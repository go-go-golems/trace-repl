package ctk_test

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dop251/goja"
	"github.com/go-go-golems/trace-repl/pkg/ctk"
	"github.com/go-go-golems/trace-repl/pkg/llvm"
	"github.com/go-go-golems/trace-repl/pkg/traceapi"
	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
	"github.com/go-go-golems/trace-repl/pkg/tracedomain"
	v8 "github.com/go-go-golems/trace-repl/pkg/v8"
)

// capture-ctk is mandel-900.js (pkg/v8/testdata) compiled whole by apps/js; capture-v8 is the same program under V8.
const (
	fixture   = "testdata/capture-ctk"
	v8Fixture = "../v8/testdata/capture-v8"
)

// session opens a capture, verifies it, and installs the query library with every domain.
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
	if _, err := vm.RunString(`var fail = f => { try { f(); return "no error"; } catch (e) { return e.code; } };`); err != nil {
		t.Fatal(err)
	}
	return vm
}

// joined is capture-v8 with capture-ctk merged into it, in a temporary directory.
func joined(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	into, add := filepath.Join(dir, "joined"), filepath.Join(dir, "ctk")
	if err := os.CopyFS(into, os.DirFS(v8Fixture)); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(add, os.DirFS(fixture)); err != nil {
		t.Fatal(err)
	}
	if _, err := tracearchive.Merge(into, add); err != nil {
		t.Fatal(err)
	}
	return into
}

// eq evaluates a JavaScript expression and compares its JSON with want's.
func eq(t *testing.T, vm *goja.Runtime, expr, want string) {
	t.Helper()
	v, err := vm.RunString("JSON.stringify(" + expr + ")")
	if err != nil {
		t.Errorf("%s: %v", expr, err)
		return
	}
	var got, exp any
	if err := json.Unmarshal([]byte(v.String()), &got); err != nil {
		t.Errorf("%s: %v", expr, err)
		return
	}
	if err := json.Unmarshal([]byte(want), &exp); err != nil {
		t.Fatalf("bad expectation %s: %v", want, err)
	}
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(exp)
	if string(g) != string(w) {
		t.Errorf("%s\n got  %s\n want %s", expr, g, w)
	}
}

// One program, one IR per track: point's stages, its ops at one instruction in each IR, and a stage's text.
func TestStages(t *testing.T) {
	vm := session(t, fixture)
	if _, err := vm.RunString(`var ctk = a.variant("mandel.ctk"), pt = ctk.function("point");`); err != nil {
		t.Fatal(err)
	}
	eq(t, vm, `[ctk.functions(), a.variants().map(v => v.variant + ":" + v.domain)]`, `[["(top)", "point", "run"], ["mandel.ctk:ctk"]]`)
	eq(t, vm, `[pt.id, ctk.function("point#55160ecf8fad").name, ctk.function("main").name]`, `["point#55160ecf8fad", "point", "(top)"]`)
	eq(t, vm, `["ign", "tjs", "mid"].map(t => q.run(pt.stages(t).select("ordinal", "name", "measures.nodes", "measures.sited", "delta.nodes")).rows)`,
		`[[{"ordinal": 0, "name": "translate", "measures.nodes": 29, "measures.sited": 23, "delta.nodes": null}],
		  [{"ordinal": 0, "name": "speculate-whole", "measures.nodes": 33, "measures.sited": 26, "delta.nodes": null}],
		  [{"ordinal": 0, "name": "lower", "measures.nodes": 267, "measures.sited": 224, "delta.nodes": null},
		   {"ordinal": 1, "name": "inline", "measures.nodes": 1122, "measures.sited": 1036, "delta.nodes": 855},
		   {"ordinal": 2, "name": "simplify", "measures.nodes": 1092, "measures.sited": 1021, "delta.nodes": -30},
		   {"ordinal": 3, "name": "gvn", "measures.nodes": 1064, "measures.sited": 995, "delta.nodes": -28}]]`)
	// `zi * zi`, offset 21: a multiply with V8's slot in ign, a generic multiply in tjs, a call of the builtin in mid
	eq(t, vm, `["ign", "tjs"].map(t => q.run(pt.stages(t).last().nodes({ site: 21 }).select("op", "label", "site.key", "site.text")).rows)`,
		`[[{"op": "mul", "label": "%14 = mul %13, %13, slot=3", "site.key": "point#55160ecf8fad@21", "site.text": "Mul r1, [3]"}],
		  [{"op": "generic_binary", "label": "%18 = generic_binary mul %9, %9", "site.key": "point#55160ecf8fad@21", "site.text": "Mul r1, [3]"}]]`)
	eq(t, vm, `q.run(pt.stages("mid").at("lower").nodes({ site: 21, op: "call" }).select("label")).rows`,
		`[{"label": "%39 = call GenericMultiply(%93, %93)"}]`)
	eq(t, vm, `q.run(pt.stages("ign").last().text()).text.split("\n").slice(3, 6)`,
		`["b0:", "  %5 = smi 0    ; point@0 LdaZero", "  %6 = smi 0    ; point@2 LdaZero"]`)
	// the shorthands are grammar expressions; a stage of a track the function does not have is absent
	eq(t, vm, `[q.run(pt.final({ op: "call" }).count()).value, q.run(pt.refusals().count()).value, pt.describe().ctkId]`, `[65, 0, "point"]`)
	eq(t, vm, `[fail(() => pt.stages("turbofan")), fail(() => pt.events("deopt")), fail(() => ctk.function("nope"))]`,
		`["unknownTrack", "unknownKind", "unknownFunction"]`)
}

// The two domains name the same function and the same instruction alike, so a query joins them on the site: for each
// instruction of point with a feedback slot, V8's feedback, TurboFan's float operations at its last phase, and our
// calls in mid after lowering (TRACE-002 design-doc 01 §6.4, the work list of apps/js's speculation).
func TestJoinWithV8(t *testing.T) {
	vm := session(t, joined(t))
	if _, err := vm.RunString(`var ctk = a.variant("mandel.ctk"), mandel = a.variant("mandel"),
		point = mandel.function("point"), ours = ctk.function("point");`); err != nil {
		t.Fatal(err)
	}
	eq(t, vm, `a.variants().map(v => v.variant + ":" + v.domain)`, `["mandel:v8", "mandel.ctk:ctk", "probe:v8"]`)
	eq(t, vm, `ctk.functions().map(n => ctk.function(n).id === mandel.function(n).id)`, `[true, true, true]`)
	eq(t, vm, `[ctk.describe().sameProgram, ctk.describe().programSHA256 === a.variant("mandel").describe().programSHA256]`, `[["mandel"], true]`)
	// every ign op V8 gives a feedback slot (all with a slot but the context's) is at an instruction with that slot
	eq(t, vm, `["point", "run"].map(n => q.run(ctk.function(n).stages("ign").last().nodes()
			.where(o => typeof o.attrs.slot === "number" && !/^ctx_/.test(o.op))
			.join(mandel.function(n).sites(), { on: "site", as: "v8" })
			.select(o => ({ op: o.op, slot: o.attrs.slot, v8: o.v8.map(s => s.slot) }))).rows)
		.map(rows => [rows.length, rows.every(r => r.v8.length === 1 && r.v8[0] === r.slot)])`, `[[13, true], [14, true]]`)
	// every instruction has the same key and text in both (V8 adds a jump's target address, which is run-local)
	eq(t, vm, `ctk.functions().map(n => {
			const w = new Map(q.run(mandel.function(n).sites().select("key", "text")).rows.map(r => [r.key, r.text.replace(/ \(0x[0-9a-f]+ @ \d+\)$/, "")]));
			const c = q.run(ctk.function(n).sites().select("key", "text")).rows;
			return [c.length, w.size, c.every(r => w.get(r.key) === r.text)];
		})`, `[[17, 17, true], [47, 47, true], [48, 48, true]]`)
	eq(t, vm, `q.run(point.sites().where(s => s.slot >= 0)
			.join(point.stages("turbofan").last().nodes({ op: /^Float64/ }), { on: "site", as: "turbofan" })
			.join(ours.stages("mid").at("lower").nodes({ op: "call" }), { on: "site", as: "ours" })
			.where(s => s.offset < 85)
			.select(s => ({ offset: s.offset, text: s.text, feedback: s.feedback, turbofan: s.turbofan.map(n => n.op),
				ours: s.ours.map(n => n.label.replace(/^%\d+ = call (\w+).*/, "$1")) }))).rows`,
		`[{"offset": 8, "text": "TestLessThan r2, [0]", "feedback": "CompareOp CompareOp:SignedSmall", "turbofan": [], "ours": ["GenericLessThan"]},
		  {"offset": 15, "text": "Mul r0, [2]", "feedback": "BinaryOp BinaryOp:Number", "turbofan": [], "ours": ["GenericMultiply"]},
		  {"offset": 21, "text": "Mul r1, [3]", "feedback": "BinaryOp BinaryOp:Number", "turbofan": ["Float64Mul"], "ours": ["GenericMultiply"]},
		  {"offset": 24, "text": "Add r4, [1]", "feedback": "BinaryOp BinaryOp:Number", "turbofan": ["Float64Add"], "ours": ["GenericAdd"]},
		  {"offset": 30, "text": "TestLessThanOrEqual r4, [4]", "feedback": "CompareOp CompareOp:Number", "turbofan": ["Float64LessThanOrEqual", "Float64Constant"], "ours": ["GenericLessThanOrEqual"]},
		  {"offset": 37, "text": "Mul r0, [7]", "feedback": "BinaryOp BinaryOp:Number", "turbofan": ["Float64Mul"], "ours": ["GenericMultiply"]},
		  {"offset": 43, "text": "Mul r1, [8]", "feedback": "BinaryOp BinaryOp:Number", "turbofan": [], "ours": ["GenericMultiply"]},
		  {"offset": 46, "text": "Sub r4, [6]", "feedback": "BinaryOp BinaryOp:Number", "turbofan": ["Float64Sub"], "ours": ["GenericSubtract"]},
		  {"offset": 52, "text": "Add r4, [5]", "feedback": "BinaryOp BinaryOp:Number", "turbofan": ["Float64Add", "Float64Add", "Float64Constant"], "ours": ["GenericAdd"]},
		  {"offset": 61, "text": "Mul r4, [10]", "feedback": "BinaryOp BinaryOp:Number", "turbofan": ["Float64Add"], "ours": ["GenericMultiply"]},
		  {"offset": 67, "text": "Mul r4, [11]", "feedback": "BinaryOp BinaryOp:Number", "turbofan": ["Float64Mul"], "ours": ["GenericMultiply"]},
		  {"offset": 73, "text": "Add r4, [9]", "feedback": "BinaryOp BinaryOp:Number", "turbofan": ["Float64Add", "Float64Add"], "ours": ["GenericAdd"]},
		  {"offset": 82, "text": "Inc [12]", "feedback": "BinaryOp BinaryOp:SignedSmall", "turbofan": [], "ours": ["GenericIncrement"]}]`)
	// after mid's inliner, the add at offset 24 is GenericAdd's body, charged to the instruction
	eq(t, vm, `[q.run(ours.stages("mid").at("lower").nodes({ site: 24 }).count()).value, q.run(ours.stages("mid").at("inline").nodes({ site: 24 }).count()).value]`,
		`[16, 143]`)
}

func TestParseFileRejects(t *testing.T) {
	for _, c := range []struct{ name, doc, want string }{
		{"format", `{"format": "ctk-stages/2"}`, `format is "ctk-stages/2"`},
		{"repeated key", `{"format": "ctk-stages/1", "functions": [{"key": "f#0"}, {"key": "f#0"}]}`, `repeated key "f#0"`},
		{"unknown function", `{"format": "ctk-stages/1", "functions": [{"key": "f#0"}], "stages": [{"seq": 0, "track": "ign", "fn": "g#1"}]}`, `unknown function "g#1"`},
		{"unknown track", `{"format": "ctk-stages/1", "functions": [{"key": "f#0"}], "stages": [{"seq": 0, "track": "llvm", "fn": "f#0"}]}`, `unknown track "llvm"`},
		{"unknown event", `{"format": "ctk-stages/1", "functions": [{"key": "f#0"}], "events": [{"kind": "deopt", "fn": "f#0"}]}`, `not a refusal`},
	} {
		if _, err := ctk.ParseFile([]byte(c.doc)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error with %q", c.name, err, c.want)
		}
	}
}

// A refused function: an event at the instruction apps/js stopped at, and no stage after ign.
func TestRefusal(t *testing.T) {
	doc := `{"format": "ctk-stages/1", "v8": "12.4.254.21", "program": {"file": "p.js"},
		"functions": [{"key": "#aa", "id": "main", "name": "", "top": true, "compiled": true, "instructions": [{"offset": 0, "text": "LdaUndefined"}]},
		              {"key": "ops#bb", "id": "ops", "name": "ops", "compiled": false, "instructions": [{"offset": 0, "text": "LdaConstant [0]"}]}],
		"stages": [{"seq": 0, "track": "ign", "name": "translate", "fn": "ops#bb", "ops": [{"id": 0, "ref": "%1", "op": "bigint", "block": "b0", "label": "%1 = bigint", "site": "ops#bb@0"}]}],
		"events": [{"kind": "refused", "type": "speculate-whole", "fn": "ops#bb", "site": "ops#bb@0", "reason": "bigint is not compiled yet"}]}`
	f, err := ctk.ParseFile([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	v := ctk.Build("p.ctk", f, func(int) tracearchive.FileRef { return tracearchive.FileRef{} })
	ev := v.Events["refused"]
	if len(ev) != 1 || ev[0]["function"] != "ops" || ev[0]["site"].(*ctk.Site).Text != "LdaConstant [0]" || ev[0]["reason"] != "bigint is not compiled yet" {
		t.Fatalf("refused: %+v", ev)
	}
	fn, _ := v.Function("ops")
	if st := v.Stages(fn, "tjs", func(int) tracearchive.FileRef { return tracearchive.FileRef{} }); len(st) != 0 {
		t.Fatalf("a refused function has tjs stages: %+v", st)
	}
	if top, ok := v.Function("(top)"); !ok || top.Key != "#aa" {
		t.Fatalf("(top): %+v", top)
	}
}

// The fixture names no path of the machine it was made on (the manifest's paths were replaced, see testdata/README.md).
func TestFixtureHasNoLocalPaths(t *testing.T) {
	err := filepath.WalkDir(fixture, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.HasSuffix(path, ".gz") {
			a, err := tracearchive.Open(fixture)
			if err != nil {
				return err
			}
			for _, name := range a.Files("mandel.ctk") {
				if data, err = a.File("mandel.ctk", name); err != nil {
					return err
				}
				if strings.Contains(string(data), "/home/") || strings.Contains(string(data), "/tmp/") {
					t.Errorf("%s names a local path", name)
				}
			}
			return nil
		}
		if strings.Contains(string(data), "/home/") || strings.Contains(string(data), "/tmp/") {
			t.Errorf("%s names a local path", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Every script of examples/ctk is quoted on trace-repl-ctk's help page, followed by what it answers on the joined
// fixture.
func TestExamplesMatchHelpPage(t *testing.T) {
	page, err := os.ReadFile("../doc/07-trace-repl-ctk.md")
	if err != nil {
		t.Fatal(err)
	}
	scripts, err := filepath.Glob("../../examples/ctk/[0-9][0-9]-*.js")
	if err != nil || len(scripts) == 0 {
		t.Fatalf("no example scripts: %v", err)
	}
	vm := session(t, joined(t))
	if _, err := vm.RunString(`var args = {};`); err != nil {
		t.Fatal(err)
	}
	for _, path := range scripts {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		quoted := "```js\n" + strings.TrimRight(string(body), "\n") + "\n```\n\n```json\n"
		at := strings.Index(string(page), quoted)
		if at < 0 {
			t.Errorf("%s: not quoted on the page with its output after it", filepath.Base(path))
			continue
		}
		rest := string(page)[at+len(quoted):]
		want := rest[:strings.Index(rest, "\n```")]
		v, err := vm.RunString(string(body))
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(path), err)
			continue
		}
		got, _ := json.Marshal(v.Export())
		var a, b any
		if err := json.Unmarshal(got, &a); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(want), &b); err != nil {
			t.Errorf("%s: the page's output is not JSON: %v", filepath.Base(path), err)
			continue
		}
		ga, _ := json.Marshal(a)
		wb, _ := json.Marshal(b)
		if string(ga) != string(wb) {
			t.Errorf("%s: the fixture answers\n%s\nthe page shows\n%s", filepath.Base(path), ga, wb)
		}
	}
}

// TRACE_REPL_CTK_JS=<compiler-toolkit>/apps/js go test -run TestCaptureEndToEnd ./pkg/ctk: capture mandel-900.js with
// that checkout and read it back.
func TestCaptureEndToEnd(t *testing.T) {
	appsJS := os.Getenv("TRACE_REPL_CTK_JS")
	if appsJS == "" {
		t.Skip("set TRACE_REPL_CTK_JS to compiler-toolkit's apps/js directory")
	}
	out := filepath.Join(t.TempDir(), "capture")
	res, err := ctk.Capture(context.Background(), ctk.CaptureOptions{Program: "../v8/testdata/mandel-900.js", Output: out, AppsJS: appsJS})
	if err != nil {
		t.Fatal(err)
	}
	if res.Variant != "mandel-900.ctk" || res.Functions != 3 || res.Compiled != 3 || res.Stages["ign"] != 3 {
		t.Fatalf("result: %+v", res)
	}
	vm := session(t, out)
	eq(t, vm, `a.variant("mandel-900.ctk").functions().map(n => a.variant("mandel-900.ctk").function(n).id)`,
		`["#496eb512800b", "point#55160ecf8fad", "run#59edf467919f"]`)
}

func TestNativeCalls(t *testing.T) {
	doc := `{"format":"ctk-stages/1","functions":[{"key":"f#abc","name":"f","compiled":true,"instructions":[{"offset":10,"text":"TestEqualStrict"}]}],
	"stages":[{"track":"native","fn":"f#abc","name":"callgrind","ops":[
	{"id":0,"op":"call","site":"f#abc@10","attrs":{"pc":"0x100","calls":5,"inclusiveIr":136}},
	{"id":1,"op":"call","site":"f#abc@10","attrs":{"pc":"0x108","calls":0,"inclusiveIr":0}}]}]}`
	f, err := ctk.ParseFile([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	v := ctk.Build("test", f, func(int) tracearchive.FileRef { return tracearchive.FileRef{} })
	fn, _ := v.Function("f")
	nodes, err := v.Nodes(fn, "native", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 || nodes[0].Site.Key != "f#abc@10" || nodes[0].Attrs["inclusiveIr"] != float64(136) || nodes[1].Attrs["calls"] != float64(0) {
		t.Fatalf("native calls: %+v", nodes)
	}
}
