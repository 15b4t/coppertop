#!/usr/bin/env bash
# Builds the backend binary and the frontend bundle into dist/.
#
#   scripts/build.sh              build for this machine
#   scripts/build.sh --release    cross-compile archives for linux, macOS and Windows (amd64 and arm64)
#
# Environment:
#   VERSION             version string for archive names (default: git describe, else "dev")
#   VITE_API_BASE_URL   backend URL baked into the frontend (default http://localhost:8080)
#   VITE_DEV_API_KEY    dev API key baked into the frontend (default change-me-for-local-dev)
#
# The backend is pure Go (CGO_ENABLED=0), so cross-compiling needs nothing but the Go toolchain.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GO="$(command -v go 2>/dev/null || echo /usr/local/go/bin/go)"
PNPM="corepack pnpm@10.34.5"
DIST="$ROOT/dist"
VERSION="${VERSION:-$(git -C "$ROOT" describe --tags --always --dirty 2>/dev/null || echo dev)}"
RELEASE=0
[ "${1:-}" = "--release" ] && RELEASE=1

log() { echo "[build] $*"; }

rm -rf "$DIST"
mkdir -p "$DIST"

log "building frontend ($VERSION)"
export VITE_API_BASE_URL="${VITE_API_BASE_URL:-http://localhost:8080}"
export VITE_DEV_API_KEY="${VITE_DEV_API_KEY:-change-me-for-local-dev}"
(cd "$ROOT/frontend" && $PNPM install --frozen-lockfile && $PNPM run build)
cp -r "$ROOT/frontend/dist" "$DIST/web"

build_backend() { # os arch out
  (cd "$ROOT/backend" && CGO_ENABLED=0 GOOS="$1" GOARCH="$2" "$GO" build -trimpath -ldflags "-s -w" -o "$3" ./cmd/server)
}

if [ "$RELEASE" -eq 0 ]; then
  log "building backend"
  build_backend "$("$GO" env GOOS)" "$("$GO" env GOARCH)" "$DIST/pcb-server"
  log "done: $DIST (pcb-server, web/)"
  exit 0
fi

for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
  os="${target%/*}"; arch="${target#*/}"
  name="pcb-editor_${VERSION}_${os}_${arch}"
  stage="$DIST/$name"
  bin="pcb-server"; [ "$os" = "windows" ] && bin="pcb-server.exe"
  log "building $name"
  mkdir -p "$stage"
  build_backend "$os" "$arch" "$stage/$bin"
  cp -r "$DIST/web" "$stage/web"
  cp "$ROOT/README.md" "$ROOT/LICENSE" "$ROOT/THIRD_PARTY_NOTICES.md" "$ROOT/docker-compose.yml" "$stage/"
  cp "$ROOT/backend/.env.example" "$stage/.env.example"
  if [ "$os" = "windows" ]; then
    (cd "$DIST" && zip -qr "$name.zip" "$name")
  else
    tar -C "$DIST" -czf "$DIST/$name.tar.gz" "$name"
  fi
  rm -rf "$stage"
done
(cd "$DIST" && sha256sum *.tar.gz *.zip > SHA256SUMS)
log "done: $DIST"
ls -1 "$DIST"
