package v8

// Capturing a JavaScript program under node 22.23.5 (TRACE-002 design-doc 01
// §5.2): one run of the program under the embedded driver with V8's tracing
// flags, stored as a variant of a trace-repl capture. stdout (the bytecode
// listings and the traces) is one stream, indexed by listing and by trace
// line; v8.log, the program's output and each Turbolizer JSON are plain files.

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
	"github.com/pkg/errors"
)

// The V8 whose formats this domain reads, and the node release that has it.
const (
	V8Version   = "12.4.254.21"
	NodeRelease = "v22.23.5"
)

//go:embed driver.cjs
var driver []byte

// TraceFlags are the flags every capture runs with (design-doc 01 §2.9).
var TraceFlags = []string{
	"--no-logfile-per-isolate", "--logfile=v8.log",
	"--log-ic", "--log-maps", "--log-deopt", "--log-feedback-vector", "--log-function-events",
	"--trace-turbo", "--trace-turbo-path=turbo",
	"--print-bytecode", "--print-bytecode-filter=*",
	"--trace-deopt-verbose", "--trace-opt-verbose",
	"--allow-natives-syntax",
}

// Keep modes: what of node's own records a capture keeps.
const (
	KeepAll     = "all"
	KeepProgram = "program"
)

// CaptureOptions describe one V8 variant to capture.
type CaptureOptions struct {
	Program     string // the JavaScript file to run
	Output      string // the capture directory to write
	Force       bool
	Name, Title string
	Variant     string   // default: the program's base name without extension
	Node        string   // the node binary; default: found as compiler-toolkit finds it
	Flags       []string // the variant's own V8 flags, after the tracing flags (so --no-log-ic turns one off)
	TurboFilter string   // --trace-turbo-filter (one pattern); default "*"
	Keep        string   // KeepAll or KeepProgram
	Timeout     time.Duration
	Log         func(format string, args ...any)
}

// CaptureResult summarizes the variant written.
type CaptureResult struct {
	Dir         string         `json:"dir"`
	Variant     string         `json:"variant"`
	Program     string         `json:"program"`
	Functions   int            `json:"functions"`
	Compiles    int            `json:"compiles"`
	Events      map[string]int `json:"events"`
	StdoutBytes int            `json:"stdoutBytes"`
	LogBytes    int            `json:"logBytes"`
	StoredBytes int64          `json:"storedBytes"`
	Seconds     float64        `json:"seconds"`
}

// FindNode returns a node whose V8 is V8Version: explicit if given (capture
// --node), else the first of ~/.cache/ctk-js/node-<release>-linux-<arch> (where
// compiler-toolkit installs it) and node on PATH.
func FindNode(ctx context.Context, explicit string) (string, string, error) {
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	dir := "node-" + NodeRelease + "-linux-" + arch
	var candidates []string
	if explicit != "" {
		candidates = []string{explicit}
	} else {
		if home, err := os.UserHomeDir(); err == nil {
			candidates = append(candidates, filepath.Join(home, ".cache", "ctk-js", dir, "bin", "node"))
		}
		if p, err := exec.LookPath("node"); err == nil {
			candidates = append(candidates, p)
		}
	}
	var tried []string
	for _, c := range candidates {
		if c == "" {
			continue
		}
		cmd := exec.CommandContext(ctx, c, "-p", "process.versions.v8")
		cmd.Env = append(os.Environ(), "NODE_OPTIONS=")
		out, err := cmd.Output()
		got := strings.TrimSpace(string(out))
		if err == nil && (got == V8Version || strings.HasPrefix(got, V8Version+"-")) {
			return c, got, nil
		}
		switch {
		case err != nil:
			got = err.Error()
		case got == "":
			got = "printed no V8 version"
		default:
			got = "V8 " + got
		}
		tried = append(tried, c+" ("+got+")")
	}
	return "", "", errors.Errorf("no node with V8 %s (node %s) was found; tried %s. Pass --node, or install node %s in ~/.cache/ctk-js/%s, as compiler-toolkit does",
		V8Version, NodeRelease, strings.Join(tried, ", "), NodeRelease, dir)
}

// Capture runs the program once and writes a capture with one v8 variant.
func Capture(ctx context.Context, o CaptureOptions) (*CaptureResult, error) {
	started := time.Now()
	if o.Log == nil {
		o.Log = func(string, ...any) {}
	}
	if o.Keep == "" {
		o.Keep = KeepAll
	}
	if o.Keep != KeepAll && o.Keep != KeepProgram {
		return nil, errors.Errorf("keep %q: use %s or %s", o.Keep, KeepAll, KeepProgram)
	}
	if o.TurboFilter == "" {
		o.TurboFilter = "*"
	}
	if o.Timeout == 0 {
		o.Timeout = 5 * time.Minute
	}
	base := filepath.Base(o.Program)
	if o.Variant == "" {
		o.Variant = strings.ToLower(strings.TrimSuffix(base, filepath.Ext(base)))
	}
	if !validVariant(o.Variant) {
		return nil, errors.Errorf("variant name %q: use a-z, 0-9, '.', '_' and '-' (pass --variant)", o.Variant)
	}
	program, err := os.ReadFile(o.Program)
	if err != nil {
		return nil, errors.Wrap(err, "read the program")
	}
	node, v8version, err := FindNode(ctx, o.Node)
	if err != nil {
		return nil, err
	}
	if err := prepareOutput(o.Output, o.Force); err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp("", "trace-repl-v8-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(work) }()
	if err := os.WriteFile(filepath.Join(work, "driver.cjs"), driver, 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(work, base), program, 0o644); err != nil {
		return nil, err
	}
	if err := os.Mkdir(filepath.Join(work, "turbo"), 0o755); err != nil {
		return nil, err
	}
	// The variant's own flags come last, so they can turn a tracing flag off (--no-log-ic): V8 reads flags in order.
	flags := append(append([]string(nil), TraceFlags...), "--trace-turbo-filter="+o.TurboFilter)
	flags = append(flags, o.Flags...)
	step, err := runNode(ctx, o, node, work, base, flags)
	if err != nil {
		return nil, err
	}
	o.Log("node ran %s in %.2fs", base, step.Seconds)

	stdout, err := os.ReadFile(filepath.Join(work, "stdout.txt"))
	if err != nil {
		return nil, err
	}
	logData, err := os.ReadFile(filepath.Join(work, "v8.log"))
	if err != nil {
		return nil, errors.Wrap(err, "node wrote no v8.log")
	}
	programOut, _ := os.ReadFile(filepath.Join(work, "program.out"))
	stderr, _ := os.ReadFile(filepath.Join(work, "stderr.txt"))
	log, err := ParseLog(logData, func(n string) bool { return n == base })
	if err != nil {
		return nil, err
	}
	parsed, err := ParseStdout(stdout)
	if err != nil {
		return nil, err
	}
	turbos, turboData, err := readTurbos(filepath.Join(work, "turbo"), o.Variant)
	if err != nil {
		return nil, err
	}
	note := ""
	if o.Keep == KeepProgram {
		note = "records and listings of the program's script only (capture --keep program); node's own were dropped"
		prog := programRecords(log, base)
		logData = filterLog(logData, log, prog)
		stdout = filterStdout(stdout, parsed, prog)
		// the index is taken from the filtered stdout; the filtered log is parsed again when the capture is opened below
		if parsed, err = ParseStdout(stdout); err != nil {
			return nil, err
		}
		for name, t := range turbos {
			if t.Function.Script != base {
				delete(turbos, name)
				delete(turboData, name)
			}
		}
	}

	// the variant's files
	dir := o.Output
	vdir := o.Variant + "/"
	vm := &tracearchive.VariantManifest{Compiler: "v8", Target: "node " + NodeRelease, Level: strings.Join(o.Flags, " "),
		Tools: map[string]string{"node": NodeRelease, "v8": v8version}, Steps: []tracearchive.Step{step},
		Modules: map[string]tracearchive.FileSpec{}, Streams: map[string]tracearchive.StreamManifest{}, Files: map[string]tracearchive.FileSpec{}}
	if vm.Level == "" {
		vm.Level = "default"
	}
	abs, _ := filepath.Abs(o.Program)
	d := sha256.Sum256(program)
	vm.Inputs = []tracearchive.InputFile{{Path: abs, SHA256: hex.EncodeToString(d[:]), Bytes: int64(len(program))}}
	if vm.Modules["initial"], err = tracearchive.WriteFile(dir, vdir+"program.js.gz", program); err != nil {
		return nil, err
	}
	sm, err := tracearchive.WriteStream(dir, vdir+"stdout", tracearchive.DialectGeneric, stdout, stdoutIndex(parsed))
	if err != nil {
		return nil, err
	}
	sm.Command = append([]string{node}, flags...)
	sm.Note = note
	vm.Streams["stdout"] = sm
	files := map[string][]byte{"v8.log": logData, "program.out": programOut}
	if len(stderr) > 0 {
		files["stderr.txt"] = stderr
	}
	for name, data := range turboData {
		files["turbo/"+name] = data
	}
	for name, data := range files {
		spec, err := tracearchive.WriteFile(dir, vdir+name+".gz", data)
		if err != nil {
			return nil, err
		}
		if name == "v8.log" {
			spec.Note = note
		}
		vm.Files[name] = spec
	}
	m := &tracearchive.Manifest{Format: tracearchive.Format, Name: o.Name, Title: o.Title, Created: time.Now().UTC().Format(time.RFC3339),
		Producer: tracearchive.Producer("trace-repl capture"), Variants: map[string]*tracearchive.VariantManifest{o.Variant: vm}}
	if m.Name == "" {
		m.Name = filepath.Base(filepath.Clean(dir))
	}
	if m.Title == "" {
		m.Title = base + " under node " + NodeRelease + " (V8 " + V8Version + ")"
	}
	if err := tracearchive.WriteManifest(dir, m); err != nil {
		return nil, err
	}
	_ = os.Remove(filepath.Join(dir, markerFile))

	// Reopen, verify, and join: a capture the domain cannot read is an error now, not at serve time.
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
		return nil, errors.Wrap(err, "join the capture's records")
	}
	v := data.(*Data).variants[o.Variant]
	res := &CaptureResult{Dir: archive.Dir(), Variant: o.Variant, Program: base, Functions: len(v.Functions), Compiles: len(v.Compiles),
		Events: map[string]int{}, StdoutBytes: len(stdout), LogBytes: len(logData), StoredBytes: dirSize(filepath.Join(dir, o.Variant)),
		Seconds: time.Since(started).Seconds()}
	for _, k := range Kinds {
		res.Events[k] = len(v.Events[k])
	}
	return res, nil
}

const markerFile = ".trace-repl-capture"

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

// runNode runs the driver. stdout and stderr go to files, never pipes: V8
// prints through C stdio, which loses text a full non-blocking pipe refuses
// (compiler-toolkit's capture.ts).
func runNode(ctx context.Context, o CaptureOptions, node, work, program string, flags []string) (tracearchive.Step, error) {
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	args := append(append([]string(nil), flags...), "driver.cjs")
	step := tracearchive.Step{Name: "node", Command: append([]string{node}, args...)}
	stdout, err := os.Create(filepath.Join(work, "stdout.txt"))
	if err != nil {
		return step, err
	}
	defer func() { _ = stdout.Close() }() // node wrote it; a close error cannot lose data
	stderr, err := os.Create(filepath.Join(work, "stderr.txt"))
	if err != nil {
		return step, err
	}
	defer func() { _ = stderr.Close() }()
	cmd := exec.CommandContext(ctx, node, args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = work, stdout, stderr
	env := []string{}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "NODE_OPTIONS=") {
			env = append(env, e)
		}
	}
	cmd.Env = append(env, "NODE_OPTIONS=", "PROGRAM="+program, "PROGRAM_OUT=program.out")
	o.Log("%s", strings.Join(step.Command, " "))
	started := time.Now()
	err = cmd.Run()
	step.Seconds = time.Since(started).Seconds()
	if cmd.ProcessState != nil {
		if ru, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage); ok {
			step.MaxRSSKiB = ru.Maxrss
		}
	}
	if err != nil {
		tail, _ := os.ReadFile(filepath.Join(work, "stderr.txt"))
		if len(tail) > 2000 {
			tail = tail[len(tail)-2000:]
		}
		return step, errors.Wrapf(err, "node %s failed:\n%s", program, tail)
	}
	return step, nil
}

func readTurbos(dir, variant string) (map[string]*Turbo, map[string][]byte, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	turbos, data := map[string]*Turbo{}, map[string][]byte{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, nil, err
		}
		t, err := ParseTurbo(path.Join("turbo", e.Name()), e.Name(), raw)
		if err != nil {
			return nil, nil, err
		}
		turbos[e.Name()], data[e.Name()] = t, raw
	}
	return turbos, data, nil
}

// stdoutIndex indexes stdout: one entry per bytecode listing (pass
// "bytecode") and per indexed trace line (pass mark, compile, completed or
// deopt), in byte order.
func stdoutIndex(s *Stdout) []tracearchive.IndexEntry {
	var out []tracearchive.IndexEntry
	for _, l := range s.Listings {
		out = append(out, tracearchive.IndexEntry{Offset: l.Offset, Header: l.HeaderLine, Pass: "bytecode", Function: l.Name})
	}
	for _, t := range s.Trace {
		out = append(out, tracearchive.IndexEntry{Offset: t.Offset, Header: t.Line, Pass: t.Kind, Function: t.Function})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Offset < out[j].Offset })
	return out
}

// programSet is what --keep program keeps: the program's script, its code
// objects, its functions' bytecode ranges and SharedFunctionInfos.
type programSet struct {
	script   int
	codes    map[uint64]bool // code starts
	sfis     map[uint64]bool // untagged
	bytecode [][2]uint64
	maps     map[uint64]bool
}

func (p programSet) inBytecode(pc uint64) bool {
	for _, r := range p.bytecode {
		if pc >= r[0] && pc < r[1] {
			return true
		}
	}
	return false
}

func programRecords(l *Log, name string) programSet {
	p := programSet{script: -1, codes: map[uint64]bool{}, sfis: map[uint64]bool{}, maps: map[uint64]bool{}}
	for id, s := range l.Scripts {
		if s.Name == name {
			p.script = id
		}
	}
	for _, c := range l.Codes {
		if c.Script != name {
			continue
		}
		p.codes[c.Start] = true
		if c.SFI != 0 {
			p.sfis[c.SFI] = true
		}
		if c.Kind == 9 {
			p.bytecode = append(p.bytecode, [2]uint64{c.Start, c.Start + c.Size})
		}
	}
	for _, r := range l.ICs {
		if p.inBytecode(r.PC) && r.Map != 0 {
			p.maps[r.Map] = true
		}
	}
	for _, r := range l.Maps {
		if p.inBytecode(r.PC) {
			p.maps[r.From], p.maps[r.To] = true, true
		}
	}
	for _, f := range l.Feedback {
		if p.codes[f.Code] {
			for _, s := range ParseSlots(f.Printed) {
				for _, m := range s.Maps {
					p.maps[m] = true
				}
			}
		}
	}
	delete(p.maps, 0)
	return p
}

// filterLog keeps the records of the program and the versions.
func filterLog(data []byte, l *Log, p programSet) []byte {
	var out bytes.Buffer
	for len(data) > 0 {
		var rec []byte
		rec, data, _ = bytes.Cut(data, []byte("\n"))
		f := strings.Split(string(rec), ",")
		keep := false
		switch kind := f[0]; {
		case kind == "v8-version" || kind == "v8-platform":
			keep = true
		case (kind == "script-details" || kind == "script-source") && len(f) > 1:
			keep = atoi(f[1]) == p.script
		case kind == "code-creation":
			if c, err := parseCodeCreation(0, f); err == nil {
				keep = p.codes[c.Start] && c.Script != ""
			}
		case kind == "code-source-info" && len(f) > 1:
			a, _ := addr(f[1])
			keep = p.codes[a]
		case kind == "function" && len(f) > 2:
			keep = atoi(f[2]) == p.script
		case strings.HasSuffix(kind, "IC") && len(f) == 11:
			pc, _ := addr(f[1])
			keep = p.inBytecode(pc)
		case kind == "map" && len(f) > 5:
			pc, _ := addr(f[5])
			keep = p.inBytecode(pc)
		case (kind == "map-create" || kind == "map-details") && len(f) > 2:
			m, _ := addr(f[2])
			keep = p.maps[m]
		case (kind == "feedback-vector" || kind == "code-deopt") && len(f) > 4:
			field := f[4]
			if kind == "code-deopt" {
				field = f[3]
			}
			a, _ := addr(field)
			keep = p.codes[a]
		}
		if keep {
			out.Write(rec)
			out.WriteByte('\n')
		}
	}
	return out.Bytes()
}

// filterStdout keeps the program's listings, the trace lines of its functions
// (a bailout with its frame translation, up to "[bailout end"), and the
// driver's %DebugPrint.
func filterStdout(data []byte, s *Stdout, p programSet) []byte {
	var ranges [][2]int
	for _, l := range s.Listings {
		if p.sfis[l.SFI-1] {
			ranges = append(ranges, [2]int{l.Offset, l.End})
		}
	}
	lineEnd := func(at int) int {
		if i := bytes.IndexByte(data[at:], '\n'); i >= 0 {
			return at + i + 1
		}
		return len(data)
	}
	for _, t := range s.Trace {
		if !p.sfis[t.SFI-1] {
			continue
		}
		end := lineEnd(t.Offset)
		if t.Kind == "deopt" {
			for at := end; at < len(data); {
				next := lineEnd(at)
				end = next
				if bytes.HasPrefix(data[at:], []byte("[bailout end")) {
					break
				}
				at = next
			}
		}
		ranges = append(ranges, [2]int{t.Offset, end})
	}
	if at := bytes.Index(data, []byte("\nDebugPrint: ")); at >= 0 {
		start, end := at+1, lineEnd(at+1)
		for end < len(data) && data[end] != '[' {
			end = lineEnd(end)
		}
		ranges = append(ranges, [2]int{start, end})
	}
	sort.Slice(ranges, func(i, j int) bool { return ranges[i][0] < ranges[j][0] })
	var out bytes.Buffer
	last := 0
	for _, r := range ranges {
		if r[0] < last {
			r[0] = last
		}
		if r[0] < r[1] {
			out.Write(data[r[0]:r[1]])
			last = r[1]
		}
	}
	return out.Bytes()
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
