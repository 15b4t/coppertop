// Package convert turns a foreign-CAD-format PCB file into a real
// .kicad_pcb, for cross-platform import (the original planning notes's §2.3
// "Cross-platform PCB import" -- landed inside Phase 2, never part of its
// original plan; see that section for the still-open Product question
// this raises against the original planning notes's own deferred-scope list). It is a
// separate, smaller sandbox
// from internal/batch, not an extension of it: internal/batch's
// OperationSpec/Run() are built specifically around `kicad-cli <fixed argv>
// --output <path> <input>` -- this package instead drives pcbnew's Python
// PCB_IO_MGR (real plugins: ALTIUM_DESIGNER, EASYEDA, EAGLE, PCAD,
// CADSTAR_PCB_ARCHIVE, SOLIDWORKS_PCB, IPC2581, ODBPP, verified 2026-09-01
// against a real kicad/kicad:9.0 Docker image -- `PCB_IO_MGR` is not
// exposed by the locally installed bare kicad-cli 7.0.11 binary at all, so
// this package is Docker-only, no bare-process fallback), a different
// entrypoint and argument shape entirely. Forcing both through one
// abstraction would have meant weakening internal/batch's own verified
// contract for every existing kicad-cli operation to accommodate a shape it
// was never built for.
//
// Write-back is impossible: pcbnew's own Save() throws IO_ERROR for every
// one of these plugins (verified against the same Docker image) -- they are
// import-only, which is why this package has no inverse Convert.
//
// This package does not attempt to report per-item conversion warnings:
// PCB_IO_MGR.Load's Python binding exposes no textual-reporter parameter
// (verified via `help(pcbnew.PCB_IO_MGR.Load)` against the same image --
// only aProgressReporter, a progress-bar callback, not a message sink), so
// there is nothing real to surface here. The caller (cmd/server/import.go)
// builds its fidelity report from the converted board's own real structure
// instead (internal/view.Project's counts and ingest Warnings), which is
// verifiable, not from a warnings list this binding cannot actually supply.
package convert

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// Format identifies one foreign CAD format this package can convert,
// verified end to end against a real source file
// (backend/testdata/imports/<format>/SOURCES.md) before being added here.
type Format string

// FormatEasyEDA is the only format verified so far (testdata/imports/
// easyeda/SOURCES.md): a real, MIT-licensed EasyEDA "Source File" JSON
// export, confirmed to load via pcbnew.PCB_IO_MGR.Load(EASYEDA, ...) and
// produce a .kicad_pcb that round-trips byte-exact through this project's
// own internal/kicad parser (T-1).
const FormatEasyEDA Format = "easyeda"

// pluginNames maps Format to the real pcbnew.PCB_IO_MGR plugin-type name.
// pcbnew.PCB_IO_MGR also exposes ALTIUM_DESIGNER/EAGLE/PCAD/
// CADSTAR_PCB_ARCHIVE/SOLIDWORKS_PCB/IPC2581/ODBPP -- none belong here yet
// because none has been verified against a real source file.
var pluginNames = map[Format]string{
	FormatEasyEDA: "EASYEDA",
}

// IsSupportedFormat reports whether f has a verified pcbnew plugin mapping.
func IsSupportedFormat(f Format) bool {
	_, ok := pluginNames[f]
	return ok
}

// convertScript is run inside the Docker container as `python3 - <plugin>
// <in> <out>` (stdin, not a scratch-dir file -- one less thing to clean up
// and nothing untrusted is interpolated into it). Exits non-zero with a
// message on stderr on any failure; Sandbox.Convert surfaces that message
// verbatim rather than pcbnew's raw traceback.
const convertScript = `
import sys
import pcbnew

def main():
    plugin_name, in_path, out_path = sys.argv[1], sys.argv[2], sys.argv[3]
    plugin = getattr(pcbnew.PCB_IO_MGR, plugin_name)
    board = pcbnew.PCB_IO_MGR.Load(plugin, in_path)
    pcbnew.PCB_IO_MGR.Save(pcbnew.PCB_IO_MGR.KICAD_SEXP, out_path, board)

if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        print("convert: {}".format(exc), file=sys.stderr)
        sys.exit(1)
`

// Real, verified finding (2026-09-01, garbage input against a real
// kicad/kicad:9.0 image): a malformed/garbage file does not always reach
// this script's own except block. Some pcbnew import failures throw a raw
// C++ IO_ERROR that std::terminate()s the whole process (exit 139) before
// SWIG can translate it into a catchable Python exception. Convert treats
// that identically to a clean sys.exit(1) -- any nonzero exit is a
// conversion failure, full stop -- so this is safe (the crash is contained
// inside a --rm'd, --network-none container, never the Go server process)
// but the resulting error message is whatever landed in stderr before the
// crash, not always a clean one-line reason.

// ErrUnsupportedFormat is returned when Convert is asked for a Format with
// no verified plugin mapping.
var ErrUnsupportedFormat = fmt.Errorf("convert: unsupported format")

// Sandbox runs pcbnew-based conversions in the same style of ephemeral,
// bounded, isolated job internal/batch.Sandbox already established
// (private scratch dir wiped unconditionally, R-DAT-6-style; a fixed-size
// worker pool; a wall-clock timeout that kills the whole process group,
// including an orphaned `docker run` client, on expiry) -- deliberately not
// sharing the type with internal/batch.Sandbox since the two invoke
// genuinely different things (see this package's own doc comment).
type Sandbox struct {
	dockerImage   string
	workDir       string
	timeout       time.Duration
	memoryLimitKB int
	sem           chan struct{}
}

// NewSandbox builds a Sandbox. dockerImage must have pcbnew's Python
// bindings with PCB_IO_MGR available -- verified for "kicad/kicad:9.0",
// not for the locally installed bare kicad-cli build (see this package's
// doc comment).
func NewSandbox(dockerImage, workDir string, poolSize int, timeout time.Duration, memoryLimitKB int) *Sandbox {
	return &Sandbox{
		dockerImage:   dockerImage,
		workDir:       workDir,
		timeout:       timeout,
		memoryLimitKB: memoryLimitKB,
		sem:           make(chan struct{}, poolSize),
	}
}

// Convert loads input as format via pcbnew's PCB_IO_MGR and returns the
// resulting real .kicad_pcb bytes. The original input is never modified or
// returned by this package -- callers are responsible for keeping it
// read-only, the same guarantee source_uri already gets (CLAUDE.md
// non-negotiable #2).
func (s *Sandbox) Convert(ctx context.Context, format Format, inputFilename string, input []byte) ([]byte, error) {
	pluginName, ok := pluginNames[format]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedFormat, format)
	}

	select {
	case s.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-s.sem }()

	scratch, err := os.MkdirTemp(s.workDir, "convert-*")
	if err != nil {
		return nil, fmt.Errorf("convert: creating scratch dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(scratch) }()

	inputPath := filepath.Join(scratch, inputFilename)
	if err := os.WriteFile(inputPath, input, 0o600); err != nil {
		return nil, fmt.Errorf("convert: writing input: %w", err)
	}
	outPath := filepath.Join(scratch, "out.kicad_pcb")

	jobCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	containerName := "convert-" + filepath.Base(scratch)
	dockerArgs := []string{
		"run", "--rm", "-i",
		"--name", containerName,
		"--network", "none",
		"--memory", fmt.Sprintf("%dk", s.memoryLimitKB),
		"-v", scratch + ":/work",
		"-w", "/work",
		s.dockerImage,
		"python3", "-", pluginName, "/work/" + inputFilename, "/work/out.kicad_pcb",
	}
	cmd := exec.CommandContext(jobCtx, "docker", dockerArgs...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdin = bytes.NewBufferString(convertScript)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("convert: starting docker: %w", err)
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case <-jobCtx.Done():
		// Mirrors internal/batch.Sandbox.exec's own reasoning: `docker kill`
		// stops the container itself, since SIGKILLing the `docker run`
		// client process does not (the container runs in the daemon,
		// independent of the client's lifetime); --rm then reclaims it.
		_ = exec.Command("docker", "kill", containerName).Run()
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		waitErr := <-done
		_ = waitErr // the process was killed; its exit error is expected
		return nil, fmt.Errorf("convert: timed out after %s", s.timeout)
	case err := <-done:
		if err != nil {
			return nil, fmt.Errorf("convert: %s", firstNonEmpty(stderr.String(), err.Error()))
		}
	}

	out, err := os.ReadFile(outPath)
	if err != nil {
		return nil, fmt.Errorf("convert: reading output: %w", err)
	}
	return out, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
