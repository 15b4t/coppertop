// Package batch is the single boundary all kicad-cli invocation lives
// behind (R-ADP-3; see
// docs/architecture/manufacturing-and-batch-tooling.md's "The sandbox: two
// KiCad builds, not one"). It never
// touches a canonical stored file (R-DAT-6): every invocation runs against
// an ephemeral scratch copy, wiped unconditionally when the job finishes.
//
// Version-capability model (see
// docs/architecture/manufacturing-and-batch-tooling.md's "The sandbox: two
// KiCad builds, not one"): the only KiCad
// available in this dev environment, 7.0.11, has no drc/erc subcommand at
// all and refuses to open KiCad-9-format files outright (confirmed, not
// assumed -- see this package's own tests). Rather than hardcode one
// binary, Sandbox is configured with a list of KiCadBuild entries, each
// declaring which Operations it actually supports and the highest
// .kicad_pcb/.kicad_sch format version it can open (both verified facts per
// build, never guessed). Installing a newer KiCad later (for DRC/ERC) means
// registering a second KiCadBuild; Run's build-selection logic already
// picks whichever configured build can do the job, so no interface change
// is needed when that happens.
package batch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Operation identifies one kicad-cli invocation shape. Only operations this
// package has actually verified against a real installed kicad-cli are
// defined here -- see batch_test.go.
type Operation string

// Every Operation this package defines -- see operationSpecs in args.go for
// each one's real, verified argv shape, and cmd/server/export.go's
// newBatchSandbox for which configured KiCadBuild(s) actually support each.
const (
	OpPCBExportSVG        Operation = "pcb_export_svg"
	OpPCBExportGerbers    Operation = "pcb_export_gerbers"
	OpPCBExportDrill      Operation = "pcb_export_drill"
	OpPCBExportPosition   Operation = "pcb_export_position"
	OpPCBExportFabDrawing Operation = "pcb_export_fab_drawing"
	OpDRC                 Operation = "drc"
	OpERC                 Operation = "erc"
	// OpSchExportNetlist is `kicad-cli sch export netlist` (Phase 3 slice 4,
	// R-SCH-6) -- verified 2026-08-31 against a real
	// backend/testdata/schematics/Arduino_Uno.kicad_sch, both against the
	// kicad/kicad:9.0 Docker build and (surprisingly, given the PCB side's
	// MaxOpenableFormatVersion finding) the locally installed kicad-cli
	// 7.0.11 binary, which opened this 20221206-format schematic
	// successfully despite refusing PCB files past 20221018 -- .kicad_sch
	// and .kicad_pcb evidently have independent version-openability
	// thresholds for the same kicad-cli build, a real fact this package's
	// single per-build MaxOpenableFormatVersion field doesn't model
	// separately. Registered only under the Docker build for now (see
	// newBatchSandbox's own comment) rather than adding that per-format
	// distinction on the strength of one file's evidence.
	OpSchExportNetlist Operation = "sch_export_netlist"
	// OpSchExportBOM is `kicad-cli sch export bom`. Verified 2026-09-02
	// against the real kicad/kicad:9.0 Docker image and the locally
	// installed KiCad 10.0.6 build, both against
	// backend/testdata/schematics/Arduino_Uno.kicad_sch -- kicad-cli 7.0.11
	// has no such subcommand at all (its "sch export" subcommand list is
	// {dxf,hpgl,netlist,pdf,ps,python-bom,svg} -- only the older
	// "python-bom" exists there), the same kind of per-build capability gap
	// OpDRC/OpERC/OpSchExportNetlist already model.
	OpSchExportBOM Operation = "sch_export_bom"
)

// KiCadBuild describes one installed kicad-cli binary: what it can
// actually do, verified against a real invocation, not assumed from a
// version number alone.
type KiCadBuild struct {
	// Name is informational (e.g. "kicad-7.0.11"), used only in error
	// messages and logs.
	Name string
	// BinaryPath is the path to this build's kicad-cli executable. Ignored
	// when DockerImage is set.
	BinaryPath string
	// DockerImage, if non-empty, makes this build run via `docker run`
	// instead of exec'ing BinaryPath directly -- e.g. "kicad/kicad:9.0".
	// Resolved 2026-08-14: Docker is
	// available in this dev sandbox (verified: `docker run --rm
	// hello-world` succeeds, no root needed), and the official KiCad
	// Docker image is the real, verified path to a second, newer KiCad
	// build for drc/erc, which 7.0.11 lacks entirely and no OS package
	// repo offers a newer version of. The scratch directory is bind-mounted
	// to /work inside the container (R-DAT-6's ephemeral-copy discipline is
	// unchanged -- the container only ever sees the scratch copy); the
	// container runs with --network none and a per-job memory cap, giving
	// real namespace/cgroup isolation on top of what the bare-process build
	// only approximates via `ulimit -v`.
	DockerImage string
	// Supports lists every Operation this build's kicad-cli has verified
	// to actually work -- e.g. 7.0.11 has no drc/erc subcommand at all, so
	// OpDRC/OpERC are simply absent from its map, not present-but-failing.
	Supports map[Operation]bool
	// MaxOpenableFormatVersion is the highest (version N) this build has
	// been confirmed to open -- e.g. 7.0.11 refuses KiCad-9-format files
	// outright ("created with a more recent version"), confirmed against
	// this project's own corpus. A file whose version exceeds every
	// configured build's MaxOpenableFormatVersion is refused before ever
	// invoking kicad-cli, rather than let a real invocation fail slowly.
	MaxOpenableFormatVersion int
}

// ErrUnsupportedOperation is returned when no configured KiCadBuild
// declares support for the requested Operation -- e.g. requesting DRC
// against a sandbox that only has 7.0.11 registered.
var ErrUnsupportedOperation = errors.New("batch: operation not supported by any configured KiCad build")

// ErrFileVersionTooNew is returned when every configured build's
// MaxOpenableFormatVersion is below the input file's format version.
var ErrFileVersionTooNew = errors.New("batch: no configured KiCad build can open this file's format version")

// Request is one batch-tooling job.
type Request struct {
	Operation Operation
	// InputFilename is the name (not path) the input is written under in
	// the scratch directory -- kicad-cli's own output filenames are often
	// derived from the input filename (e.g. gerbers name each layer file
	// "<input>-<layer>.<ext>"), so callers should pass something
	// recognizable, not a random token.
	InputFilename string
	Input         []byte
	// FileFormatVersion is the input's (version N) integer, already known
	// to the caller (e.g. projects.kicad_version) -- Sandbox does not
	// re-parse the file to discover it.
	FileFormatVersion int
	// ExtraArgs are appended to the operation's own fixed argv, for options
	// this package's fixed OperationSpec doesn't hardcode (e.g. --layers).
	ExtraArgs []string
}

// Result is what a batch job produced.
//
// ExitCode caveat, resolved 2026-08-14 (the original planning notes OQ-14,
// verified against kicad/kicad:9.0's real drc/erc): exit code only ever
// distinguishes "ran" (0) from "crashed / couldn't load the file" (nonzero,
// e.g. 3 for a missing input) -- it does NOT distinguish "ran and found
// violations" from "ran and found none." Both a 0-violation and a
// 2,000-violation real DRC run exit 0. Callers must parse the JSON body's
// own violations array; never treat a nonzero exit as "just violations" or
// a zero exit as "clean."
type Result struct {
	Stdout      []byte
	Stderr      []byte
	ExitCode    int
	TimedOut    bool
	OutputFiles map[string][]byte // filename -> content
	BuildUsed   string            // KiCadBuild.Name, for diagnostics
}

// Sandbox runs kicad-cli jobs against ephemeral scratch copies, bounded by
// a fixed-size worker pool (the first backpressure mechanism, see
// docs/architecture/manufacturing-and-batch-tooling.md) and a per-job
// wall-clock timeout.
type Sandbox struct {
	builds  []KiCadBuild
	workDir string
	timeout time.Duration
	// memoryLimitKB bounds each kicad-cli process's virtual memory via a
	// `ulimit -v` wrapper -- the only memory-limiting mechanism available
	// without root or containers in this dev environment (a real
	// deployment should additionally run each worker in a container/VM for
	// real filesystem and network isolation; this package's own isolation
	// is process-level only: a private scratch directory and this ulimit,
	// not network denial or a read-only base filesystem, since neither is
	// achievable without root here).
	memoryLimitKB int

	sem chan struct{}
}

// NewSandbox builds a Sandbox. poolSize bounds concurrent kicad-cli
// processes; workDir is the base directory scratch subdirectories are
// created under (typically an ephemeral, disposable path).
func NewSandbox(builds []KiCadBuild, workDir string, poolSize int, timeout time.Duration, memoryLimitKB int) *Sandbox {
	return &Sandbox{
		builds:        builds,
		workDir:       workDir,
		timeout:       timeout,
		memoryLimitKB: memoryLimitKB,
		sem:           make(chan struct{}, poolSize),
	}
}

// selectBuild picks the first configured build that supports op and can
// open a file at fileFormatVersion, preferring (all else equal) the build
// with the highest MaxOpenableFormatVersion -- so once a newer build is
// registered, it's chosen over an older one for operations both support,
// without needing explicit priority configuration.
func (s *Sandbox) selectBuild(op Operation, fileFormatVersion int) (KiCadBuild, error) {
	var candidates []KiCadBuild
	anySupportsOp := false
	for _, b := range s.builds {
		if !b.Supports[op] {
			continue
		}
		anySupportsOp = true
		if b.MaxOpenableFormatVersion >= fileFormatVersion {
			candidates = append(candidates, b)
		}
	}
	if !anySupportsOp {
		return KiCadBuild{}, ErrUnsupportedOperation
	}
	if len(candidates) == 0 {
		return KiCadBuild{}, ErrFileVersionTooNew
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].MaxOpenableFormatVersion > candidates[j].MaxOpenableFormatVersion
	})
	return candidates[0], nil
}

// Run executes req, selecting a build that supports the operation and can
// open the file, writing the input to a fresh scratch directory (never a
// canonical stored path, R-DAT-6), invoking kicad-cli with a wall-clock
// timeout that kills the *entire process group* on expiry (not just the
// direct child -- exec.CommandContext's default signal only reaches that
// one process), and wiping the scratch directory
// unconditionally before returning.
func (s *Sandbox) Run(ctx context.Context, req Request) (Result, error) {
	build, err := s.selectBuild(req.Operation, req.FileFormatVersion)
	if err != nil {
		return Result{}, err
	}

	spec, ok := operationSpecs[req.Operation]
	if !ok {
		return Result{}, fmt.Errorf("%w: %s has no argv spec", ErrUnsupportedOperation, req.Operation)
	}

	select {
	case s.sem <- struct{}{}:
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
	defer func() { <-s.sem }()

	scratch, err := os.MkdirTemp(s.workDir, "batch-*")
	if err != nil {
		return Result{}, fmt.Errorf("batch: creating scratch dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(scratch) }()

	inputPath := filepath.Join(scratch, req.InputFilename)
	if err := os.WriteFile(inputPath, req.Input, 0o600); err != nil {
		return Result{}, fmt.Errorf("batch: writing input: %w", err)
	}

	outDir := filepath.Join(scratch, "out")
	if err := os.Mkdir(outDir, 0o700); err != nil {
		return Result{}, fmt.Errorf("batch: creating output dir: %w", err)
	}
	outputArg := outDir + string(os.PathSeparator)
	if !spec.OutputIsDirectory {
		outputArg = filepath.Join(outDir, spec.SingleOutputName(req.InputFilename))
	}

	args := append([]string{}, spec.Argv...)
	args = append(args, "--output", outputArg)
	args = append(args, req.ExtraArgs...)
	args = append(args, inputPath)

	result, err := s.exec(ctx, build, args, scratch)
	if err != nil {
		return Result{}, err
	}
	result.BuildUsed = build.Name

	files, err := collectFiles(outDir)
	if err != nil {
		return Result{}, fmt.Errorf("batch: collecting output files: %w", err)
	}
	result.OutputFiles = files
	return result, nil
}

func (s *Sandbox) exec(ctx context.Context, build KiCadBuild, args []string, scratch string) (Result, error) {
	jobCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	var name string
	var cmdArgs []string
	var containerName string
	if build.DockerImage != "" {
		containerName = "batch-" + filepath.Base(scratch)
		name, cmdArgs = dockerInvocation(build, args, scratch, s.memoryLimitKB, containerName)
	} else {
		name, cmdArgs = bareProcessInvocation(build, args, s.memoryLimitKB)
	}
	cmd := exec.CommandContext(jobCtx, name, cmdArgs...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		// An already-expired context (an absurdly short timeout, or one
		// inherited from a caller that was itself about to give up) makes
		// exec.CommandContext fail Start() outright rather than ever
		// launching the process. Reported the same way a mid-flight
		// timeout is (Result.TimedOut), not as a distinct error shape --
		// from a caller's perspective both are "this job didn't finish in
		// time," and treating them identically means TimedOut is the one
		// place to check, not two.
		if jobCtx.Err() != nil {
			return Result{TimedOut: true, ExitCode: -1}, nil
		}
		return Result{}, fmt.Errorf("batch: starting %s: %w", build.Name, err)
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case <-jobCtx.Done():
		if containerName != "" {
			// For a Docker build, `cmd` is the `docker run` *client*
			// process -- SIGKILLing it does not necessarily stop the
			// container itself, since the container runs inside the
			// Docker daemon independent of the client's lifetime (verified
			// by reasoning about `docker run`'s documented behavior, not
			// guessed: without -d the client attaches and streams output,
			// but killing that client leaves an orphaned container running
			// in the daemon). `docker kill` stops the actual container;
			// --rm (added in dockerInvocation) then reclaims it once
			// stopped. Best-effort: if this fails the container will still
			// be reaped by --rm once it exits on its own, just later than
			// this job's own timeout.
			_ = exec.Command("docker", "kill", containerName).Run()
		}
		// Kill the whole process group (negative PID), not just the
		// direct child, in case kicad-cli (or `docker run` itself) spawns
		// its own subprocesses.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		waitErr := <-done
		_ = waitErr // the process was killed; its exit error is expected
		return Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), TimedOut: true, ExitCode: -1}, nil
	case waitErr := <-done:
		_ = waitErr // exit status is read from cmd.ProcessState
		return Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), ExitCode: cmd.ProcessState.ExitCode()}, nil
	}
}

// bareProcessInvocation builds `sh -c 'ulimit -v N && exec "$0" "$@"'
// <binary> <args...>`, which bounds virtual memory without root (ulimit can
// only lower limits for the current process tree, always permitted) and
// without ever interpolating untrusted data into the shell script text
// itself -- binary and every arg arrive as separate argv entries referenced
// by $0/$@, never concatenated into the script string.
func bareProcessInvocation(build KiCadBuild, args []string, memoryLimitKB int) (string, []string) {
	shellArgs := append([]string{"-c", fmt.Sprintf("ulimit -v %d && exec \"$0\" \"$@\"", memoryLimitKB), build.BinaryPath}, args...)
	return "sh", shellArgs
}

// dockerInvocation builds `docker run --rm --name <containerName>
// --network none --memory <N>k -v scratch:/work -w /work <image> kicad-cli
// <args, with scratch rewritten to /work>`. args are built by Run() as
// absolute host paths under scratch (e.g. "<scratch>/board.kicad_pcb",
// "<scratch>/out/board.json") -- exactly one rewrite (the scratch-dir
// prefix) is needed to turn every such path into its container-side
// equivalent, since scratch is a freshly created os.MkdirTemp path that
// cannot collide with any other argv content (operation flags, --format
// json, etc.).
func dockerInvocation(build KiCadBuild, args []string, scratch string, memoryLimitKB int, containerName string) (string, []string) {
	containerArgs := make([]string, len(args))
	for i, a := range args {
		containerArgs[i] = strings.Replace(a, scratch, "/work", 1)
	}
	dockerArgs := []string{
		"run", "--rm",
		"--name", containerName,
		"--network", "none",
		"--memory", fmt.Sprintf("%dk", memoryLimitKB),
		"-v", scratch + ":/work",
		"-w", "/work",
		build.DockerImage,
		"kicad-cli",
	}
	dockerArgs = append(dockerArgs, containerArgs...)
	return "docker", dockerArgs
}

func collectFiles(dir string) (map[string][]byte, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	files := make(map[string][]byte, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		files[e.Name()] = data
	}
	return files, nil
}
