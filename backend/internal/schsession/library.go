package schsession

import (
	"sync"

	"github.com/15b4t/pcb_design_ai/backend/internal/symbollib"
)

// symbolLibraryOnce lazily loads the hosted symbol library exactly once
// per process -- mirrors internal/session's own loadedFootprintLibrary
// singleton (create_footprint.go).
var (
	symbolLibraryOnce sync.Once
	symbolLibrary     *symbollib.Library
	symbolLibraryErr  error
)

func loadedSymbolLibrary() (*symbollib.Library, error) {
	symbolLibraryOnce.Do(func() {
		symbolLibrary, symbolLibraryErr = symbollib.New()
	})
	return symbolLibrary, symbolLibraryErr
}
