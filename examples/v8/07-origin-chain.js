// From one machine multiply back to the bytecode it came from: the node's origin chain, and that instruction's feedback.
// trace-repl eval --session "$sid" < 07-origin-chain.js
(() => {
  const point = a.variant(args.variant ?? "mandel").function(args.fn ?? "point");
  const node = q.run(point.stages("turbofan").last().node(args.node ?? 77));
  return { node: node.op + " #" + node.id, chain: node.attrs.chain, site: node.site && point.site(node.site.offset).value() };
})()
