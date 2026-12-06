// Read the function as LoopVectorizePass left it: the vector loop's lines.
// trace-repl eval --session "$sid" < 07-read-a-print.js
(() => {
  const fn = a.variant(args.variant ?? "x86_64-o2").function(args.fn ?? "sum_squares");
  const after = fn.timeline("middle").where(e => e.pass === "LoopVectorizePass").first().after;
  return q.run(after.excerpt({contains: "<4 x i32>"})).hits.slice(0, 4).map(h => h.text.trim());
})()
