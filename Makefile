GO := $(shell command -v go 2>/dev/null || echo /usr/local/go/bin/go)
PNPM := corepack pnpm@10.34.5

.PHONY: verify backend-verify frontend-verify fuzz bench-corpus deploy

verify: backend-verify frontend-verify

backend-verify:
	cd backend && $(GO) build ./... && $(GO) vet ./... && $(GO) test ./... && golangci-lint run

frontend-verify:
	cd frontend && $(PNPM) install --frozen-lockfile
	cd frontend && $(PNPM) run lint
	cd frontend && $(PNPM) run typecheck
	cd frontend && $(PNPM) run test
	cd frontend && $(PNPM) run bench

# Not part of the default gate: each run takes ~60s. Run before release.
fuzz:
	cd backend && $(GO) test ./internal/kicad -run Fuzz -fuzz=Fuzz -fuzztime=60s

# Not part of the default gate: characterizes performance across the full
# corpus (backend/bench_results/README.md), doesn't gate correctness.
bench-corpus:
	cd backend && $(GO) run ./cmd/corpusbench

# Builds and runs backend + frontend together for local/single-box use.
deploy:
	./scripts/deploy.sh
