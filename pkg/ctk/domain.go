// Package ctk is trace-repl's compiler-toolkit domain: a JavaScript program
// compiled whole by compiler-toolkit's apps/js, read from the stages file
// apps/js writes (ctk-stages/1, CTK-JS-TRACE-REPL; TRACE-002 phase 4). A
// variant is one program. Each function's stages are IR tracks and optional native call costs
// (ign, tjs, mid: mid after lowering, then after each of mid's passes that
// changed it); each op is a node at the bytecode instruction it came from; a
// function the compiler refused is a refused event. Functions and sites are
// keyed as the v8 domain keys them, so a query joins our ops with V8's
// feedback and TurboFan's nodes of the same program on their site.
package ctk

import (
	"embed"
	"io/fs"
	"strings"

	"github.com/dop251/goja"
	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
	"github.com/go-go-golems/trace-repl/pkg/tracedomain"
	"github.com/pkg/errors"
)

//go:embed query/*.js
var queryFiles embed.FS

// Domain reads variants whose manifest names the compiler "ctk".
type Domain struct{}

var _ tracedomain.Domain = Domain{}

// Name is the manifest's compiler value.
func (Domain) Name() string { return "ctk" }

// Data is every ctk variant of one capture.
type Data struct {
	archive  *tracearchive.Archive
	variants map[string]*Variant
	order    []string
}

var _ tracedomain.Data = (*Data)(nil)

// Open parses every ctk variant once; the result is read-only.
func (Domain) Open(a *tracearchive.Archive) (tracedomain.Data, error) {
	d := &Data{archive: a, variants: map[string]*Variant{}}
	for _, name := range a.VariantsOf("ctk") {
		raw, err := a.File(name, StagesFile)
		if err != nil {
			return nil, errors.Wrapf(err, "ctk variant %s", name)
		}
		f, err := ParseFile(raw)
		if err != nil {
			return nil, errors.Wrapf(err, "ctk variant %s", name)
		}
		d.variants[name] = Build(name, f, d.fileRef(name))
		d.order = append(d.order, name)
	}
	return d, nil
}

// fileRef cites an entry of a variant's stages file: a stage's seq, or an
// event's index.
func (d *Data) fileRef(variant string) func(int) tracearchive.FileRef {
	return func(entry int) tracearchive.FileRef {
		r, _ := d.archive.FileRef(variant, StagesFile, entry)
		return r
	}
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
		return nil, errors.Errorf("no ctk variant %q (ctk variants: %s)", name, strings.Join(d.order, ", "))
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

// Bridge serves the model. Every method copies its answer into the session's
// VM, so a query cannot change what another session reads.
func (d *Data) Bridge(vm *goja.Runtime, copyJSON func(any, error) goja.Value) map[string]any {
	return map[string]any{
		"ctkDescribe": func(variant string) goja.Value {
			v, err := d.variant(variant)
			if err != nil {
				return copyJSON(nil, err)
			}
			return copyJSON(d.describe(v), nil)
		},
		"ctkFunctions": func(variant string) goja.Value {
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
		"ctkStages": func(variant, fn, track string) goja.Value {
			v, f, err := d.function(variant, fn)
			if err != nil {
				return copyJSON(nil, err)
			}
			return copyJSON(v.Stages(f, track, d.fileRef(variant)), nil)
		},
		"ctkNodes": func(variant, fn, track string, ordinal int) goja.Value {
			v, f, err := d.function(variant, fn)
			if err != nil {
				return copyJSON(nil, err)
			}
			return copyJSON(v.Nodes(f, track, ordinal))
		},
		"ctkText": func(variant, fn, track string, ordinal int) goja.Value {
			v, f, err := d.function(variant, fn)
			if err != nil {
				return copyJSON(nil, err)
			}
			text, err := v.Text(f, track, ordinal)
			if err != nil {
				return copyJSON(nil, err)
			}
			return copyJSON(map[string]any{"text": text}, nil)
		},
		"ctkEvents": func(variant, fn, kind string) goja.Value {
			v, err := d.variant(variant)
			if err != nil {
				return copyJSON(nil, err)
			}
			label := ""
			if fn != "" {
				_, f, err := d.function(variant, fn)
				if err != nil {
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
		"ctkSites": func(variant, fn string) goja.Value {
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
	compiled := 0
	for _, f := range v.Functions {
		if f.Compiled {
			compiled++
		}
	}
	events := map[string]int{}
	for _, k := range Kinds {
		events[k] = len(v.Events[k])
	}
	var programSHA any
	if v.File.Program.SHA256 != nil {
		programSHA = *v.File.Program.SHA256
	}
	out := map[string]any{"variant": v.Name, "domain": "ctk", "program": v.Program, "programSHA256": programSHA, "v8": v.File.V8,
		"producer": v.File.Producer.Tool, "functions": len(v.Functions), "compiled": compiled, "stages": v.trackCounts(), "events": events}
	if vm := d.archive.Variant(v.Name); vm != nil {
		out["tools"] = vm.Tools
	}
	out["sameProgram"] = d.sameProgram(v)
	return out
}

// sameProgram are the capture's other variants of the same program text (by
// the SHA-256 of their input): the ones whose site keys can meet this
// variant's. A join does not need it (a key holds its function's bytecode
// digest, so different programs' instructions never pair); it says why one
// finds nothing.
func (d *Data) sameProgram(v *Variant) []string {
	out := []string{}
	if v.File.Program.SHA256 == nil {
		return out
	}
	for _, name := range d.archive.Variants() {
		vm := d.archive.Variant(name)
		if name == v.Name || vm == nil || len(vm.Inputs) != 1 {
			continue
		}
		if vm.Inputs[0].SHA256 == *v.File.Program.SHA256 {
			out = append(out, name)
		}
	}
	return out
}

func functionInfo(f *Function) map[string]any {
	tracks := []string{}
	for _, t := range Tracks {
		if len(f.stages[t]) > 0 {
			tracks = append(tracks, t)
		}
	}
	return map[string]any{"name": f.Label, "id": f.Key, "ctkId": f.ID, "debugName": f.Name, "top": f.Top, "compiled": f.Compiled,
		"instructions": len(f.Sites), "tracks": tracks}
}
