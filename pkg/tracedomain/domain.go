// Package tracedomain is the boundary between trace-repl's core and one
// compiler's knowledge (a domain): LLVM, V8, compiler-toolkit.
//
// The core owns captures, verification, sessions and the query engine. A
// domain reads its own variants of a capture (VariantManifest.Compiler names
// the domain), gives each session the bridge methods its query files call, and
// ships those query files. The core installs every domain's files with its own,
// in one JavaScript scope, in file-name order; the files register the domain
// with the query library (design-doc 02 of TRACE-002).
package tracedomain

import (
	"io/fs"

	"github.com/dop251/goja"
	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
)

// Domain reads one compiler's variants.
type Domain interface {
	// Name is the VariantManifest.Compiler value this domain reads: "llvm", "v8".
	Name() string
	// Open parses every variant of this domain in the capture, once, after
	// the core has verified it. A capture without such variants still opens:
	// the domain's query files are installed in every session either way.
	// The result is shared, read-only, by every session.
	Open(a *tracearchive.Archive) (Data, error)
}

// Data is one domain's parsed variants of one capture.
type Data interface {
	// Bridge returns the methods this domain adds to the session's bridge
	// object (the query files reach them through callBridge). copyJSON
	// materializes a Go value as a private JavaScript value, panicking with a
	// TypeError when err is not nil. It is called once per session VM.
	Bridge(vm *goja.Runtime, copyJSON func(any, error) goja.Value) map[string]any
	// QueryFiles holds the domain's query files at its root, named
	// NN-name.js; their names must not collide with the core's or another
	// domain's.
	QueryFiles() fs.FS
}
