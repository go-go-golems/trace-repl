package main

// capture: run clang, opt and llc with every pass printing, and write a
// verified capture that serve loads.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/go-go-golems/glazed/pkg/cmds"
	"github.com/go-go-golems/glazed/pkg/cmds/fields"
	"github.com/go-go-golems/glazed/pkg/cmds/schema"
	"github.com/go-go-golems/glazed/pkg/cmds/values"
	"github.com/go-go-golems/glazed/pkg/middlewares"
	"github.com/go-go-golems/glazed/pkg/types"
	"github.com/go-go-golems/trace-repl/pkg/ctk"
	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
	"github.com/go-go-golems/trace-repl/pkg/tracecapture"
	v8 "github.com/go-go-golems/trace-repl/pkg/v8"
	"github.com/pkg/errors"
)

type captureCommand struct {
	*cmds.CommandDescription
}

var _ cmds.GlazeCommand = (*captureCommand)(nil)

type captureSettings struct {
	Inputs           []string `glazed:"inputs"`
	Output           string   `glazed:"output"`
	Into             string   `glazed:"into"`
	Domain           string   `glazed:"domain"`
	Force            bool     `glazed:"force"`
	Name             string   `glazed:"name"`
	Title            string   `glazed:"title"`
	Functions        []string `glazed:"function"`
	Levels           []string `glazed:"level"`
	Targets          []string `glazed:"target"`
	CFlags           string   `glazed:"cflags"`
	TargetCFlags     []string `glazed:"target-cflags"`
	Print            string   `glazed:"print"`
	DebugPassManager bool     `glazed:"debug-pass-manager"`
	ModuleScope      bool     `glazed:"module-scope"`
	Backend          bool     `glazed:"backend"`
	Remarks          bool     `glazed:"remarks"`
	AllRemarks       bool     `glazed:"all-remarks"`
	DebugLines       bool     `glazed:"debug-lines"`
	Variant          string   `glazed:"variant"`
	Clang            string   `glazed:"clang"`
	Opt              string   `glazed:"opt"`
	LLC              string   `glazed:"llc"`
	LLVMLink         string   `glazed:"llvm-link"`
	LLVMDis          string   `glazed:"llvm-dis"`
	Jobs             int      `glazed:"jobs"`
	Keep             bool     `glazed:"keep-work"`
	Quiet            bool     `glazed:"quiet"`
	Node             string   `glazed:"node"`
	V8Flags          string   `glazed:"v8-flags"`
	TurboFilter      string   `glazed:"turbo-filter"`
	KeepRecords      string   `glazed:"keep"`
	CtkJS            string   `glazed:"ctk-js"`
	CtkNativeCosts   bool     `glazed:"ctk-native-costs"`
	CtkNode          string   `glazed:"ctk-node"`
}

func newCaptureCommand() *captureCommand {
	return &captureCommand{CommandDescription: cmds.NewCommandDescription("capture",
		cmds.WithShort("Run clang, opt and llc with every pass printing (or a JavaScript program under node's V8), and write a verified capture for serve"),
		cmds.WithLong("Compiles C/C++ sources (or takes LLVM modules) for each target and optimization level,\n"+
			"runs opt's `default<On>` pipeline and llc with -print-after-all (opt: or -print-changed), records the\n"+
			"optimization remarks of both, and writes a capture directory that serve, passes, remarks and\n"+
			"compare read. One variant per target and level, named `<target>-<level>` (e.g. x86_64-o2).\n"+`

    trace-repl capture sqlite3.c --function sqlite3VdbeExec --target x86_64 --target wasm32 \
        --cflags "-DSQLITE_THREADSAFE=0" --output /tmp/vdbe
    trace-repl serve --archive /tmp/vdbe

A JavaScript program (.js, .cjs, .mjs) is run once under node 22.23.5 with V8's tracing flags (bytecode,
TurboFan's phases, inline caches, maps, feedback vectors, deopts): one variant per run, named after the
program or --variant; --v8-flags gives the run its own V8 flags, and --into adds it to an existing capture.

    trace-repl capture mandel.js -o /tmp/mandel
    trace-repl capture mandel.js --variant sparkplug --v8-flags "--max-opt=1" --into /tmp/mandel

With --domain ctk, the same program is compiled whole by a compiler-toolkit checkout's apps/js (--ctk-js DIR),
which records each function after each step of its compiler (ign, tjs, mid), keyed by the same bytecode sites:
added to a V8 capture, one query joins our ops with V8's feedback and TurboFan's nodes.

    trace-repl capture mandel.js --domain ctk --ctk-js ~/code/compiler-toolkit/apps/js --into /tmp/mandel

See 'trace-repl help trace-repl-capture', 'trace-repl help trace-repl-v8' and 'trace-repl help trace-repl-ctk'
for the format, sizes and choices.`),
		cmds.WithArguments(
			fields.New("inputs", fields.TypeStringList, fields.WithIsArgument(true), fields.WithRequired(true),
				fields.WithHelp("C/C++ sources (.c, .cc, .cpp, .i) or LLVM modules (.ll, .bc); several are linked with llvm-link. Or one JavaScript program (.js, .cjs, .mjs)")),
		),
		cmds.WithFlags(
			fields.New("output", fields.TypeString, fields.WithShortFlag("o"), fields.WithHelp("Capture directory to write (must not exist, unless --force); or give --into")),
			fields.New("into", fields.TypeString, fields.WithHelp("Existing capture directory to add the new variants to (their names must be new); instead of --output")),
			fields.New("domain", fields.TypeChoice, fields.WithChoices("auto", "llvm", "v8", "ctk"), fields.WithDefault("auto"),
				fields.WithHelp("Compiler domain; auto chooses by the inputs' extensions (.c .cc .cpp .cxx .i .ll .bc: llvm; .js .cjs .mjs: v8); ctk: compiler-toolkit's apps/js (give --ctk-js)")),
			fields.New("force", fields.TypeBool, fields.WithDefault(false), fields.WithHelp("Replace an existing capture directory")),
			fields.New("name", fields.TypeString, fields.WithHelp("Capture name for help and /info (default: the directory name)")),
			fields.New("title", fields.TypeString, fields.WithHelp("One-line description (default: functions, inputs and levels)")),
			fields.New("function", fields.TypeStringList, fields.WithShortFlag("f"), fields.WithHelp("Function to print (-filter-print-funcs); repeat or comma-separate; default: every function (large)")),
			fields.New("level", fields.TypeStringList, fields.WithShortFlag("O"), fields.WithDefault([]string{"O2"}), fields.WithHelp("Optimization levels: O1, O2, O3, Os, Oz; one variant each")),
			fields.New("target", fields.TypeStringList, fields.WithShortFlag("t"), fields.WithHelp("Targets: x86_64, wasm32, riscv32 (rv32imafc, ilp32f) or a triple; default x86_64 (an .ll/.bc keeps its own triple)")),
			fields.New("cflags", fields.TypeString, fields.WithHelp("Extra front-end flags, split like a shell: \"-I inc -DNDEBUG -nostdinc\"")),
			fields.New("target-cflags", fields.TypeStringList, fields.WithHelp("TARGET=FLAGS: front-end flags for one target only, e.g. 'wasm32=-mbulk-memory -msimd128'; repeat per target")),
			fields.New("print", fields.TypeChoice, fields.WithChoices(tracecapture.PrintAfterAll, tracecapture.PrintChanged), fields.WithDefault(tracecapture.PrintAfterAll),
				fields.WithHelp("opt's print mode. after-all: a print after every pass (-print-after-all); changed: only passes that changed the IR (-print-changed=quiet; smaller, not faster). llc always prints after every pass")),
			fields.New("module-scope", fields.TypeBool, fields.WithDefault(false), fields.WithHelp("opt -print-module-scope: loop passes print whole functions, so their changes are attributed exactly; prints the whole module every time (small inputs only)")),
			fields.New("debug-pass-manager", fields.TypeBool, fields.WithDefault(true), fields.WithHelp("Also record opt -debug-pass-manager (which passes and analyses ran, including on unprinted functions)")),
			fields.New("backend", fields.TypeBool, fields.WithDefault(true), fields.WithHelp("Also run llc -print-after-all on opt's output")),
			fields.New("remarks", fields.TypeBool, fields.WithDefault(true), fields.WithHelp("Record optimization remarks (-pass-remarks-output) of opt and llc")),
			fields.New("all-remarks", fields.TypeBool, fields.WithDefault(false), fields.WithHelp("Keep the remarks of every function, not only --function ones")),
			fields.New("debug-lines", fields.TypeBool, fields.WithDefault(false), fields.WithHelp("Compile with -gline-tables-only so remarks and IR carry source lines")),
			fields.New("variant", fields.TypeString, fields.WithHelp("Variant name when there is one target and level (default <target>-<level>)")),
			fields.New("clang", fields.TypeString, fields.WithDefault("clang-18"), fields.WithHelp("clang binary")),
			fields.New("opt", fields.TypeString, fields.WithDefault("opt-18"), fields.WithHelp("opt binary")),
			fields.New("llc", fields.TypeString, fields.WithDefault("llc-18"), fields.WithHelp("llc binary")),
			fields.New("llvm-link", fields.TypeString, fields.WithDefault("llvm-link-18"), fields.WithHelp("llvm-link binary (several inputs)")),
			fields.New("llvm-dis", fields.TypeString, fields.WithDefault("llvm-dis-18"), fields.WithHelp("llvm-dis binary (stores opt's output as text)")),
			fields.New("jobs", fields.TypeInteger, fields.WithShortFlag("j"), fields.WithDefault(1), fields.WithHelp("Variants captured at once")),
			fields.New("keep-work", fields.TypeBool, fields.WithDefault(false), fields.WithHelp("Keep the uncompressed tool outputs in OUTPUT/work")),
			fields.New("quiet", fields.TypeBool, fields.WithDefault(false), fields.WithHelp("Do not log each tool invocation to stderr")),
			fields.New("node", fields.TypeString, fields.WithHelp("v8: the node binary (its V8 must be "+v8.V8Version+"); default ~/.cache/ctk-js/node-"+v8.NodeRelease+"-linux-<arch>, then node on PATH")),
			fields.New("v8-flags", fields.TypeString, fields.WithHelp("v8: the run's own V8 flags, split like a shell: \"--max-opt=1\"; recorded as the variant's level")),
			fields.New("turbo-filter", fields.TypeString, fields.WithDefault("*"), fields.WithHelp("v8: --trace-turbo-filter, one pattern: * (all), a name, a prefix*, -name (all but), - (all but anonymous functions), or '' (anonymous only)")),
			fields.New("keep", fields.TypeChoice, fields.WithChoices(v8.KeepAll, v8.KeepProgram), fields.WithDefault(v8.KeepAll),
				fields.WithHelp("v8: all keeps v8.log and stdout whole (node's own startup is most of them); program keeps the program's records and listings only")),
			fields.New("ctk-js", fields.TypeString, fields.WithHelp("ctk: compiler-toolkit's apps/js directory, whose `stages` command compiles the program whole")),
			fields.New("ctk-native-costs", fields.TypeBool, fields.WithHelp("ctk: run the compiled program under Callgrind and record direct call costs at bytecode sites (Linux x86-64)")),
			fields.New("ctk-node", fields.TypeString, fields.WithHelp("ctk: the node that runs apps/js's command line (default: node on PATH); apps/js finds its own node 22.23.5 for the bytecode")),
		),
	)}
}

func (c *captureCommand) RunIntoGlazeProcessor(ctx context.Context, parsed *values.Values, gp middlewares.Processor) error {
	var s captureSettings
	if err := parsed.DecodeSectionInto(schema.DefaultSlug, &s); err != nil {
		return err
	}
	if (s.Output == "") == (s.Into == "") {
		return errors.New("give either --output DIR (a new capture) or --into DIR (an existing capture to add variants to)")
	}
	domain, err := captureDomain(s.Domain, s.Inputs)
	if err != nil {
		return err
	}
	switch domain {
	case "llvm":
		return captureLLVM(ctx, s, gp)
	case "v8":
		return captureV8(ctx, s, gp)
	case "ctk":
		return captureCtk(ctx, s, gp)
	}
	return errors.Errorf("no capture runner for domain %q", domain)
}

// captureDomain chooses the compiler domain from --domain, or from the inputs'
// extensions when --domain is auto; every input must belong to that domain.
func captureDomain(flag string, inputs []string) (string, error) {
	if flag != "" && flag != "auto" {
		return flag, nil
	}
	byExt := map[string]string{".c": "llvm", ".cc": "llvm", ".cpp": "llvm", ".cxx": "llvm", ".i": "llvm", ".ll": "llvm", ".bc": "llvm",
		".js": "v8", ".cjs": "v8", ".mjs": "v8"}
	chosen := ""
	for _, in := range inputs {
		d, ok := byExt[strings.ToLower(filepath.Ext(in))]
		if !ok {
			return "", errors.Errorf("cannot tell the compiler domain of %s from its extension; pass --domain", in)
		}
		if chosen != "" && d != chosen {
			return "", errors.Errorf("inputs of two domains (%s and %s): capture them separately, then add one to the other with --into", chosen, d)
		}
		chosen = d
	}
	return chosen, nil
}

// staged runs capture into a new capture directory: --output itself, or for
// --into a staging directory beside the target whose variants are then merged
// into it. It returns the directory the user's capture now is.
func staged(s captureSettings, capture func(output string) error) (string, error) {
	if s.Into == "" {
		return s.Output, capture(s.Output)
	}
	if st, err := os.Stat(filepath.Join(s.Into, "manifest.json")); err != nil || st.IsDir() {
		return "", errors.Errorf("--into %s: not a capture (no manifest.json)", s.Into)
	}
	stage, err := os.MkdirTemp(filepath.Dir(filepath.Clean(s.Into)), ".trace-repl-capture-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	out := filepath.Join(stage, "capture")
	if err := capture(out); err != nil {
		return "", err
	}
	if _, err := tracearchive.Merge(s.Into, out); err != nil {
		return "", errors.Wrapf(err, "add the new variants to %s", s.Into)
	}
	return filepath.Abs(s.Into)
}

func captureLLVM(ctx context.Context, s captureSettings, gp middlewares.Processor) error {
	cflags, err := splitShell(s.CFlags)
	if err != nil {
		return errors.Wrap(err, "--cflags")
	}
	targetFlags := map[string][]string{}
	for _, spec := range s.TargetCFlags {
		name, flags, ok := strings.Cut(spec, "=")
		if !ok || name == "" {
			return errors.Errorf("--target-cflags %q: use TARGET=FLAGS, e.g. wasm32=-mbulk-memory", spec)
		}
		split, err := splitShell(flags)
		if err != nil {
			return errors.Wrapf(err, "--target-cflags %s", name)
		}
		targetFlags[name] = append(targetFlags[name], split...)
	}
	opts := tracecapture.Options{
		TargetCFlags: targetFlags,
		Inputs:       s.Inputs, Output: s.Output, Force: s.Force, Name: s.Name, Title: s.Title, Functions: s.Functions,
		Levels: s.Levels, Targets: s.Targets, CFlags: cflags, Print: s.Print, ModuleScope: s.ModuleScope, DebugPassManager: s.DebugPassManager,
		Backend: s.Backend, Remarks: s.Remarks, AllRemarks: s.AllRemarks, DebugLines: s.DebugLines, Variant: s.Variant,
		Clang: s.Clang, Opt: s.Opt, LLC: s.LLC, LLVMLink: s.LLVMLink, LLVMDis: s.LLVMDis, Jobs: s.Jobs, Keep: s.Keep,
	}
	if !s.Quiet {
		opts.Log = func(format string, args ...any) { fmt.Fprintf(os.Stderr, "capture: "+format+"\n", args...) }
	}
	var result *tracecapture.Result
	dir, err := staged(s, func(output string) error {
		opts.Output = output
		var err error
		result, err = tracecapture.Capture(ctx, opts)
		return err
	})
	if err != nil {
		return err
	}
	for _, w := range result.Warnings {
		fmt.Fprintln(os.Stderr, "warning:", w)
	}
	for _, v := range result.Variants {
		if err := gp.AddRow(ctx, types.NewRow(
			types.MRP("capture", dir),
			types.MRP("variant", v.Variant),
			types.MRP("target", v.Target),
			types.MRP("level", v.Level),
			types.MRP("middleDumps", v.MiddleDumps),
			types.MRP("middleBytes", v.MiddleBytes),
			types.MRP("backendDumps", v.BackendDumps),
			types.MRP("backendBytes", v.BackendBytes),
			types.MRP("remarks", v.Remarks),
			types.MRP("storedBytes", v.CompressedBytes),
			types.MRP("seconds", round(v.Seconds, 2)),
		)); err != nil {
			return err
		}
	}
	return nil
}

func captureV8(ctx context.Context, s captureSettings, gp middlewares.Processor) error {
	if len(s.Inputs) != 1 {
		return errors.Errorf("a v8 capture runs one program; got %d inputs (capture each, then add it with --into)", len(s.Inputs))
	}
	flags, err := splitShell(s.V8Flags)
	if err != nil {
		return errors.Wrap(err, "--v8-flags")
	}
	opts := v8.CaptureOptions{Program: s.Inputs[0], Force: s.Force, Name: s.Name, Title: s.Title, Variant: s.Variant, Node: s.Node,
		Flags: flags, TurboFilter: s.TurboFilter, Keep: s.KeepRecords}
	if !s.Quiet {
		opts.Log = func(format string, args ...any) { fmt.Fprintf(os.Stderr, "capture: "+format+"\n", args...) }
	}
	var result *v8.CaptureResult
	dir, err := staged(s, func(output string) error {
		opts.Output = output
		var err error
		result, err = v8.Capture(ctx, opts)
		return err
	})
	if err != nil {
		return err
	}
	row := types.NewRow(
		types.MRP("capture", dir),
		types.MRP("variant", result.Variant),
		types.MRP("program", result.Program),
		types.MRP("functions", result.Functions),
		types.MRP("compiles", result.Compiles),
	)
	for _, k := range v8.Kinds {
		row.Set(k, result.Events[k])
	}
	row.Set("storedBytes", result.StoredBytes)
	row.Set("seconds", round(result.Seconds, 2))
	return gp.AddRow(ctx, row)
}

func captureCtk(ctx context.Context, s captureSettings, gp middlewares.Processor) error {
	if len(s.Inputs) != 1 {
		return errors.Errorf("a ctk capture compiles one program; got %d inputs (capture each, then add it with --into)", len(s.Inputs))
	}
	opts := ctk.CaptureOptions{Program: s.Inputs[0], Force: s.Force, Name: s.Name, Title: s.Title, Variant: s.Variant, AppsJS: s.CtkJS, Node: s.CtkNode, NativeCosts: s.CtkNativeCosts}
	if !s.Quiet {
		opts.Log = func(format string, args ...any) { fmt.Fprintf(os.Stderr, "capture: "+format+"\n", args...) }
	}
	var result *ctk.CaptureResult
	dir, err := staged(s, func(output string) error {
		opts.Output = output
		var err error
		result, err = ctk.Capture(ctx, opts)
		return err
	})
	if err != nil {
		return err
	}
	row := types.NewRow(
		types.MRP("capture", dir),
		types.MRP("variant", result.Variant),
		types.MRP("program", result.Program),
		types.MRP("functions", result.Functions),
		types.MRP("compiled", result.Compiled),
		types.MRP("refused", result.Refused),
	)
	for _, t := range ctk.Tracks {
		row.Set(t, result.Stages[t])
	}
	row.Set("stagesBytes", result.StagesBytes)
	row.Set("storedBytes", result.StoredBytes)
	row.Set("seconds", round(result.Seconds, 2))
	return gp.AddRow(ctx, row)
}

func round(x float64, digits int) float64 {
	p := 1.0
	for i := 0; i < digits; i++ {
		p *= 10
	}
	if x < 0 {
		return -float64(int64(-x*p+0.5)) / p
	}
	return float64(int64(x*p+0.5)) / p
}

// splitShell splits flags as a POSIX shell would split words: whitespace
// separates, single quotes are literal, double quotes allow \" and \\, and a
// backslash outside quotes escapes the next character. Nothing is expanded.
func splitShell(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	inWord := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				return nil, errors.New("unterminated single quote")
			}
			cur.WriteString(s[i+1 : i+1+end])
			i += end + 1
			inWord = true
		case c == '"':
			i++
			for ; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '\\' || s[i+1] == '$' || s[i+1] == '`') {
					i++
				}
				cur.WriteByte(s[i])
			}
			if i >= len(s) {
				return nil, errors.New("unterminated double quote")
			}
			inWord = true
		case c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
			inWord = true
		case unicode.IsSpace(rune(c)):
			if inWord {
				out = append(out, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteByte(c)
			inWord = true
		}
	}
	if inWord {
		out = append(out, cur.String())
	}
	return out, nil
}
