---
Title: "Tracing V8: TurboFan's Phases, Inline Caches, Maps and Deopts of a JavaScript Program"
Slug: "trace-repl-v8"
Short: "Run a JavaScript program once under node 22.23.5 with V8's tracing flags, then ask what TurboFan did in each phase, which bytecode instruction every graph node came from, what the inline caches saw, and why code deoptimized."
Topics:
- trace-repl
- v8
- compiler-evidence
- capture
Commands:
- capture
- serve
Flags:
- v8-flags
- keep
- turbo-filter
- node
IsTopLevel: true
IsTemplate: false
ShowPerDefault: true
SectionType: Tutorial
---

trace-repl reads V8 as it reads LLVM: a capture keeps the evidence a run produced, verified by its digests, and the query grammar (`trace-repl help trace-repl-js-api`, "The query grammar") asks questions of it. A **v8 variant** is one run of one program under one set of V8 flags. Its functions' bytecode instructions are **sites**; each TurboFan compilation's phases are **stages** of three tracks; tier changes, compiles, inline caches, map transitions, feedback slots and deoptimizations are **events** at those sites. Every graph node carries the site it came from, so "which instruction is this multiply" is a field, not a search.

The domain reads the formats of V8 12.4.254.21, the V8 of node v22.23.5, and refuses any other node. This page is the reference: how to capture a program, every field of what the capture holds, and seven questions answered with the scripts in `examples/v8/`. `trace-repl help trace-repl-v8-guide` explains V8's pipeline and these records step by step.

## Capturing a program

```
trace-repl capture mandel.js -o /tmp/mandel
trace-repl capture mandel.js --variant sparkplug --v8-flags "--max-opt=1" --into /tmp/mandel
trace-repl serve --archive /tmp/mandel
```

`capture` chooses the v8 domain for `.js`, `.cjs` and `.mjs` inputs (or `--domain v8`). It takes node from `--node`, else `~/.cache/ctk-js/node-v22.23.5-linux-<arch>/bin/node` (where compiler-toolkit installs it), else `node` on `PATH`, and refuses one whose V8 is not 12.4.254.21. It runs the program once under an embedded driver, as compiler-toolkit's `apps/js` does: the program is compiled as the body of a function and its own writes to stdout go to a file, so they never mix with V8's listings, and the program's functions have the bytecode compiler-toolkit sees. The run has these flags:

| Flag | What it records |
| --- | --- |
| `--print-bytecode` | every function's bytecode listing: the sites |
| `--trace-turbo`, `--trace-turbo-path=turbo`, `--trace-turbo-filter` | one Turbolizer JSON per TurboFan compile: the stages |
| `--log-function-events` | parse, interpreter, baseline and TurboFan steps: events of kind `tier` |
| `--trace-opt-verbose` | marks, compiles (and OSR) and completions: events of kind `compile` |
| `--log-ic` | inline-cache state changes: events of kind `ic` |
| `--log-maps` | map transitions: events of kind `map` |
| `--log-feedback-vector` | the feedback vector logged with each TurboFan compile: events of kind `feedback` |
| `--trace-deopt-verbose`, `--log-deopt` | deoptimizations: events of kind `deopt` |

Options of a v8 capture:

| Flag | Default | Meaning |
| --- | --- | --- |
| `--variant` | the program's base name | the variant's name |
| `--v8-flags` | none | the run's own flags, split like a shell, placed after the tracing flags: `--max-opt=1`, `--max-inlined-bytecode-size=0`, or `--no-log-ic` to leave a kind out. The variant's `level` records them |
| `--turbo-filter` | `*` | `--trace-turbo-filter`, one pattern: `*`, a name, `prefix*`, `-name` (all but), `-` (all but anonymous functions, which drops the top-level code's compiles) |
| `--keep` | `all` | `all` keeps v8.log and stdout whole; node's own startup is most of them (18 MB and 550 KB raw for a short program). `program` keeps the program's records, listings and traces only, about a fifth of the size |
| `--into` | | add the run to an existing capture, of either domain; its variant name must be new |

A variant stores stdout as one verified stream (`stdout`), indexed at each bytecode listing and each trace line, and as plain files `v8.log`, `program.out` (what the program printed) and `turbo/turbo-<function>-<optimization id>.json`. The program's text is the variant's initial module. The offline commands (`functions`, `passes`, `remarks`, `compare`) read LLVM variants only; v8 variants are read through `serve`.

## What a v8 variant holds

**Functions.** `v.functions()` lists the program's functions by the names `v.function(name)` takes: `(top)` for the program's top-level code, a function's own name when no other function has it, and otherwise its **id**. An id is the function's name, `#`, and the first 12 hex digits of the SHA-256 of its bytecode (`point#55160ecf8fad`), with `.2`, `.3` when the same name and bytecode repeat. The id names a function across runs and tools; addresses do not. `v.functions({ compiled: true })` keeps the functions TurboFan compiled, and `fn.describe()` lists a function's extent, bytecode length, compiles and code objects.

**Sites.** A function's sites are its bytecode instructions: `{key, function, offset, position, file, line, column, text, slot, feedback}`. `key` is the function's id, `@`, and the offset (`point#55160ecf8fad@37`). `slot` is the instruction's feedback slot (-1 when it has none) and `feedback` is that slot's kind and state in the vector logged with the function's last compile (`"BinaryOp BinaryOp:Number"`). `position`, `line` and `column` come from the source position the listing prints; an instruction without one has position -1. `fn.site(37)` is one site; its `events(kind)` are the events at it.

**Stages.** `fn.stages(track)` reads the function's last TurboFan compile; `fn.stages(track, { compile: id })` names one by its optimization id, and an id the function does not have is refused with `unknownCompile`. A function TurboFan never compiled answers `absent` (`notCompiled`).

| Track | Stages | Nodes |
| --- | --- | --- |
| `turbofan` | the sea-of-nodes graph after each phase, `V8.TFBytecodeGraphBuilder` to `V8.TFEarlyOptimization` | graph nodes: `op` is the opcode, `inputs` the sources of its edges, `attrs.edges` their types, `attrs.type` the typer's type |
| `turboshaft` | Turboshaft's graph after each of its phases | operations: `op` is the operation, `attrs.block` its block, and the phase's side tables as `attrs.properties`, `attrs.types`, `attrs.representations`, `attrs.uses` |
| `codegen` | the schedule, the three instruction sequences, code generation and the disassembly | none: `nodes()` answers `unsupported` (`textStage`); read them with `.text()` |

A stage's `ordinal` is its index in the Turbolizer file's phases, and its `ref` cites that file and entry. Its `measures` are `nodes`, `edges` (and `blocks` for Turboshaft) and `op:<opcode>` counts, or `lines` for a text stage. Turbolizer also prints nodes no longer reachable from the graph's end, marked dead (after inlining, `run`'s call of `point` is one): they are left out of `nodes()` and of every count, and `measures.dead` says how many there were. `changed` says whether the stage's live nodes differ from the previous stage of its track, and `delta` holds the measures that moved. Nodes count with `q.count(q.nodes(spec))` in the unit "graph nodes".

**Where a node came from.** Every node's `site` is found through its origin chain, recorded in `attrs.chain`. A node the graph builder made names its bytecode offset; a node a later reducer made names the node it was made from. An inlined function's nodes name offsets in the inlined function, so their `site.function` is that function. A Turboshaft operation names an operation of its phase's input graph, and the first Turboshaft phase names a graph node, so the chain continues across the switch between the two IRs. A node whose chain ends nowhere (constants, the start node) has `site: null`.

**Events.**

| Kind | `type` | Fields besides `kind`, `type`, `variant`, `function`, `site`, `time`, `ref` |
| --- | --- | --- |
| `tier` | the step: `preparse-resolution`, `full-parse`, `interpreter`, `first-execution`, `baseline`, `turbofan`, … | `ms`, `compile` (the compile a `turbofan` step made) |
| `compile` | `mark`, `compile`, `completed` | `compile`, `osr`, `target`, `reason` (why it was marked), `took` (ms) |
| `ic` | `LoadIC`, `StoreIC`, `KeyedLoadIC`, `LoadGlobalIC`, … | `from`, `to` (V8's marks `X 0 1 ^ P N D G`), `fromState`, `toState`, `map`, `key`, `modifier`, `slowReason`, `line`, `column`, `slot` |
| `map` | `Transition`, `ReplaceDescriptors`, … | `from`, `to`, `reason`, `name`, `line`, `column` |
| `feedback` | the slot's kind: `BinaryOp`, `CompareOp`, `LoadProperty`, `Call`, `JumpLoop`, … | `compile`, `slot`, `state`, `maps`, `invocations`, `text` |
| `deopt` | `deopt-eager`, `deopt-lazy`, `deopt-soft`, … | `compile`, `reason`, `pc`, `code`, `scriptOffset`, `inlining`, `location`, `logRef`, `feedbackAtCompile` |

An inline cache or a map transition is placed at a site by its pc: in an interpreted frame V8 logs the address of the bytecode array plus the offset, and the array's start comes from its `code-creation` record. Records whose pc lies in no function of the program (node's own code) are not events. A deopt is placed at the bytecode offset the deoptimizer resumes at, and `feedbackAtCompile` is the state of that instruction's slot in the vector its compile read. `ref` cites the evidence: a stream entry for trace lines, `v8.log` and its line for log records.

Addresses and optimization ids name things inside one run only. They are run-local fields: a join on `map`, `from`, `to`, `pc`, `code`, `compile` or `maps` across two variants is refused with `runLocalKey`, and a join on `site` is not. A kind the variant was captured without (its flag turned off with `--v8-flags`) answers `{status: "unavailable", reason: "missingLogIC", …}`, and `v.doc().unavailable` names such kinds and their flags; that is never confused with zero events.

**Shorthands.** The `v8.v1` fragment adds, on v8 functions, `ics(spec)`, `deopts(spec)`, `history()`, `feedback(spec)` (the last compile's slots unless the spec names a compile), `compiles()` (eager: each compile's id, `osr`, inlined functions, deopts, invocations and tracks) and `describe()`; on v8 variants, `describe()` (program, flags, event counts, unavailable kinds). Calling one of them on an LLVM handle, or `timeline()`, `passes()` or `remarks()` on a v8 handle, is `notInDomain`, with the grammar's form as the fix.

## Examples

`examples/v8/run-all.sh` captures `mandel-900.js` (a Mandelbrot kernel, as `mandel`) and `probe.js` (a small program that deoptimizes, as `probe`) with `--keep program`, the probe with `--turbo-filter=-`, serves the capture and runs the scripts below in one session. `pkg/v8/testdata/capture-v8` is that capture, and a test checks every output on this page against it. Run them yourself:

```
TRACE_REPL=trace-repl SHOW=1 examples/v8/run-all.sh
```

### 01. What ran, and how far each function got

```js
// What the capture holds: each V8 run, its functions, and how far each got (interpreted, baseline, TurboFan).
// trace-repl eval --session "$sid" < 01-what-ran.js
(() => a.variants({ domain: "v8" }).map(d => {
  const v = a.variant(d.variant);
  return { variant: d.variant, program: d.program, functions: v.functions().map(name => {
    const fn = v.function(name), info = fn.describe();
    return { name, tiers: info.codes.map(c => c.kind).join(" → "), compiles: info.compiles };
  }) };
}))()
```

```json
[
  {"variant": "mandel", "program": "mandel-900.js", "functions": [{"name": "(top)", "tiers": "interpreted", "compiles": []}, {"name": "point", "tiers": "interpreted → baseline → turbofan", "compiles": [0]}, {"name": "run", "tiers": "interpreted → turbofan", "compiles": [1]}]},
  {"variant": "probe", "program": "probe.js", "functions": [{"name": "(top)", "tiers": "interpreted → baseline → turbofan → turbofan", "compiles": []}, {"name": "add", "tiers": "interpreted → baseline → turbofan → turbofan", "compiles": [0, 3]}, {"name": "pt", "tiers": "interpreted → baseline → turbofan", "compiles": [1]}]}
]
```

`point` went from the interpreter to Sparkplug (baseline) to TurboFan; `run` went straight to TurboFan, by on-stack replacement, because its loop was hot while it was still running. In the probe, `add` was compiled twice: the first compile was thrown away by a deopt. The probe's top-level code was compiled too (its code objects say so), but `--turbo-filter=-` kept its graphs out of this capture, so it lists no compiles.

### 02. TurboFan's phases, measured

```js
// What TurboFan did to point, phase by phase: the graph's size, and where the machine multiplies appear.
// trace-repl eval --session "$sid" < 02-turbofan-phases.js
(() => {
  const point = a.variant(args.variant ?? "mandel").function(args.fn ?? "point");
  const fmul = q.count(q.nodes({ op: "Float64Mul" }));
  return {
    phases: q.run(point.stages("turbofan").select("ordinal", "name", "measures.nodes", "changed")).rows,
    float64Mul: q.run(point.stages("turbofan").measure(fmul).changes().where({ status: "known" }).where(c => c.delta !== 0)
      .select("stage", "before", "after", "delta")).rows,
  };
})()
```

```json
{
 "phases": [
   {"ordinal": 0, "name": "V8.TFBytecodeGraphBuilder", "measures.nodes": 60, "changed": true},
   {"ordinal": 1, "name": "V8.TFInlining", "measures.nodes": 57, "changed": true},
   {"ordinal": 2, "name": "V8.TFEarlyGraphTrimming", "measures.nodes": 57, "changed": false},
   {"ordinal": 3, "name": "V8.TFTyper", "measures.nodes": 58, "changed": true},
   {"ordinal": 4, "name": "V8.TFTypedLowering", "measures.nodes": 58, "changed": true},
   {"ordinal": 5, "name": "V8.TFLoopPeeling", "measures.nodes": 84, "changed": true},
   {"ordinal": 6, "name": "V8.TFLoadElimination", "measures.nodes": 60, "changed": true},
   {"ordinal": 7, "name": "V8.TFEscapeAnalysis", "measures.nodes": 60, "changed": false},
   {"ordinal": 8, "name": "V8.TFSimplifiedLowering", "measures.nodes": 71, "changed": true},
   {"ordinal": 9, "name": "V8.TFGenericLowering", "measures.nodes": 98, "changed": true},
   {"ordinal": 10, "name": "V8.TFEarlyOptimization", "measures.nodes": 91, "changed": true}],
 "float64Mul": [
   {"stage": "V8.TFSimplifiedLowering", "before": 0, "after": 4, "delta": 4},
   {"stage": "V8.TFEarlyOptimization", "before": 4, "after": 3, "delta": -1}]
}
```

Load elimination takes away the loop copies that loop peeling added (84 → 60 nodes), and simplified lowering chooses machine representations: the multiplies become `Float64Mul`. `changed` is false for phases that left the graph as it was.

### 03. Where each multiply went

```js
// Each multiply in point's bytecode, its feedback, and the nodes TurboFan had at that site after the graph builder,
// after load elimination, and at the end: a join of sites with nodes on the site key.
// trace-repl eval --session "$sid" < 03-where-multiplies-went.js
(() => {
  const point = a.variant(args.variant ?? "mandel").function(args.fn ?? "point");
  const at = name => point.stages("turbofan").at(name).nodes({ op: /Multiply|Mul$/ });
  return q.run(point.sites().where({ text: /^Mul / })
    .join(at("V8.TFBytecodeGraphBuilder"), { on: "site", as: "built" })
    .join(at("V8.TFLoadElimination"), { on: "site", as: "loadElim" })
    .join(point.stages("turbofan").last().nodes({ op: /Mul$/ }), { on: "site", as: "last" })
    .select(s => ({ offset: s.offset, text: s.text, line: s.line, feedback: s.feedback,
      built: s.built.map(n => n.op), loadElim: s.loadElim.map(n => n.op + " #" + n.id), last: s.last.map(n => n.op + " #" + n.id) }))).rows;
})()
```

```json
[
  {"offset": 15, "text": "Mul r0, [2]", "line": 8, "feedback": "BinaryOp BinaryOp:Number", "built": ["SpeculativeNumberMultiply"], "loadElim": [], "last": []},
  {"offset": 21, "text": "Mul r1, [3]", "line": 8, "feedback": "BinaryOp BinaryOp:Number", "built": ["SpeculativeNumberMultiply"], "loadElim": ["NumberMultiply #77"], "last": ["Float64Mul #77"]},
  {"offset": 37, "text": "Mul r0, [7]", "line": 9, "feedback": "BinaryOp BinaryOp:Number", "built": ["SpeculativeNumberMultiply"], "loadElim": ["NumberMultiply #79"], "last": ["Float64Mul #79"]},
  {"offset": 43, "text": "Mul r1, [8]", "line": 9, "feedback": "BinaryOp BinaryOp:Number", "built": ["SpeculativeNumberMultiply"], "loadElim": [], "last": []},
  {"offset": 61, "text": "Mul r4, [10]", "line": 10, "feedback": "BinaryOp BinaryOp:Number", "built": ["SpeculativeNumberMultiply"], "loadElim": ["NumberMultiply #73"], "last": []},
  {"offset": 67, "text": "Mul r4, [11]", "line": 10, "feedback": "BinaryOp BinaryOp:Number", "built": ["SpeculativeNumberMultiply"], "loadElim": ["NumberMultiply #74"], "last": ["Float64Mul #74"]}
]
```

Six multiplies in the source, six `SpeculativeNumberMultiply` nodes after the graph builder, each at its own instruction. Load elimination keeps four: the products at offsets 15 (`zr * zr` in the loop condition) and 43 (`zi * zi` in `t`) are the same values as those at 37 and 21, and have no node of their own any more. At the end three `Float64Mul` remain: node #73, from `2 * zr` at offset 61, became a `Float64Add` (`zr + zr`).

### 04. Inline caches and the transitions that made their maps

```js
// pt's inline caches at their bytecode sites, and the map transition that made the map each one saw.
// trace-repl eval --session "$sid" < 04-ics-and-maps.js
(() => {
  const probe = a.variant(args.variant ?? "probe");
  return q.run(probe.function("pt").events("ic")
    .join(probe.function("(top)").events("map").where({ type: "Transition" }), { on: { left: "map", right: "to" }, as: "madeBy" })
    .select(e => ({ type: e.type, offset: e.site.offset, text: e.site.text, slot: e.slot, change: e.fromState + " → " + e.toState, key: e.key,
      madeBy: e.madeBy.map(m => "added " + m.name + " at " + m.site.function + "@" + m.site.offset) }))).rows;
})()
```

```json
[
  {"type": "LoadIC", "offset": 0, "text": "GetNamedProperty a0, [0], [1]", "slot": 1, "change": "UNINITIALIZED → MONOMORPHIC", "key": "x", "madeBy": ["added y at (top)@31"]},
  {"type": "LoadIC", "offset": 5, "text": "GetNamedProperty a0, [1], [3]", "slot": 3, "change": "UNINITIALIZED → MONOMORPHIC", "key": "y", "madeBy": ["added y at (top)@31"]}
]
```

Both loads of `pt` went from uninitialized to monomorphic on one map, and the join on `map` = `to` finds the transition that made that map: the object literal `{x: i, y: 1}` adding `y`, at offset 31 of the top-level code. The join is on an address, which is valid because both sides are of one run.

### 05. Why code deoptimized

```js
// Every deoptimization: the instruction it resumed at, the reason, and the feedback the compile had read there.
// trace-repl eval --session "$sid" < 05-deopts.js
(() => q.run(a.events("deopt").select("variant", "function", "compile", "site.offset", "site.text", "reason", "feedbackAtCompile")).rows)()
```

```json
[
  {"variant": "probe", "function": "(top)", "compile": 2, "site.offset": 46, "site.text": "Add r2, [3]", "reason": "overflow", "feedbackAtCompile": null},
  {"variant": "probe", "function": "add", "compile": 0, "site.offset": 2, "site.text": "Add a0, [0]", "reason": "not a Smi", "feedbackAtCompile": "BinaryOp BinaryOp:SignedSmall"},
  {"variant": "probe", "function": "(top)", "compile": 4, "site.offset": 66, "site.text": "GetNamedProperty r5, [5], [13]", "reason": "Insufficient type feedback for generic named access", "feedbackAtCompile": null},
  {"variant": "probe", "function": "add", "compile": 3, "site.offset": 2, "site.text": "Add a0, [0]", "reason": "not a Number or Oddball", "feedbackAtCompile": "BinaryOp BinaryOp:Number"}
]
```

Each deopt is explained by the feedback its compile read at the instruction it resumed at. `add`'s first code assumed small integers (`SignedSmall`) and failed when `s` became a double; its second assumed numbers and failed when `add("a", "b")` passed strings. The top-level deopts have no `feedbackAtCompile` because this capture has no graphs for the top-level compiles (`--turbo-filter=-`).

### 06. Does the hot loop allocate or call?

```js
// Does mandel's hot loop allocate or call anything? run's compile (OSR, inlining point), Allocate nodes in every phase,
// and the calls left in the last graph phase, at their sites.
// trace-repl eval --session "$sid" < 06-hot-loop.js
(() => {
  const run = a.variant(args.variant ?? "mandel").function(args.fn ?? "run");
  return {
    compiles: run.compiles().map(c => ({ compile: c.compile, osr: c.osr, inlined: c.inlined, deopts: c.deopts })),
    allocatingPhases: q.run(run.stages("turbofan").measure(q.count(q.nodes({ op: "Allocate" }))).where(m => m.value > 0).count()).value,
    calls: q.run(run.stages("turbofan").last().nodes({ op: "Call" }).select("id", "label", "site.function", "site.offset")).rows,
  };
})()
```

```json
{
 "compiles": [
   {"compile": 1, "osr": true, "inlined": ["point"], "deopts": 0}],
 "allocatingPhases": 0,
 "calls": [
   {"id": 91, "label": "Call[Code:HandleNoHeapWritesInterrupts:r1s0i4f1]", "site.function": "run", "site.offset": 102},
   {"id": 84, "label": "Call[Code:HandleNoHeapWritesInterrupts:r1s0i4f1]", "site.function": "run", "site.offset": 93},
   {"id": 151, "label": "Call[Code:HandleNoHeapWritesInterrupts:r1s0i4f1]", "site.function": "point", "site.offset": 85},
   {"id": 198, "label": "Call[Code:HandleNoHeapWritesInterrupts:r1s0i4f1]", "site.function": "point", "site.offset": 85},
   {"id": 20, "label": "Call[Code:StackGuardWithGap:r1s1i5f1]", "site.function": "run", "site.offset": 0}]
}
```

`run` was compiled once, by OSR, with `point` inlined; no phase of its graph holds an `Allocate`, and the five calls left are interrupt and stack checks, two of them in the inlined `point` (at its `JumpLoop`). The loop computes in unboxed doubles.

### 07. From a machine operation back to its bytecode

```js
// From one machine multiply back to the bytecode it came from: the node's origin chain, and that instruction's feedback.
// trace-repl eval --session "$sid" < 07-origin-chain.js
(() => {
  const point = a.variant(args.variant ?? "mandel").function(args.fn ?? "point");
  const node = q.run(point.stages("turbofan").last().node(args.node ?? 77));
  return { node: node.op + " #" + node.id, chain: node.attrs.chain, site: node.site && point.site(node.site.offset).value() };
})()
```

```json
{
 "node": "Float64Mul #77",
 "chain": [
   {"phase": "V8.TFTypedLowering", "node": 77, "op": "Float64Mul", "reducer": "TypedOptimization"},
   {"phase": "V8.TFBytecodeGraphBuilder", "node": 38, "op": "SpeculativeNumberMultiply", "bytecode": 21}],
 "site": {"key": "point#55160ecf8fad@21", "variant": "mandel", "function": "point", "offset": 21, "position": 288, "file": "mandel-900.js", "line": 8, "column": 33, "text": "Mul r1, [3]", "slot": 3, "feedback": "BinaryOp BinaryOp:Number"}
}
```

Node #77, a machine multiply in the last graph phase, was made by TypedLowering from node #38, which the graph builder made from offset 21: `Mul r1, [3]`, `zi * zi`, whose feedback slot 3 said `BinaryOp:Number`.

## Limits

- **One V8.** The log, the listing and the Turbolizer JSON are internal formats; this domain reads V8 12.4.254.21's. Another version needs new parsers, tested on new captures.
- **Observing changes the run.** Tracing turns off concurrent recompilation and moved the allocation of a feedback vector in one probe run. A capture says what V8 did in this run, not what it does; time a program without these flags.
- **Feedback slots.** Which operand of an instruction is its feedback slot comes from a table of V8 12.4's bytecodes; a test checks that every slot the table names exists in the logged vectors, with a kind that fits the instruction.
- **Turboshaft origins** are followed through the input graph of the phase they name. This was checked on `point` (every `FloatBinop` reaches an arithmetic instruction), not proven for every phase V8 may run.

## See Also

- `trace-repl help trace-repl-v8-guide`: V8's pipeline and this domain's records, explained step by step on `point`.
- `trace-repl help trace-repl-js-api`: the query grammar every domain shares.
- `trace-repl help trace-repl-capture`: capturing LLVM, the capture format, `--into`.
- TRACE-002's design documents: the V8 pipeline as this domain reads it (design-doc 01 §2), and the grammar (design-doc 02).
