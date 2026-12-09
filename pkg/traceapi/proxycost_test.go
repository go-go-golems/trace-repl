package traceapi_test

import (
	"os"
	"testing"
	"time"

	"github.com/dop251/goja"
)

// TRACE_PROXY_COST=1 go test -run TestProxyCost -v ./pkg/traceapi: what the diagnostics factory costs (design-doc 02
// §7.1). Rows reach run-time lambdas as views whether or not plans are proxied, so the factory's cost is per call
// while a plan is built; this measures both, on goja.
func TestProxyCost(t *testing.T) {
	if os.Getenv("TRACE_PROXY_COST") == "" {
		t.Skip("set TRACE_PROXY_COST=1")
	}
	vm, _ := grammarSession(t, sumGFixture)
	value(t, vm, `const site = x86.site("4fca0bba8166:6:10"); for (let i = 0; i < 10000; i++) q.session.note(site, "n" + i, { tag: i % 2 ? "odd" : "even" });
	const plainNotes = q.session.notes().list({ maxRows: 20000 });`)
	timeJS := func(name, expr string, n int) {
		start := time.Now()
		for i := 0; i < n; i++ {
			value(t, vm, expr)
		}
		t.Logf("%-58s %8.2f ms", name, float64(time.Since(start).Microseconds())/1000/float64(n))
	}
	timeJS("where(lambda) over 10,000 rows (a view per row)", `q.run(q.session.notes().where(n => n.tag === "odd").count()).value`, 5)
	timeJS("where(spec) over 10,000 rows", `q.run(q.session.notes().where({ tag: "odd" }).count()).value`, 5)
	timeJS("Array.filter over the same 10,000 plain records", `plainNotes.filter(n => n.tag === "odd").length`, 5)
	timeJS("10,000 calls through the factory (x86.tracks())", `for (let i = 0; i < 10000; i++) x86.tracks()`, 1)
	timeJS("10,000 plans built through the factory (stages().where())", `for (let i = 0; i < 10000; i++) x86.stages("middle").where({ changed: true })`, 1)

	// The same shapes without the library: one method call, plain and through a trap like the factory's.
	bare := goja.New()
	if _, err := bare.RunString(`
	class C { m(x) { return x + 1; } }
	const raw = new C();
	const wrapped = new Proxy(raw, { get(t, k) { const v = t[k]; return typeof v === 'function' ? function () { return v.apply(t, arguments); } : v; } });`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, expr string }{{"100,000 plain method calls", "raw"}, {"100,000 calls through a factory-like trap", "wrapped"}} {
		start := time.Now()
		if _, err := bare.RunString(`{ let s = 0; for (let i = 0; i < 100000; i++) s = ` + c.expr + `.m(s); }`); err != nil {
			t.Fatal(err)
		}
		t.Logf("%-58s %8.2f ms", c.name, float64(time.Since(start).Microseconds())/1000)
	}
}
