// The program's functions as apps/js compiled them: each one's key (the v8 domain's id of the same function), whether
// it compiled, and its ops after each stage of mid, the last IR before the backends.
// trace-repl eval --session "$sid" < 01-what-we-compiled.js
(() => {
  const ctk = a.variant(args.variant ?? "mandel.ctk");
  return ctk.functions().map(name => {
    const fn = ctk.function(name);
    return { name, id: fn.id, compiled: fn.describe().compiled,
      mid: q.run(fn.stages("mid").select("name", "measures.nodes", "measures.sited")).rows
        .map(s => s.name + " " + s["measures.nodes"] + " (" + s["measures.sited"] + " at an instruction)") };
  });
})()
