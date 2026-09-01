// Command server is the Phase 1 backend entrypoint.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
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
	// mail.NewDevSender is Phase 2's accepted dev-transport stub
	// (docs/plan/phase_02.md, R-ACC-1): it logs verification/reset links
	// instead of sending real email. Swapping in a real provider later
	// means constructing a different mail.Sender here, nothing else.
	authSvc := auth.New(pool, mail.NewDevSender())
	batchWorkDir := envOr("BATCH_WORK_DIR", filepath.Join(os.TempDir(), "kicad-batch"))
	if err := os.MkdirAll(batchWorkDir, 0o700); err != nil {
		log.Fatalf("creating batch work dir: %v", err)
	}
	mux := newMux(pool, objStore, allowedOrigins(), authSvc, batchWorkDir)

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
func newMux(pool *pgxpool.Pool, objStore store.ObjectStore, origins []string, authSvc *auth.Service, batchWorkDir string) http.Handler {
	registry := newProjectRegistry(pool, objStore)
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
	// doc comment).
	schRegistry := newSchematicRegistry(pool, blobStore)
	schHub := ws.NewHub(origins, schRegistry, authSvc)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealthz)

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
	mux.HandleFunc("POST /api/projects/{id}/duplicate", handleDuplicateProject(pool, blobStore, limits, authSvc, registry))
	mux.HandleFunc("POST /api/projects/{id}/save", handleSave(pool, blobStore, registry, authSvc, limits))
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
