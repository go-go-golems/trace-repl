package traceapi_test

import (
	"testing"

	"github.com/go-go-golems/trace-repl/pkg/llvm"
	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
	"github.com/go-go-golems/trace-repl/pkg/tracedomain"
)

// llvmData opens the llvm domain, whose bridge methods and query file every
// LLVM session has (serve installs it in every session).
func llvmData(t testing.TB, a *tracearchive.Archive) tracedomain.Data {
	t.Helper()
	d, err := llvm.Domain{}.Open(a)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
