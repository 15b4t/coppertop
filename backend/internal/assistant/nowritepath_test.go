package assistant_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// G5 (AI non-negotiable 1): the assistant has no privileged write path. Statically: no non-test file under
// internal/assistant calls a session mutation method except the allowlisted, reviewed sites below (the
// proposal package replaying ops on its own FORK, and its Target interface whose live implementation is the
// router's ordinary command pipeline), and none imports the WS router or the store.
var mutators = map[string]bool{
	"Apply": true, "CreateSegment": true, "CreateVia": true, "CreateFootprint": true, "CreateZone": true,
	"CreateZoneWithFillResult": true, "CreateGraphic": true, "CreateText": true, "DeleteObject": true,
	"EditObject": true, "SetLocked": true, "DuplicateObject": true, "Undo": true, "Redo": true, "Compact": true,
	"Replay": true, "ClearUndoHistory": true, "RollbackLastMutation": true, "Save": true,
}

// allowed maps a file (relative to internal/assistant) to the mutator names it may call, with the reason.
var allowed = map[string]map[string]string{
	"proposal/proposal.go": {
		"Replay": "replays validated ops on the proposal's private fork, never the live session",
		"Apply":  "Target.Apply: the merge destination; production Target is the router's command pipeline",
		"Undo":   "Target.Undo: rollback of a half-merged proposal through the same pipeline",
	},
}

func TestNoPrivilegedWritePath(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if strings.HasSuffix(p, "/internal/ws") || strings.HasSuffix(p, "/internal/store") {
				t.Errorf("%s imports %s: the assistant packages must not reach the router or the store", path, p)
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || !mutators[sel.Sel.Name] {
				return true
			}
			if _, ok := allowed[filepath.ToSlash(path)][sel.Sel.Name]; !ok {
				t.Errorf("%s: call to %s() is a session mutation not on the reviewed allowlist", fset.Position(call.Pos()), sel.Sel.Name)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
