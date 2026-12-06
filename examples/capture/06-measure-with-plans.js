// The plan API on a capture: count loads after every print and keep the passes that changed the count.
// trace-repl eval --session "$sid" < 06-measure-with-plans.js
(() => {
  const fn = a.variant(args.variant ?? "x86_64-o2").function(args.fn ?? "sum_squares");
  const loads = q.ir.instructions().opcode("load").count();
  return q.run(fn.timeline("middle").measure(loads).changes()
    .where(c => c.status === "known" && c.delta !== 0).table("ordinal", "pass", "before", "after", "delta"));
})()
