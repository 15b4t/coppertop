package main

// Phase 6 Track B: the analysis-only assistant endpoint. Off unless ASSISTANT_ENABLED=true and fully
// configured (fail closed). It never writes to a board: the analyst has read-only context tools and only a
// snapshot of the session (internal/assistant/agent). The LLM key is read here from the environment and goes
// nowhere but the provider adapter.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/agent"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/boardctx"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/budget"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/drc"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/provider"
	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/batch"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicadpro"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

// assistantDeps is everything the ask handler needs. Fields below the model block are filled by newMux.
type assistantDeps struct {
	model     assistant.Model
	ceilings  budget.Ceilings
	gate      *budget.Gate
	prices    budget.Prices
	limitsCfg budget.Limits
	runs      *store.AssistantRunStore
	// estTokens is reserved against rate windows at admission.
	estTokens int
	// proposals is non-nil only when ASSISTANT_PROPOSALS_ENABLED=true: the write-capable (proposal) mode is a
	// separate switch from analysis so Track B can run on its own first (plan section 6 checkpoint).
	proposals *proposalStore

	pool      *pgxpool.Pool
	registry  *ProjectRegistry
	authSvc   *auth.Service
	blobStore *store.BlobStore
	sandbox   *batch.Sandbox
	limits    *Limits
}

func envInt(key string) int {
	n, _ := strconv.Atoi(os.Getenv(key))
	return n
}

func envFloat(key string) float64 {
	f, _ := strconv.ParseFloat(os.Getenv(key), 64)
	return f
}

// assistantFromEnv returns nil (feature off) unless ASSISTANT_ENABLED=true and the provider is configured.
func assistantFromEnv(pool *pgxpool.Pool) *assistantDeps {
	if os.Getenv("ASSISTANT_ENABLED") != "true" {
		return nil
	}
	model, err := provider.ModelFromEnv()
	if err != nil {
		log.Printf("assistant: %v; assistant stays off", err)
		return nil
	}
	prices, err := provider.PricesFromEnv()
	if err != nil {
		log.Printf("assistant: %v; assistant stays off", err)
		return nil
	}
	lim := budget.Limits{
		AccountTokensPerMinute: envInt("ASSISTANT_ACCOUNT_TPM"), GlobalTokensPerMinute: envInt("ASSISTANT_GLOBAL_TPM"),
		AccountDailyUSD: envFloat("ASSISTANT_ACCOUNT_DAILY_USD"), GlobalDailyUSD: envFloat("ASSISTANT_GLOBAL_DAILY_USD"),
	}
	var ps *proposalStore
	if os.Getenv("ASSISTANT_PROPOSALS_ENABLED") == "true" {
		ps = newProposalStore()
	}
	return &assistantDeps{
		proposals: ps,
		model:     model, ceilings: budget.DefaultCeilings(), prices: prices, limitsCfg: lim,
		gate:      budget.NewGate(lim, prices, os.Getenv("ASSISTANT_KILL_SWITCH") == "true"),
		runs:      store.NewAssistantRunStore(pool),
		estTokens: 20_000,
	}
}

type askRequest struct {
	Question string `json:"question"`
	// SkipDRC asks for an answer without running real DRC first (faster/cheaper; violation and connectivity
	// questions then cannot be answered).
	SkipDRC bool `json:"skip_drc"`
}

const maxQuestionBytes = 4000

// sseWriter serializes events; the handler goroutine and the analyst callback share it.
type sseWriter struct {
	mu sync.Mutex
	w  http.ResponseWriter
	f  http.Flusher
}

func (s *sseWriter) send(event string, v any) {
	b, _ := json.Marshal(v)
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, b)
	if s.f != nil {
		s.f.Flush()
	}
}

// admit runs pre-run admission: the DB-backed daily account spend cap (so a restart cannot reset it), then the
// kill switch, token-rate backpressure and in-memory spend caps. On refusal it has already written the
// response and returns false.
func (ad *assistantDeps) admit(w http.ResponseWriter, r *http.Request, accountID string) bool {
	if ad.limitsCfg.AccountDailyUSD > 0 {
		now := time.Now().UTC()
		spent, _, err := ad.runs.SpendSince(r.Context(), accountID, time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC))
		if err != nil {
			log.Printf("assistant: spend lookup: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return false
		}
		if spent >= ad.limitsCfg.AccountDailyUSD {
			writeError(w, http.StatusTooManyRequests, "ASSISTANT_SPEND_CAP")
			return false
		}
	}
	if err := ad.gate.Admit(accountID, ad.model.ID(), ad.estTokens); err != nil {
		switch {
		case errors.Is(err, budget.ErrKilled):
			writeError(w, http.StatusServiceUnavailable, "ASSISTANT_DISABLED")
		case errors.Is(err, budget.ErrSpendUnpriced):
			log.Printf("assistant: %v", err)
			writeError(w, http.StatusServiceUnavailable, "ASSISTANT_MISCONFIGURED")
		default:
			writeError(w, http.StatusTooManyRequests, "ASSISTANT_RATE_LIMITED")
		}
		return false
	}
	return true
}

func handleAssistantAsk(ad *assistantDeps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		accountID, ok := ad.authSvc.FromRequest(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		projectID := r.PathValue("id")
		if !ad.authSvc.Owns(r.Context(), accountID, projectID) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		var req askRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil || strings.TrimSpace(req.Question) == "" || len(req.Question) > maxQuestionBytes {
			writeError(w, http.StatusBadRequest, "INVALID_QUESTION")
			return
		}

		if !ad.admit(w, r, accountID) {
			return
		}
		var settled bool
		started := time.Now()
		var usage assistant.Usage
		defer func() {
			if !settled {
				ad.gate.Settle(accountID, ad.model.ID(), ad.estTokens, usage)
			}
		}()

		var kicadVersionStr string
		if err := ad.pool.QueryRow(r.Context(), `SELECT kicad_version FROM projects WHERE id = $1`, projectID).Scan(&kicadVersionStr); err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		formatVersion, err := strconv.Atoi(kicadVersionStr)
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		router, err := ad.registry.routerFor(r.Context(), projectID)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		sse := &sseWriter{w: w, f: fl}

		sess := router.Session()
		snapText, docVersion := sess.Snapshot()
		bc := &boardctx.Context{Snap: boardctx.Take(sess)}
		if bc.Snap.DocVersion != docVersion {
			// A mutation landed between the two reads; the text we would DRC is not the snapshot we describe.
			// Retry once; analysis is advisory, but its evidence must match.
			snapText, _ = sess.Snapshot()
			bc.Snap = boardctx.Take(sess)
		}

		drcRuns := 0
		if !req.SkipDRC && ad.sandbox != nil && ad.limits.allowBatch(accountID) {
			sse.send("status", map[string]string{"stage": "running DRC"})
			rep, err := drc.SandboxRunner{Sandbox: ad.sandbox}.Run(r.Context(), snapText, formatVersion)
			drcRuns = 1
			if err != nil {
				log.Printf("assistant: drc: %v", err)
				sse.send("status", map[string]string{"stage": "DRC unavailable; answering without it"})
			} else {
				bc.DRC = &rep
			}
		}
		if doc, hadFile, err := loadProjectPro(r.Context(), ad.pool, ad.blobStore, projectID); err == nil && hadFile {
			rules := &boardctx.Rules{}
			if raw, err := kicadpro.NetClasses(doc); err == nil {
				for _, c := range raw {
					rules.NetClasses = append(rules.NetClasses, kicadpro.ToNetClass(c))
				}
			}
			if raw, err := kicadpro.NetClassPatterns(doc); err == nil {
				for _, p := range raw {
					rules.Patterns = append(rules.Patterns, kicadpro.ToNetClassPattern(p))
				}
			}
			bc.Rules = rules
		}

		sse.send("status", map[string]string{"stage": "thinking"})
		an := &agent.Analyst{Model: ad.model, Ceilings: ad.ceilings, OnToolCall: func(name string) { sse.send("tool", map[string]string{"name": name}) }}
		ans := an.Ask(r.Context(), bc, req.Question)
		usage = ans.Usage
		ad.gate.Settle(accountID, ad.model.ID(), ad.estTokens, ans.Usage)
		settled = true

		var cost *float64
		if c, ok := ad.prices.Cost(ad.model.ID(), ans.Usage); ok {
			cost = &c
		}
		base := int64(docVersion)
		if _, err := ad.runs.Insert(r.Context(), store.AssistantRun{
			AccountID: accountID, ProjectID: projectID, Kind: "analysis", Model: ans.Model, StartedAt: started,
			WallMS: ans.Wall.Milliseconds(), TokensIn: ans.Usage.TokensIn, TokensOut: ans.Usage.TokensOut, TokensCached: ans.Usage.CachedIn,
			ToolCalls: ans.ToolCalls, Iterations: ans.Iterations, DRCRuns: drcRuns, CostUSD: cost,
			Outcome: string(ans.Outcome), StopReason: ans.StopReason, BaseDocVersion: &base,
		}); err != nil {
			log.Printf("assistant: recording run: %v", err)
		}
		sse.send("answer", struct {
			agent.Answer
			DocVersion uint64 `json:"doc_version"`
			DRCRan     bool   `json:"drc_ran"`
		}{ans, docVersion, bc.DRC != nil})
	}
}
