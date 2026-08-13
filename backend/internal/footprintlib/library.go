package footprintlib

import (
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

// Library is a loaded, searchable set of footprints plus the provenance
// label (R-LIB-1) they were seeded from.
type Library struct {
	footprints    []*Footprint
	byID          map[string]*Footprint
	sourceVersion string
}

// New loads the platform's embedded, pinned footprint seed data (see
// seed/SOURCES.md) -- the constructor production code should use.
func New() (*Library, error) {
	return LoadFS(seedFS, "seed", SourceVersion)
}

// LoadFS loads every *.kicad_mod file found anywhere under root inside
// fsys, tagging the result with sourceVersion (R-LIB-1's pinning label).
// Exposed separately from New so a test -- or a future re-seed tool -- can
// point it at a different fs.FS, e.g. os.DirFS("/usr/share/kicad/footprints")
// to load directly from an installed system package instead of the
// checked-in subset, without this package needing to special-case that.
func LoadFS(fsys fs.FS, root, sourceVersion string) (*Library, error) {
	lib := &Library{byID: make(map[string]*Footprint), sourceVersion: sourceVersion}

	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".kicad_mod") {
			return nil
		}
		raw, err := fs.ReadFile(fsys, p)
		if err != nil {
			return fmt.Errorf("footprintlib: reading %s: %w", p, err)
		}
		fp, err := parseFootprintFile(p, string(raw))
		if err != nil {
			return err
		}
		lib.footprints = append(lib.footprints, fp)
		return nil
	})
	if err != nil {
		return nil, err
	}

	for _, fp := range lib.footprints {
		if existing, dup := lib.byID[fp.ID]; dup {
			return nil, fmt.Errorf("footprintlib: duplicate footprint ID %q (from %s and %s)", fp.ID, existing.SourceFile, fp.SourceFile)
		}
		lib.byID[fp.ID] = fp
	}

	sort.Slice(lib.footprints, func(i, j int) bool { return lib.footprints[i].ID < lib.footprints[j].ID })

	return lib, nil
}

// Get returns the footprint with the given ID, or ErrNotFound if none
// exists (R-LIB-4: the caller must handle this explicitly, never treat a
// missing footprint as "nothing to show").
func (lib *Library) Get(id string) (*Footprint, error) {
	fp, ok := lib.byID[id]
	if !ok {
		return nil, ErrNotFound
	}
	return fp, nil
}

// All returns every footprint in the library, sorted by ID. The returned
// slice is a copy; mutating it doesn't affect the library.
func (lib *Library) All() []*Footprint {
	out := make([]*Footprint, len(lib.footprints))
	copy(out, lib.footprints)
	return out
}

// Len returns the number of footprints loaded.
func (lib *Library) Len() int { return len(lib.footprints) }

// SourceVersion returns the R-LIB-1 provenance label this library was
// loaded with.
func (lib *Library) SourceVersion() string { return lib.sourceVersion }
