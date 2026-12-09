// What the capture holds: LLVM variants (target, level), streams, and the exact commands that made them.
// trace-repl eval --session "$sid" < 01-what-is-captured.js
(() => a.variants({ domain: "llvm" }).map(v => {
  const d = a.variant(v.variant).describe();
  return {variant: v.variant, target: d.capture.target, level: d.capture.level, functions: d.capture.functions,
    streams: v.phases.map(p => p.phase + ":" + p.events).join(" "), remarks: d.remarks,
    middle: d.capture.streams.middle.command.join(" ")};
}))()
