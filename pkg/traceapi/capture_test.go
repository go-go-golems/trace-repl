package traceapi_test

import (
	"encoding/json"
	"testing"

	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
)

// The query language over a capture written by `trace-repl capture` (the
// fixture of pkg/tracearchive): the old plan API and the host-computed pass
// summaries, remarks and comparisons.
func TestQueriesOverACapture(t *testing.T) {
	archive, err := tracearchive.Open("../tracearchive/testdata/capture-sum")
	if err != nil {
		t.Fatal(err)
	}
	vm := session(t, archive)
	value(t, vm, `
	const fn = a.variant("x86_64-o2").function("sum_squares");
	const loads = q.ir.instructions().opcode("load").count();
	`)
	for _, c := range []struct{ expr, want string }{
		{`a.variants().map(v => v.variant)`, `["wasm32-o2","x86_64-o2"]`},
		{`q.run(fn.timeline("middle").measure(loads).changes().where(c => c.status === "known" && c.delta !== 0).table("ordinal", "pass", "delta")).rows`,
			`[{"delta":-7,"ordinal":6,"pass":"SROAPass"},{"delta":2,"ordinal":89,"pass":"LoopVectorizePass"}]`},
		{`fn.passes("middle").filter(r => r.pass === "LoopVectorizePass").map(r => [r.ordinal, r.instructions, r.delta.vector])`, `[[89,46,10]]`},
		{`fn.passTotals("middle").filter(r => r.pass === "SROAPass").map(r => [r.runs, r.changed, r.delta.instructions])`, `[[4,2,-19]]`},
		{`fn.stats("middle", 10).instructions`, `13`},
		{`a.comparePasses({ left: "x86_64-o2", right: "wasm32-o2", function: "sum_squares" }).filter(r => r.only === "left").map(r => r.pass)`,
			`["TailCallElimPass","LoopVectorizePass","LoopLoadEliminationPass"]`},
		{`fn.remarks({ pass: "loop-vectorize" }).map(r => r.name)`, `["Vectorized"]`},
		{`a.variant("wasm32-o2").remarks().summary({ kind: "missed", pass: "loop-vectorize" }).map(r => r.name + ":" + r.count).sort()`,
			`["InterleavingNotBeneficial:1","VectorizationNotBeneficial:1"]`},
		{`q.run(a.variant("x86_64-o2").remarks().forEvent(fn.timeline("middle").where(e => e.pass === "LoopVectorizePass").first())).rows.map(r => r.name)`,
			`["Vectorized"]`},
		{`a.compareRemarks({ left: "x86_64-o2", right: "wasm32-o2", function: "sum_squares" }).filter(r => r.pass === "loop-vectorize").map(r => r.name + ":" + r.difference).sort()`,
			`["InterleavingNotBeneficial:1","VectorizationNotBeneficial:1","Vectorized:-1"]`},
		{`a.variant("wasm32-o2").describe().capture.target`, `"wasm32-unknown-unknown"`},
		{`a.variant("x86_64-o2").module("assembly").includes("sum_squares:")`, `true`},
		{`q.capabilities().filter(c => c.capability === "optimization remarks")[0].status`, `"available"`},
		{`typeof hardware + typeof compiler + typeof rv32`, `"undefinedundefinedundefined"`},
	} {
		got, err := json.Marshal(value(t, vm, c.expr).Export())
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.expr, got, c.want)
		}
	}
}
