package symbollib

import (
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

// ErrNotFound is returned by Get/Instantiate when no symbol matches the
// requested ID (R-LIB-9: a missing symbol is a visible, non-destructive
// gap, never a silent substitution) -- same convention footprintlib.ErrNotFound
// already establishes one phase earlier.
var ErrNotFound = errors.New("symbollib: symbol not found")

// Library is a loaded, searchable set of symbols plus the provenance label
// (R-LIB-5) they were seeded from.
type Library struct {
	symbols       []*Symbol
	byID          map[string]*Symbol
	sourceVersion string
}

// New loads the platform's embedded, pinned symbol seed data (see
// seed/SOURCES.md) -- the constructor production code should use.
func New() (*Library, error) {
	return LoadFS(seedFS, "seed", SourceVersion)
}

// LoadFS loads every *.kicad_sym file found anywhere under root inside
// fsys, tagging the result with sourceVersion (R-LIB-5's "versioned and
// pinned" requirement). Exposed separately from New so a test -- or a
// future re-seed tool -- can point it at a different fs.FS, e.g.
// os.DirFS("/usr/share/kicad/symbols") to load directly from an installed
// system package, without this package needing to special-case that.
func LoadFS(fsys fs.FS, root, sourceVersion string) (*Library, error) {
	lib := &Library{byID: make(map[string]*Symbol), sourceVersion: sourceVersion}

	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".kicad_sym") {
			return nil
		}
		raw, err := fs.ReadFile(fsys, p)
		if err != nil {
			return fmt.Errorf("symbollib: reading %s: %w", p, err)
		}
		syms, err := parseSymbolLibFile(p, string(raw))
		if err != nil {
			return err
		}
		lib.symbols = append(lib.symbols, syms...)
		return nil
	})
	if err != nil {
		return nil, err
	}

	for _, sym := range lib.symbols {
		if existing, dup := lib.byID[sym.ID]; dup {
			return nil, fmt.Errorf("symbollib: duplicate symbol ID %q (from %s and %s)", sym.ID, existing.SourceFile, sym.SourceFile)
		}
		lib.byID[sym.ID] = sym
	}

	sort.Slice(lib.symbols, func(i, j int) bool { return lib.symbols[i].ID < lib.symbols[j].ID })

	return lib, nil
}

// Get returns the symbol with the given ID, or ErrNotFound if none exists
// (R-LIB-9).
func (lib *Library) Get(id string) (*Symbol, error) {
	sym, ok := lib.byID[id]
	if !ok {
		return nil, ErrNotFound
	}
	return sym, nil
}

// All returns every symbol in the library, sorted by ID. The returned
// slice is a copy; mutating it doesn't affect the library.
func (lib *Library) All() []*Symbol {
	out := make([]*Symbol, len(lib.symbols))
	copy(out, lib.symbols)
	return out
}

// Len returns the number of symbols loaded.
func (lib *Library) Len() int { return len(lib.symbols) }

// SourceVersion returns the R-LIB-5 provenance label this library was
// loaded with.
func (lib *Library) SourceVersion() string { return lib.sourceVersion }
