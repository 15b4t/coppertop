// Read-only access to the hosted footprint library (R-LIB-1/2/4,
// internal/footprintlib) for the frontend's footprint-placement tool
// (CREATE_FOOTPRINT, see docs/architecture/session-and-protocol.md's "The
// object lifecycle protocol"). Not project-scoped: the library is
// shared, static, seeded data, not a project's own state -- any
// authenticated account can browse/search it, matching how the library
// itself has no per-account ownership concept.
package main

import (
	"net/http"
	"sync"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/footprintlib"
)

// searchResultLimit bounds a search response the same way any other list
// endpoint in this codebase would -- the library has under 1,000 entries
// today, but an unqualified/broad query ("r") could still match most of
// them.
const searchResultLimit = 60

var (
	footprintLibraryOnce sync.Once
	footprintLibrary     *footprintlib.Library
	footprintLibraryErr  error
)

// loadedFootprintLibrary lazily parses the embedded seed data once per
// process -- mirrors internal/session/create_footprint.go's own identical
// singleton, kept separate rather than exported from that package since
// cmd/server has no other reason to depend on internal/session's internals.
func loadedFootprintLibrary() (*footprintlib.Library, error) {
	footprintLibraryOnce.Do(func() {
		footprintLibrary, footprintLibraryErr = footprintlib.New()
	})
	return footprintLibrary, footprintLibraryErr
}

type footprintSearchResult struct {
	ID          string   `json:"id"`
	Library     string   `json:"library"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	PadCount    int      `json:"pad_count"`
}

// handleSearchFootprints implements GET /api/footprints/search?q=.... An
// empty/missing q returns the library's full contents (capped), matching
// how a placement tool's initial "browse" view (before the user types
// anything) still needs something to show.
func handleSearchFootprints(authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := authSvc.FromRequest(r); !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		lib, err := loadedFootprintLibrary()
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		query := r.URL.Query().Get("q")
		var results []*footprintlib.Footprint
		if query == "" {
			results = lib.All()
		} else {
			results = lib.Search(query)
		}
		if len(results) > searchResultLimit {
			results = results[:searchResultLimit]
		}

		out := make([]footprintSearchResult, len(results))
		for i, fp := range results {
			out[i] = footprintSearchResult{
				ID: fp.ID, Library: fp.Library, Name: fp.Name,
				Description: fp.Description, Tags: fp.Tags, PadCount: fp.PadCount,
			}
		}
		writeJSON(w, http.StatusOK, out)
	}
}
