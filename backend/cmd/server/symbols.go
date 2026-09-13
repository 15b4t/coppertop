// Read-only access to the hosted schematic symbol library (R-LIB-5/6/9,
// internal/symbollib) for the frontend's symbol-placement tool
// (CREATE_SYMBOL, see docs/architecture/schematic-editor.md's "The real
// action set"). Not project-scoped, same rationale as
// footprints.go's own handler one phase earlier: shared, static, seeded
// data, not per-account state.
package main

import (
	"net/http"
	"sync"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/symbollib"
)

var (
	symbolLibraryOnce sync.Once
	symbolLibrary     *symbollib.Library
	symbolLibraryErr  error
)

// loadedSymbolLibrary lazily parses the embedded seed data once per
// process -- mirrors loadedFootprintLibrary above.
func loadedSymbolLibrary() (*symbollib.Library, error) {
	symbolLibraryOnce.Do(func() {
		symbolLibrary, symbolLibraryErr = symbollib.New()
	})
	return symbolLibrary, symbolLibraryErr
}

type symbolSearchResult struct {
	ID              string   `json:"id"`
	Library         string   `json:"library"`
	Name            string   `json:"name"`
	ReferencePrefix string   `json:"reference_prefix"`
	Description     string   `json:"description"`
	Keywords        []string `json:"keywords"`
	IsPower         bool     `json:"is_power"`
	PinCount        int      `json:"pin_count"`
	UnitCount       int      `json:"unit_count"`
}

// handleSearchSymbols implements GET /api/symbols/search?q=.... An
// empty/missing q returns the library's full contents (capped), same
// convention handleSearchFootprints already establishes.
func handleSearchSymbols(authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := authSvc.FromRequest(r); !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		lib, err := loadedSymbolLibrary()
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		query := r.URL.Query().Get("q")
		var results []*symbollib.Symbol
		if query == "" {
			results = lib.All()
		} else {
			results = lib.Search(query)
		}
		if len(results) > searchResultLimit {
			results = results[:searchResultLimit]
		}

		out := make([]symbolSearchResult, len(results))
		for i, sym := range results {
			out[i] = symbolSearchResult{
				ID: sym.ID, Library: sym.Library, Name: sym.Name,
				ReferencePrefix: sym.ReferencePrefix, Description: sym.Description,
				Keywords: sym.Keywords, IsPower: sym.IsPower,
				PinCount: sym.PinCount, UnitCount: sym.UnitCount,
			}
		}
		writeJSON(w, http.StatusOK, out)
	}
}
