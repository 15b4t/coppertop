// Command server is the Phase 1 backend entrypoint.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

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

	objStore := &store.LocalDiskStore{Root: envOr("STORAGE_ROOT", "./data")}
	mux := newMux(pool, objStore, allowedOrigins())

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
func newMux(pool *pgxpool.Pool, objStore store.ObjectStore, origins []string) http.Handler {
	registry := newProjectRegistry(pool, objStore)
	hub := ws.NewHub(origins, registry)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleHealthz)
	mux.HandleFunc("POST /api/projects", handleUpload(pool, objStore))
	mux.HandleFunc("POST /api/projects/{id}/save", handleSave(pool, objStore, registry))
	mux.HandleFunc("GET /api/projects/{id}/revisions/{n}/download", handleDownload(pool, objStore))
	mux.HandleFunc("GET /ws/projects/{id}", func(w http.ResponseWriter, r *http.Request) {
		hub.Upgrade(w, r, r.PathValue("id"))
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
