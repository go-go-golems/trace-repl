package v8_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dop251/goja"
	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
	v8 "github.com/go-go-golems/trace-repl/pkg/v8"
)

const fixture = "testdata/capture-v8"

// The handles every query below starts from (design-doc 02 §3 uses the same names).
const prelude = `
var probe = a.variant("probe"), pt = probe.function("pt"), add = probe.function("add"), top = probe.function("(top)");
var mandel = a.variant("mandel"), point = mandel.function("point"), run = mandel.function("run");
var fmul = q.count(q.nodes({ op: "Float64Mul" }));
var fail = f => { try { f(); return "no error"; } catch (e) { return e.code; } };
`

func v8Session(t *testing.T, dir string) *goja.Runtime {
	t.Helper()
	vm := session(t, dir)
	if _, err := vm.RunString(prelude); err != nil {
		t.Fatal(err)
	}
	return vm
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

// Design-doc 01 §2, observed on the probe: inline caches, map transitions, deopts and feedback, joined to sites.
func TestGoldenProbe(t *testing.T) {
	vm := v8Session(t, fixture)
	eq(t, vm, `probe.functions()`, `["(top)", "add", "pt"]`)
	// §2.4: pt's two loads, at offsets 0 and 5, slots 1 and 3, uninitialized to monomorphic on one map
	eq(t, vm, `q.run(pt.events("ic").select("type", "site.offset", "site.slot", "from", "to", "key")).rows`,
		`[{"type": "LoadIC", "site.offset": 0, "site.slot": 1, "from": "0", "to": "1", "key": "x"},
		  {"type": "LoadIC", "site.offset": 5, "site.slot": 3, "from": "0", "to": "1", "key": "y"}]`)
	eq(t, vm, `q.run(pt.events("ic").select("map")).rows.map(r => r.map).filter((m, i, all) => all.indexOf(m) === i).length`, `1`)
	// §2.5 and §5.6 question 5: the map both loads saw is the one the literal's second transition (adding y) made
	eq(t, vm, `q.run(pt.events("ic").join(top.events("map").where({ type: "Transition" }), { on: { left: "map", right: "to" }, as: "madeBy" })
		.select(e => ({ key: e.key, madeBy: e.madeBy.map(m => m.name + "@" + m.site.offset) }))).rows`,
		`[{"key": "x", "madeBy": ["y@31"]}, {"key": "y", "madeBy": ["y@31"]}]`)
	// §2.8: four deopts, each explained by the feedback the compile read at that instruction
	eq(t, vm, `q.run(a.events("deopt").select("function", "compile", "site.offset", "site.text", "reason", "feedbackAtCompile")).rows`,
		`[{"function": "(top)", "compile": 2, "site.offset": 46, "site.text": "Add r2, [3]", "reason": "overflow", "feedbackAtCompile": null},
		  {"function": "add", "compile": 0, "site.offset": 2, "site.text": "Add a0, [0]", "reason": "not a Smi", "feedbackAtCompile": "BinaryOp BinaryOp:SignedSmall"},
		  {"function": "(top)", "compile": 4, "site.offset": 66, "site.text": "GetNamedProperty r5, [5], [13]", "reason": "Insufficient type feedback for generic named access", "feedbackAtCompile": null},
		  {"function": "add", "compile": 3, "site.offset": 2, "site.text": "Add a0, [0]", "reason": "not a Number or Oddball", "feedbackAtCompile": "BinaryOp BinaryOp:Number"}]`)
	// the deopt joined its code-deopt record: script offset 30 is "a + b" (§2.8)
	eq(t, vm, `q.run(add.deopts().select("scriptOffset", "location")).rows.map(r => r.scriptOffset + " " + r.location)`,
		`["30 <probe.js:1:31>", "30 <probe.js:1:31>"]`)
	// §2.6: the tier history; the turbofan event names its compile
	eq(t, vm, `q.run(pt.history().select("type", "compile")).rows.filter(r => ["interpreter", "baseline", "turbofan"].indexOf(r.type) >= 0)`,
		`[{"type": "interpreter", "compile": null}, {"type": "baseline", "compile": null}, {"type": "turbofan", "compile": 1}]`)
	// the probe was captured with --turbo-filter=-: the top-level compiles 2 and 4 have no graphs, but their deopts are there
	eq(t, vm, `top.compiles()`, `[]`)
	eq(t, vm, `add.compiles().map(c => c.compile + (c.osr ? " osr" : "") + " deopts " + c.deopts)`, `["0 deopts 1", "3 deopts 1"]`)
	eq(t, vm, `q.run(top.events("compile").where({ type: "completed" }).select("osr")).rows`, `[{"osr": true}, {"osr": true}]`)
}

// Design-doc 01 §2.7, observed on mandel: what TurboFan did to point and run, phase by phase.
func TestGoldenMandel(t *testing.T) {
	vm := v8Session(t, fixture)
	// live nodes only: EarlyOptimization also prints two dead Word32Equal nodes (93 in all), as doc 01 §2.7 counted
	eq(t, vm, `q.run(point.stages("turbofan").select("name", "measures.nodes")).rows.map(r => r.name.replace("V8.TF", "") + " " + r["measures.nodes"])`,
		`["BytecodeGraphBuilder 60", "Inlining 57", "EarlyGraphTrimming 57", "Typer 58", "TypedLowering 58", "LoopPeeling 84",
		  "LoadElimination 60", "EscapeAnalysis 60", "SimplifiedLowering 71", "GenericLowering 98", "EarlyOptimization 91"]`)
	eq(t, vm, `q.run(point.stages("turbofan").last()).measures.dead`, `2`)
	// Dead nodes are not the program: after inlining, run's call of point is dead, and no stage counts or lists it
	eq(t, vm, `q.run(run.stages("turbofan").measure(q.count(q.nodes({ op: "JSCall" }))).select("stage", "value")).rows.slice(0, 2)`,
		`[{"stage": "V8.TFBytecodeGraphBuilder", "value": 1}, {"stage": "V8.TFInlining", "value": 0}]`)
	eq(t, vm, `(s => [s.measures.dead, s.measures["op:JSCall"]])(q.run(run.stages("turbofan").at("V8.TFInlining")))`, `[14, null]`)
	// one SpeculativeNumberMultiply[Number] per * in the source, at bytecode offsets 15, 21, 37, 43, 61, 67
	eq(t, vm, `q.run(point.stages("turbofan").first().nodes({ op: "SpeculativeNumberMultiply" }).select("site.offset")).rows.map(r => r["site.offset"]).sort((x, y) => x - y)`,
		`[15, 21, 37, 43, 61, 67]`)
	eq(t, vm, `q.run(point.stages("turbofan").at("V8.TFLoadElimination").nodes({ op: "NumberMultiply" }).select("id", "site.offset")).rows`,
		`[{"id": 77, "site.offset": 21}, {"id": 74, "site.offset": 67}, {"id": 79, "site.offset": 37}, {"id": 73, "site.offset": 61}]`)
	eq(t, vm, `q.run(point.stages("turbofan").measure(fmul).changes().where({ status: "known" }).where(c => c.delta !== 0).select("stage", "delta")).rows`,
		`[{"stage": "V8.TFSimplifiedLowering", "delta": 4}, {"stage": "V8.TFEarlyOptimization", "delta": -1}]`)
	// node 77's origin chain: Float64Mul ← TypedLowering's node 38 ← bytecode 21 (Mul r1, [3], zi * zi)
	eq(t, vm, `q.run(point.stages("turbofan").last().node(77)).attrs.chain.map(h => h.node + (h.bytecode !== undefined ? "@" + h.bytecode : ""))`, `["77", "38@21"]`)
	eq(t, vm, `point.site(21).value().text + " " + point.site(21).value().feedback`, `"Mul r1, [3] BinaryOp BinaryOp:Number"`)
	// run inlines point, allocates nothing, and calls only interrupt and stack checks; two of them are point's
	eq(t, vm, `run.compiles().map(c => [c.compile, c.osr, c.inlined])`, `[[1, true, ["point"]]]`)
	eq(t, vm, `q.run(run.stages("turbofan").measure(q.count(q.nodes({ op: "Allocate" }))).where(m => m.value > 0).count()).value`, `0`)
	eq(t, vm, `q.run(run.stages("turbofan").last().nodes({ op: "Call" }).select("id", "site.function")).rows.map(r => r.id + " " + r["site.function"])`,
		`["91 run", "84 run", "151 point", "198 point", "20 run"]`)
	// an inlined node's bytecode position is an offset in the inlined function (design-doc 01 §8.6, answered here)
	eq(t, vm, `q.run(run.stages("turbofan").at("V8.TFInlining").nodes({ op: "Loop" }).where(n => n.site && n.site.function === "point").select("site.offset", "site.text")).rows[0]`,
		`{"site.offset": 6, "site.text": "LdaSmi [50]"}`)
	// Turboshaft's FloatBinops reach the graph's float operations, and through them their bytecode: the four multiplies
	// that survive (21, 37, 61, 67) and the adds and subtracts; 52 and 73 twice, in the loop and in its peeled copy
	eq(t, vm, `q.run(point.stages("turboshaft").first().nodes({ op: "FloatBinop" }).select("site.offset")).rows.map(r => r["site.offset"]).sort((x, y) => x - y)`,
		`[21, 24, 37, 46, 52, 52, 61, 67, 73, 73]`)
	// §2.3: point's feedback at its compile
	eq(t, vm, `q.run(point.feedback().where(f => f.state !== "BinaryOp:Number").select("slot", "state")).rows`,
		`[{"slot": 0, "state": "CompareOp:SignedSmall"}, {"slot": 4, "state": "CompareOp:Number"}, {"slot": 12, "state": "BinaryOp:SignedSmall"}, {"slot": 13, "state": "JumpLoop"}]`)
	eq(t, vm, `q.run(point.stages("codegen").select("name")).rows.map(r => r.name)`,
		`["schedule", "after instruction selection", "before register allocation", "after register allocation", "code generation", "disassembly"]`)
	eq(t, vm, `q.run(point.stages("codegen").at("disassembly").text()).text.split("\n")[0]`, `"kind = TURBOFAN"`)
}

// Design-doc 02 §3.2 to §3.13, on the v8 fixture (TRACE-002 doc 02 §7.2).
func TestDesignDoc02Examples(t *testing.T) {
	vm := v8Session(t, fixture)
	// §3.1
	eq(t, vm, `point.tracks()`, `{"stages": ["turbofan", "turboshaft", "codegen"], "events": ["tier", "compile", "ic", "map", "feedback", "deopt", "note"]}`)
	eq(t, vm, `mandel.functions({ compiled: true })`, `["point", "run"]`)
	// §3.2
	eq(t, vm, `q.run(point.stages("turbofan").at("V8.TFSimplifiedLowering").nodes({ op: "Float64Mul" }).count()).value`, `4`)
	// §3.5
	eq(t, vm, `q.run(point.sites().where(s => s.offset >= 13 && s.offset <= 18).select("offset", "text", "slot", "position")).rows`,
		`[{"offset": 13, "text": "Ldar r0", "slot": -1, "position": -1}, {"offset": 15, "text": "Mul r0, [2]", "slot": 2, "position": 278},
		  {"offset": 18, "text": "Star4", "slot": -1, "position": -1}]`)
	eq(t, vm, `(s => [s.offset, s.text, s.slot, s.feedback])(point.site(37).value())`, `[37, "Mul r0, [7]", 7, "BinaryOp BinaryOp:Number"]`)
	eq(t, vm, `q.run(point.stages("turbofan").at("V8.TFLoadElimination").nodes({ site: 37 }).select("id", "op")).rows`, `[{"id": 79, "op": "NumberMultiply"}]`)
	// §3.6
	eq(t, vm, `q.run(pt.events("ic").where({ type: "LoadIC", to: "1" }).count()).value`, `2`)
	eq(t, vm, `q.run(pt.events("ic").where(e => e.from !== e.to && e.key.length === 1).count()).value`, `2`)
	eq(t, vm, `q.run(q.metric("calls other than interrupt checks", g => g.nodes({ op: "Call" }).filter(n => !/Interrupt|StackGuard/.test(n.label)).length).at(run.stages("turbofan").last())).value`, `0`)
	// §3.7: parameters become controls
	if _, err := vm.RunString(`
		var phase = q.param.choice("phase", point.stages("turbofan").names(), { default: "V8.TFSimplifiedLowering" }).doc({ label: "TurboFan phase", widget: "select" });
		var ops = q.param.regex("ops", { default: "^Float64" }).doc({ label: "node operations", widget: "text" });
		var minDelta = q.param.int("minDelta", { min: 1, max: 20, default: 1 }).doc({ label: "smallest change", widget: "slider" });
		var view = q.bundle({
		  nodesAt: point.stages("turbofan").at(phase).nodes({ op: ops }).select("id", "op", "site.offset"),
		  moves: point.stages("turbofan").measure(q.count(q.nodes({ op: ops }))).changes()
		    .where((c, ctx) => c.status === "known" && Math.abs(c.delta) >= ctx.param(minDelta), { dependsOn: [minDelta] }),
		});
		var which = q.param.choice("function", ["point", "run"]);
		var perFunction = q.choose(which, { point: point.stages("turbofan").measure(fmul).changes(), run: run.stages("turbofan").measure(fmul).changes() });
	`); err != nil {
		t.Fatal(err)
	}
	eq(t, vm, `view.params().map(p => p.name + ":" + p.kind + ":" + p.widget)`, `["ops:regex:text", "phase:choice:select", "minDelta:int:slider"]`)
	eq(t, vm, `q.run(view, { bindings: { phase: "V8.TFEarlyOptimization", ops: "Mul$" } }).outputs.nodesAt.rows.map(r => r.op)`,
		`["Float64Mul", "Float64Mul", "Float64Mul"]`)
	eq(t, vm, `q.run(view, { bindings: { ops: "^Float64Mul$", minDelta: 2 } }).outputs.moves.rows.map(r => r.stage + " " + r.delta)`, `["V8.TFSimplifiedLowering 4"]`)
	eq(t, vm, `q.run(perFunction, { bindings: { function: "run" } }).rows.filter(r => r.status === "known" && r.delta).map(r => r.stage + " " + r.delta)`,
		`["V8.TFSimplifiedLowering 6", "V8.TFEarlyOptimization 1"]`)
	// §3.8: docs, computed docs on results, completion
	eq(t, vm, `point.doc().title`, `"point · v8 · mandel"`)
	eq(t, vm, `point.doc().members.filter(m => m.from === "v8.v1").map(m => m.name)`, `["ics", "deopts", "history", "feedback", "compiles", "describe"]`)
	eq(t, vm, `(d => [d.summary, d.highlights.map(h => h.site.text + " " + h.note)])(q.run(add.events("deopt").doc((plan, env) => ({ title: "deopts of add",
		summary: env.result ? env.result.rows.map(r => r.reason).join("; ") : "not run yet",
		highlights: env.result ? env.result.rows.map(r => ({ site: r.site, tone: "warn", note: r.reason })) : [] }))).doc())`,
		`["not a Smi; not a Number or Oddball", ["Add a0, [0] not a Smi", "Add a0, [0] not a Number or Oddball"]]`)
	eq(t, vm, `q.complete(point, "st").map(e => [e.insert, e.choices])`, `[["stages(", ["turbofan", "turboshaft", "codegen"]]]`)
	eq(t, vm, `q.complete(point.stages("turbofan"), "me").map(e => e.insert)`, `["measure("]`)
	// §3.9: diagnostics
	eq(t, vm, `[fail(() => point.stage("turbofan")), fail(() => point.stages("turbofan").nodes({ op: "Phi" })),
		fail(() => q.run(point.stages("turbofan").last().nodes().where(n => n.opcode === "Phi"))),
		fail(() => q.run(point.stages("turbofan").where(s => s.nodes().length > 60))),
		fail(() => point.events("deopt").count().value), fail(() => point.timeline("middle")),
		fail(() => add.stages("turbofan", { compile: 1 }))]`,
		`["unknownMethod", "needStage", "unknownField", "valueInLambda", "notEvaluated", "notInDomain", "unknownCompile"]`)
	eq(t, vm, `(r => [r.status, r.reason])(q.run(mandel.function("(top)").stages("turbofan")))`, `["absent", "notCompiled"]`)
	// §3.10: fragments, with methods at build time and fields at run time
	if _, err := vm.RunString(`
		var speculation = q.fragment("ctk.speculation.v1")
		  .on("v8.function", { hotCalls: fn => fn.stages("turbofan").last().nodes({ op: "Call" }).where({ interruptCheck: false }) })
		  .fields("v8.node", { interruptCheck: n => /Interrupt|StackGuard/.test(n.label), machine: n => /^(Float64|Int32|Int64|Word)/.test(n.op) });
		q.use(speculation);
	`); err != nil {
		t.Fatal(err)
	}
	eq(t, vm, `q.run(run.hotCalls().count()).value`, `0`)
	eq(t, vm, `q.run(point.stages("turbofan").last().nodes().where({ machine: true }).count()).value > 0`, `true`)
	// §3.11: comparing two compiles of one function, stage by stage
	eq(t, vm, `q.run(q.compare(add.stages("turbofan", { compile: 0 }).measure(q.count(q.nodes({ op: /^Speculative/ }))),
		add.stages("turbofan", { compile: 3 }).measure(q.count(q.nodes({ op: /^Speculative/ })))).matchOn("stage")).rows.slice(0, 2).map(r => [r.stage, r.only, r.left[0].value, r.right[0].value])`,
		`[["V8.TFBytecodeGraphBuilder", "both", 1, 1], ["V8.TFInlining", "both", 1, 1]]`)
	// §3.13: direct mode
	eq(t, vm, `(c => [c.stage.name, c.seek(s => s.delta && s.delta["op:Float64Mul"] > 0).name, c.diff({ op: /^Float64Mul$|^CheckedTaggedToFloat64$/ })])(point.stages("turbofan").cursor())`,
		`["V8.TFBytecodeGraphBuilder", "V8.TFSimplifiedLowering", {"op:CheckedTaggedToFloat64": 4, "op:Float64Mul": 4}]`)
	if _, err := vm.RunString(`var cur = point.stages("turbofan").cursor(); cur.at("V8.TFSimplifiedLowering");
		cur.nodes({ op: "Float64Mul" }).forEach(n => q.session.note(n.site, "machine multiply from " + cur.stage.name, { tag: "fmul" }));`); err != nil {
		t.Fatal(err)
	}
	eq(t, vm, `q.run(point.events("note").where({ tag: "fmul" }).select("site.offset")).rows.map(r => r["site.offset"]).sort((x, y) => x - y)`, `[21, 37, 61, 67]`)
}

// Two domains in one capture: today's LLVM names on a v8 handle and v8's shorthands on an LLVM handle are
// notInDomain, a join on an address across two runs is runLocalKey, and each domain answers its own kinds.
func TestCrossDomain(t *testing.T) {
	dir := t.TempDir()
	llvmDir, v8Dir := filepath.Join(dir, "mixed"), filepath.Join(dir, "v8")
	if err := os.CopyFS(llvmDir, os.DirFS("../tracearchive/testdata/capture-sum")); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(v8Dir, os.DirFS(fixture)); err != nil {
		t.Fatal(err)
	}
	merged, err := tracearchive.Merge(llvmDir, v8Dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(merged, ",") != "mandel,probe" {
		t.Fatalf("merged %v", merged)
	}
	vm := v8Session(t, llvmDir)
	if _, err := vm.RunString(`var sum = a.variant("x86_64-o2").function("sum_squares");`); err != nil {
		t.Fatal(err)
	}
	eq(t, vm, `a.variants().map(v => v.variant + ":" + v.domain)`, `["mandel:v8", "probe:v8", "wasm32-o2:llvm", "x86_64-o2:llvm"]`)
	eq(t, vm, `[fail(() => sum.ics()), fail(() => pt.remarks()), fail(() => probe.phases()),
		fail(() => q.run(pt.events("ic").join(mandel.function("(top)").events("ic"), { on: "map" })))]`,
		`["notInDomain", "notInDomain", "notInDomain", "runLocalKey"]`)
	eq(t, vm, `fail(() => sum.ics()) === "notInDomain" && (() => { try { sum.ics(); } catch (e) { return e.fix; } })()`,
		`"the grammar form is events(\"ic\"); here: a.variant(\"x86_64-o2\").function(\"sum_squares\").events(\"remark\")"`)
	eq(t, vm, `[q.run(a.events("remark").count()).value, q.run(a.events("deopt").count()).value, q.run(sum.stages("middle").count()).value]`, `[34, 4, 118]`)
	// a join on sites stays within one run's keys, and is allowed across variants
	eq(t, vm, `q.run(pt.sites().join(pt.events("ic"), { on: "site" }).select(s => ({ offset: s.offset, ics: s.matches.length }))).rows`,
		`[{"offset": 0, "ics": 1}, {"offset": 4, "ics": 0}, {"offset": 5, "ics": 1}, {"offset": 9, "ics": 0}, {"offset": 12, "ics": 0}]`)
}

// A variant captured without a flag answers its kind as unavailable, naming the flag, never as zero events.
func TestUnavailableKind(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "capture")
	if err := os.CopyFS(dir, os.DirFS(fixture)); err != nil {
		t.Fatal(err)
	}
	m, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	// What --no-log-ic would have given: a log without IC records, and the flag in the stream's command (the domain
	// reads the flags from there).
	var raw map[string]any
	if err := json.Unmarshal(m, &raw); err != nil {
		t.Fatal(err)
	}
	probeV := raw["variants"].(map[string]any)["probe"].(map[string]any)
	stream := probeV["streams"].(map[string]any)["stdout"].(map[string]any)
	stream["command"] = append(stream["command"].([]any), "--no-log-ic")
	a, err := tracearchive.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	logData, err := a.File("probe", "v8.log")
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, line := range strings.Split(string(logData), "\n") {
		if kind, _, _ := strings.Cut(line, ","); !strings.HasSuffix(kind, "IC") {
			kept = append(kept, line)
		}
	}
	spec, err := tracearchive.WriteFile(dir, "probe/v8.log.gz", []byte(strings.Join(kept, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	probeV["files"].(map[string]any)["v8.log"] = spec
	out, _ := json.Marshal(raw)
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), out, 0o644); err != nil {
		t.Fatal(err)
	}
	vm := v8Session(t, dir)
	eq(t, vm, `(r => [r.status, r.reason, r.count])(q.run(pt.events("ic")))`, `["unavailable", "missingLogIC", 0]`)
	eq(t, vm, `probe.doc().unavailable`, `[{"kind": "ic", "flag": "--log-ic"}]`)
	eq(t, vm, `q.run(pt.events("tier").count()).value > 0`, `true`)
}

// End to end with the real node 22.23.5 (skipped without it, as the LLVM capture test skips without LLVM 18).
func TestCaptureEndToEnd(t *testing.T) {
	ctx := context.Background()
	if _, _, err := v8.FindNode(ctx, ""); err != nil {
		t.Skip(err)
	}
	dir := filepath.Join(t.TempDir(), "capture")
	res, err := v8.Capture(ctx, v8.CaptureOptions{Program: "testdata/probe.js", Output: dir, Keep: v8.KeepProgram})
	if err != nil {
		t.Fatal(err)
	}
	if res.Variant != "probe" || res.Functions != 3 || res.Events["ic"] != 4 || res.Events["deopt"] != 4 {
		t.Errorf("capture result %+v", res)
	}
	// a variant's own flags come after the tracing flags, so they can turn one off
	into := filepath.Join(t.TempDir(), "nolog")
	if _, err := v8.Capture(ctx, v8.CaptureOptions{Program: "testdata/probe.js", Output: into, Variant: "nolog", Flags: []string{"--no-log-ic"}, Keep: v8.KeepProgram}); err != nil {
		t.Fatal(err)
	}
	if _, err := tracearchive.Merge(dir, into); err != nil {
		t.Fatal(err)
	}
	vm := session(t, dir)
	if _, err := vm.RunString(`var pt = a.variant("probe").function("pt");`); err != nil {
		t.Fatal(err)
	}
	eq(t, vm, `q.run(pt.events("ic").select("site.offset", "key")).rows`, `[{"site.offset": 0, "key": "x"}, {"site.offset": 5, "key": "y"}]`)
	eq(t, vm, `(r => [r.status, r.reason])(q.run(a.variant("nolog").function("pt").events("ic")))`, `["unavailable", "missingLogIC"]`)
	eq(t, vm, `a.variant("nolog").describe().flags`, `"--no-log-ic"`)
}

// Every script of examples/v8, run on the fixture, answers exactly the JSON the trace-repl-v8 help page shows after it.
func TestExamplesMatchHelpPage(t *testing.T) {
	page, err := os.ReadFile("../doc/06-trace-repl-v8.md")
	if err != nil {
		t.Fatal(err)
	}
	scripts, err := filepath.Glob("../../examples/v8/[0-9][0-9]-*.js")
	if err != nil || len(scripts) == 0 {
		t.Fatalf("no example scripts: %v", err)
	}
	vm := session(t, fixture)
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
