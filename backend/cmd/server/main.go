// Command server is the Phase 1 backend entrypoint.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/mail"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
	"github.com/15b4t/pcb_design_ai/backend/internal/ws"
)

func main() {
	addr := ":" + envOr("PORT", "8080")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := store.Open(ctx, envOr("DATABASE_URL", ""))
	if err != nil {
		log.Fatalf("connecting to Postgres: %v", err)
	}
	defer pool.Close()

	if err := store.ApplyMigrations(ctx, pool); err != nil {
		log.Fatalf("applying migrations: %v", err)
	}

	objStore := &store.LocalDiskStore{Root: envOr("STORAGE_ROOT", "./data")}
	mailSender, err := buildMailSender()
	if err != nil {
		log.Fatalf("configuring mail sender: %v", err)
	}
	authSvc := auth.New(pool, mailSender)
	batchWorkDir := envOr("BATCH_WORK_DIR", filepath.Join(os.TempDir(), "kicad-batch"))
	if err := os.MkdirAll(batchWorkDir, 0o700); err != nil {
		log.Fatalf("creating batch work dir: %v", err)
	}
	mux := newMux(pool, objStore, allowedOrigins(), authSvc, batchWorkDir, retentionConfigFromEnv(), evictionConfigFromEnv())

	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("listening on %s", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("graceful shutdown failed: %v", err)
	}
}

// newMux wires every route. Factored out of main so tests can build the
// exact same server against a test Postgres and a temp-dir object store.
func newMux(pool *pgxpool.Pool, objStore store.ObjectStore, origins []string, authSvc *auth.Service, batchWorkDir string, retentionCfg RetentionConfig, evictionCfg EvictionConfig) http.Handler {
	return newMuxWithAssistant(pool, objStore, origins, authSvc, batchWorkDir, retentionCfg, evictionCfg, assistantFromEnv(pool))
}

// newMuxWithAssistant is newMux with the assistant wiring supplied by the caller (nil = feature off), so tests
// can inject a fake model. With ad == nil no assistant route exists and behavior is identical to main.
func newMuxWithAssistant(pool *pgxpool.Pool, objStore store.ObjectStore, origins []string, authSvc *auth.Service, batchWorkDir string, retentionCfg RetentionConfig, evictionCfg EvictionConfig, ad *assistantDeps) http.Handler {
	registry := newProjectRegistry(pool, objStore, evictionCfg)
	hub := ws.NewHub(origins, registry, authSvc)
	limits := newLimits(pool)
	blobStore := store.NewBlobStore(objStore, pool)
	sandbox := newBatchSandbox(batchWorkDir)
	convertSandbox := newConvertSandbox(batchWorkDir)

	// schRegistry/schHub are a second, independent WS serving stack for a
	// project's .kicad_sch document (Phase 3 slice 2) -- a separate Hub
	// (not a second route dispatched through the same one) since Hub binds
	// one Handler for its whole lifetime, and registry/schRegistry must
	// never share an in-memory router cache (see SchematicRegistry's own
	// doc comment). Each gets its own EvictionConfig instance (same
	// values) since ISS-04's eviction is per-Registry, not shared state.
	schRegistry := newSchematicRegistry(pool, blobStore, evictionCfg)
	schHub := ws.NewHub(origins, schRegistry, authSvc)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealthz)
	mux.HandleFunc("GET /api/kicad-versions", handleKicadVersions)

	mux.HandleFunc("POST /api/auth/signup", handleSignup(authSvc))
	mux.HandleFunc("POST /api/auth/verify-email", handleVerifyEmail(authSvc))
	mux.HandleFunc("POST /api/auth/login", handleLogin(authSvc))
	mux.HandleFunc("POST /api/auth/logout", handleLogout(authSvc))
	mux.HandleFunc("POST /api/auth/password-reset/request", handlePasswordResetRequest(authSvc))
	mux.HandleFunc("POST /api/auth/password-reset/confirm", handlePasswordResetConfirm(authSvc))

	mux.HandleFunc("POST /api/projects", handleUpload(pool, blobStore, authSvc, limits))
	mux.HandleFunc("POST /api/projects/import", handleImport(pool, blobStore, convertSandbox, authSvc, limits))
	mux.HandleFunc("POST /api/projects/blank", handleCreateBlankProject(pool, blobStore, authSvc, limits))
	mux.HandleFunc("GET /api/projects", handleListProjects(pool, authSvc))
	mux.HandleFunc("PATCH /api/projects/{id}", handleRenameProject(pool, authSvc))
	mux.HandleFunc("DELETE /api/projects/{id}", handleDeleteProject(pool, blobStore, limits, authSvc, registry))
	mux.HandleFunc("POST /api/projects/{id}/archive", handleSetArchived(pool, authSvc, true))
	mux.HandleFunc("POST /api/projects/{id}/unarchive", handleSetArchived(pool, authSvc, false))
	mux.HandleFunc("POST /api/projects/{id}/duplicate", handleDuplicateProject(pool, blobStore, limits, authSvc, registry, schRegistry))
	mux.HandleFunc("POST /api/projects/{id}/save", handleSave(pool, blobStore, registry, authSvc, limits, retentionCfg))
	mux.HandleFunc("GET /api/projects/{id}/revisions/{n}/download", handleDownload(pool, objStore, authSvc))
	mux.HandleFunc("GET /api/projects/{id}/export/svg", handleExportSVG(sandbox, pool, registry, authSvc, limits))
	mux.HandleFunc("GET /api/projects/{id}/export/gerbers", handleExportGerbers(sandbox, pool, registry, authSvc, limits))
	mux.HandleFunc("GET /api/projects/{id}/export/drill", handleExportDrill(sandbox, pool, registry, authSvc, limits))
	mux.HandleFunc("GET /api/projects/{id}/export/position", handleExportPosition(sandbox, pool, registry, authSvc, limits))
	mux.HandleFunc("GET /api/projects/{id}/export/fab-drawing", handleExportFabDrawing(sandbox, pool, registry, authSvc, limits))
	mux.HandleFunc("GET /api/projects/{id}/export/bom", handleExportBOM(sandbox, pool, schRegistry, authSvc, limits))
	mux.HandleFunc("GET /api/projects/{id}/manufacturing/readiness", handleManufacturingReadiness(sandbox, pool, registry, schRegistry, authSvc, limits))
	mux.HandleFunc("GET /api/projects/{id}/manufacturing/package", handleGenerateManufacturingPackage(sandbox, pool, registry, schRegistry, authSvc, limits))
	mux.HandleFunc("POST /api/projects/{id}/drc", handleDRC(sandbox, pool, registry, authSvc, limits))
	mux.HandleFunc("GET /api/projects/{id}/net-classes", handleGetNetClasses(pool, blobStore, authSvc))
	mux.HandleFunc("POST /api/projects/{id}/net-classes", handleCreateNetClass(pool, blobStore, authSvc, limits))
	mux.HandleFunc("PATCH /api/projects/{id}/net-classes/{name}", handleEditNetClass(pool, blobStore, authSvc, limits))
	mux.HandleFunc("DELETE /api/projects/{id}/net-classes/{name}", handleDeleteNetClass(pool, blobStore, authSvc, limits))
	mux.HandleFunc("POST /api/projects/{id}/net-class-patterns", handleCreateNetClassPattern(pool, blobStore, authSvc, limits))
	mux.HandleFunc("DELETE /api/projects/{id}/net-class-patterns/{index}", handleDeleteNetClassPattern(pool, blobStore, authSvc, limits))
	mux.HandleFunc("PUT /api/projects/{id}/design-rule-presets", handleSetDesignRulePresets(pool, blobStore, authSvc, limits))
	mux.HandleFunc("GET /api/projects/{id}/schematic", handleGetSchematic(pool, blobStore, authSvc))
	mux.HandleFunc("POST /api/projects/{id}/schematic", handleUploadSchematic(pool, blobStore, authSvc, limits, schRegistry))
	mux.HandleFunc("POST /api/projects/{id}/schematic/blank", handleCreateBlankSchematic(pool, blobStore, authSvc, limits, schRegistry))
	mux.HandleFunc("POST /api/projects/{id}/schematic/generate-from-pcb", handleGenerateSchematicFromPCB(pool, blobStore, registry, authSvc, limits, schRegistry))
	mux.HandleFunc("POST /api/projects/{id}/schematic/save", handleSaveSchematic(pool, blobStore, schRegistry, authSvc, limits))
	mux.HandleFunc("POST /api/projects/{id}/netlist", handleNetlist(sandbox, pool, schRegistry, authSvc, limits))
	mux.HandleFunc("POST /api/projects/{id}/erc", handleERC(sandbox, pool, schRegistry, authSvc, limits))
	mux.HandleFunc("POST /api/projects/{id}/sync-pcb/preview", handleSyncPreview(sandbox, pool, registry, schRegistry, authSvc, limits))
	mux.HandleFunc("POST /api/projects/{id}/sync-pcb/apply", handleSyncApply(sandbox, pool, registry, schRegistry, authSvc, limits))
	if ad != nil {
		ad.sandbox, ad.pool, ad.registry, ad.authSvc, ad.blobStore = sandbox, pool, registry, authSvc, blobStore
		ad.limits = limits
		mux.HandleFunc("POST /api/projects/{id}/assistant/ask", handleAssistantAsk(ad))
		if ad.proposals != nil {
			mux.HandleFunc("POST /api/projects/{id}/assistant/propose", handleAssistantPropose(ad))
			mux.HandleFunc("GET /api/projects/{id}/assistant/proposals/{pid}", handleAssistantProposal(ad))
			mux.HandleFunc("POST /api/projects/{id}/assistant/proposals/{pid}/merge", handleAssistantMerge(ad))
			mux.HandleFunc("POST /api/projects/{id}/assistant/proposals/{pid}/reject", handleAssistantReject(ad))
		}
	}
	mux.HandleFunc("GET /api/footprints/search", handleSearchFootprints(authSvc))
	mux.HandleFunc("GET /api/symbols/search", handleSearchSymbols(authSvc))
	mux.HandleFunc("GET /ws/projects/{id}", func(w http.ResponseWriter, r *http.Request) {
		hub.Upgrade(w, r, r.PathValue("id"))
	})
	mux.HandleFunc("GET /ws/projects/{id}/schematic", func(w http.ResponseWriter, r *http.Request) {
		schHub.Upgrade(w, r, r.PathValue("id"))
	})
	return withCORS(origins, mux)
}

func handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write([]byte("ok")); err != nil {
		log.Printf("healthz write: %v", err)
	}
}

// allowedOrigins is the WS_ALLOWED_ORIGINS env var, comma-separated. There
// is no default: an unset value means no Origin is ever accepted, failing
// closed rather than accidentally permissive (CLAUDE.md "Backend
// conventions": CheckOrigin must be set explicitly).
func allowedOrigins() []string {
	v := os.Getenv("WS_ALLOWED_ORIGINS")
	if v == "" {
		return nil
	}
	return strings.Split(v, ",")
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// Defaults for ISS-03's checkpoint promotion/retention policy
// (RetentionConfig, handlers.go), overridable via CHECKPOINT_PROMOTION_BYTES
// / CHECKPOINT_RETENTION_DEPTH (retentionConfigFromEnv below) so an operator
// can retune them without a redeploy -- both numbers were decided from real
// measurements against this project's own Postgres/corpus
// (tmp/planning/architecture_review_fix_plan.md's ISS-03 section):
// defaultCheckpointPromotionBytes is the middle of a measured 2-5MB
// reasonable range, defaultCheckpointRetentionDepth is the proposal's own
// R≈10 logarithmic-retention example.
const (
	defaultCheckpointPromotionBytes = 3 * 1024 * 1024 // 3 MiB
	defaultCheckpointRetentionDepth = 10
)

// retentionConfigFromEnv reads CHECKPOINT_PROMOTION_BYTES and
// CHECKPOINT_RETENTION_DEPTH, falling back to the defaults above when unset
// or unparsable (a malformed override is logged and ignored rather than
// crashing startup -- consistent with this file's other envOr-based config,
// none of which fails startup on a bad value either).
func retentionConfigFromEnv() RetentionConfig {
	cfg := RetentionConfig{
		PromotionBytes: defaultCheckpointPromotionBytes,
		RetentionDepth: defaultCheckpointRetentionDepth,
	}
	if v := os.Getenv("CHECKPOINT_PROMOTION_BYTES"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			cfg.PromotionBytes = n
		} else {
			log.Printf("CHECKPOINT_PROMOTION_BYTES=%q invalid, using default %d", v, defaultCheckpointPromotionBytes)
		}
	}
	if v := os.Getenv("CHECKPOINT_RETENTION_DEPTH"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.RetentionDepth = n
		} else {
			log.Printf("CHECKPOINT_RETENTION_DEPTH=%q invalid, using default %d", v, defaultCheckpointRetentionDepth)
		}
	}
	return cfg
}

// EvictionConfig controls ISS-04's session-eviction policy: how long an
// idle (zero active connections) cached router survives before being
// dropped, and a resident-count backstop for handling many concurrently
// *active* projects at once. Either field zero disables that mechanism.
// See docs/architecture.md's "Process topology and session residency"
// section for the topology decision this implements (single-instance with
// a documented RAM ceiling, not multi-instance sticky routing).
type EvictionConfig struct {
	IdleTimeout         time.Duration
	MaxResidentSessions int
}

// Defaults for ISS-04's eviction policy, overridable via
// EVICTION_IDLE_TIMEOUT / EVICTION_MAX_RESIDENT (evictionConfigFromEnv
// below), following the same env-configurable-with-a-documented-default
// pattern as ISS-03's RetentionConfig -- deliberately not hardcoded to a
// single "correct" number, because nothing in the original planning notes or any
// the original planning notes states a target concurrent-user or concurrent-
// project count to derive one from (verified by direct search before this
// was written). defaultEvictionIdleTimeout is a conservative guess at a
// reasonable "stepped away" grace period, not a measured number.
// defaultEvictionMaxResident is grounded in real data where a guess isn't
// needed: backend/bench_results/corpus_bench.ndjson's
// session_resident_bytes_total across the full 34-board corpus has a
// median of ~1.3MB but a max of ~286MB (the largest real board on hand,
// jetson-agx-thor-baseboard.kicad_pcb) -- 200 residents is comfortably
// bounded (a few GB) if most concurrently-open projects are corpus-typical
// size, but could reach tens of GB in a worst case of all-large-boards;
// operators should retune this once a real RAM ceiling is decided for the
// actual deployment target, which this project has not chosen yet.
const (
	defaultEvictionIdleTimeout = 20 * time.Minute
	defaultEvictionMaxResident = 200
)

// evictionConfigFromEnv reads EVICTION_IDLE_TIMEOUT (a Go duration string,
// e.g. "20m") and EVICTION_MAX_RESIDENT, falling back to the defaults above
// when unset or unparsable -- same malformed-override-is-logged-not-fatal
// behavior as retentionConfigFromEnv.
func evictionConfigFromEnv() EvictionConfig {
	cfg := EvictionConfig{
		IdleTimeout:         defaultEvictionIdleTimeout,
		MaxResidentSessions: defaultEvictionMaxResident,
	}
	if v := os.Getenv("EVICTION_IDLE_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			cfg.IdleTimeout = d
		} else {
			log.Printf("EVICTION_IDLE_TIMEOUT=%q invalid, using default %s", v, defaultEvictionIdleTimeout)
		}
	}
	if v := os.Getenv("EVICTION_MAX_RESIDENT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.MaxResidentSessions = n
		} else {
			log.Printf("EVICTION_MAX_RESIDENT=%q invalid, using default %d", v, defaultEvictionMaxResident)
		}
	}
	return cfg
}

// buildMailSender selects the outbound mail.Sender based on MAIL_PROVIDER
// (default "dev", preserving today's local-dev behavior). "dev" never
// contacts a real provider -- it only logs and records messages in memory
// -- so selecting it logs a loud, unmissable startup warning every time:
// this is exactly the gap a real deployment could otherwise hit silently
// (password-reset tokens only ever reaching stdout, never a real inbox).
// "smtp" wires a real mail.SMTPSender from SMTP_* env vars and fails
// startup loudly if a required one is missing, rather than silently
// falling back to DevSender.
func buildMailSender() (mail.Sender, error) {
	switch provider := envOr("MAIL_PROVIDER", "dev"); provider {
	case "dev":
		log.Printf("WARNING: MAIL_PROVIDER=dev -- password reset emails will NOT be delivered, only logged. Set MAIL_PROVIDER=smtp for real delivery.")
		return mail.NewDevSender(), nil
	case "smtp":
		return buildSMTPSender()
	default:
		return nil, fmt.Errorf("unknown MAIL_PROVIDER %q (expected \"dev\" or \"smtp\")", provider)
	}
}

func buildSMTPSender() (mail.Sender, error) {
	host := os.Getenv("SMTP_HOST")
	portStr := os.Getenv("SMTP_PORT")
	from := os.Getenv("SMTP_FROM")
	username := os.Getenv("SMTP_USERNAME")
	password := os.Getenv("SMTP_PASSWORD")

	var missing []string
	if host == "" {
		missing = append(missing, "SMTP_HOST")
	}
	if portStr == "" {
		missing = append(missing, "SMTP_PORT")
	}
	if from == "" {
		missing = append(missing, "SMTP_FROM")
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("MAIL_PROVIDER=smtp requires %s to be set", strings.Join(missing, ", "))
	}
	if (username == "") != (password == "") {
		return nil, fmt.Errorf("MAIL_PROVIDER=smtp: SMTP_USERNAME and SMTP_PASSWORD must both be set or both be empty")
	}

	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, fmt.Errorf("invalid SMTP_PORT %q: %w", portStr, err)
	}

	implicitTLS := envOr("SMTP_IMPLICIT_TLS", "false") == "true"

	log.Printf("mail: using SMTP provider host=%s port=%d from=%s", host, port, from)
	return mail.NewSMTPSender(mail.SMTPConfig{
		Host:        host,
		Port:        port,
		Username:    username,
		Password:    password,
		From:        from,
		ImplicitTLS: implicitTLS,
	}), nil
}
