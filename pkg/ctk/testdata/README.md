# capture-ctk: the ctk domain's test capture

`capture-ctk` holds one variant, `mandel.ctk`: `pkg/v8/testdata/mandel-900.js` compiled whole by compiler-toolkit's
apps/js at 0223a36 (branch `ctk-js-trace-repl/stages`, ticket CTK-JS-TRACE-REPL), made from `pkg/v8/testdata`:

```
trace-repl capture mandel-900.js --domain ctk --ctk-js <compiler-toolkit>/apps/js --variant mandel.ctk \
    --name ctk-fixture -o ../../ctk/testdata/capture-ctk
```

It is the same program as `pkg/v8/testdata/capture-v8`'s variant `mandel`, so the two join: `pkg/ctk`'s tests merge
both into a temporary capture (`tracearchive.Merge`) and query them together.

The manifest named three local paths, which were then replaced: the program's directory (now `<testdata>/`), the node
that ran apps/js (now `node`) and the checkout's apps/js directory (now `<compiler-toolkit>/apps/js/`). The manifest is
not under a digest, so `Verify` still passes. `TestFixtureHasNoLocalPaths` fails if a local path comes back.
