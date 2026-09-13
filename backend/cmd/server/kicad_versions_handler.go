package main

import (
	"net/http"
	"sort"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// handleKicadVersions exposes internal/kicad.SupportedVersions as a plain
// JSON list (QA-6): ImportScreen peeks a picked file's own (version ...)
// integer client-side and checks it against this, so it can warn *before*
// committing an upload that the backend would only mark read-only after
// the fact. Unauthenticated and cacheable like /healthz -- which versions
// this server accepts isn't account-specific or sensitive, and hardcoding
// the same list into the frontend instead would drift the moment
// versions.go's own allowlist changes, exactly the kind of duplicated
// fact CLAUDE.md's "do not guess file-format facts" section warns against.
func handleKicadVersions(w http.ResponseWriter, _ *http.Request) {
	versions := make([]string, 0, len(kicad.SupportedVersions))
	for v := range kicad.SupportedVersions {
		versions = append(versions, v)
	}
	sort.Strings(versions)
	writeJSON(w, http.StatusOK, map[string]any{"supported": versions})
}
