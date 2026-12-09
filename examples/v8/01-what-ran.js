// What the capture holds: each V8 run, its functions, and how far each got (interpreted, baseline, TurboFan).
// trace-repl eval --session "$sid" < 01-what-ran.js
(() => a.variants({ domain: "v8" }).map(d => {
  const v = a.variant(d.variant);
  return { variant: d.variant, program: d.program, functions: v.functions().map(name => {
    const fn = v.function(name), info = fn.describe();
    return { name, tiers: info.codes.map(c => c.kind).join(" → "), compiles: info.compiles };
  }) };
}))()
