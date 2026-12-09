---
Title: "Capturing and Querying Any LLVM Run"
Slug: "trace-repl-capture"
Short: "Capture clang, opt and llc pass dumps of any C file or LLVM module, then ask what each pass did to a function, which remarks it left, and how two targets or levels differ."
Topics:
- trace-repl
- llvm
- compiler-evidence
- capture
Commands:
- capture
- functions
- passes
- remarks
- compare
- serve
Flags:
- function
- target
- level
- cflags
- target-cflags
- print
- module-scope
- remarks
- archive
IsTopLevel: true
IsTemplate: false
ShowPerDefault: true
SectionType: Tutorial
---

`trace-repl capture` compiles a C file (or takes an LLVM module) for each target and optimization level you name. It runs LLVM's middle end and backend with every pass printing its result, records the optimization remarks of both, and writes a *capture*: a directory of verified, indexed pass dumps. Every other command reads a capture. `passes`, `remarks`, `compare` and `functions` answer from the shell. `serve` opens it for persistent JavaScript sessions. This page shows the whole loop on a 17-line file, then explains the options, the format and what huge functions cost.

## Quick start

The example is `examples/capture/sum.c`. `sum_squares` calls a static helper in a loop; `count_matches` is a second function that we do not print.

```c
static int square(int x) { return x * x; }

int sum_squares(const int *a, int n) {
  int s = 0;
  for (int i = 0; i < n; i++)
    s += square(a[i]);
  return s;
}
```

Capture it for x86-64 and wasm32 at `-O2`, printing only `sum_squares`:

```sh
cd examples/capture
trace-repl capture sum.c -f sum_squares -t x86_64 -t wasm32 -o /tmp/sum
```

```text
| variant   | target                   | level | middleDumps | backendDumps | remarks | storedBytes |
| wasm32-o2 | wasm32-unknown-unknown   | O2    | 118         | 92           | 19      | 28255       |
| x86_64-o2 | x86_64-unknown-linux-gnu | O2    | 118         | 119          | 15      | 28239       |
```

(The table is abridged: it also has `capture`, `middleBytes`, `backendBytes` and `seconds`. `--format json` gives every field.)

**What did each pass change in `sum_squares`?** `passes` prints one row per pass that changed the function, with its size after the pass and the difference from the previous print:

```sh
trace-repl passes -a /tmp/sum --variant x86_64-o2 -f sum_squares \
  --output-fields ordinal,pass,instructions,dInstructions,delta
```

```text
| ordinal | pass              | instructions | dInstructions | delta                                                                |
| 0       | Annotation2Metad… | 34           | 0             |                                                                      |
| 6       | SROAPass          | 13           | -19           | op:load -7, op:store -6, intrinsics -4, op:alloca -4, op:call -4, …  |
| 19      | InlinerPass       | 13           | 0             | op:call -1, op:mul +1                                                |
| 89      | LoopVectorizePass | 46           | 29            | vector +10, op:add +6, op:phi +5, op:br +4, op:getelementptr +4, …   |
| 97      | LoopUnrollPass    | 43           | 7             | op:phi +5, op:br +2, vector +2                                       |
```

(abridged: 33 rows). SROA turned the four stack slots into SSA values, the inliner replaced the call of `square` by a multiply, and the loop vectorizer added a 4-wide loop with 10 vector instructions. `--by-pass` sums the runs of each pass instead; `--phase backend` does the same for llc's machine passes (MIR opcodes such as `op:COPY` or `op:LOCAL_GET_I32`).

**Which passes did something on x86-64 and not on wasm32?**

```sh
trace-repl compare -a /tmp/sum --left x86_64-o2 --right wasm32-o2 -f sum_squares \
  --output-fields pass,changedOn,leftDInstructions,rightDInstructions
```

```text
| pass                    | changedOn | leftDInstructions | rightDInstructions |
| TailCallElimPass        | left      | 0                 | 0                  |
| LoopVectorizePass       | left      | 29                | 0                  |
| LoopLoadEliminationPass | left      | 1                 | 0                  |
```

(abridged: the 13 rows with `changedOn: both` are left out; `--all` adds passes that changed the function on neither side.) **Why?** The remarks say so:

```sh
trace-repl remarks -a /tmp/sum --variant wasm32-o2 --pass loop-vectorize --output-fields kind,name,message
```

```text
| kind   | name                       | message                                                       |
| missed | VectorizationNotBeneficial | the cost-model indicates that vectorization is not beneficial |
| missed | InterleavingNotBeneficial  | the cost-model indicates that interleaving is not beneficial  |
```

Without `-msimd128`, wasm32 has no vector registers, so the cost model declines; x86-64 reports `Vectorized: vectorized loop (vectorization width: 4, interleaved count: 2)`. `compare --remarks` lines up remark counts the same way.

**The same questions from JavaScript**, in a session that keeps its bindings:

```sh
trace-repl serve --archive /tmp/sum &
sid=$(trace-repl open)
trace-repl eval --session "$sid" --code 'f = a.variant("x86_64-o2").function("sum_squares")'
trace-repl eval --session "$sid" --code 'f.passes("middle").filter(r => r.pass === "LoopVectorizePass")'
trace-repl eval --session "$sid" --code 'a.comparePasses({left: "x86_64-o2", right: "wasm32-o2", function: "sum_squares"})'
trace-repl eval --session "$sid" --code 'f.remarks({kind: "passed"}).map(r => r.message)'
```

The eight scripts in `examples/capture/` go further; their outputs are at the end of this page. `examples/capture/run-all.sh` captures `sum.c`, serves it and runs them all.

## The capture command

```text
trace-repl capture INPUT... -o DIR [-f FUNCTION]... [-t TARGET]... [-O LEVEL]... [options]
trace-repl capture INPUT... --into DIR [options]
```

The inputs' extensions choose the compiler domain (`.c`, `.cc`, `.cpp`, `.cxx`, `.i`, `.ll`, `.bc`: LLVM; `.js`, `.cjs`, `.mjs`: V8, described in `trace-repl help trace-repl-v8`); `--domain` names it instead. `--into DIR` adds the new variants to an existing capture rather than writing a new one, so one capture can hold several programs, targets or compilers side by side.

For every (target, level) pair, capture runs:

1. **The front end.** `clang --target=T -O<level> -Xclang -disable-llvm-passes -fno-discard-value-names CFLAGS -S -emit-llvm INPUT`. Clang applies the attributes and metadata that `clang -O<level>` would give its pipeline (TBAA, lifetime markers, no `optnone`) and runs no pass. `-O0 -Xclang -disable-O0-optnone` would drop TBAA and lifetime markers, so capture does not use it. A `.ll` or `.bc` input skips this step and keeps its own target triple. A module with `optnone` functions draws a warning, because passes skip them. Several inputs are linked with `llvm-link` into one module, so the middle end can inline across them. The front end runs in your current directory, so relative `-I` paths in `--cflags` work.
2. **The middle end.** `opt -passes=default<On> -debug-pass-manager -print-after-all -filter-print-funcs=F -pass-remarks-output=... raw.ll -o final.bc`. opt writes bitcode, because its textual `-S` output obeys `-filter-print-funcs` and would drop every other function.
3. **The backend.** `llc -On -print-after-all -filter-print-funcs=F -pass-remarks-output=... final.bc -o final.s`. `-Os` and `-Oz` use `llc -O2`; the function attributes carry the size preference.
4. **Storing and verifying.** Every log is gzipped with its SHA-256 and an index of its `IR Dump After` headers. The capture is then reopened and verified as `serve` would.

| Option | Meaning |
| --- | --- |
| `-f, --function NAME` | Print only this function (repeat, or separate with commas). Without it every function is printed, which is fine for a small file and enormous for a large one. |
| `-t, --target T` | `x86_64`, `wasm32`, `riscv32` (`-march=rv32imafc -mabi=ilp32f`, as the PicoCalc's ESP32-P4), or any target triple. Default `x86_64`. One variant per target and level. |
| `-O, --level L` | `O1`, `O2`, `O3`, `Os`, `Oz` (also `2`, `-O2`). Default `O2`. |
| `--cflags "..."` | Extra front-end flags, split like a shell: includes, defines, `-nostdinc`, `-std=`, warnings. |
| `--target-cflags 'T=...'` | Front-end flags for one target only, e.g. `'wasm32=-mbulk-memory -msimd128'`. |
| `--print after-all` | The default: a print after every pass that ran on the function. |
| `--print changed` | opt runs with `-print-changed=quiet`: only passes that changed the function print. The middle stream shrinks (1.8 times on `sqlite3VdbeExec`), but passes that did nothing leave no trace and opt is not faster. llc always prints after every pass. |
| `--module-scope` | `-print-module-scope`: loop passes print the whole function instead of a loop fragment, so their changes are attributed exactly. opt 18 then prints the whole module every time and ignores `-filter-print-funcs`; use it for small inputs only. |
| `--debug-pass-manager` | Record which passes and analyses ran (default on). It adds one line per pass per function of the module: 16 % of SQLite's log. |
| `--backend` | Run llc (default on). |
| `--remarks` | Record remarks of opt and llc (default on). Only the remarks of the `--function` functions are kept; `--all-remarks` keeps all. |
| `--debug-lines` | `-gline-tables-only`, so remarks and IR carry source lines. |
| `--variant NAME` | Name the variant when there is one target and level (default `<target>-<level>`, lowercase). |
| `-j, --jobs N` | Variants captured at once (default 1). |
| `--clang`, `--opt`, `--llc`, `--llvm-link`, `--llvm-dis` | Tool binaries (default the `-18` names). |
| `--force` | Replace an existing capture. |
| `--into DIR` | Add the variants to the capture DIR instead of writing a new one (instead of `-o`). They are captured into a staging directory beside DIR, then moved in; a variant name DIR already has is refused, and DIR is verified again afterwards. |
| `--domain D` | The compiler domain: `auto` (default: by the inputs' extensions), `llvm` or `v8`. |
| `--keep-work` | Keep the uncompressed tool outputs in `DIR/work`. |

### Huge functions

SQLite 3.54.1's `sqlite3VdbeExec`, the bytecode interpreter loop (about 10,000 lines of C), captured for x86-64 and wasm32 at `-O2` on a 32-core machine that other jobs were also using:

| | x86_64-o2 | wasm32-o2 |
| --- | --- | --- |
| clang front end | 2.5 s | 2.5 s |
| opt, every pass printing | 233.9 s | 221.8 s |
| llc, every pass printing | 214.2 s | 178.7 s |
| middle stream (dumps, bytes) | 1,880 dumps, 208.8 MB | 1,830 dumps, 205.0 MB |
| backend stream | 269 dumps, 157.9 MB | 238 dumps, 124.8 MB |
| remarks kept / written by opt | 18,446 / 298,318 | 18,645 / 296,956 |
| stored (gzip) | 56.5 MB | 51.7 MB |

The whole capture took 8 minutes (both variants in parallel, `-j 2`). The largest process, at 1.6 GB, was trace-repl itself, whose final verification inflates every stream; opt peaked at 196 MB and llc at 372 MB. Without printing, opt takes 27 s and llc 21 s on the x86-64 variant: the cost is printing about 1.2 MB of IR at every print.

With `--print changed`, opt printed `sqlite3VdbeExec` 154 times on x86-64 instead of 1,880. Its stream was 113.4 MB instead of 208.8 MB, and the stored x86-64 variant was 42.6 MB instead of 56.5 MB. opt took 284 s, not less, because it still prints the function after every pass in order to compare. Both captures end at the same final function: 12,210 instructions on x86-64 and 11,825 on wasm32. `passes -a ... --by-pass` on that capture answers in about 6 s, nearly all of it inflating and verifying the 209 MB stream. The JavaScript `fn.passes()` uses the same host code, so it fits within a cell's 15 s deadline. Plans that parse every print in JavaScript, such as `timeline().measure()`, are slow on a print this large; run them as a job (`eval --job`).

A function that large prints 113 times as itself, 22 times inside module prints, 10 times in call-graph SCC prints and 1,734 times as loop fragments. Loop passes print only the loop they ran on, so their changes appear in the next whole-function print. That row's `alsoLoopPasses` (CLI) or `loopPasses` (JavaScript) lists them, and `--by-pass` counts such runs as `mixed`.

## Reading a capture from the shell

| Command | Answers |
| --- | --- |
| `functions -a DIR` | Each variant's printed functions, how many prints show them, how many passes changed them, their final size. |
| `passes -a DIR [--variant V] [--phase middle\|backend] [-f F] [--all] [--by-pass]` | What each pass did to `F`: instructions, blocks, calls and per-opcode deltas. |
| `remarks -a DIR [--variant V] [--phase P] [-f F] [--kind K] [--pass P] [--name N] [--summary]` | Optimization remarks, or their counts by kind, pass and name. |
| `compare -a DIR --left V1 --right V2 [-f F] [--right-archive DIR2] [--right-function F2] [--remarks]` | One function in two variants (two targets, two levels) or two captures (before and after a source change), pass by pass or remark by remark. |

All four are Glazed commands: `--format json|csv|yaml|tsv` and `--output-fields a,b,c` shape their output. `-f` defaults to the capture's only printed function when it has exactly one.

A pass "changed" the function when its text differs from the previous print of the function in the same stream. The printer's numbering of metadata (`!12`) and attribute groups (`#3`) is ignored, because it differs between module and function prints. Slot indexes of machine code (`16B`) are ignored too. A change in the function's attributes counts: it shows only in the `; Function Attrs:` line.

## Querying a capture from JavaScript

`trace-repl serve --archive DIR` verifies the capture and serves sessions (see `trace-repl help trace-repl-user-guide`). Besides the plan API (`q`, `a`, timelines, metrics, states), a session has:

| Call | Returns |
| --- | --- |
| `fn.passes(phase?, {all?, pass?})` | Rows `{ordinal, pass, changed, first, printed, instructions, blocks, calls, delta, loopPasses, ref}`. |
| `fn.passTotals(phase?)` | Per pass `{pass, runs, changed, mixed, delta, ordinals}`. |
| `fn.stats(phase, ordinal?)` | The function's size at its last print (or at or before `ordinal`): instructions, blocks, calls, intrinsics, vector, opcodes. |
| `fn.remarks(filter?)`, `run.remarks().list(filter?)`, `.summary(filter?)` | Remark rows `{kind, pass, name, function, file, line, column, message, args}`, or counts. |
| `q.run(run.remarks().forEvent(event))` | The remarks of the pass of that event on its function (remarks carry no ordinal). |
| `a.comparePasses({left, right, function, phase?, rightFunction?, all?})` | Per pass, both sides' totals and `only: "left" \| "right" \| "both"`. |
| `a.compareRemarks({left, right, function?})` | Remark counts by kind, pass and name, with the difference. |
| `run.describe()` | Target, level, the printed functions, tool versions, each command with its time and peak memory. |
| `run.module("initial" \| "final" \| "assembly")` | The module given to opt, opt's output, llc's assembly. |
| `a.manifest()` | The capture manifest. |

`q.help("passes")` and `q.help("remarks")` summarize them in a session.

## The capture format

A capture is a directory:

```text
DIR/manifest.json              format "trace-repl-capture/v1", name, title, variants
DIR/<variant>/initial.ll.gz    the module given to opt
DIR/<variant>/final.ll.gz      opt's output (what llc compiled)
DIR/<variant>/final.s.gz       llc's assembly
DIR/<variant>/middle.log.gz    opt's stderr: every print, -debug-pass-manager lines
DIR/<variant>/middle.index.json.gz   [{offset, header}] for every "IR Dump After" line
DIR/<variant>/backend.log.gz, backend.index.json.gz
DIR/<variant>/middle-remarks.yaml.gz, backend-remarks.yaml.gz
```

`manifest.json` records, per variant, the compiler (the domain that reads the variant; `llvm` here), target triple, level, printed functions and print mode, the inputs with their SHA-256, the tool versions, every command with its wall time and peak RSS, and for every file its path, SHA-256 and uncompressed length. Paths are relative to the capture and may not leave it. `serve` inflates every stream before it listens and checks it against the manifest and the index, so a damaged capture fails at startup.

The format is open to other compilers. A stream declares its `dialect`: `llvm-new-pm` (opt), `llvm-legacy-pm` (llc), or `generic`. In a generic stream, every index entry names its own `pass` and, optionally, `function`, and its `header` is the dump's first line verbatim. Another compiler's archiver writes such a variant next to LLVM's, and `passes` and `compare` line the two up by pass name. Phases are named freely; `middle` and `backend` sort first.

A variant may also list plain `files`: gzip files that are not dump streams (another compiler's JSON or logs), each with its path, SHA-256 and uncompressed length. `serve` checks them before it listens too, and a citation into one names the file's key, its digest and an entry the domain defines.

The original PicoCalc capture layout (a docmgr ticket with `various/llvm-pipeline/manifest.json`) still opens unchanged.

## Example scripts

Each script in `examples/capture/` is one expression that reads its parameters from `args`. The outputs below come from the capture of `sum.c` in `pkg/tracearchive/testdata/capture-sum`, abridged where marked.

### 01. What the capture holds

```js
// What the capture holds: LLVM variants (target, level), streams, and the exact commands that made them.
// trace-repl eval --session "$sid" < 01-what-is-captured.js
(() => a.variants({ domain: "llvm" }).map(v => {
  const d = a.variant(v.variant).describe();
  return {variant: v.variant, target: d.capture.target, level: d.capture.level, functions: d.capture.functions,
    streams: v.phases.map(p => p.phase + ":" + p.events).join(" "), remarks: d.remarks,
    middle: d.capture.streams.middle.command.join(" ")};
}))()
```

```json
[{"variant": "wasm32-o2", "target": "wasm32-unknown-unknown", "level": "O2", "functions": ["sum_squares"],
  "streams": "backend:92 middle:118", "remarks": ["middle", "backend"],
  "middle": "opt-18 -passes=default<O2> -print-after-all -filter-print-funcs=sum_squares -pass-remarks-output=middle-remarks.yaml raw.ll -o final.bc"},
 {"variant": "x86_64-o2", "target": "x86_64-unknown-linux-gnu", ... "streams": "backend:119 middle:118", ...}]
```

The fixture was captured with `--debug-pass-manager=false`, so the command has no `-debug-pass-manager`.

### 02. What each pass did

```js
// What did each pass change in one function? One row per middle-end pass that changed it.
// trace-repl eval --session "$sid" --arg variant='"x86_64-o2"' --arg fn='"sum_squares"' < 02-what-each-pass-did.js
(() => {
  const fn = a.variant(args.variant ?? "x86_64-o2").function(args.fn ?? "sum_squares");
  return fn.passes("middle").map(r => ({ordinal: r.ordinal, pass: r.pass, instructions: r.instructions,
    blocks: r.blocks, delta: Object.entries(r.delta).filter(([k]) => k !== "lines").map(([k, v]) => k + (v > 0 ? " +" : " ") + v).join(", "),
    alsoLoopPasses: r.loopPasses.join(",")}));
})()
```

```json
[{"ordinal": 0, "pass": "Annotation2MetadataPass", "instructions": 34, "blocks": 6, "delta": "", "alsoLoopPasses": ""},
 {"ordinal": 6, "pass": "SROAPass", "instructions": 13, "blocks": 4, "delta": "instructions -19, intrinsics -4, op:alloca -4, op:call -4, op:load -7, op:phi +2, op:store -6", "alsoLoopPasses": ""},
 {"ordinal": 43, "pass": "SimplifyCFGPass", "instructions": 14, "blocks": 3, "delta": "blocks -1, op:br -1, op:icmp +1",
  "alsoLoopPasses": "LoopInstSimplifyPass,LoopSimplifyCFGPass,LICMPass,LoopRotatePass,SimpleLoopUnswitchPass"},
 {"ordinal": 89, "pass": "LoopVectorizePass", "instructions": 46, "blocks": 9, "delta": "blocks +4, instructions +29, ... vector +10", "alsoLoopPasses": ""},
 "... 29 more"]
```

Row 43 is the first whole-function print after the loop pipeline. Its change includes what `LoopRotatePass` and the other loop passes did, which they printed only as loop fragments. A capture with `--module-scope` attributes it exactly: `LoopRotatePass +3` at ordinal 40, then `SimplifyCFGPass -3`.

### 03. The backend per pass

```js
// The backend, summed per pass: which machine passes changed the function, how often, and by how much.
// trace-repl eval --session "$sid" --arg variant='"wasm32-o2"' < 03-backend-pass-totals.js
(() => {
  const fn = a.variant(args.variant ?? "wasm32-o2").function(args.fn ?? "sum_squares");
  return fn.passTotals("backend").filter(t => t.changed > 0)
    .map(t => ({pass: t.pass, runs: t.runs, changed: t.changed, instructions: t.delta.instructions ?? 0}));
})()
```

```json
[{"pass": "loop-simplify", "runs": 1, "changed": 1, "instructions": 3},
 {"pass": "phi-node-elimination", "runs": 1, "changed": 1, "instructions": 21},
 {"pass": "register-coalescer", "runs": 1, "changed": 1, "instructions": -27},
 {"pass": "wasm-explicit-locals", "runs": 1, "changed": 1, "instructions": 34},
 "... 22 more"]
```

The first rows are llc's IR passes (CodeGenPrepare and friends); machine passes follow from instruction selection on. Their opcodes are MIR opcodes (`op:LOCAL_GET_I32` on wasm32).

### 04. Remarks

```js
// Optimization remarks: what was inlined, vectorized or unrolled, and what was missed and why.
// trace-repl eval --session "$sid" < 04-remarks.js
(() => ["x86_64-o2", "wasm32-o2"].map(v => ({
  variant: v,
  middle: a.variant(v).remarks().list({phase: "middle"}).map(r => r.kind + " " + r.pass + "/" + r.name + ": " + r.message),
})))()
```

```json
[{"variant": "x86_64-o2", "middle": [
   "passed inline/Inlined: 'square' inlined into 'sum_squares' with (cost=-15030, threshold=337)",
   "passed loop-vectorize/Vectorized: vectorized loop (vectorization width: 4, interleaved count: 2)",
   "missed slp-vectorizer/NotPossible: Cannot SLP vectorize list: vectorization was impossible with available vectorization factors"]},
 {"variant": "wasm32-o2", "middle": [
   "passed inline/Inlined: 'square' inlined into 'sum_squares' with (cost=-15030, threshold=337)",
   "missed loop-vectorize/VectorizationNotBeneficial: the cost-model indicates that vectorization is not beneficial",
   "missed loop-vectorize/InterleavingNotBeneficial: the cost-model indicates that interleaving is not beneficial",
   "... 3 more", "passed loop-unroll/PartialUnrolled: unrolled loop by a factor of 4 with run-time trip count"]}]
```

### 05. Two targets side by side

```js
// Which passes changed the function on x86-64 and not on wasm32 (or the reverse)?
// trace-repl eval --session "$sid" --arg left='"x86_64-o2"' --arg right='"wasm32-o2"' < 05-compare-targets.js
(() => {
  const spec = {left: args.left ?? "x86_64-o2", right: args.right ?? "wasm32-o2", function: args.fn ?? "sum_squares"};
  return {
    oneSideOnly: a.comparePasses(spec).filter(c => c.only !== "both")
      .map(c => ({pass: c.pass, only: c.only, left: c.left?.delta.instructions ?? 0, right: c.right?.delta.instructions ?? 0})),
    remarks: a.compareRemarks(spec).filter(r => r.difference !== 0 && r.pass !== "asm-printer"),
  };
})()
```

```json
{"oneSideOnly": [
   {"pass": "TailCallElimPass", "only": "left", "left": 0, "right": 0},
   {"pass": "LoopVectorizePass", "only": "left", "left": 29, "right": 0},
   {"pass": "LoopLoadEliminationPass", "only": "left", "left": 1, "right": 0}],
 "remarks": [
   {"kind": "missed", "pass": "slp-vectorizer", "name": "NotPossible", "left": 1, "right": 3, "difference": 2},
   {"kind": "passed", "pass": "loop-unroll", "name": "PartialUnrolled", "left": 0, "right": 1, "difference": 1},
   {"kind": "passed", "pass": "loop-vectorize", "name": "Vectorized", "left": 1, "right": 0, "difference": -1},
   "... 3 more"]}
```

wasm32 compensates for the missing vectorization with a partial unroll by 4.

### 06. The plan API on a capture

```js
// The plan API on a capture: count loads after every print and keep the passes that changed the count.
// trace-repl eval --session "$sid" < 06-measure-with-plans.js
(() => {
  const fn = a.variant(args.variant ?? "x86_64-o2").function(args.fn ?? "sum_squares");
  const loads = q.ir.instructions().opcode("load").count();
  return q.run(fn.timeline("middle").measure(loads).changes()
    .where(c => c.status === "known" && c.delta !== 0).table("ordinal", "pass", "before", "after", "delta"));
})()
```

```json
{"kind": "rows", "unit": "static instruction sites", "count": 2, "rows": [
  {"ordinal": 6, "pass": "SROAPass", "before": 8, "after": 1, "delta": -7},
  {"ordinal": 89, "pass": "LoopVectorizePass", "before": 1, "after": 3, "delta": 2}]}
```

The JavaScript metric parses each print in the session and agrees with `passes` (SROA -7 loads, LoopVectorize +2). `trace-repl help trace-repl-llvm-guide` explains stages, states and loop fragments, and `trace-repl help trace-repl-user-guide` plans and statuses.

### 07. Reading a print

```js
// Read the function as LoopVectorizePass left it: the vector loop's lines.
// trace-repl eval --session "$sid" < 07-read-a-print.js
(() => {
  const fn = a.variant(args.variant ?? "x86_64-o2").function(args.fn ?? "sum_squares");
  const after = fn.timeline("middle").where(e => e.pass === "LoopVectorizePass").first().after;
  return q.run(after.excerpt({contains: "<4 x i32>"})).hits.slice(0, 4).map(h => h.text.trim());
})()
```

```json
["%vec.phi = phi <4 x i32> [ zeroinitializer, %vector.ph ], [ %8, %vector.body ]",
 "%vec.phi8 = phi <4 x i32> [ zeroinitializer, %vector.ph ], [ %9, %vector.body ]",
 "%wide.load = load <4 x i32>, ptr %4, align 4, !tbaa !5",
 "%wide.load9 = load <4 x i32>, ptr %5, align 4, !tbaa !5"]
```

### 08. The query grammar

The same questions as 02, 05 and 06, asked in the grammar every compiler domain shares: stages of a track, nodes counted by a spec, events of one kind, and rows compared by a field (`q.help("grammar")`).

```js
// The query grammar (stages, nodes, events): what removed the allocas, which passes changed the
// function on one target only, and the missed optimizations, as one bundle.
// trace-repl eval --session "$sid" < 08-the-query-grammar.js
(() => {
  const fn = a.variant(args.variant ?? "x86_64-o2").function(args.fn ?? "sum_squares");
  const other = a.variant(args.other ?? "wasm32-o2").function(args.fn ?? "sum_squares");
  const allocas = q.count(q.nodes({ op: "alloca" }));
  const changed = f => f.stages("middle").where({ changed: true });
  return q.run({
    allocas: fn.stages("middle").measure(allocas).changes().where({ status: "known" }).where(c => c.delta !== 0)
      .select("stage", "ordinal", "before", "after", "delta"),
    oneSideOnly: q.compare(changed(fn), changed(other)).matchOn("name").where(r => r.only !== "both").select("name", "only"),
    missed: fn.events("remark").where({ type: "missed" }).select("pass", "name", "message"),
  });
})()
```

```json
{"kind": "bundle", "outputs": {
  "allocas": {"kind": "rows", "unit": "static instruction sites", "count": 1, "rows": [
    {"stage": "SROAPass", "ordinal": 6, "before": 4, "after": 0, "delta": -4}]},
  "oneSideOnly": {"kind": "rows", "unit": "keys", "count": 3, "rows": [
    {"name": "LoopVectorizePass", "only": "left"}, {"name": "LoopLoadEliminationPass", "only": "left"},
    {"name": "TailCallElimPass", "only": "left"}]},
  "missed": {"kind": "rows", "unit": "events", "count": 2, "rows": [
    {"pass": "slp-vectorizer", "name": "NotPossible", "message": "Cannot SLP vectorize list: vectorization was impossible with available vectorization factors"},
    {"pass": "regalloc", "name": "SpillReloadCopies", "message": "2 virtual registers copies 6.250000e-01 total copies cost generated in function"}]}},
 "keys": ["allocas", "oneSideOnly", "missed"]}
```

`allocas` is example 06's question about `alloca` instead of `load`: the stage rows carry `stage` and `track` besides today's change-row fields. `oneSideOnly` is `a.comparePasses` of example 05 as a comparison of two row lists.

## Troubleshooting

| Problem | Cause | Solution |
| --- | --- | --- |
| `frontend failed: ... fatal error: 'stdio.h' file not found` for wasm32 | wasm32 has no C library headers by default. | Point `--cflags` at a C library: `-nostdinc -isystem LIBC/include` (compiler-toolkit's `apps/c/libc/include` works for wasm32 and x86-64), or a WASI sysroot with `--sysroot`. |
| `unsupported option '-mbulk-memory' for target 'x86_64-unknown-linux-gnu'` | A target-specific flag in `--cflags`. | Move it to `--target-cflags 'wasm32=-mbulk-memory'`. |
| `... exists; choose a new directory or pass --force` | Captures are never overwritten silently. | Add `--force`, or choose another `-o`. |
| A huge capture takes minutes | Every pass prints the whole function. | Expected (see "Huge functions"). `--backend=false` saves almost half; `--print changed` and `--debug-pass-manager=false` shrink the capture, not the time. Capture several variants in parallel with `-j`. |
| A row's change looks too large and lists `alsoLoopPasses` | Loop passes printed fragments only. | Capture a small reproducer with `--module-scope`. |
| `give --function: the capture does not name exactly one printed function` | The capture printed several functions or all. | Pass `-f NAME`; `functions -a DIR` lists them. |

## See Also

- `trace-repl help trace-repl-llvm-guide`: what an LLVM capture records and how to read it, chapter by chapter.
- `trace-repl help trace-repl-user-guide`: sessions, plans, the grammar, units and statuses.
- `trace-repl help trace-repl-js-api`: every global and method.
- `trace-repl help trace-repl-cli-and-http`: every command, flag and HTTP route.
- `trace-repl help trace-repl-query-examples`: the 25 PicoCalc example scripts.
