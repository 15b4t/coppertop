#!/usr/bin/env bash
# Builds and runs the backend and frontend together for a local/single-box
# deployment. Not a production orchestrator (no TLS, no process supervisor,
# no zero-downtime reload) -- see docs/architecture_phase_01.md for the
# real deployment target. This is the "run both halves as one thing" script
# CONTRIBUTING.md's dev workflow doesn't otherwise provide.
#
# Reads backend/.env and frontend/.env if present; every variable also has
# a hardcoded fallback below so the script still runs against a missing or
# partial .env (dev-mode defaults only -- never use these in production).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GO="$(command -v go 2>/dev/null || echo /usr/local/go/bin/go)"
PNPM="corepack pnpm@10.34.5"
RUN_DIR="$ROOT/tmp/run"
mkdir -p "$RUN_DIR"
BACKEND_PID_FILE="$RUN_DIR/backend.pid"
BACKEND_LOG="$RUN_DIR/backend.log"

log() { echo "[deploy] $*"; }

# --- load env with fallbacks -------------------------------------------
# Precedence: already-exported shell env > backend/.env > hardcoded default
# below. This lets a real deployment override via the environment without
# editing a checked-out .env file.
if [ -f "$ROOT/backend/.env" ]; then
  while IFS='=' read -r key value; do
    [[ "$key" =~ ^[A-Za-z_][A-Za-z0-9_]*$ ]] || continue
    if [ -z "${!key:-}" ]; then
      export "$key=$value"
    fi
  done < <(grep -v '^\s*#' "$ROOT/backend/.env" | grep -v '^\s*$')
else
  log "backend/.env not found, using built-in dev defaults"
fi

: "${PORT:=8080}"
: "${DATABASE_URL:=postgres://pcb:pcb@localhost:5432/pcb_design_ai}"
: "${DEV_API_KEY:=change-me-for-local-dev}"
: "${STORAGE_ROOT:=$ROOT/backend/data}"
: "${FRONTEND_PORT:=4173}"
: "${WS_ALLOWED_ORIGINS:=http://localhost:$FRONTEND_PORT}"

export PORT DATABASE_URL DEV_API_KEY STORAGE_ROOT WS_ALLOWED_ORIGINS

# --- stop a previous run, if any ----------------------------------------
if [ -f "$BACKEND_PID_FILE" ] && kill -0 "$(cat "$BACKEND_PID_FILE")" 2>/dev/null; then
  log "stopping previous backend (pid $(cat "$BACKEND_PID_FILE"))"
  kill "$(cat "$BACKEND_PID_FILE")" 2>/dev/null || true
  wait "$(cat "$BACKEND_PID_FILE")" 2>/dev/null || true
fi
rm -f "$BACKEND_PID_FILE"

cleanup() {
  if [ -f "$BACKEND_PID_FILE" ]; then
    log "shutting down backend"
    kill "$(cat "$BACKEND_PID_FILE")" 2>/dev/null || true
    rm -f "$BACKEND_PID_FILE"
  fi
}
trap cleanup EXIT INT TERM

# --- build backend --------------------------------------------------------
log "building backend"
(cd "$ROOT/backend" && "$GO" build -o bin/server ./cmd/server)

# --- apply schema migration if not already applied ------------------------
if command -v psql >/dev/null 2>&1; then
  if [ "$(psql "$DATABASE_URL" -tAc "SELECT to_regclass('public.projects')" 2>/dev/null || true)" = "" ]; then
    log "applying schema migration"
    psql "$DATABASE_URL" -f "$ROOT/backend/internal/store/migrations/0001_init.sql"
  else
    log "schema already present, skipping migration"
  fi
else
  log "WARNING: psql not found -- skipping migration check; ensure the schema is already applied"
fi

# --- start backend ---------------------------------------------------------
mkdir -p "$STORAGE_ROOT"
log "starting backend on :$PORT (origins: $WS_ALLOWED_ORIGINS)"
(cd "$ROOT/backend" && ./bin/server >"$BACKEND_LOG" 2>&1 &
 echo $! >"$BACKEND_PID_FILE")

for _ in $(seq 1 30); do
  if curl -fsS "http://localhost:$PORT/healthz" >/dev/null 2>&1; then
    log "backend healthy"
    break
  fi
  sleep 0.5
done
if ! curl -fsS "http://localhost:$PORT/healthz" >/dev/null 2>&1; then
  log "backend did not become healthy -- see $BACKEND_LOG"
  cat "$BACKEND_LOG"
  exit 1
fi

# --- build frontend, pointed at the backend that's actually running -------
log "building frontend"
export VITE_API_BASE_URL="http://localhost:$PORT"
export VITE_DEV_API_KEY="$DEV_API_KEY"
(cd "$ROOT/frontend" && $PNPM install --frozen-lockfile && $PNPM run build)

# --- serve frontend (foreground) -------------------------------------------
log "serving frontend on :$FRONTEND_PORT"
log "backend:  http://localhost:$PORT"
log "frontend: http://localhost:$FRONTEND_PORT"
(cd "$ROOT/frontend" && exec $PNPM run preview -- --port "$FRONTEND_PORT" --host --strictPort)
