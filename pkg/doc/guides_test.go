package doc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/dop251/goja"
	"github.com/go-go-golems/trace-repl/pkg/ctk"
	"github.com/go-go-golems/trace-repl/pkg/llvm"
	"github.com/go-go-golems/trace-repl/pkg/traceapi"
	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
	"github.com/go-go-golems/trace-repl/pkg/tracedomain"
	"github.com/go-go-golems/trace-repl/pkg/v8"
)

// The guides' cells. A ```js block whose first line is "// capture: NAME" is a cell: the cells of one page run in page
// order in one session per capture, as a reader would send them, so a later cell sees the bindings of an earlier one.
// When a ```json block follows a cell, the cell's value, serialized as the service serializes it (JSON.stringify), must
// equal it. TRACE_REPL_UPDATE_GUIDES=1 rewrites those blocks with the values instead (read every change before
// committing it: the prose around a block describes it).
//
// The captures are the repository's test fixtures:
var guideCaptures = map[string][]string{
	"sum":    {"../tracearchive/testdata/capture-sum"},                     // examples/capture/sum.c, LLVM
	"v8":     {"../v8/testdata/capture-v8"},                                // examples/v8: mandel and probe
	"v8+ctk": {"../v8/testdata/capture-v8", "../ctk/testdata/capture-ctk"}, // and apps/js's mandel, as --into makes it
}

var (
	cellRE   = regexp.MustCompile("(?s)```js\n// capture: (\\S+)\n(.*?)\n```")
	outputRE = regexp.MustCompile("(?s)^\n\n```json\n(.*?)\n```")
)

func TestGuideCells(t *testing.T) {
	update := os.Getenv("TRACE_REPL_UPDATE_GUIDES") != ""
	entries, err := docFS.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	cells := 0
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		page, err := docFS.ReadFile(e.Name())
		if err != nil {
			t.Fatal(err)
		}
		text := string(page)
		sessions := map[string]*goja.Runtime{}
		var out strings.Builder
		last := 0
		for _, m := range cellRE.FindAllStringSubmatchIndex(text, -1) {
			cells++
			name, code := text[m[2]:m[3]], text[m[4]:m[5]]
			where := e.Name() + ": cell at byte " + itoa(m[0])
			vm, ok := sessions[name]
			if !ok {
				dirs, known := guideCaptures[name]
				if !known {
					t.Fatalf("%s: unknown capture %q", where, name)
				}
				vm = guideSession(t, dirs)
				sessions[name] = vm
			}
			if _, err := vm.RunString(`globalThis.args = {};`); err != nil {
				t.Fatal(err)
			}
			v, err := vm.RunString(code)
			if err != nil {
				t.Errorf("%s: %v", where, err)
				continue
			}
			o := outputRE.FindStringSubmatchIndex(text[m[1]:])
			if o == nil {
				continue
			}
			format, _ := goja.AssertFunction(vm.Get("__docFormat"))
			shown, err := format(goja.Undefined(), v)
			if err != nil {
				t.Errorf("%s: %v", where, err)
				continue
			}
			got := shown.String()
			if update {
				out.WriteString(text[last : m[1]+o[2]])
				out.WriteString(got)
				last = m[1] + o[3]
				continue
			}
			want := text[m[1]+o[2] : m[1]+o[3]]
			var a, b any
			if err := json.Unmarshal([]byte(got), &a); err != nil {
				t.Fatalf("%s: %v", where, err)
			}
			if err := json.Unmarshal([]byte(want), &b); err != nil {
				t.Errorf("%s: the page's output is not JSON: %v", where, err)
				continue
			}
			if !reflect.DeepEqual(a, b) {
				t.Errorf("%s: the capture answers\n%s\nthe page shows\n%s", where, got, want)
			}
		}
		if update && last > 0 {
			out.WriteString(text[last:])
			if err := os.WriteFile(e.Name(), []byte(out.String()), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if cells == 0 {
		t.Fatal("no guide cells found")
	}
}

// guideSession opens a session over the captures, merged into one when there are several (as `capture --into` adds a
// variant to a capture).
func guideSession(t *testing.T, dirs []string) *goja.Runtime {
	t.Helper()
	dir := dirs[0]
	if len(dirs) > 1 {
		dir = filepath.Join(t.TempDir(), "capture")
		if err := os.CopyFS(dir, os.DirFS(dirs[0])); err != nil {
			t.Fatal(err)
		}
		for _, add := range dirs[1:] {
			staged := filepath.Join(t.TempDir(), "add")
			if err := os.CopyFS(staged, os.DirFS(add)); err != nil {
				t.Fatal(err)
			}
			if _, err := tracearchive.Merge(dir, staged); err != nil {
				t.Fatal(err)
			}
		}
	}
	a, err := tracearchive.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Verify(); err != nil {
		t.Fatal(err)
	}
	var data []tracedomain.Data
	for _, d := range []tracedomain.Domain{llvm.Domain{}, v8.Domain{}, ctk.Domain{}} {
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
	// The value as the service sends it (JSON.stringify), laid out as the pages show values: a short value on one line,
	// a long array one element per line, a long object one member per line (and a long array member one element per line).
	if _, err := vm.RunString(`globalThis.__docFormat = v => {
  const s = JSON.stringify(v);
  if (s === undefined) throw new Error("the cell has no value to show");
  const x = JSON.parse(s);
  const c = y => y === null || typeof y !== "object" ? JSON.stringify(y)
    : Array.isArray(y) ? "[" + y.map(c).join(", ") + "]"
    : "{" + Object.keys(y).map(k => JSON.stringify(k) + ": " + c(y[k])).join(", ") + "}";
  const long = y => c(y).length > 110;
  if (Array.isArray(x) && x.length > 1 && long(x)) return "[\n  " + x.map(c).join(",\n  ") + "\n]";
  if (x && typeof x === "object" && !Array.isArray(x) && long(x)) return "{\n" + Object.keys(x).map(k =>
    " " + JSON.stringify(k) + ": " + (Array.isArray(x[k]) && x[k].length > 1 && long(x[k])
      ? "[\n   " + x[k].map(c).join(",\n   ") + "]" : c(x[k]))).join(",\n") + "\n}";
  return c(x);
};`); err != nil {
		t.Fatal(err)
	}
	return vm
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
