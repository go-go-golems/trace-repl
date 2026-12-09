package v8_test

import (
	"os"
	"testing"

	"github.com/dop251/goja"
	"github.com/go-go-golems/trace-repl/pkg/llvm"
	"github.com/go-go-golems/trace-repl/pkg/traceapi"
	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
	"github.com/go-go-golems/trace-repl/pkg/tracedomain"
	v8 "github.com/go-go-golems/trace-repl/pkg/v8"
)

// session opens a capture, verifies it, and installs the query library with both domains.
func session(t testing.TB, dir string) *goja.Runtime {
	t.Helper()
	a, err := tracearchive.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Verify(); err != nil {
		t.Fatal(err)
	}
	var data []tracedomain.Data
	for _, d := range []tracedomain.Domain{llvm.Domain{}, v8.Domain{}} {
		x, err := d.Open(a)
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, x)
	}
	vm := goja.New()
	if err := traceapi.Install(vm, a, data...); err != nil {
		t.Fatal(err)
	}
	return vm
}

// TRACE_JS_FILE=f.js TRACE_CAPTURE=dir go test -run TestScratchJS -v ./pkg/v8: evaluates f.js on a capture.
func TestScratchJS(t *testing.T) {
	path, dir := os.Getenv("TRACE_JS_FILE"), os.Getenv("TRACE_CAPTURE")
	if path == "" || dir == "" {
		t.Skip("set TRACE_JS_FILE and TRACE_CAPTURE")
	}
	vm := session(t, dir)
	src, _ := os.ReadFile(path)
	v, err := vm.RunString(string(src))
	if err != nil {
		t.Fatal(err)
	}
	t.Log(v.String())
}
