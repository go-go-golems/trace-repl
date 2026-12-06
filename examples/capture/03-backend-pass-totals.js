// The backend, summed per pass: which machine passes changed the function, how often, and by how much.
// trace-repl eval --session "$sid" --arg variant='"wasm32-o2"' < 03-backend-pass-totals.js
(() => {
  const fn = a.variant(args.variant ?? "wasm32-o2").function(args.fn ?? "sum_squares");
  return fn.passTotals("backend").filter(t => t.changed > 0)
    .map(t => ({pass: t.pass, runs: t.runs, changed: t.changed, instructions: t.delta.instructions ?? 0}));
})()
