package traceapi_test

// The query grammar of TRACE-002 design-doc 02 on the LLVM domain: golden pairs against today's names, the
// examples of §3 that LLVM answers, every diagnostic code of §4.8 that one domain can raise, the doc registry,
// parameters, cursors and notes. The numbers were read off the fixtures with today's names (the left side of each
// golden pair) and by eye on the prints.

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/dop251/goja"
	"github.com/go-go-golems/trace-repl/pkg/traceapi"
	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
)

const (
	sumFixture  = "../tracearchive/testdata/capture-sum"
	sumGFixture = "../tracearchive/testdata/capture-sum-g" // the same sum.c, x86_64 only, captured with --debug-lines
)

func grammarSession(t *testing.T, capture string) (*goja.Runtime, *tracearchive.Archive) {
	t.Helper()
	a, err := tracearchive.Open(capture)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Verify(); err != nil {
		t.Fatal(err)
	}
	vm := goja.New()
	if err := traceapi.Install(vm, a, llvmData(t, a)); err != nil {
		t.Fatal(err)
	}
	value(t, vm, `const x86 = a.variant("x86_64-o2").function("sum_squares");`)
	return vm, a
}

// js evaluates expr and returns its JSON.
func js(t *testing.T, vm *goja.Runtime, expr string) string {
	t.Helper()
	return value(t, vm, "JSON.stringify("+expr+")").String()
}

// queryError evaluates expr, which must throw a QueryError with code, and returns its message.
func queryError(t *testing.T, vm *goja.Runtime, expr, code string) string {
	t.Helper()
	_, err := vm.RunString(expr)
	if err == nil {
		t.Fatalf("%s: no error, want [%s]", expr, code)
	}
	if !strings.Contains(err.Error(), "["+code+"]") {
		t.Fatalf("%s: want [%s], got %v", expr, code, err)
	}
	return err.Error()
}

func TestGrammarGoldenPairs(t *testing.T) {
	vm, _ := grammarSession(t, sumFixture)
	// timeline().measure(q.ir…count()).changes() ≡ stages().measure(q.count(q.nodes(…))).changes(): every field of
	// the legacy rows is equal; the grammar's rows add track and stage.
	value(t, vm, `
	const legacy = q.run(x86.timeline("middle").measure(q.ir.instructions().opcode("alloca").count()).changes()).rows;
	const grammar = q.run(x86.stages("middle").measure(q.count(q.nodes({ op: "alloca" }))).changes()).rows;`)
	if got := js(t, vm, `[legacy.length, grammar.length]`); got != "[118,118]" {
		t.Fatalf("rows %s", got)
	}
	if got := js(t, vm, `legacy.filter((r, i) => Object.keys(r).some(k => JSON.stringify(r[k]) !== JSON.stringify(grammar[i][k]))).length`); got != "0" {
		t.Fatalf("%s rows differ", got)
	}
	if got := js(t, vm, `grammar.every((r, i) => r.track === "middle" && r.stage === legacy[i].pass)`); got != "true" {
		t.Fatal("track and stage")
	}
	// fn.passes() ≡ the stages that changed the function or are its first print.
	if got, want := js(t, vm, `x86.stages("middle").where(s => s.changed || s.first).list({ maxRows: 500 }).map(s => [s.ordinal, s.name])`),
		js(t, vm, `x86.passes("middle").map(p => [p.ordinal, p.pass])`); got != want {
		t.Fatalf("stages %s\npasses %s", got, want)
	}
	// fn.remarks({ kind }) ≡ fn.events("remark").where({ type }).
	if got, want := js(t, vm, `x86.events("remark").where({ type: "missed" }).list().map(e => [e.pass, e.name, e.message])`),
		js(t, vm, `x86.remarks({ kind: "missed" }).map(r => [r.pass, r.name, r.message])`); got != want || got == "[]" {
		t.Fatalf("events %s\nremarks %s", got, want)
	}
	// a.comparePasses ≡ q.compare(changed stages, changed stages).matchOn("name"), as sets of (pass, only).
	value(t, vm, `
	const changed = fn => fn.stages("middle").where({ changed: true });
	const wasm = a.variant("wasm32-o2").function("sum_squares");
	const pairs = rows => rows.map(r => r[0] + ":" + r[1]).sort();`)
	if got, want := js(t, vm, `pairs(q.run(q.compare(changed(x86), changed(wasm)).matchOn("name")).rows.map(r => [r.name, r.only]))`),
		js(t, vm, `pairs(a.comparePasses({ left: "x86_64-o2", right: "wasm32-o2", function: "sum_squares" }).map(r => [r.pass, r.only]))`); got != want {
		t.Fatalf("compare %s\ncomparePasses %s", got, want)
	}
}

// Design-doc 02 §3.2, §3.3, §3.4 and §3.11 on the fixture.
func TestGrammarDocExamples(t *testing.T) {
	vm, _ := grammarSession(t, sumFixture)
	value(t, vm, `const sroa = x86.stages("middle").at("SROAPass"), allocas = q.count(q.nodes({ op: "alloca" }));`)
	for _, c := range []struct{ expr, want string }{
		{`q.run(sroa.before.nodes({ op: "alloca" }).count()).value`, "4"},
		{`q.run(sroa.nodes({ op: "alloca" }).count()).value`, "0"},
		{`q.run(x86.stages("middle").measure(allocas).changes().where({ status: "known" }).where(c => c.delta !== 0).select("stage", "ordinal", "before", "after", "delta")).rows`,
			`[{"stage":"SROAPass","ordinal":6,"before":4,"after":0,"delta":-4}]`},
		{`q.run(a.variant("wasm32-o2").function("sum_squares").events("remark").where({ type: "missed" }).first()).pass`, `"loop-vectorize"`},
		{`q.run(q.compare(x86.stages("middle").where({ changed: true }), a.variant("wasm32-o2").function("sum_squares").stages("middle").where({ changed: true })).matchOn("name").where(r => r.only !== "both").select("name", "only")).rows.map(r => r.name).sort()`,
			`["LoopLoadEliminationPass","LoopVectorizePass","TailCallElimPass"]`},
		{`x86.tracks()`, `{"stages":["backend","middle"],"events":["remark","note"]}`},
		{`a.variants({ domain: "llvm" }).map(v => v.variant + ":" + v.domain)`, `["wasm32-o2:llvm","x86_64-o2:llvm"]`},
		// a capture without debug locations: sites are unavailable, not empty
		{`q.run(x86.sites()).reason`, `"missingDebugLocations"`},
		{`q.run(x86.sites().count()).status`, `"unavailable"`},
	} {
		if got := js(t, vm, c.expr); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.expr, got, c.want)
		}
	}
}

func TestGrammarSitesRemarksAndNotes(t *testing.T) {
	vm, a := grammarSession(t, sumGFixture)
	before := a.Stats()
	value(t, vm, `const sites = x86.sites().list({ maxRows: 100 });`)
	if got := js(t, vm, `[sites.length, sites[0].key, sites[0].line, sites[0].column]`); got != `[17,"4fca0bba8166:4:3",4,3]` {
		t.Fatalf("sites %s", got)
	}
	// The inliner's remark sits at the call square(a[i]), sum.c:6:10: a join on site finds it there.
	if got := js(t, vm, `q.run(x86.sites().join(x86.events("remark"), { on: "site", as: "remarks" }).where(s => s.remarks.some(r => r.pass === "inline")).select("key", "line", "column")).rows`); got != `[{"key":"4fca0bba8166:6:10","line":6,"column":10}]` {
		t.Fatalf("join %s", got)
	}
	// Notes are events of kind note, on the site's function; they never change the capture.
	value(t, vm, `q.session.note(x86.site("4fca0bba8166:6:10"), "the call that was inlined", { tag: "inline" });`)
	for _, c := range []struct{ expr, want string }{
		{`q.run(x86.events("note").where({ tag: "inline" }).select("site.line", "text")).rows`, `[{"site.line":6,"text":"the call that was inlined"}]`},
		{`q.run(q.session.notes({ tag: "inline" }).count()).value`, "1"},
		{`q.run(x86.site("4fca0bba8166:6:10").events("note").count()).value`, "1"},
		{`q.run(x86.site("4fca0bba8166:4:3").events("note").count()).value`, "0"},
	} {
		if got := js(t, vm, c.expr); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.expr, got, c.want)
		}
	}
	queryError(t, vm, `q.session.note(q.run(x86.stages("middle").last().nodes().first()), "x")`, "noSite")
	if err := a.Verify(); err != nil {
		t.Fatal(err)
	}
	if after := a.Stats(); after["inflatedBytes"] != before["inflatedBytes"] || after["fileBytes"] != before["fileBytes"] {
		t.Fatalf("notes changed what the archive read: %v → %v", before, after)
	}
}

func TestGrammarCursors(t *testing.T) {
	vm, _ := grammarSession(t, sumFixture)
	value(t, vm, `const c = x86.stages("middle").cursor();`)
	// A cursor's values are the values of the matching plans.
	if got := js(t, vm, `[c.length, c.stage.name, c.index]`); got != `[118,"Annotation2MetadataPass",0]` {
		t.Fatal(got)
	}
	if got := js(t, vm, `c.seek(s => s.delta !== null && s.delta["op:alloca"] < 0).name`); got != `"SROAPass"` {
		t.Fatal(got)
	}
	if got, want := js(t, vm, `c.stage`), js(t, vm, `q.run(x86.stages("middle").at("SROAPass"))`); got != want {
		t.Fatalf("cursor %s\nplan %s", got, want)
	}
	if got, want := js(t, vm, `c.nodes({ op: "load" })`), js(t, vm, `q.run(x86.stages("middle").at("SROAPass").nodes({ op: "load" })).rows`); got != want {
		t.Fatalf("cursor nodes %s\nplan %s", got, want)
	}
	if got := js(t, vm, `c.diff({ op: /^(alloca|load|store)$/ })`); got != `{"op:load":-7,"op:alloca":-4,"op:store":-6}` {
		t.Fatal(got)
	}
	if got := js(t, vm, `[c.prev().name, c.first().name, c.prev()]`); got != `["SimplifyCFGPass","Annotation2MetadataPass",null]` {
		t.Fatal(got)
	}
}

func TestGrammarParams(t *testing.T) {
	vm, _ := grammarSession(t, sumFixture)
	value(t, vm, `
	const phase = q.param.choice("phase", x86.stages("middle").names(), { default: "SROAPass" }).doc({ label: "pass", widget: "select" });
	const ops = q.param.regex("ops", { default: "^alloca$" });
	const most = q.param.int("most", { min: 1, max: 50, default: 5 });
	const minDelta = q.param.int("minDelta", { min: 1, max: 20, default: 1 });
	const which = q.param.choice("which", ["x86", "wasm"], { default: "x86" });
	const nodesAt = x86.stages("middle").at(phase).nodes({ op: ops }).count();
	const moves = x86.stages("middle").measure(q.count(q.nodes({ op: ops }))).changes()
	  .where((c, ctx) => Math.abs(c.endpointDelta === null ? c.delta || 0 : c.endpointDelta) >= ctx.param(minDelta), { dependsOn: [minDelta] }).limit(most);
	const chosen = q.choose(which, { x86: moves, wasm: a.variant("wasm32-o2").function("sum_squares").stages("middle").where({ name: q.param.text("pass", { default: "GVNPass" }) }).count() });`)
	names := func(expr string) string { return js(t, vm, expr+".params().map(p => p.name).sort()") }
	if got := names("nodesAt"); got != `["ops","phase"]` {
		t.Fatal(got)
	}
	if got := names("moves"); got != `["minDelta","most","ops"]` {
		t.Fatal(got)
	}
	if got := names("chosen"); got != `["minDelta","most","ops","pass","which"]` {
		t.Fatal(got)
	}
	if got := js(t, vm, `nodesAt.params().filter(p => p.name === "phase").map(p => [p.label, p.widget, p.default])`); got != `[["pass","select","SROAPass"]]` {
		t.Fatal(got)
	}
	for _, c := range []struct{ expr, want string }{
		{`q.run(nodesAt).value`, "0"},
		{`q.run(nodesAt, { bindings: { phase: "EarlyCSEPass", ops: "^(alloca|load)$" } }).value`, "1"},
		{`q.run(chosen, { bindings: { which: "wasm" } }).value`, "1"},
		{`q.run(chosen, { bindings: { which: "x86", ops: "^load$", minDelta: 2 } }).rows.map(r => r.stage)`, `["SROAPass","LoopVectorizePass"]`},
	} {
		if got := js(t, vm, c.expr); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.expr, got, c.want)
		}
	}
	queryError(t, vm, `q.run(nodesAt, { bindings: { ops: 3 } })`, "badBinding")
	queryError(t, vm, `q.run(nodesAt, { bindings: { ops: "(" } })`, "badBinding")
	queryError(t, vm, `a.variant(which)`, "badArgument")
}

// One test per error code of design-doc 02 §4.8 that the LLVM domain alone can raise (notInDomain and runLocalKey
// need a second domain: the v8 domain's tests cover them).
func TestGrammarDiagnostics(t *testing.T) {
	vm, _ := grammarSession(t, sumFixture)
	for _, c := range []struct{ expr, code, fix string }{
		{`x86.stage("middle")`, "unknownMethod", `stages(`},
		{`x86.stages("middle").nodes({ op: "phi" })`, "needStage", `.last().nodes(`},
		{`q.run(x86.stages("middle").where(s => s.nodes().length > 60))`, "valueInLambda", `s.measures.nodes`},
		{`q.run(x86.stages("middle").last().nodes().where(n => n.opcode === "phi"))`, "unknownField", ``},
		{`x86.stages("middle").where({ nam: "SROAPass" })`, "unknownField", `"name"`},
		{`x86.stages("middle").count().value`, "notEvaluated", `q.run(plan).value`},
		{`q.run("plan")`, "notAPlan", ``},
		{`q.run(x86.stages("middle").where({ name: q.param.text("p") }))`, "unboundParam", `bindings`},
		{`q.run(x86.stages("middle").where(s => { s.name = "x"; return true; }))`, "readOnly", ``},
		{`x86.doc({ sumary: "x" })`, "unknownDocField", `x:`},
		{`q.use(q.fragment("a.v1").on("function", { stages: h => 1 }))`, "fragmentShadowsCore", ``},
		{`q.use(q.fragment("b.v1").fields("node", { op: n => 1 }))`, "fragmentShadowsCore", ``},
		{`q.use(q.fragment("c.v1").on("function", { hot: h => 1 })); q.use(q.fragment("d.v1").on("llvm.function", { hot: h => 2 }))`, "fragmentCollision", ``},
		{`q.fragment("e.v1").on("loop", { m: h => 1 })`, "unknownTarget", ``},
		{`x86.events("deopt")`, "unknownPhase", ``},
		{`q.run(x86.stages("middle").at("NoSuchPass"))`, "unknownStage", ``},
	} {
		msg := queryError(t, vm, c.expr, c.code)
		if c.fix != "" && !strings.Contains(msg, c.fix) {
			t.Errorf("%s: [%s] without %q: %s", c.expr, c.code, c.fix, msg)
		}
	}
	// Missing evidence is a status, not an error; a computed doc that throws is a docError, not an exception.
	if got := js(t, vm, `q.run(x86.sites()).status`); got != `"unavailable"` {
		t.Fatal(got)
	}
	if got := js(t, vm, `x86.stages("middle").doc(() => { throw new Error("boom"); }).doc().docError`); got != `"boom"` {
		t.Fatal(got)
	}
	// Probes that JSON and promise machinery make must not throw.
	if got := js(t, vm, `[typeof x86.then, typeof x86.toJSON, JSON.parse(JSON.stringify(x86)).function]`); got != `["undefined","function","sum_squares"]` {
		t.Fatal(got)
	}
}

func TestGrammarFragmentsAndDocs(t *testing.T) {
	vm, _ := grammarSession(t, sumFixture)
	value(t, vm, `
	const memory = q.fragment("mem.v1")
	  .on("function", { allocaChanges: fn => fn.stages("middle").measure(q.count(q.nodes({ op: "alloca" }))).changes().where({ status: "known" }).where(c => c.delta !== 0) })
	  .fields("node", { memory: n => /^(load|store)$/.test(n.op) })
	  .doc({ summary: "memory operations", members: { allocaChanges: "passes that changed the allocas" } });
	q.use(memory);`)
	for _, c := range []struct{ expr, want string }{
		{`q.run(x86.allocaChanges().count()).value`, "1"},
		{`q.run(x86.stages("middle").last().nodes({ memory: true }).count()).value`, "3"},
		{`q.run(x86.stages("middle").last().nodes().where(n => n.memory).select("op", "memory")).rows.map(r => r.op)`, `["load","load","load"]`},
		{`q.complete(x86, "alloca").map(e => [e.insert, e.from, e.summary])`, `[["allocaChanges(","mem.v1","passes that changed the allocas"]]`},
		{`q.complete(x86, "time").map(e => [e.insert, e.legacy, e.grammar])`, `[["timeline(",true,"stages(track, { follow })"]]`},
		{`x86.use(q.fragment("one.v1").on("function", { lastStage: fn => fn.stages("middle").last() })).lastStage().run().name`, `"BitcodeWriterPass"`},
		{`x86.doc().title`, `"sum_squares · llvm · x86_64-o2"`},
		{`q.run(x86.stages("middle").where({ changed: true }).doc((p, env) => ({ summary: env.result ? env.result.count + " stages" : "not run" }))).doc().summary`, `"33 stages"`},
		{`x86.stages("middle").doc({ title: "t", highlights: [{ site: { key: "k", line: 3 }, tone: "warn", note: "n" }] }).doc().highlights`,
			`[{"site":{"key":"k","function":null,"position":null,"line":3,"column":null,"text":null},"tone":"warn","note":"n"}]`},
	} {
		if got := js(t, vm, c.expr); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.expr, got, c.want)
		}
	}
	queryError(t, vm, `x86.lastStage()`, "unknownMethod") // handle.use is for that handle only
}

// Every core member has a registry entry with a signature, a summary and an example, and every example runs.
func TestGrammarRegistryExamples(t *testing.T) {
	vm, _ := grammarSession(t, sumFixture)
	var reg struct {
		Prelude string                               `json:"prelude"`
		Nouns   map[string]map[string]map[string]any `json:"nouns"`
	}
	if err := json.Unmarshal([]byte(js(t, vm, `q.docs()`)), &reg); err != nil {
		t.Fatal(err)
	}
	n := 0
	for noun, members := range reg.Nouns {
		if strings.Contains(noun, ".") {
			continue // a domain's legacy names (llvm.v1) document existing methods, with their grammar form
		}
		for name, e := range members {
			sig, _ := e["signature"].(string)
			sum, _ := e["summary"].(string)
			ex, _ := e["example"].(string)
			if sig == "" || sum == "" || ex == "" {
				t.Errorf("%s.%s: signature %q summary %q example %q", noun, name, sig, sum, ex)
				continue
			}
			if _, err := vm.RunString("(() => { " + reg.Prelude + " return " + ex + "; })()"); err != nil {
				t.Errorf("%s.%s: %s: %v", noun, name, ex, err)
			}
			n++
		}
	}
	if n < 60 {
		t.Fatalf("only %d registry entries", n)
	}
}

// The query files share one scope, where a second declaration of a name silently replaces the first: names are
// unique across the core and every domain.
func TestQueryFilesHaveUniqueNames(t *testing.T) {
	decl := regexp.MustCompile(`(?m)^  (?:function|class|const|let) ([A-Za-z_$][A-Za-z0-9_$]*)`)
	seen := map[string]string{}
	var dup []string
	for _, dir := range []string{"query", "../llvm/query", "../v8/query"} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".js") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, m := range decl.FindAllStringSubmatch(string(src), -1) {
				if prev, ok := seen[m[1]]; ok {
					dup = append(dup, m[1]+" ("+prev+", "+filepath.Base(path)+")")
				}
				seen[m[1]] = filepath.Base(path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	sort.Strings(dup)
	if len(dup) > 0 {
		t.Fatalf("names declared twice: %s", strings.Join(dup, ", "))
	}
}
