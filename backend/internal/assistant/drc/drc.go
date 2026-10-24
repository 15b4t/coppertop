// Package drc gives the assistant structured access to real kicad-cli DRC. Real DRC is the authority on
// whether a board is clean (CLAUDE.md AI non-negotiable 2); this package only runs it through the existing
// batch sandbox, parses its report, and shapes it for an agent: stable fingerprints, categories, and deltas.
// Nothing here models or approximates a rule.
package drc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/15b4t/pcb_design_ai/backend/internal/batch"
)

// Item is one object a violation names. UUID is kicad-cli's identity for it, which matches this platform's
// native uuid/tstamp where the object has one.
type Item struct {
	Description string  `json:"description"`
	UUID        string  `json:"uuid"`
	X           float64 `json:"x"`
	Y           float64 `json:"y"`
}

// Violation is one DRC finding. Unrouted is true for kicad-cli's unconnected_items list (a separate array in
// its report), which is also the only trustworthy source of "not connected" -- the client ratsnest ignores
// zone fills (pre6-10).
type Violation struct {
	ID          string `json:"id"` // "v1".. in report order; stable only within one report
	Fingerprint string `json:"fingerprint"`
	Type        string `json:"type"`
	Severity    string `json:"severity"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Items       []Item `json:"items"`
	Unrouted    bool   `json:"unrouted"`
}

// Report is a parsed kicad-cli DRC report.
type Report struct {
	BuildUsed    string      `json:"build_used"`
	KiCadVersion string      `json:"kicad_version"`
	Violations   []Violation `json:"violations"` // includes unrouted ones (Unrouted = true), violations first
}

// Counts returns how many violations have each severity ("error"/"warning"/...) in this report.
func (r Report) Counts() map[string]int {
	out := map[string]int{}
	for _, v := range r.Violations {
		out[v.Severity]++
	}
	return out
}

// ErrorCount is the number of violations with severity "error" -- the definition of "DRC clean" (errors only;
// warnings are shown but do not count, decided 2026-10-24). Unrouted items are errors in kicad-cli's report.
func (r Report) ErrorCount() int { return r.Counts()["error"] }

type rawItem struct {
	Description string `json:"description"`
	UUID        string `json:"uuid"`
	Pos         struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	} `json:"pos"`
}

type rawViolation struct {
	Description string    `json:"description"`
	Severity    string    `json:"severity"`
	Type        string    `json:"type"`
	Items       []rawItem `json:"items"`
}

type rawReport struct {
	KiCadVersion     string         `json:"kicad_version"`
	Violations       []rawViolation `json:"violations"`
	UnconnectedItems []rawViolation `json:"unconnected_items"`
}

// Parse parses a kicad-cli `pcb drc --format json` report.
func Parse(data []byte, buildUsed string) (Report, error) {
	var raw rawReport
	if err := json.Unmarshal(data, &raw); err != nil {
		return Report{}, fmt.Errorf("drc: parsing report: %w", err)
	}
	rep := Report{BuildUsed: buildUsed, KiCadVersion: raw.KiCadVersion}
	add := func(list []rawViolation, unrouted bool) {
		for _, rv := range list {
			v := Violation{
				ID: fmt.Sprintf("v%d", len(rep.Violations)+1), Type: rv.Type, Severity: rv.Severity,
				Category: Categorize(rv.Type, unrouted), Description: rv.Description, Unrouted: unrouted,
			}
			for _, it := range rv.Items {
				v.Items = append(v.Items, Item{Description: it.Description, UUID: it.UUID, X: it.Pos.X, Y: it.Pos.Y})
			}
			v.Fingerprint = fingerprint(v)
			rep.Violations = append(rep.Violations, v)
		}
	}
	add(raw.Violations, false)
	add(raw.UnconnectedItems, true)
	return rep, nil
}

// netRe pulls the net name out of an item description as kicad-cli prints it, e.g. "Pad 2 [/GRN+] of Q2 on
// F.Cu" or "Track [/RED+] on F.Cu, length 5.2320 mm" (observed in real reports).
var netRe = regexp.MustCompile(`\[([^\]]*)\]`)

// fingerprint identifies a violation across runs: its type plus the sorted uuids of the objects it names.
// Position is deliberately excluded so moving an offender slightly does not look like a new violation, but
// it also means two violations between the same pair of objects collapse -- Delta counts them as a multiset.
//
// Unrouted items are keyed by the net(s) named in their item descriptions instead of by uuid: kicad-cli picks
// WHICH two items to name for a missing connection, and that pairing differs between otherwise-equivalent
// boards (found in testing: an exact undo of a perturbation "introduced" a missing connection that was the
// same gap with a different pad pairing). A gap on the same net is the same gap; a genuinely new gap raises
// that net's count, which the multiset comparison still catches.
func fingerprint(v Violation) string {
	if v.Unrouted {
		var nets []string
		for _, it := range v.Items {
			if m := netRe.FindStringSubmatch(it.Description); m != nil {
				nets = append(nets, m[1])
			}
		}
		if len(nets) > 0 {
			sort.Strings(nets)
			sum := sha256.Sum256([]byte(v.Type + "|unrouted|" + strings.Join(nets, ",")))
			return hex.EncodeToString(sum[:8])
		}
	}
	ids := make([]string, 0, len(v.Items))
	for _, it := range v.Items {
		ids = append(ids, it.UUID)
	}
	sort.Strings(ids)
	sum := sha256.Sum256([]byte(v.Type + "|" + strings.Join(ids, ",")))
	return hex.EncodeToString(sum[:8])
}

// Delta is the change in violations between two reports of (versions of) the same board.
type Delta struct {
	Cleared    []Violation `json:"cleared"`    // in before, not in after
	Introduced []Violation `json:"introduced"` // in after, not in before
	Unchanged  []Violation `json:"unchanged"`  // in both (the after copy)
}

// Compare computes the delta by fingerprint multiset. Warnings and errors both participate; callers decide
// what counts (errors only for "clean").
func Compare(before, after Report) Delta {
	pool := map[string][]Violation{}
	for _, v := range before.Violations {
		pool[v.Fingerprint] = append(pool[v.Fingerprint], v)
	}
	var d Delta
	for _, v := range after.Violations {
		if q := pool[v.Fingerprint]; len(q) > 0 {
			pool[v.Fingerprint] = q[1:]
			d.Unchanged = append(d.Unchanged, v)
		} else {
			d.Introduced = append(d.Introduced, v)
		}
	}
	for _, v := range before.Violations {
		if len(pool[v.Fingerprint]) > 0 {
			d.Cleared = append(d.Cleared, v)
			pool[v.Fingerprint] = pool[v.Fingerprint][1:]
		}
	}
	return d
}

// Runner runs real DRC on serialized board text.
type Runner interface {
	Run(ctx context.Context, boardText string, fileFormatVersion int) (Report, error)
}

// SandboxRunner runs DRC through the existing batch sandbox, version-routed like user DRC.
type SandboxRunner struct{ Sandbox *batch.Sandbox }

// Run implements Runner.
func (r SandboxRunner) Run(ctx context.Context, boardText string, fileFormatVersion int) (Report, error) {
	if r.Sandbox == nil {
		return Report{}, errors.New("drc: batch sandbox unavailable")
	}
	res, err := r.Sandbox.Run(ctx, batch.Request{
		Operation:         batch.OpDRC,
		InputFilename:     "board.kicad_pcb",
		Input:             []byte(boardText),
		FileFormatVersion: fileFormatVersion,
	})
	if err != nil {
		return Report{}, fmt.Errorf("drc: sandbox: %w", err)
	}
	if res.TimedOut {
		return Report{}, errors.New("drc: timed out")
	}
	if res.ExitCode != 0 {
		return Report{}, fmt.Errorf("drc: kicad-cli exited %d: %s", res.ExitCode, res.Stderr)
	}
	body, ok := res.OutputFiles["board.json"]
	if !ok {
		return Report{}, errors.New("drc: kicad-cli produced no report")
	}
	return Parse(body, res.BuildUsed)
}
