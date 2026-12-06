// Optimization remarks: what was inlined, vectorized or unrolled, and what was missed and why.
// trace-repl eval --session "$sid" < 04-remarks.js
(() => ["x86_64-o2", "wasm32-o2"].map(v => ({
  variant: v,
  middle: a.variant(v).remarks().list({phase: "middle"}).map(r => r.kind + " " + r.pass + "/" + r.name + ": " + r.message),
})))()
