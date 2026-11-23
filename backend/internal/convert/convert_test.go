package convert

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// skipIfNoDocker mirrors internal/batch's own real-invocation test
// convention (batch_test.go's realKiCad9DockerBuild): skip, don't fail,
// when Docker or the image isn't available -- an environment capability
// check, not a test bug.
func skipIfNoDocker(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not found on PATH; skipping Docker-backed convert tests")
	}
	if err := exec.Command("docker", "image", "inspect", "kicad/kicad:9.0").Run(); err != nil {
		t.Skip("kicad/kicad:9.0 image not present locally (docker pull kicad/kicad:9.0); skipping")
	}
}

func realEasyEDAFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "imports", "easyeda", "AVR-ZIF-programming-socket.json"))
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading fixture: %v", err)
	}
	return data
}

// TestConvert_RealEasyEDAFile verifies against a real, MIT-licensed EasyEDA
// export (testdata/imports/easyeda/SOURCES.md), not a synthetic fixture --
// the same file whose real load (34 footprints, 375 tracks) is cited there.
// Also confirms the converted output is byte-exact-round-trip-able through
// this project's own internal/kicad parser (T-1) -- a converted file is
// stored as source_uri (cmd/server/import.go) and must satisfy the same
// guarantee every other stored board does.
func TestConvert_RealEasyEDAFile(t *testing.T) {
	skipIfNoDocker(t)

	s := NewSandbox("kicad/kicad:9.0", t.TempDir(), 2, 60*time.Second, 2_000_000)
	out, err := s.Convert(context.Background(), FormatEasyEDA, "board.json", realEasyEDAFixture(t))
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}

	if !strings.Contains(string(out), "(kicad_pcb") {
		t.Fatalf("output does not look like a .kicad_pcb (first 100 bytes: %q)", out[:min(100, len(out))])
	}

	doc, err := kicad.ParseAsPCB(context.Background(), string(out))
	if err != nil {
		t.Fatalf("parsing converted output: %v", err)
	}
	roundTripped := kicad.Serialize(doc)
	if roundTripped != string(out) {
		t.Errorf("converted output does not round-trip byte-exact through internal/kicad (T-1)")
	}
}

// TestConvert_UnsupportedFormat verifies the format check happens before
// ever touching Docker (no skipIfNoDocker -- this must pass even in an
// environment with no Docker at all).
func TestConvert_UnsupportedFormat(t *testing.T) {
	s := NewSandbox("kicad/kicad:9.0", t.TempDir(), 2, time.Second, 1_000)
	_, err := s.Convert(context.Background(), Format("altium"), "board.PcbDoc", []byte("whatever"))
	if err == nil {
		t.Fatal("expected an error for an unsupported format, got nil")
	}
}

// TestConvert_GarbageInputFailsCleanly verifies a malformed input produces
// a Go error, not a crash of the calling process -- real, verified finding
// (this package's own doc comment): some pcbnew import failures crash the
// container via an untranslated C++ exception (exit 139) rather than a
// clean Python sys.exit(1). Both must surface as an ordinary error here.
func TestConvert_GarbageInputFailsCleanly(t *testing.T) {
	skipIfNoDocker(t)

	s := NewSandbox("kicad/kicad:9.0", t.TempDir(), 2, 30*time.Second, 2_000_000)
	_, err := s.Convert(context.Background(), FormatEasyEDA, "garbage.json", []byte("not a real easyeda file"))
	if err == nil {
		t.Fatal("expected an error for garbage input, got nil")
	}
}
