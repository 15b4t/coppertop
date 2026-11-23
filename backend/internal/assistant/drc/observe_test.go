package drc

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"testing"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/batch"
)

func dockerSandbox(t *testing.T) *batch.Sandbox {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not on PATH")
	}
	if err := exec.Command("docker", "image", "inspect", "kicad/kicad:9.0").Run(); err != nil {
		t.Skip("kicad/kicad:9.0 image not present")
	}
	b := batch.KiCadBuild{Name: "kicad-9.0-docker", DockerImage: "kicad/kicad:9.0",
		Supports: map[batch.Operation]bool{batch.OpDRC: true}, MaxOpenableFormatVersion: 20241229}
	return batch.NewSandbox([]batch.KiCadBuild{b}, t.TempDir(), 2, 120*time.Second, 2_000_000)
}

func TestObservedTypes(t *testing.T) {
	r := SandboxRunner{dockerSandbox(t)}
	counts := map[string]int{}
	for _, b := range []string{"medium", "small", "openbook_c1", "qron0b", "esp32s3_devboard", "ergotravel"} {
		src, err := os.ReadFile("../../../testdata/boards/" + b + ".kicad_pcb")
		if err != nil {
			if os.IsNotExist(err) {
				t.Skip("test data not present; run scripts/fetch-test-boards.sh")
			}
			continue
		}
		rep, err := r.Run(context.Background(), string(src), 20241229)
		if err != nil {
			t.Logf("%s: %v", b, err)
			continue
		}
		for _, v := range rep.Violations {
			counts[fmt.Sprintf("%s unrouted=%v sev=%s", v.Type, v.Unrouted, v.Severity)]++
		}
	}
	var keys []string
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Logf("%5d  %s", counts[k], k)
	}
}
