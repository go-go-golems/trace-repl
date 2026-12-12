package ctk

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
	"github.com/pkg/errors"
)

// CaptureOptions are the inputs of one ctk capture: one program compiled
// whole by a compiler-toolkit checkout's apps/js.
type CaptureOptions struct {
	NativeCosts bool   // run the compiled program under Callgrind
	Program     string // the JavaScript file to compile
	Output      string // the capture directory to write
	Force       bool
	Name, Title string
	Variant     string // default: the program's base name without extension, then ".ctk"
	AppsJS      string // compiler-toolkit's apps/js directory (it has src/stages.ts)
	Node        string // the node that runs apps/js's command line; default: node on PATH
	Timeout     time.Duration
	Log         func(format string, args ...any)
}

// CaptureResult summarizes a written capture.
type CaptureResult struct {
	Dir, Variant, Program string
	Functions, Compiled   int
	Refused               int
	Stages                map[string]int // by track
	StagesBytes           int
	StoredBytes           int64
	Seconds               float64
}

const markerFile = ".trace-repl-capture"

// Capture runs apps/js's stages command on the program and writes a capture
// with one ctk variant: the program, the stages file and what the command
// printed on standard error.
func Capture(ctx context.Context, o CaptureOptions) (*CaptureResult, error) {
	started := time.Now()
	if o.Log == nil {
		o.Log = func(string, ...any) {}
	}
	if o.Timeout == 0 {
		o.Timeout = 10 * time.Minute
	}
	base := filepath.Base(o.Program)
	if o.Variant == "" {
		o.Variant = strings.ToLower(strings.TrimSuffix(base, filepath.Ext(base))) + ".ctk"
	}
	if !validVariant(o.Variant) {
		return nil, errors.Errorf("variant name %q: use a-z, 0-9, '.', '_' and '-' (pass --variant)", o.Variant)
	}
	if o.AppsJS == "" {
		return nil, errors.New("a ctk capture needs compiler-toolkit's apps/js directory (--ctk-js DIR)")
	}
	appsJS, err := filepath.Abs(o.AppsJS)
	if err != nil {
		return nil, err
	}
	cli := filepath.Join(appsJS, "src", "cli.ts")
	if _, err := os.Stat(filepath.Join(appsJS, "src", "stages.ts")); err != nil {
		return nil, errors.Errorf("--ctk-js %s: no src/stages.ts there; give compiler-toolkit's apps/js directory, at CTK-JS-TRACE-REPL or later", o.AppsJS)
	}
	node := o.Node
	if node == "" {
		if node, err = exec.LookPath("node"); err != nil {
			return nil, errors.New("no node on PATH to run apps/js's command line; pass --ctk-node")
		}
	}
	program, err := os.ReadFile(o.Program)
	if err != nil {
		return nil, errors.Wrap(err, "read the program")
	}
	if err := prepareOutput(o.Output, o.Force); err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp("", "trace-repl-ctk-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(work) }()
	if err := os.WriteFile(filepath.Join(work, base), program, 0o644); err != nil {
		return nil, err
	}

	step, stderr, err := runStages(ctx, o, node, cli, work, base)
	if err != nil {
		return nil, err
	}
	o.Log("apps/js compiled %s in %.2fs", base, step.Seconds)
	raw, err := os.ReadFile(filepath.Join(work, StagesFile))
	if err != nil {
		return nil, errors.Wrap(err, "apps/js wrote no stages file")
	}
	f, err := ParseFile(raw)
	if err != nil {
		return nil, err
	}
	if o.NativeCosts {
		measured := false
		for _, st := range f.Stages {
			if st.Track == "native" {
				measured = true
				break
			}
		}
		if !measured {
			return nil, errors.New("no native stage recorded: use apps/js with --native-costs support and select a compiled function")
		}
	}
	d := sha256.Sum256(program)
	sum := hex.EncodeToString(d[:])
	if f.Program.SHA256 == nil || *f.Program.SHA256 != sum {
		return nil, errors.Errorf("the stages file is not of %s (its program's SHA-256 is not %s)", base, sum)
	}

	dir, vdir := o.Output, o.Variant+"/"
	tools := map[string]string{"v8": f.V8}
	if out, err := exec.CommandContext(ctx, node, "--version").Output(); err == nil {
		tools["node"] = strings.TrimSpace(string(out))
	}
	if rev := gitRevision(ctx, appsJS); rev != "" {
		tools["compiler-toolkit"] = rev
	}
	vm := &tracearchive.VariantManifest{Compiler: "ctk", Target: "apps/js whole program", Level: "whole", Tools: tools,
		Steps: []tracearchive.Step{step}, Modules: map[string]tracearchive.FileSpec{}, Streams: map[string]tracearchive.StreamManifest{},
		Files: map[string]tracearchive.FileSpec{}}
	abs, _ := filepath.Abs(o.Program)
	vm.Inputs = []tracearchive.InputFile{{Path: abs, SHA256: sum, Bytes: int64(len(program))}}
	if vm.Modules["initial"], err = tracearchive.WriteFile(dir, vdir+"program.js.gz", program); err != nil {
		return nil, err
	}
	files := map[string][]byte{StagesFile: raw}
	if len(stderr) > 0 {
		files["stderr.txt"] = stderr
	}
	for name, data := range files {
		spec, err := tracearchive.WriteFile(dir, vdir+name+".gz", data)
		if err != nil {
			return nil, err
		}
		vm.Files[name] = spec
	}
	m := &tracearchive.Manifest{Format: tracearchive.Format, Name: o.Name, Title: o.Title, Created: time.Now().UTC().Format(time.RFC3339),
		Producer: tracearchive.Producer("trace-repl capture"), Variants: map[string]*tracearchive.VariantManifest{o.Variant: vm}}
	if m.Name == "" {
		m.Name = filepath.Base(filepath.Clean(dir))
	}
	if m.Title == "" {
		m.Title = base + " compiled whole by compiler-toolkit apps/js"
	}
	if err := tracearchive.WriteManifest(dir, m); err != nil {
		return nil, err
	}
	_ = os.Remove(filepath.Join(dir, markerFile))

	// Reopen, verify and read: a capture the domain cannot read is an error now, not at serve time.
	o.Log("verifying %s", dir)
	archive, err := tracearchive.Open(dir)
	if err != nil {
		return nil, errors.Wrap(err, "reopen the capture")
	}
	if err := archive.Verify(); err != nil {
		return nil, errors.Wrap(err, "verify the capture")
	}
	data, err := Domain{}.Open(archive)
	if err != nil {
		return nil, errors.Wrap(err, "read the capture's stages")
	}
	v := data.(*Data).variants[o.Variant]
	res := &CaptureResult{Dir: archive.Dir(), Variant: o.Variant, Program: base, Functions: len(v.Functions), Refused: len(v.Events["refused"]),
		Stages: v.trackCounts(), StagesBytes: len(raw), StoredBytes: dirSize(filepath.Join(dir, o.Variant)), Seconds: time.Since(started).Seconds()}
	for _, fn := range v.Functions {
		if fn.Compiled {
			res.Compiled++
		}
	}
	return res, nil
}

// runStages runs `node --conditions=ctk-source <apps/js>/src/cli.ts stages
// PROGRAM -o stages.json` in the work directory.
func runStages(ctx context.Context, o CaptureOptions, node, cli, work, program string) (tracearchive.Step, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	args := []string{"--conditions=ctk-source", cli, "stages", program, "-o", StagesFile}
	if o.NativeCosts {
		args = append(args, "--native-costs")
	}
	step := tracearchive.Step{Name: "apps/js stages", Command: append([]string{node}, args...)}
	cmd := exec.CommandContext(ctx, node, args...)
	cmd.Dir = work
	env := []string{}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "NODE_OPTIONS=") {
			env = append(env, e)
		}
	}
	cmd.Env = append(env, "NODE_OPTIONS=")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	o.Log("%s", strings.Join(step.Command, " "))
	started := time.Now()
	err := cmd.Run()
	step.Seconds = time.Since(started).Seconds()
	if cmd.ProcessState != nil {
		if ru, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage); ok {
			step.MaxRSSKiB = ru.Maxrss
		}
	}
	if err != nil {
		tail := stderr.String()
		if len(tail) > 2000 {
			tail = tail[len(tail)-2000:]
		}
		return step, nil, errors.Wrapf(err, "apps/js stages %s failed:\n%s", program, tail)
	}
	return step, []byte(stderr.String()), nil
}

// gitRevision is the checkout's HEAD, with "+changes" when its tree differs;
// empty when it is not a git checkout.
func gitRevision(ctx context.Context, dir string) string {
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		return ""
	}
	rev := strings.TrimSpace(string(out))
	if st, err := exec.CommandContext(ctx, "git", "-C", dir, "status", "--porcelain", "--untracked-files=no").Output(); err == nil && len(strings.TrimSpace(string(st))) > 0 {
		rev += "+changes"
	}
	return rev
}

func validVariant(s string) bool {
	return s != "" && !strings.HasPrefix(s, ".") && strings.IndexFunc(s, func(c rune) bool {
		return (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' && c != '-' && c != '.'
	}) < 0
}

func prepareOutput(out string, force bool) error {
	if out == "" {
		return errors.New("no output directory")
	}
	if _, err := os.Stat(out); err == nil {
		if !force {
			return errors.Errorf("%s exists; choose a new directory or pass --force to replace it", out)
		}
		_, errManifest := os.Stat(filepath.Join(out, "manifest.json"))
		_, errMarker := os.Stat(filepath.Join(out, markerFile))
		if errManifest != nil && errMarker != nil {
			if entries, _ := os.ReadDir(out); len(entries) > 0 {
				return errors.Errorf("%s exists and is not a capture (no manifest.json); refusing to replace it", out)
			}
		}
		if err := os.RemoveAll(out); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, markerFile), []byte("written by trace-repl capture\n"), 0o644)
}

func dirSize(dir string) int64 {
	var n int64
	_ = filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			n += info.Size()
		}
		return nil
	})
	return n
}
