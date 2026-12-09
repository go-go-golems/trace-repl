// For each instruction of point with a feedback slot: what V8's feedback said, which float operations TurboFan made of
// it, and what apps/js calls there after lowering. One join per domain, on the site key both domains give it.
// trace-repl eval --session "$sid" < 02-worklist.js
(() => {
  const point = a.variant(args.v8 ?? "mandel").function("point");
  const ours = a.variant(args.variant ?? "mandel.ctk").function("point");
  return q.run(point.sites().where(s => s.slot >= 0 && !/^JumpLoop/.test(s.text))
    .join(point.stages("turbofan").last().nodes({ op: /^Float64/ }), { on: "site", as: "turbofan" })
    .join(ours.stages("mid").at("lower").nodes({ op: "call" }), { on: "site", as: "ours" })
    .select(s => ({ offset: s.offset, text: s.text, feedback: s.feedback.replace(/^\w+ /, ""),
      turbofan: s.turbofan.map(n => n.op + " #" + n.id), ours: s.ours.map(n => n.label.replace(/^%\d+ = call (\w+).*/, "$1")) }))).rows;
})()
