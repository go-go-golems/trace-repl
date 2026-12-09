// Package llvm is trace-repl's LLVM domain: the variants clang, opt and llc
// produced (pkg/tracecapture writes them), the bridge methods that serve LLVM's
// per-pass function summaries, remarks and renames (computed by tracearchive
// from the verified streams), and the query files that use them.
package llvm

import (
	"embed"
	"io/fs"

	"github.com/dop251/goja"
	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
	"github.com/go-go-golems/trace-repl/pkg/tracedomain"
)

//go:embed query/*.js
var queryFiles embed.FS

// Domain reads LLVM variants: VariantManifest.Compiler "llvm", every variant
// of the original PicoCalc ticket layout, and a capture variant that names no
// compiler.
type Domain struct{}

var _ tracedomain.Domain = Domain{}

// Name is the manifest's compiler value.
func (Domain) Name() string { return "llvm" }

// Open needs no parsing ahead of queries: tracearchive computes LLVM's
// summaries on first use and caches them for every session.
func (Domain) Open(a *tracearchive.Archive) (tracedomain.Data, error) {
	return data{archive: a}, nil
}

type data struct{ archive *tracearchive.Archive }

var _ tracedomain.Data = data{}

func (d data) QueryFiles() fs.FS {
	sub, err := fs.Sub(queryFiles, "query")
	if err != nil {
		panic(err)
	}
	return sub
}

// Bridge serves the LLVM-only host computations: per-pass function summaries
// (timeline, passTotals, comparePasses), optimization remarks and renames.
func (d data) Bridge(vm *goja.Runtime, copyJSON func(any, error) goja.Value) map[string]any {
	archive := d.archive
	return map[string]any{
		"renames": func(variant string) goja.Value { return copyJSON(archive.Renames(variant)) },
		"timeline": func(variant, phase, function string) goja.Value {
			return copyJSON(archive.FunctionTimeline(variant, phase, function))
		},
		"passTotals": func(variant, phase, function string) goja.Value {
			steps, err := archive.FunctionTimeline(variant, phase, function)
			if err != nil {
				return copyJSON(nil, err)
			}
			return copyJSON(tracearchive.TotalsByPass(steps), nil)
		},
		"comparePasses": func(left, right, phase, leftFn, rightFn string) goja.Value {
			l, err := archive.FunctionTimeline(left, phase, leftFn)
			if err != nil {
				return copyJSON(nil, err)
			}
			r, err := archive.FunctionTimeline(right, phase, rightFn)
			if err != nil {
				return copyJSON(nil, err)
			}
			return copyJSON(tracearchive.ComparePasses(l, r), nil)
		},
		// remarkSpec is the manifest entry of a remarks file, which a remark event's ref cites.
		"remarkSpec": func(variant, phase string) goja.Value {
			spec, ok := archive.RemarkSpec(variant, phase)
			if !ok {
				return copyJSON(nil, nil)
			}
			return copyJSON(spec, nil)
		},
		"remarkPhases": func(variant string) goja.Value {
			phases := archive.RemarkPhases(variant)
			if phases == nil {
				phases = []string{}
			}
			return copyJSON(phases, nil)
		},
		"remarks": func(variant, phase string, filter map[string]any) goja.Value {
			str := func(k string) string { v, _ := filter[k].(string); return v }
			return copyJSON(archive.Remarks(variant, phase, tracearchive.RemarkFilter{Function: str("function"), Kind: str("kind"), Pass: str("pass"), Name: str("name")}))
		},
	}
}
