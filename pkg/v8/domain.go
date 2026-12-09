// Package v8 is trace-repl's V8 domain: JavaScript programs run under node
// 22.23.5 with V8's tracing flags (TRACE-002). A variant is one run of one
// program under one set of flags. Its functions' bytecode instructions are
// sites; each TurboFan compilation's phases are stages of three tracks
// (turbofan, turboshaft, codegen); tier changes, compiles, inline caches, map
// transitions, feedback slots and deoptimizations are events at those sites.
package v8

import (
	"embed"
	"io/fs"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
	"github.com/go-go-golems/trace-repl/pkg/tracedomain"
	"github.com/pkg/errors"
)

//go:embed query/*.js
var queryFiles embed.FS

// Domain reads variants whose manifest names the compiler "v8".
type Domain struct{}

var _ tracedomain.Domain = Domain{}

// Name is the manifest's compiler value.
func (Domain) Name() string { return "v8" }

// Data is every v8 variant of one capture, joined.
type Data struct {
	archive  *tracearchive.Archive
	variants map[string]*Variant
	order    []string
}

var _ tracedomain.Data = (*Data)(nil)

// Open parses and joins every v8 variant once; the result is read-only.
func (Domain) Open(a *tracearchive.Archive) (tracedomain.Data, error) {
	d := &Data{archive: a, variants: map[string]*Variant{}}
	for _, name := range a.VariantsOf("v8") {
		v, err := openVariant(a, name)
		if err != nil {
			return nil, errors.Wrapf(err, "v8 variant %s", name)
		}
		d.variants[name] = v
		d.order = append(d.order, name)
	}
	return d, nil
}

func openVariant(a *tracearchive.Archive, name string) (*Variant, error) {
	vm := a.Variant(name)
	if vm == nil || len(vm.Inputs) == 0 {
		return nil, errors.New("the manifest names no program input")
	}
	script := filepath.Base(vm.Inputs[0].Path)
	var flags []string
	if sm, ok := vm.Streams["stdout"]; ok && len(sm.Command) > 1 {
		flags = sm.Command[1:]
	}
	logData, err := a.File(name, "v8.log")
	if err != nil {
		return nil, err
	}
	log, err := ParseLog(logData, func(n string) bool { return n == script })
	if err != nil {
		return nil, err
	}
	events, err := a.Events(name, "stdout")
	if err != nil {
		return nil, err
	}
	var text strings.Builder
	base := 0
	if len(events) > 0 {
		base = events[0].Ref.Start
	}
	byStart := map[int]tracearchive.Ref{}
	for i, e := range events {
		t, err := a.Text(name, "stdout", i)
		if err != nil {
			return nil, err
		}
		text.WriteString(t)
		byStart[e.Ref.Start] = e.Ref
	}
	stdout, err := ParseStdout([]byte(text.String()))
	if err != nil {
		return nil, err
	}
	var turbos []*Turbo
	for _, key := range a.Files(name) {
		if !strings.HasPrefix(key, "turbo/") {
			continue
		}
		raw, err := a.File(name, key)
		if err != nil {
			return nil, err
		}
		t, err := ParseTurbo(key, path.Base(key), raw)
		if err != nil {
			return nil, err
		}
		turbos = append(turbos, t)
	}
	return Build(Inputs{Variant: name, ScriptName: script, Log: log, Stdout: stdout, Turbos: turbos, Flags: flags,
		LogRef: func(line int) tracearchive.FileRef {
			r, _ := a.FileRef(name, "v8.log", line)
			return r
		},
		StreamRef: func(offset int) *tracearchive.Ref {
			if r, ok := byStart[base+offset]; ok {
				return &r
			}
			return nil
		}})
}

// QueryFiles are the domain's registration with the query library.
func (d *Data) QueryFiles() fs.FS {
	sub, err := fs.Sub(queryFiles, "query")
	if err != nil {
		panic(err)
	}
	return sub
}

func (d *Data) variant(name string) (*Variant, error) {
	v := d.variants[name]
	if v == nil {
		return nil, errors.Errorf("no v8 variant %q (v8 variants: %s)", name, strings.Join(d.order, ", "))
	}
	return v, nil
}

func (d *Data) function(variant, fn string) (*Variant, *Function, error) {
	v, err := d.variant(variant)
	if err != nil {
		return nil, nil, err
	}
	f, ok := v.Function(fn)
	if !ok {
		labels := make([]string, len(v.Functions))
		for i, f := range v.Functions {
			labels[i] = f.Label
		}
		return nil, nil, errors.Errorf("unknownFunction: %s has no function %q; functions: %s", variant, fn, strings.Join(labels, ", "))
	}
	return v, f, nil
}

// Bridge serves the joined model. Every method copies its answer into the
// session's VM, so a query cannot change what another session reads.
func (d *Data) Bridge(vm *goja.Runtime, copyJSON func(any, error) goja.Value) map[string]any {
	fileRef := func(variant string) func(string, int) tracearchive.FileRef {
		return func(file string, entry int) tracearchive.FileRef {
			r, _ := d.archive.FileRef(variant, file, entry)
			return r
		}
	}
	return map[string]any{
		"v8Describe": func(variant string) goja.Value {
			v, err := d.variant(variant)
			if err != nil {
				return copyJSON(nil, err)
			}
			return copyJSON(d.describe(v), nil)
		},
		"v8Functions": func(variant string) goja.Value {
			v, err := d.variant(variant)
			if err != nil {
				return copyJSON(nil, err)
			}
			out := make([]map[string]any, 0, len(v.Functions))
			for _, f := range v.Functions {
				out = append(out, functionInfo(f))
			}
			return copyJSON(out, nil)
		},
		"v8Compiles": func(variant, fn string) goja.Value {
			_, f, err := d.function(variant, fn)
			if err != nil {
				return copyJSON(nil, err)
			}
			out := make([]map[string]any, 0, len(f.Compiles))
			for _, c := range f.Compiles {
				out = append(out, compileInfo(c))
			}
			return copyJSON(out, nil)
		},
		// v8Stages: one compile's stages of a track; compile -1 is the function's last compile.
		"v8Stages": func(variant, fn, track string, compile int) goja.Value {
			v, f, err := d.function(variant, fn)
			if err != nil {
				return copyJSON(nil, err)
			}
			if len(f.Compiles) == 0 {
				return copyJSON([]StageRecord{}, nil)
			}
			c := f.Compiles[len(f.Compiles)-1]
			if compile >= 0 {
				c = v.Compiles[compile]
				if c == nil || c.Function != f {
					ids := make([]string, len(f.Compiles))
					for i, c := range f.Compiles {
						ids[i] = itoa(c.OptID)
					}
					return copyJSON(nil, errors.Errorf("unknownCompile: %s has no compile %d; its compiles: %s", fn, compile, strings.Join(ids, ", ")))
				}
			}
			out := v.Stages(c, track, fileRef(variant))
			if out == nil {
				out = []StageRecord{}
			}
			return copyJSON(out, nil)
		},
		"v8Nodes": func(variant string, compile, ordinal int) goja.Value {
			v, err := d.variant(variant)
			if err != nil {
				return copyJSON(nil, err)
			}
			c := v.Compiles[compile]
			if c == nil {
				return copyJSON(nil, errors.Errorf("no compile %d in %s", compile, variant))
			}
			nodes, ok := c.nodes[ordinal]
			if !ok {
				return copyJSON(nil, errors.Errorf("compile %d of %s has no graph at phase %d", compile, variant, ordinal))
			}
			return copyJSON(nodes, nil)
		},
		"v8Text": func(variant string, compile, ordinal int) goja.Value {
			v, err := d.variant(variant)
			if err != nil {
				return copyJSON(nil, err)
			}
			c := v.Compiles[compile]
			if c == nil || ordinal < 0 {
				return copyJSON(nil, errors.Errorf("no compile %d in %s", compile, variant))
			}
			for _, p := range c.Turbo.Phases {
				if p.Index == ordinal {
					return copyJSON(map[string]any{"name": p.Name, "track": p.Track, "type": p.Type, "text": phaseText(p)}, nil)
				}
			}
			return copyJSON(nil, errors.Errorf("compile %d of %s has no phase %d", compile, variant, ordinal))
		},
		"v8Events": func(variant, fn, kind string) goja.Value {
			v, err := d.variant(variant)
			if err != nil {
				return copyJSON(nil, err)
			}
			label := ""
			if fn != "" {
				f, ok := v.Function(fn)
				if !ok {
					_, _, err := d.function(variant, fn)
					return copyJSON(nil, err)
				}
				label = f.Label
			}
			out := []Event{}
			for _, e := range v.Events[kind] {
				if label == "" || e["function"] == label {
					out = append(out, e)
				}
			}
			return copyJSON(out, nil)
		},
		"v8Sites": func(variant, fn string) goja.Value {
			_, f, err := d.function(variant, fn)
			if err != nil {
				return copyJSON(nil, err)
			}
			out := f.Sites
			if out == nil {
				out = []*Site{}
			}
			return copyJSON(out, nil)
		},
	}
}

func (d *Data) describe(v *Variant) map[string]any {
	vm := d.archive.Variant(v.Name)
	counts := map[string]int{}
	for _, k := range Kinds {
		counts[k] = len(v.Events[k])
	}
	missing := []map[string]string{}
	keys := make([]string, 0, len(v.Missing))
	for k := range v.Missing {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		missing = append(missing, map[string]string{"kind": k, "flag": v.Missing[k]})
	}
	out := map[string]any{"variant": v.Name, "domain": "v8", "program": v.ScriptName, "functions": len(v.Functions),
		"compiles": len(v.Compiles), "events": counts, "unavailable": missing, "otherCompiles": v.OtherTurbo, "unjoined": v.Unjoined}
	if vm != nil {
		out["node"], out["v8"], out["flags"] = vm.Tools["node"], vm.Tools["v8"], vm.Level
		if len(vm.Inputs) > 0 {
			out["programSHA256"] = vm.Inputs[0].SHA256
		}
		if sm, ok := vm.Streams["stdout"]; ok && sm.Note != "" {
			out["kept"] = KeepProgram
		} else {
			out["kept"] = KeepAll
		}
	}
	return out
}

func functionInfo(f *Function) map[string]any {
	compiles := make([]int, len(f.Compiles))
	for i, c := range f.Compiles {
		compiles[i] = c.OptID
	}
	codes := make([]map[string]any, len(f.Codes))
	for i, c := range f.Codes {
		codes[i] = map[string]any{"kind": codeKinds[c.Kind], "time": c.Time, "size": c.Size}
	}
	length := 0
	if f.Listing != nil {
		length = f.Listing.Length
	}
	return map[string]any{"name": f.Label, "id": f.ID, "debugName": f.Name, "top": f.Top, "start": f.From, "end": f.To,
		"line": f.Line, "column": f.Column, "bytecodeLength": length, "instructions": len(f.Sites), "compiles": compiles, "codes": codes}
}

var codeKinds = map[int]string{9: "interpreted", 10: "baseline", 11: "maglev", 12: "turbofan", 2: "builtin"}

func compileInfo(c *Compile) map[string]any {
	tracks := map[string]int{}
	for _, p := range c.Turbo.Phases {
		tracks[p.Track]++
	}
	out := map[string]any{"compile": c.OptID, "function": c.Function.Label, "osr": c.OSR, "file": c.Turbo.File, "tracks": tracks,
		"deopts": len(c.Deopts), "feedback": c.Feedback != nil, "inlined": inlinedNames(c)}
	if c.Code != nil {
		out["time"], out["codeSize"] = c.Code.Time, c.Code.Size
	}
	if c.Feedback != nil {
		out["invocations"] = c.Feedback.Invocations
	}
	return out
}

func inlinedNames(c *Compile) []string {
	ids := make([]int, 0, len(c.Turbo.Inlinings))
	for id := range c.Turbo.Inlinings {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	out := []string{}
	for _, id := range ids {
		if src, ok := c.Turbo.Sources[c.Turbo.Inlinings[id].Source]; ok {
			out = append(out, src.Name)
		}
	}
	return out
}

func phaseText(p *Phase) string {
	if p.Track == "codegen" {
		return p.Text
	}
	var b strings.Builder
	for _, n := range p.Nodes {
		b.WriteString(itoa(n.ID) + ": " + n.Label)
		if len(n.Inputs) > 0 {
			b.WriteString("(")
			for i, in := range n.Inputs {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(itoa(in))
			}
			b.WriteString(")")
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func itoa(n int) string { return strconv.Itoa(n) }
