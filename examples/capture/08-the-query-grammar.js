// The query grammar (stages, nodes, events): what removed the allocas, which passes changed the
// function on one target only, and the missed optimizations, as one bundle.
// trace-repl eval --session "$sid" < 08-the-query-grammar.js
(() => {
  const fn = a.variant(args.variant ?? "x86_64-o2").function(args.fn ?? "sum_squares");
  const other = a.variant(args.other ?? "wasm32-o2").function(args.fn ?? "sum_squares");
  const allocas = q.count(q.nodes({ op: "alloca" }));
  const changed = f => f.stages("middle").where({ changed: true });
  return q.run({
    allocas: fn.stages("middle").measure(allocas).changes().where({ status: "known" }).where(c => c.delta !== 0)
      .select("stage", "ordinal", "before", "after", "delta"),
    oneSideOnly: q.compare(changed(fn), changed(other)).matchOn("name").where(r => r.only !== "both").select("name", "only"),
    missed: fn.events("remark").where({ type: "missed" }).select("pass", "name", "message"),
  });
})()
