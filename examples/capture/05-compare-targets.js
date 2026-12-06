// Which passes changed the function on x86-64 and not on wasm32 (or the reverse)?
// trace-repl eval --session "$sid" --arg left='"x86_64-o2"' --arg right='"wasm32-o2"' < 05-compare-targets.js
(() => {
  const spec = {left: args.left ?? "x86_64-o2", right: args.right ?? "wasm32-o2", function: args.fn ?? "sum_squares"};
  return {
    oneSideOnly: a.comparePasses(spec).filter(c => c.only !== "both")
      .map(c => ({pass: c.pass, only: c.only, left: c.left?.delta.instructions ?? 0, right: c.right?.delta.instructions ?? 0})),
    remarks: a.compareRemarks(spec).filter(r => r.difference !== 0 && r.pass !== "asm-printer"),
  };
})()
