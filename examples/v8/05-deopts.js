// Every deoptimization: the instruction it resumed at, the reason, and the feedback the compile had read there.
// trace-repl eval --session "$sid" < 05-deopts.js
(() => q.run(a.events("deopt").select("variant", "function", "compile", "site.offset", "site.text", "reason", "feedbackAtCompile")).rows)()
