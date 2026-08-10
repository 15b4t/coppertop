GO := $(shell command -v go 2>/dev/null || echo /usr/local/go/bin/go)
PNPM := corepack pnpm@10.34.5

.PHONY: verify backend-verify frontend-verify fuzz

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
