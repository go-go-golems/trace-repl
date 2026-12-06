// Package tracecapture runs clang, opt and llc on a C file or an LLVM module
// with every pass printing its result, and writes a verified capture that
// tracearchive.Open (and so `trace-repl serve`) reads.
//
// One capture holds one variant per target and optimization level. Each
// variant has a middle-end stream (opt -passes=default<On> with
// -print-after-all or -print-changed, and optionally -debug-pass-manager), a
// backend stream (llc -print-after-all), the module given to opt, opt's
// output, llc's assembly and the optimization remarks of both tools.
package tracecapture

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
	"github.com/pkg/errors"
	"golang.org/x/sync/errgroup"
)

// markerFile marks a directory that capture created.
const markerFile = ".trace-repl-capture"

// Print modes.
const (
	PrintAfterAll = "after-all"
	PrintChanged  = "changed"
)

// Options configure one capture.
type Options struct {
	// Inputs are C or C++ sources (.c, .cc, .cpp, .cxx, .i) or LLVM modules
	// (.ll, .bc). Several inputs are linked into one module with llvm-link
	// after the front end, which lets the middle end inline across them.
	Inputs []string
	// Output is the capture directory; it must not exist unless Force.
	Output string
	Force  bool
	Name   string
	Title  string
	// Functions to print; empty prints every function (large).
	Functions []string
	// Levels: O1, O2, O3, Os, Oz.
	Levels []string
	// Targets: x86_64, wasm32, riscv32, or a target triple. Ignored for
	// .ll/.bc inputs, which keep their own triple, unless set explicitly.
	Targets []string
	// CFlags are extra front-end flags (includes, defines, -nostdinc, ...).
	CFlags []string
	// TargetCFlags are front-end flags for one target only, by short name
	// (x86_64, wasm32, riscv32) or triple, e.g. wasm32: -mbulk-memory.
	TargetCFlags map[string][]string
	// Print is PrintAfterAll or PrintChanged.
	Print string
	// ModuleScope prints the whole module after every pass (-print-module-scope),
	// so loop passes show whole functions instead of loop fragments. opt 18
	// then ignores -filter-print-funcs: only for small inputs.
	ModuleScope      bool
	DebugPassManager bool
	Backend          bool
	Remarks          bool
	// AllRemarks keeps the remarks of every function, not only Functions.
	AllRemarks bool
	// DebugLines compiles with -gline-tables-only, so remarks carry source lines.
	DebugLines bool
	// Variant overrides the variant name when there is one target and level.
	Variant string
	// Clang, Opt, LLC, LLVMLink and LLVMDis are the tools (defaults: clang-18,
	// opt-18, llc-18, llvm-link-18, llvm-dis-18).
	Clang, Opt, LLC, LLVMLink, LLVMDis string
	// Jobs is how many variants run at once (default 1).
	Jobs int
	// Keep leaves the uncompressed work files in Output/work.
	Keep bool
	// Log receives progress lines.
	Log func(format string, args ...any)
}

// Target is a short target name and what it means for clang.
type Target struct {
	Name   string
	Triple string
	Flags  []string
}

// Targets known by short name. Anything else is used as a triple.
var knownTargets = map[string]Target{
	"x86_64":  {Name: "x86_64", Triple: "x86_64-unknown-linux-gnu"},
	"x86-64":  {Name: "x86_64", Triple: "x86_64-unknown-linux-gnu"},
	"wasm32":  {Name: "wasm32", Triple: "wasm32-unknown-unknown"},
	"riscv32": {Name: "riscv32", Triple: "riscv32-unknown-elf", Flags: []string{"-march=rv32imafc", "-mabi=ilp32f"}},
	"rv32":    {Name: "riscv32", Triple: "riscv32-unknown-elf", Flags: []string{"-march=rv32imafc", "-mabi=ilp32f"}},
}

// ResolveTarget maps a short name or triple to a Target.
func ResolveTarget(name string) Target {
	if t, ok := knownTargets[strings.ToLower(name)]; ok {
		return t
	}
	short := name
	if arch, _, ok := strings.Cut(name, "-"); ok {
		short = arch
	}
	return Target{Name: short, Triple: name}
}

var levels = map[string]struct{ opt, llc string }{
	"O1": {"default<O1>", "-O1"}, "O2": {"default<O2>", "-O2"}, "O3": {"default<O3>", "-O3"},
	"Os": {"default<Os>", "-O2"}, "Oz": {"default<Oz>", "-O2"},
}

// NormalizeLevel accepts O2, -O2, o2 or 2.
func NormalizeLevel(level string) (string, error) {
	l := strings.TrimPrefix(strings.TrimSpace(level), "-")
	if len(l) == 1 {
		l = "O" + l
	}
	if len(l) == 2 && (l[0] == 'o' || l[0] == 'O') {
		l = "O" + l[1:]
	}
	if _, ok := levels[l]; !ok {
		return "", errors.Errorf("unknown optimization level %q: use O1, O2, O3, Os or Oz", level)
	}
	return l, nil
}

type variantPlan struct {
	name   string
	target *Target // nil: an LLVM module keeps its own triple
	level  string
}

// Result is what Capture wrote.
type Result struct {
	Dir      string                    `json:"dir"`
	Manifest *tracearchive.Manifest    `json:"manifest"`
	Variants []VariantResult           `json:"variants"`
	Warnings []string                  `json:"warnings,omitempty"`
	Streams  []tracearchive.StreamInfo `json:"streams"`
}

// VariantResult summarizes one variant for the command's output rows.
type VariantResult struct {
	Variant         string  `json:"variant"`
	Target          string  `json:"target"`
	Level           string  `json:"level"`
	MiddleDumps     int     `json:"middleDumps"`
	MiddleBytes     int     `json:"middleBytes"`
	BackendDumps    int     `json:"backendDumps"`
	BackendBytes    int     `json:"backendBytes"`
	Remarks         int     `json:"remarks"`
	CompressedBytes int64   `json:"compressedBytes"`
	Seconds         float64 `json:"seconds"`
}

func (o *Options) defaults() error {
	if len(o.Inputs) == 0 {
		return errors.New("capture needs at least one input (.c, .cc, .ll or .bc)")
	}
	if o.Output == "" {
		return errors.New("capture needs an output directory")
	}
	abs, err := filepath.Abs(o.Output)
	if err != nil {
		return err
	}
	o.Output = abs
	if len(o.Levels) == 0 {
		o.Levels = []string{"O2"}
	}
	for i, l := range o.Levels {
		n, err := NormalizeLevel(l)
		if err != nil {
			return err
		}
		o.Levels[i] = n
	}
	switch o.Print {
	case "":
		o.Print = PrintAfterAll
	case PrintAfterAll, PrintChanged:
	default:
		return errors.Errorf("--print %q: use %s or %s", o.Print, PrintAfterAll, PrintChanged)
	}
	if o.Clang == "" {
		o.Clang = "clang-18"
	}
	if o.Opt == "" {
		o.Opt = "opt-18"
	}
	if o.LLC == "" {
		o.LLC = "llc-18"
	}
	if o.LLVMLink == "" {
		o.LLVMLink = "llvm-link-18"
	}
	if o.LLVMDis == "" {
		o.LLVMDis = "llvm-dis-18"
	}
	if o.Jobs <= 0 {
		o.Jobs = 1
	}
	if o.Log == nil {
		o.Log = func(string, ...any) {}
	}
	for name := range o.TargetCFlags {
		known := false
		for _, t := range o.Targets {
			rt := ResolveTarget(t)
			if name == rt.Name || name == rt.Triple || name == t {
				known = true
			}
		}
		if !known {
			return errors.Errorf("target flags for %q, which is not one of the --target values", name)
		}
	}
	for _, f := range o.Functions {
		if f == "" || strings.ContainsAny(f, ", \t\n") {
			return errors.Errorf("function name %q: give one name per --function (no commas or spaces)", f)
		}
	}
	return nil
}

func isModule(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".ll" || ext == ".bc"
}

func (o *Options) plans() ([]variantPlan, error) {
	allModules := true
	for _, in := range o.Inputs {
		if !isModule(in) {
			allModules = false
		}
	}
	targets := o.Targets
	if len(targets) == 0 && !allModules {
		targets = []string{"x86_64"}
	}
	var out []variantPlan
	seen := map[string]bool{}
	if len(targets) == 0 {
		for _, l := range o.Levels {
			out = append(out, variantPlan{name: "module-" + strings.ToLower(l), level: l})
		}
	}
	for _, t := range targets {
		target := ResolveTarget(t)
		for _, l := range o.Levels {
			out = append(out, variantPlan{name: strings.ToLower(target.Name + "-" + l), target: &target, level: l})
		}
	}
	if o.Variant != "" {
		if len(out) != 1 {
			return nil, errors.Errorf("--variant names one variant, but the targets and levels make %d", len(out))
		}
		out[0].name = o.Variant
	}
	for _, p := range out {
		if seen[p.name] {
			return nil, errors.Errorf("two variants are both named %q", p.name)
		}
		seen[p.name] = true
		if !validVariantName(p.name) {
			return nil, errors.Errorf("variant name %q: use a-z, 0-9, '.', '_' and '-'", p.name)
		}
	}
	return out, nil
}

func validVariantName(s string) bool {
	return s != "" && !strings.HasPrefix(s, ".") && strings.IndexFunc(s, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.')
	}) < 0
}

// Capture runs the tools and writes the capture. It verifies the result by
// opening it as `trace-repl serve` would.
func Capture(ctx context.Context, o Options) (*Result, error) {
	if err := o.defaults(); err != nil {
		return nil, err
	}
	plans, err := o.plans()
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(o.Output); err == nil {
		if !o.Force {
			return nil, errors.Errorf("%s exists; choose a new directory or pass --force to replace it", o.Output)
		}
		_, errManifest := os.Stat(filepath.Join(o.Output, "manifest.json"))
		_, errMarker := os.Stat(filepath.Join(o.Output, markerFile)) // a capture that failed before its manifest
		if errManifest != nil && errMarker != nil {
			if entries, _ := os.ReadDir(o.Output); len(entries) > 0 {
				return nil, errors.Errorf("%s exists and is not a capture (no manifest.json); refusing to replace it", o.Output)
			}
		}
		if err := os.RemoveAll(o.Output); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(o.Output, 0o755); err != nil {
		return nil, err
	}
	// The marker lets --force replace a capture that failed before its manifest.
	if err := os.WriteFile(filepath.Join(o.Output, markerFile), []byte("written by trace-repl capture\n"), 0o644); err != nil {
		return nil, err
	}
	inputs, err := describeInputs(o.Inputs)
	if err != nil {
		return nil, err
	}
	tools := toolVersions(ctx, o)
	manifest := &tracearchive.Manifest{
		Format: tracearchive.Format, Name: o.Name, Title: o.Title, Created: time.Now().UTC().Format(time.RFC3339),
		Producer: producer(), Variants: map[string]*tracearchive.VariantManifest{},
	}
	if manifest.Name == "" {
		manifest.Name = filepath.Base(filepath.Clean(o.Output))
	}
	if manifest.Title == "" {
		manifest.Title = defaultTitle(o)
	}
	var (
		mu       sync.Mutex
		results  []VariantResult
		warnings []string
	)
	group, gctx := errgroup.WithContext(ctx)
	group.SetLimit(o.Jobs)
	for _, p := range plans {
		group.Go(func() error {
			started := time.Now()
			vm, vr, warn, err := captureVariant(gctx, o, p, inputs, tools)
			if err != nil {
				return errors.Wrapf(err, "variant %s", p.name)
			}
			vr.Seconds = time.Since(started).Seconds()
			mu.Lock()
			defer mu.Unlock()
			manifest.Variants[p.name] = vm
			results = append(results, vr)
			warnings = append(warnings, warn...)
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	sort.Slice(results, func(i, j int) bool { return results[i].Variant < results[j].Variant })
	sort.Strings(warnings)
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(o.Output, "manifest.json"), append(raw, '\n'), 0o644); err != nil {
		return nil, err
	}
	if !o.Keep {
		_ = os.RemoveAll(filepath.Join(o.Output, "work"))
	}
	_ = os.Remove(filepath.Join(o.Output, markerFile))
	o.Log("verifying %s", o.Output)
	archive, err := tracearchive.Open(o.Output)
	if err != nil {
		return nil, errors.Wrap(err, "reopen the capture")
	}
	if err := archive.Verify(); err != nil {
		return nil, errors.Wrap(err, "verify the capture")
	}
	return &Result{Dir: archive.Dir(), Manifest: manifest, Variants: results, Warnings: warnings, Streams: archive.Streams()}, nil
}

func defaultTitle(o Options) string {
	names := make([]string, len(o.Inputs))
	for i, in := range o.Inputs {
		names[i] = filepath.Base(in)
	}
	fns := "every function"
	if len(o.Functions) > 0 {
		fns = strings.Join(o.Functions, ", ")
	}
	return fmt.Sprintf("%s of %s at %s", fns, strings.Join(names, ", "), strings.Join(o.Levels, ", "))
}

func producer() map[string]any {
	out := map[string]any{"tool": "trace-repl capture"}
	if info, ok := debug.ReadBuildInfo(); ok {
		out["module"] = info.Main.Path
		out["version"] = info.Main.Version
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				out["revision"] = s.Value
			}
		}
	}
	return out
}

func describeInputs(paths []string) ([]tracearchive.InputFile, error) {
	var out []tracearchive.InputFile
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, err
		}
		f, err := os.Open(abs)
		if err != nil {
			return nil, errors.Wrap(err, "open input")
		}
		h := sha256.New()
		n, err := io.Copy(h, f)
		f.Close()
		if err != nil {
			return nil, errors.Wrapf(err, "read %s", p)
		}
		out = append(out, tracearchive.InputFile{Path: abs, SHA256: hex.EncodeToString(h.Sum(nil)), Bytes: n})
	}
	return out, nil
}

func toolVersions(ctx context.Context, o Options) map[string]string {
	out := map[string]string{}
	for name, bin := range map[string]string{"clang": o.Clang, "opt": o.Opt, "llc": o.LLC} {
		cmd := exec.CommandContext(ctx, bin, "--version")
		data, err := cmd.Output()
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if strings.Contains(line, "version") {
				out[name] = line
				break
			}
		}
		if path, err := exec.LookPath(bin); err == nil {
			out[name+"Path"] = path
		}
	}
	return out
}

// step runs one tool with stdout and stderr redirected to files (either may
// be "" for /dev/null) and records its time and peak memory.
func step(ctx context.Context, name string, args []string, dir, stdout, stderr string) (tracearchive.Step, error) {
	st := tracearchive.Step{Name: name, Command: args}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	open := func(path string) (*os.File, error) {
		if path == "" {
			return nil, nil
		}
		return os.Create(path)
	}
	out, err := open(stdout)
	if err != nil {
		return st, err
	}
	if out != nil {
		defer out.Close()
		cmd.Stdout = out
	}
	errf, err := open(stderr)
	if err != nil {
		return st, err
	}
	if errf != nil {
		defer errf.Close()
		cmd.Stderr = errf
	}
	started := time.Now()
	runErr := cmd.Run()
	st.Seconds = time.Since(started).Seconds()
	if cmd.ProcessState != nil {
		if ru, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage); ok {
			st.MaxRSSKiB = ru.Maxrss
		}
	}
	if runErr != nil {
		tail := ""
		if stderr != "" {
			tail = fileTail(stderr, 2000)
		}
		return st, errors.Errorf("%s failed: %v: %s\n%s", name, runErr, strings.Join(args, " "), tail)
	}
	return st, nil
}

func fileTail(path string, n int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	if st.Size() > n {
		if _, err := f.Seek(-n, io.SeekEnd); err != nil {
			return ""
		}
	}
	data, _ := io.ReadAll(f)
	return string(data)
}

func captureVariant(ctx context.Context, o Options, p variantPlan, inputs []tracearchive.InputFile, tools map[string]string) (*tracearchive.VariantManifest, VariantResult, []string, error) {
	vr := VariantResult{Variant: p.name, Level: p.level}
	var warnings []string
	work := filepath.Join(o.Output, "work", p.name)
	store := filepath.Join(o.Output, p.name)
	for _, d := range []string{work, store} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, vr, nil, err
		}
	}
	shown := make([]tracearchive.InputFile, len(inputs))
	for i, in := range inputs {
		shown[i] = in
		shown[i].Path = o.Inputs[i]
	}
	vm := &tracearchive.VariantManifest{Compiler: "llvm", Level: p.level, Functions: o.Functions, Print: o.Print, Inputs: shown,
		Tools: tools, Modules: map[string]tracearchive.FileSpec{}, Streams: map[string]tracearchive.StreamManifest{}}
	if p.target != nil {
		vm.Target = p.target.Triple
		vr.Target = p.target.Triple
	}
	// Recorded commands name work files relative to the variant's work
	// directory (where the tools run) and inputs as they were given, so a
	// manifest does not depend on where the capture was made.
	given := map[string]string{}
	for i, in := range inputs {
		given[in.Path] = o.Inputs[i]
	}
	recorded := func(args []string) []string {
		out := make([]string, len(args))
		for i, a := range args {
			if g, ok := given[a]; ok {
				a = g
			}
			out[i] = strings.ReplaceAll(a, work+string(filepath.Separator), "")
		}
		return out
	}
	// The front end runs in the caller's directory with the inputs as given,
	// so relative --cflags paths work and the module names the source as
	// given; the other tools run in the work directory.
	runIn := func(dir, name string, args []string, stdout, stderr string) error {
		o.Log("%s: %s", p.name, strings.Join(args, " "))
		st, err := step(ctx, name, args, dir, stdout, stderr)
		st.Command = recorded(args)
		if stdout != "" {
			st.Output = filepath.Base(stdout)
		}
		vm.Steps = append(vm.Steps, st)
		return err
	}
	run := func(name string, args []string, stdout, stderr string) error {
		return runIn(work, name, args, stdout, stderr)
	}
	// 1. The module given to the pipeline.
	var modules []string
	for i, in := range inputs {
		if isModule(in.Path) {
			if p.target != nil {
				warnings = append(warnings, fmt.Sprintf("%s: %s is an LLVM module; its own target triple applies, not %s", p.name, filepath.Base(in.Path), p.target.Triple))
			}
			out := filepath.Join(work, fmt.Sprintf("input-%d.ll", i))
			if err := runIn("", "normalize", []string{o.Opt, "-S", "-passes=verify", o.Inputs[i], "-o", out}, "", out+".log"); err != nil {
				return nil, vr, nil, err
			}
			modules = append(modules, out)
			continue
		}
		out := filepath.Join(work, fmt.Sprintf("input-%d.ll", i))
		args := []string{o.Clang}
		if p.target != nil {
			args = append(args, "--target="+p.target.Triple)
			args = append(args, p.target.Flags...)
		}
		// Clang at the chosen level with its own pipeline disabled: the module
		// carries exactly the attributes and metadata clang -On gives the
		// pipeline (no optnone, TBAA and lifetime markers present).
		args = append(args, "-"+p.level, "-Xclang", "-disable-llvm-passes", "-fno-discard-value-names")
		if o.DebugLines {
			args = append(args, "-gline-tables-only")
		}
		args = append(args, o.CFlags...)
		if p.target != nil {
			args = append(args, o.TargetCFlags[p.target.Name]...)
			if p.target.Triple != p.target.Name {
				args = append(args, o.TargetCFlags[p.target.Triple]...)
			}
		}
		args = append(args, "-S", "-emit-llvm", o.Inputs[i], "-o", out)
		if err := runIn("", "frontend", args, "", out+".log"); err != nil {
			return nil, vr, nil, err
		}
		modules = append(modules, out)
	}
	raw := filepath.Join(work, "raw.ll")
	if len(modules) == 1 {
		if err := os.Rename(modules[0], raw); err != nil {
			return nil, vr, nil, err
		}
	} else if err := run("link", append([]string{o.LLVMLink, "-S", "-o", raw}, modules...), "", raw+".log"); err != nil {
		return nil, vr, nil, err
	}
	if text, err := os.ReadFile(raw); err == nil && strings.Contains(string(text), " optnone ") {
		warnings = append(warnings, fmt.Sprintf("%s: the input module has optnone functions (compiled at -O0 without -Xclang -disable-O0-optnone?); passes skip them", p.name))
	}
	// 2. The middle end.
	lv := levels[p.level]
	// opt writes bitcode: its textual printer (-S) obeys -filter-print-funcs
	// and would drop every other function from the module llc compiles.
	finalBC := filepath.Join(work, "final.bc")
	final := filepath.Join(work, "final.ll")
	middleLog := filepath.Join(work, "middle.log")
	args := []string{o.Opt, "-passes=" + lv.opt}
	if o.DebugPassManager {
		args = append(args, "-debug-pass-manager")
	}
	args = append(args, printFlags(o)...)
	var middleRemarks string
	if o.Remarks {
		middleRemarks = filepath.Join(work, "middle-remarks.yaml")
		args = append(args, "-pass-remarks-output="+middleRemarks)
	}
	args = append(args, raw, "-o", finalBC)
	middleCommand := recorded(args)
	if err := run("middle", args, "", middleLog); err != nil {
		return nil, vr, nil, err
	}
	// Relative names: llvm-dis writes its input's path into the ModuleID.
	if err := run("disassemble", []string{o.LLVMDis, filepath.Base(finalBC), "-o", filepath.Base(final)}, "", final+".log"); err != nil {
		return nil, vr, nil, err
	}
	// 3. The backend.
	var backendLog, backendRemarks, asm string
	var backendCommand []string
	if o.Backend {
		backendLog = filepath.Join(work, "backend.log")
		asm = filepath.Join(work, "final.s")
		args := []string{o.LLC, lv.llc, "-print-after-all"}
		if len(o.Functions) > 0 {
			args = append(args, "-filter-print-funcs="+strings.Join(o.Functions, ","))
		}
		if o.Remarks {
			backendRemarks = filepath.Join(work, "backend-remarks.yaml")
			args = append(args, "-pass-remarks-output="+backendRemarks)
		}
		args = append(args, finalBC, "-o", asm)
		backendCommand = recorded(args)
		if err := run("backend", args, "", backendLog); err != nil {
			return nil, vr, nil, err
		}
	}
	// 4. Store and index.
	stored := func(src, rel, note string) (tracearchive.FileSpec, error) {
		spec, err := gzipFile(src, filepath.Join(o.Output, filepath.FromSlash(rel)))
		spec.Path, spec.Note = rel, note
		return spec, err
	}
	var err error
	if vm.Modules["initial"], err = stored(raw, p.name+"/initial.ll.gz", ""); err != nil {
		return nil, vr, nil, err
	}
	if vm.Modules["final"], err = stored(final, p.name+"/final.ll.gz", ""); err != nil {
		return nil, vr, nil, err
	}
	if asm != "" {
		if vm.Modules["assembly"], err = stored(asm, p.name+"/final.s.gz", ""); err != nil {
			return nil, vr, nil, err
		}
	}
	middle, err := storeStream(middleLog, store, p.name, "middle", tracearchive.DialectLLVMNewPM)
	if err != nil {
		return nil, vr, nil, err
	}
	middle.Command = middleCommand
	vm.Streams["middle"] = middle
	vr.MiddleDumps, vr.MiddleBytes = middle.Dumps, middle.RawBytes
	if backendLog != "" {
		backend, err := storeStream(backendLog, store, p.name, "backend", tracearchive.DialectLLVMLegacyPM)
		if err != nil {
			return nil, vr, nil, err
		}
		backend.Command = backendCommand
		vm.Streams["backend"] = backend
		vr.BackendDumps, vr.BackendBytes = backend.Dumps, backend.RawBytes
	}
	if o.Remarks {
		vm.Remarks = map[string]tracearchive.FileSpec{}
		for phase, src := range map[string]string{"middle": middleRemarks, "backend": backendRemarks} {
			if src == "" {
				continue
			}
			spec, err := storeRemarks(src, store, p.name, phase, o)
			if err != nil {
				return nil, vr, nil, err
			}
			vm.Remarks[phase] = spec
			vr.Remarks += spec.Count
		}
	}
	vr.CompressedBytes = dirSize(store)
	return vm, vr, warnings, nil
}

func printFlags(o Options) []string {
	var out []string
	switch o.Print {
	case PrintChanged:
		// quiet: no "omitted because no change" or "filtered out" lines, which
		// opt 18 writes for every pass on every other function and every loop.
		out = append(out, "-print-changed=quiet")
	default:
		out = append(out, "-print-after-all")
	}
	if len(o.Functions) > 0 {
		out = append(out, "-filter-print-funcs="+strings.Join(o.Functions, ","))
	}
	if o.ModuleScope {
		out = append(out, "-print-module-scope")
	}
	return out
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

// gzipFile compresses src into dst and describes the uncompressed bytes.
func gzipFile(src, dst string) (tracearchive.FileSpec, error) {
	in, err := os.Open(src)
	if err != nil {
		return tracearchive.FileSpec{}, err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return tracearchive.FileSpec{}, err
	}
	zw, _ := gzip.NewWriterLevel(out, 6)
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(zw, h), in)
	if err == nil {
		err = zw.Close()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return tracearchive.FileSpec{SHA256: hex.EncodeToString(h.Sum(nil)), RawBytes: int(n)}, err
}

type indexEntry struct {
	Offset int    `json:"offset"`
	Header string `json:"header"`
}

// storeStream gzips a tool's stderr and indexes every "IR Dump After" header
// line by its byte offset, as the original archiver did.
func storeStream(log, store, variant, phase, dialect string) (tracearchive.StreamManifest, error) {
	sm := tracearchive.StreamManifest{Dialect: dialect}
	sm.Path = variant + "/" + phase + ".log.gz"
	sm.Index = variant + "/" + phase + ".index.json.gz"
	in, err := os.Open(log)
	if err != nil {
		return sm, err
	}
	defer in.Close()
	out, err := os.Create(filepath.Join(store, phase+".log.gz"))
	if err != nil {
		return sm, err
	}
	defer out.Close()
	zw, _ := gzip.NewWriterLevel(out, 6)
	h := sha256.New()
	w := io.MultiWriter(zw, h)
	r := bufio.NewReaderSize(in, 1<<20)
	var index []indexEntry
	offset := 0
	for {
		line, err := r.ReadSlice('\n')
		if err == bufio.ErrBufferFull {
			// A line longer than the buffer: copy it whole, it is never a header.
			if _, werr := w.Write(line); werr != nil {
				return sm, werr
			}
			offset += len(line)
			for err == bufio.ErrBufferFull {
				line, err = r.ReadSlice('\n')
				if _, werr := w.Write(line); werr != nil {
					return sm, werr
				}
				offset += len(line)
			}
			if err != nil && err != io.EOF {
				return sm, err
			}
			if err == io.EOF {
				break
			}
			continue
		}
		if len(line) > 0 {
			if header, ok := dumpHeader(dialect, line); ok {
				index = append(index, indexEntry{Offset: offset, Header: header})
			}
			if _, werr := w.Write(line); werr != nil {
				return sm, werr
			}
			offset += len(line)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return sm, err
		}
	}
	if err := zw.Close(); err != nil {
		return sm, err
	}
	if index == nil {
		index = []indexEntry{}
	}
	sm.SHA256, sm.RawBytes, sm.Dumps = hex.EncodeToString(h.Sum(nil)), offset, len(index)
	data, err := json.Marshal(index)
	if err != nil {
		return sm, err
	}
	if err := writeGzip(filepath.Join(store, phase+".index.json.gz"), data); err != nil {
		return sm, err
	}
	return sm, nil
}

// dumpHeader recognizes a pass-dump header line: "*** IR Dump After ... ***"
// after any of "; ", "# " (the printers' comment prefixes).
func dumpHeader(dialect string, line []byte) (string, bool) {
	s := strings.TrimRight(string(line), "\r\n")
	if !strings.Contains(s, "*** IR Dump After ") {
		return "", false
	}
	header, ok := tracearchive.HeaderOf(dialect, s)
	if !ok || !strings.HasPrefix(header, "IR Dump After ") || strings.HasSuffix(header, " filtered out") {
		return "", false
	}
	return header, true
}

func writeGzip(path string, data []byte) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	zw, _ := gzip.NewWriterLevel(f, 6)
	if _, err := zw.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// storeRemarks keeps the remarks of the chosen functions (or all of them)
// and records how many the tool wrote.
func storeRemarks(src, store, variant, phase string, o Options) (tracearchive.FileSpec, error) {
	spec := tracearchive.FileSpec{Path: variant + "/" + phase + "-remarks.yaml.gz"}
	in, err := os.Open(src)
	if os.IsNotExist(err) {
		// llc writes no file when it has nothing to report.
		if err := os.WriteFile(src, nil, 0o644); err != nil {
			return spec, err
		}
		in, err = os.Open(src)
	}
	if err != nil {
		return spec, err
	}
	defer in.Close()
	var keep func(string) bool
	if len(o.Functions) > 0 && !o.AllRemarks {
		want := map[string]bool{}
		for _, f := range o.Functions {
			want[f] = true
		}
		keep = func(fn string) bool { return want[fn] }
	}
	filtered := filepath.Join(filepath.Dir(src), phase+"-remarks.kept.yaml")
	out, err := os.Create(filtered)
	if err != nil {
		return spec, err
	}
	kept, total, err := tracearchive.FilterRemarks(in, out, keep)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return spec, errors.Wrapf(err, "filter %s remarks", phase)
	}
	gz, err := gzipFile(filtered, filepath.Join(store, phase+"-remarks.yaml.gz"))
	if err != nil {
		return spec, err
	}
	spec.SHA256, spec.RawBytes, spec.Count = gz.SHA256, gz.RawBytes, kept
	if keep != nil {
		spec.Note = fmt.Sprintf("the %d remarks of %s out of %d the tool wrote", kept, strings.Join(o.Functions, ", "), total)
	}
	return spec, nil
}
