// What did each pass change in one function? One row per middle-end pass that changed it.
// trace-repl eval --session "$sid" --arg variant='"x86_64-o2"' --arg fn='"sum_squares"' < 02-what-each-pass-did.js
(() => {
  const fn = a.variant(args.variant ?? "x86_64-o2").function(args.fn ?? "sum_squares");
  return fn.passes("middle").map(r => ({ordinal: r.ordinal, pass: r.pass, instructions: r.instructions,
    blocks: r.blocks, delta: Object.entries(r.delta).filter(([k]) => k !== "lines").map(([k, v]) => k + (v > 0 ? " +" : " ") + v).join(", "),
    alsoLoopPasses: r.loopPasses.join(",")}));
})()
