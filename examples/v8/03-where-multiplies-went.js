// Each multiply in point's bytecode, its feedback, and the nodes TurboFan had at that site after the graph builder,
// after load elimination, and at the end: a join of sites with nodes on the site key.
// trace-repl eval --session "$sid" < 03-where-multiplies-went.js
(() => {
  const point = a.variant(args.variant ?? "mandel").function(args.fn ?? "point");
  const at = name => point.stages("turbofan").at(name).nodes({ op: /Multiply|Mul$/ });
  return q.run(point.sites().where({ text: /^Mul / })
    .join(at("V8.TFBytecodeGraphBuilder"), { on: "site", as: "built" })
    .join(at("V8.TFLoadElimination"), { on: "site", as: "loadElim" })
    .join(point.stages("turbofan").last().nodes({ op: /Mul$/ }), { on: "site", as: "last" })
    .select(s => ({ offset: s.offset, text: s.text, line: s.line, feedback: s.feedback,
      built: s.built.map(n => n.op), loadElim: s.loadElim.map(n => n.op + " #" + n.id), last: s.last.map(n => n.op + " #" + n.id) }))).rows;
})()
