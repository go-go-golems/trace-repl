# capture-v8: the v8 domain's test capture

`capture-v8` holds two variants, made with node v22.23.5 (V8 12.4.254.21-node.57) as `examples/v8/run-all.sh` makes
them, from this directory:

```
trace-repl capture mandel-900.js --variant mandel --keep program --name v8-fixture -o capture-v8
trace-repl capture probe.js --variant probe --keep program --turbo-filter=- --into capture-v8
```

- `--keep program` drops node's own records from v8.log and stdout (18 MB and 550 KB raw per run otherwise).
- `--turbo-filter=-` keeps the probe's top-level compiles (optimization ids 2 and 4, about 230 KB gzipped) out of
  the capture; their deopts are still there, without graphs.

The manifest named two local paths, which were then replaced: the node binary (Command[0] of the step and of the
stdout stream, now `node`) and the inputs' directory (now `<testdata>/`). The manifest is not under a digest, so
`Verify` still passes; the domain reads the flags from the stream's command after its first word.
`TestFixtureHasNoLocalPaths` fails if a local path comes back.

`pkg/v8`'s tests check the facts of TRACE-002 design-doc 01 §2 on this capture, run design-doc 02 §3's examples on
it, and check that every script of `examples/v8` answers on it what `trace-repl help trace-repl-v8` shows.
