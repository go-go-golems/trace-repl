// Does mandel's hot loop allocate or call anything? run's compile (OSR, inlining point), Allocate nodes in every phase,
// and the calls left in the last graph phase, at their sites.
// trace-repl eval --session "$sid" < 06-hot-loop.js
(() => {
  const run = a.variant(args.variant ?? "mandel").function(args.fn ?? "run");
  return {
    compiles: run.compiles().map(c => ({ compile: c.compile, osr: c.osr, inlined: c.inlined, deopts: c.deopts })),
    allocatingPhases: q.run(run.stages("turbofan").measure(q.count(q.nodes({ op: "Allocate" }))).where(m => m.value > 0).count()).value,
    calls: q.run(run.stages("turbofan").last().nodes({ op: "Call" }).select("id", "label", "site.function", "site.offset")).rows,
  };
})()
