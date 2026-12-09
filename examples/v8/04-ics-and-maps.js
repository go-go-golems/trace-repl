// pt's inline caches at their bytecode sites, and the map transition that made the map each one saw.
// trace-repl eval --session "$sid" < 04-ics-and-maps.js
(() => {
  const probe = a.variant(args.variant ?? "probe");
  return q.run(probe.function("pt").events("ic")
    .join(probe.function("(top)").events("map").where({ type: "Transition" }), { on: { left: "map", right: "to" }, as: "madeBy" })
    .select(e => ({ type: e.type, offset: e.site.offset, text: e.site.text, slot: e.slot, change: e.fromState + " → " + e.toState, key: e.key,
      madeBy: e.madeBy.map(m => "added " + m.name + " at " + m.site.function + "@" + m.site.offset) }))).rows;
})()
