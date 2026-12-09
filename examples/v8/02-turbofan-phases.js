// What TurboFan did to point, phase by phase: the graph's size, and where the machine multiplies appear.
// trace-repl eval --session "$sid" < 02-turbofan-phases.js
(() => {
  const point = a.variant(args.variant ?? "mandel").function(args.fn ?? "point");
  const fmul = q.count(q.nodes({ op: "Float64Mul" }));
  return {
    phases: q.run(point.stages("turbofan").select("ordinal", "name", "measures.nodes", "changed")).rows,
    float64Mul: q.run(point.stages("turbofan").measure(fmul).changes().where({ status: "known" }).where(c => c.delta !== 0)
      .select("stage", "before", "after", "delta")).rows,
  };
})()
