// One instruction through apps/js's pipeline: the ops at point's offset 24 (`zr * zr + zi * zi`) in each stage.
// After inlining, GenericAdd's body is in point, and every op of it is charged to the instruction that called it.
// trace-repl eval --session "$sid" < 03-one-instruction.js
(() => {
  const fn = a.variant(args.variant ?? "mandel.ctk").function("point"), at = args.offset ?? 24;
  return ["ign", "tjs", "mid"].flatMap(track => q.run(fn.stages(track).select("name", "ordinal")).rows.map(st => {
    const ops = q.run(fn.stages(track).at(st.ordinal).nodes({ site: at }).select("op")).rows.map(n => n.op);
    const kinds = {};
    ops.forEach(op => { kinds[op] = (kinds[op] || 0) + 1; });
    return { track, stage: st.name, ops: ops.length, calls: kinds.call || 0,
      most: Object.keys(kinds).sort((x, y) => kinds[y] - kinds[x] || (x < y ? -1 : 1)).slice(0, 4).map(k => k + " " + kinds[k]) };
  }));
})()
