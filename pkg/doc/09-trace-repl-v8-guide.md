---
Title: "The V8 Domain: How V8 Compiled a JavaScript Program, Instruction by Instruction"
Slug: "trace-repl-v8-guide"
Short: "How V8 runs a JavaScript program and what a v8 capture records of it, explained on one function: its bytecode as sites, the feedback V8 collected, TurboFan's phases as stages, where every graph node came from, inline caches and maps, deoptimizations, and the join with compiler-toolkit's apps/js."
Topics:
- trace-repl
- v8
- javascript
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
- into
- domain
- ctk-js
IsTopLevel: true
IsTemplate: false
ShowPerDefault: true
SectionType: Tutorial
---

This guide explains how V8 compiles a JavaScript program and how to read what a `v8` capture records of it. V8 does not compile a function once. It interprets the function's bytecode while recording what types and object shapes each instruction sees, compiles the function with an optimizing compiler that speculates on those observations, and throws the compiled code away when a speculation fails. Each of those steps leaves evidence, and the domain keys all of it by one thing: the **bytecode instruction** it concerns. By the end you should be able to capture a program, follow one instruction from its bytecode through every TurboFan phase to the machine operation it became, say why V8 made that operation, and explain a deoptimization by the feedback the compile had read.

The guide is written for two readers. One studies V8's optimizing compiler and wants evidence instead of folklore. The other works on compiler-toolkit's `apps/js`, which compiles the same bytecode, and wants to see, instruction by instruction, what V8 did that `apps/js` does not yet do; the last chapter is for that reader, and compiler-toolkit's `apps/js/docs/trace-repl.md` continues it.

The cells run against two captures from the repository, and `pkg/doc`'s tests check every output shown after a cell: `v8` is `pkg/v8/testdata/capture-v8`, and `v8+ctk` is the same capture with `apps/js`'s compilation of one of its programs added (`trace-repl help trace-repl-user-guide`, "How to read this guide"). The running example is `point`, the inner function of a Mandelbrot kernel (`examples/v8/mandel-900.js`):

```js
function point(cr, ci) {
  let zr = 0;
  let zi = 0;
  let k = 0;
  while (k < 50 && zr * zr + zi * zi <= 4) {
    const t = zr * zr - zi * zi + cr;
    zi = 2 * zr * zi + ci;
    zr = t;
    k++;
  }
  return k;
}
function run(n) {
  let s = 0;
  for (let r = 0; r < n; r++) {
    const ci = -1.25 + (2.5 * ((r * 37) % 256)) / 256;
    for (let x = 0; x < 256; x++) s += point(-2 + (2.5 * x) / 256, ci);
  }
  return s;
}
console.log(run(N));      // the file starts with const N = 900;
```

## 1. How V8 runs a program

V8 compiles lazily and in tiers. The map below names each step, the evidence it leaves, and the flag that makes V8 print that evidence:

```text
 source text
   |  parsed when a function is first called
   v
 Ignition bytecode ---------------------------------------------- --print-bytecode
   |  instructions that depend on types have a feedback slot; the interpreter
   |  records what each one saw in the function's feedback vector -- --log-feedback-vector
   |  inline caches change state as they learn ----------------------- --log-ic
   |  objects get hidden classes (maps) and transitions ------------- --log-maps
   |  hot
   v
 Sparkplug (baseline): bytecode to machine code, no speculation --- --log-function-events
   |  hot and stable feedback
   v
 TurboFan: a graph built from bytecode and feedback, then phases --- --trace-turbo
   |  graph builder, inlining, typer, typed lowering, loop peeling, load elimination,
   |  escape analysis, simplified lowering, generic lowering, early optimization;
   |  then Turboshaft's phases, scheduling, instruction selection, register allocation
   |  a speculation fails at run time
   v
 deoptimization: back to the interpreter at a bytecode offset ----- --trace-deopt-verbose, --log-deopt
```

The terms on this map are the vocabulary of the rest of the guide:

- **Bytecode.** V8 compiles each function to bytecode for its interpreter, Ignition, the first time the function is called. A bytecode instruction is named by its **offset** from the start of the function's bytecode, and that offset is what every other record refers back to: it is where the deoptimizer resumes, and it is what TurboFan's graph builder records on each node it creates.
- **Feedback.** An instruction whose behavior depends on types, such as an arithmetic operator, a comparison, a property access or a call, has a **feedback slot**. As the interpreter runs, it records in the function's **feedback vector** what the instruction saw: only small integers (`SignedSmall`; a **Smi** is a small integer stored in the tagged value itself), any numbers (`Number`), one object shape (`MONOMORPHIC`), several, or anything.
- **Maps.** Every object has a hidden class, its **map**, which describes its layout. Adding a property moves an object to a new map by a **transition**. An **inline cache** (IC) is the per-instruction cache of maps a property access has seen and the handler for each.
- **Tiers.** A function that runs often is compiled by Sparkplug, a baseline compiler that translates bytecode to machine code without speculating, and, when it is hot and its feedback stable, by **TurboFan**, the optimizing compiler. Maglev, the tier between them in recent V8, is not enabled in this node's build (`process.config.variables.v8_enable_maglev` is 0).
- **TurboFan's graph.** TurboFan builds a graph whose nodes are operations and whose edges carry values, effects and control, from the bytecode and its feedback. Its phases rewrite that graph: speculative operations become typed ones, then machine operations. In V8 12.4 the second half of the pipeline runs on **Turboshaft**, a newer IR of operations in blocks, before code generation.
- **Deoptimization.** Optimized code checks its speculations. When a check fails, for instance an `Add` compiled for small integers meets a double, the code **deoptimizes**: execution returns to the interpreter at the bytecode offset of the failing instruction, and the function may be compiled again with the new feedback.

The `v8` domain reads all of these records and places each at a bytecode instruction. That is the design decision this guide rests on, and the reason is practical: an offset is the one name that every V8 record shares and that stays the same across runs of the same program under the same V8.

## 2. Capturing a program

A v8 capture runs the program once, under node 22.23.5, with the flags on the map. The domain reads the internal formats of that node's V8 (12.4.254.21) and refuses any other node:

```sh
trace-repl capture mandel.js --variant mandel --keep program -o /tmp/mandel
trace-repl capture mandel.js --variant maxopt1 --v8-flags "--max-opt=1" --keep program --into /tmp/mandel
trace-repl serve --archive /tmp/mandel
```

`capture` chooses the v8 domain for `.js`, `.cjs` and `.mjs` inputs. It finds node at `--node`, else where compiler-toolkit installs it (`~/.cache/ctk-js/node-v22.23.5-linux-<arch>/bin/node`), else on `PATH`. It runs the program as compiler-toolkit's `apps/js` does: the program is compiled as the body of a function, and the program's own output goes to a file, so it never mixes with V8's listings and the program's functions have exactly the bytecode `apps/js` sees. The options that change what is recorded:

| Option | Meaning |
| --- | --- |
| `--v8-flags` | The run's own V8 flags, placed after the tracing flags: `--max-opt=1` (stop at Sparkplug), `--max-inlined-bytecode-size=0` (no inlining), `--no-log-ic` (leave a record kind out). The variant records them. |
| `--keep program` | Keep only the program's records. node's own startup is most of a short program's log (18 MB raw); without it, `all` is kept. |
| `--turbo-filter` | Which functions' TurboFan compiles are written as graphs: `*` (all), a name, `prefix*`, `-name` (all but), `-` (all but anonymous functions, which leaves out the top-level code). |
| `--into DIR` | Add the run to an existing capture, for instance a second run of the same program with other flags. |

`trace-repl help trace-repl-v8` lists every flag the capture passes to node and the files a variant stores. A variant describes itself:

```js
// capture: v8
const mandel = a.variant("mandel"), point = mandel.function("point"), runfn = mandel.function("run")
```

```js
// capture: v8
mandel.describe()
```

```json
{
 "compiles": 2,
 "domain": "v8",
 "events": {"compile": 6, "deopt": 0, "feedback": 30, "ic": 2, "map": 0, "tier": 17},
 "flags": "default",
 "functions": 3,
 "kept": "program",
 "node": "v22.23.5",
 "otherCompiles": 0,
 "program": "mandel-900.js",
 "programSHA256": "f00289a0780773ff663eae1e458279935cd5e6545ba4d3129cb275158581631f",
 "unavailable": [],
 "unjoined": {"tier": 1},
 "v8": "12.4.254.21-node.57",
 "variant": "mandel"
}
```

Two inline-cache records, thirty feedback events (one per slot per compile, for two compiles), six compile records, seventeen tier steps, and no deoptimization or map transition: `mandel` is a well-behaved program. `unavailable` lists the record kinds the run was captured without, and `unjoined` counts records the domain could not place at an instruction of the program (here one tier step).

## 3. Functions and their keys

A JavaScript function has no stable name in V8's records: its address changes from run to run, and two functions can share a name. The domain therefore names each function by its content. A function's **id** is its name, `#`, and the first 12 hex digits of the SHA-256 of its bytecode; `.2`, `.3` follow when the same name and bytecode repeat. `v.function(name)` takes the plain name when no other function has it, `(top)` for the program's top-level code, or the id:

```js
// capture: v8
mandel.functions().map(name => { const f = mandel.function(name); return { name, id: f.id, tiers: f.describe().codes.map(c => c.kind).join(" → ") } })
```

```json
[
  {"name": "(top)", "id": "#496eb512800b", "tiers": "interpreted"},
  {"name": "point", "id": "point#55160ecf8fad", "tiers": "interpreted → baseline → turbofan"},
  {"name": "run", "id": "run#59edf467919f", "tiers": "interpreted → turbofan"}
]
```

`point` went from the interpreter to Sparkplug to TurboFan. `run` went from the interpreter straight to TurboFan: its loop became hot while the function was still running its first and only call, so V8 compiled it with **on-stack replacement** (OSR), entering the optimized code in the middle of the loop. The top-level code ran once and was never compiled further. `fn.describe()` gives a function's extent in the source, its bytecode, and its code objects:

```js
// capture: v8
point.describe()
```

```json
{
 "bytecodeLength": 92,
 "codes": [
   {"kind": "interpreted", "size": 92, "time": 887384},
   {"kind": "baseline", "size": 556, "time": 887505},
   {"kind": "turbofan", "size": 632, "time": 900446}],
 "column": 15,
 "compiles": [0],
 "debugName": "point",
 "end": 404,
 "id": "point#55160ecf8fad",
 "instructions": 47,
 "line": 4,
 "name": "point",
 "start": 204,
 "top": false
}
```

The id is the reason a v8 capture and a ctk capture of the same program can be joined: compiler-toolkit computes the same digest of the same bytecode (chapter 11).

## 4. Bytecode instructions are sites

A function's **sites** are its bytecode instructions, as `--print-bytecode` lists them. A listing line such as

```text
   69 E> 0x28a9a2b01615 @    5 : 2f 03 01 03       GetNamedProperty a0, [1], [3]
```

is the second load of `pt` (chapter 10), and says: at source position 69 (an **E**xpression starts there; `S` marks a statement), at address `0x28a9a2b01615`, at offset 5, with bytes `2f 03 01 03`, read from the object in `a0` the property named by constant 1, using feedback slot 3. A site keeps what is stable of that line:

```js
// capture: v8
q.run(point.sites().select("offset", "line", "column", "text", "slot", "feedback").limit(14)).rows
```

```json
[
  {"offset": 0, "line": 5, "column": 12, "text": "LdaZero", "slot": -1, "feedback": null},
  {"offset": 1, "line": null, "column": null, "text": "Star0", "slot": -1, "feedback": null},
  {"offset": 2, "line": 6, "column": 12, "text": "LdaZero", "slot": -1, "feedback": null},
  {"offset": 3, "line": null, "column": null, "text": "Star1", "slot": -1, "feedback": null},
  {"offset": 4, "line": 7, "column": 11, "text": "LdaZero", "slot": -1, "feedback": null},
  {"offset": 5, "line": null, "column": null, "text": "Star2", "slot": -1, "feedback": null},
  {"offset": 6, "line": 8, "column": 17, "text": "LdaSmi [50]", "slot": -1, "feedback": null},
  {"offset": 8, "line": 8, "column": 12, "text": "TestLessThan r2, [0]", "slot": 0, "feedback": "CompareOp CompareOp:SignedSmall"},
  {"offset": 11, "line": null, "column": null, "text": "JumpIfFalse [78] (0x250faebca069 @ 89)", "slot": -1, "feedback": null},
  {"offset": 13, "line": null, "column": null, "text": "Ldar r0", "slot": -1, "feedback": null},
  {"offset": 15, "line": 8, "column": 23, "text": "Mul r0, [2]", "slot": 2, "feedback": "BinaryOp BinaryOp:Number"},
  {"offset": 18, "line": null, "column": null, "text": "Star4", "slot": -1, "feedback": null},
  {"offset": 19, "line": null, "column": null, "text": "Ldar r1", "slot": -1, "feedback": null},
  {"offset": 21, "line": 8, "column": 33, "text": "Mul r1, [3]", "slot": 3, "feedback": "BinaryOp BinaryOp:Number"}
]
```

Read the first fourteen instructions of `point` against its source. The three `LdaZero`/`Star` pairs initialize `zr`, `zi` and `k` (registers `r0`, `r1`, `r2`). `TestLessThan r2, [0]` at offset 8 is `k < 50`, with feedback slot 0; `Mul r0, [2]` at offset 15 is `zr * zr` and `Mul r1, [3]` at offset 21 is `zi * zi`, both on line 8. Instructions that only move values (`Star0`, `Ldar r0`) have no source position of their own, so their `line` is `null`, and only instructions that depend on types have a `slot` (`-1` otherwise). A site's `key` is the function's id, `@`, and the offset: `point#55160ecf8fad@21`.

A jump's text holds an address (`JumpIfFalse [78] (0x250faebca069 @ 89)`), because V8 prints its target that way. That part of the text differs from run to run; the offset and the key do not.

## 5. Feedback: what the interpreter learned

A site's `feedback` is the state of its slot in the vector V8 logged with the function's last compile. The vector itself is a set of events of kind `feedback`, one per slot per compile, so you can see what each compile read:

```js
// capture: v8
q.run(point.events("feedback").select("slot", "type", "state", "invocations", "compile")).rows.slice(0, 6)
```

```json
[
  {"slot": 0, "type": "CompareOp", "state": "CompareOp:SignedSmall", "invocations": 664, "compile": 0},
  {"slot": 1, "type": "BinaryOp", "state": "BinaryOp:Number", "invocations": 664, "compile": 0},
  {"slot": 2, "type": "BinaryOp", "state": "BinaryOp:Number", "invocations": 664, "compile": 0},
  {"slot": 3, "type": "BinaryOp", "state": "BinaryOp:Number", "invocations": 664, "compile": 0},
  {"slot": 4, "type": "CompareOp", "state": "CompareOp:Number", "invocations": 664, "compile": 0},
  {"slot": 5, "type": "BinaryOp", "state": "BinaryOp:Number", "invocations": 664, "compile": 0}
]
```

`point` had run 664 times when TurboFan compiled it. `k < 50` compared small integers (`CompareOp:SignedSmall`); every operation on `zr`, `zi`, `cr` and `ci` saw doubles (`BinaryOp:Number`). This is the information TurboFan speculates on, and the reason chapter 7's graph can use machine float operations: the feedback says these operands were always numbers, so TurboFan inserts a check that they still are and computes with unboxed doubles.

## 6. Tiers and compiles

Two kinds of events record how a function moved between tiers. Events of kind `tier`, from `--log-function-events`, are the steps of each function's life: parsing, the interpreter, the first execution, Sparkplug, TurboFan:

```js
// capture: v8
q.run(mandel.events("tier").where({ function: ["point", "run"] }).select("function", "type", "ms", "compile")).rows
```

```json
[
  {"function": "point", "type": "preparse-resolution", "ms": 0.016, "compile": null},
  {"function": "run", "type": "preparse-resolution", "ms": 0.019, "compile": null},
  {"function": "run", "type": "full-parse", "ms": 0.017, "compile": null},
  {"function": "run", "type": "parse-function", "ms": 0.025, "compile": null},
  {"function": "run", "type": "interpreter", "ms": 0.733, "compile": null},
  {"function": "run", "type": "first-execution", "ms": 0, "compile": null},
  {"function": "point", "type": "full-parse", "ms": 0.01, "compile": null},
  {"function": "point", "type": "parse-function", "ms": 0.016, "compile": null},
  {"function": "point", "type": "interpreter", "ms": 0.649, "compile": null},
  {"function": "point", "type": "first-execution", "ms": 0, "compile": null},
  {"function": "point", "type": "baseline", "ms": 0.094, "compile": null},
  {"function": "point", "type": "turbofan", "ms": 11.972, "compile": 0},
  {"function": "run", "type": "turbofan", "ms": 19.845, "compile": 1}
]
```

Events of kind `compile`, from `--trace-opt-verbose`, are TurboFan's side of the story: the function was **marked** for optimization, with the reason, its compile started, and it completed, with the time of its three phases in milliseconds:

```js
// capture: v8
q.run(mandel.events("compile").select("function", "type", "compile", "osr", "reason", "took")).rows
```

```json
[
  {"function": "point", "type": "mark", "compile": null, "osr": false, "reason": "hot and stable", "took": null},
  {"function": "point", "type": "compile", "compile": 0, "osr": false, "reason": null, "took": null},
  {"function": "point", "type": "completed", "compile": 0, "osr": false, "reason": null, "took": [0.05, 10.187, 1.735]},
  {"function": "run", "type": "mark", "compile": null, "osr": false, "reason": "hot and stable", "took": null},
  {"function": "run", "type": "compile", "compile": 1, "osr": true, "reason": null, "took": null},
  {"function": "run", "type": "completed", "compile": 1, "osr": true, "reason": null, "took": [0.025, 16.797, 3.023]}
]
```

Each TurboFan compile has an **optimization id** (`compile`): 0 for `point`, 1 for `run`, the OSR compile. `fn.compiles()` summarizes a function's compiles: which functions were inlined into it, how many deopts its code suffered, and how many stages each track holds:

```js
// capture: v8
runfn.compiles()
```

```json
[{"codeSize": 1312, "compile": 1, "deopts": 0, "feedback": true, "file": "turbo/turbo-run-1.json", "function": "run", "inlined": ["point"], "invocations": 1, "osr": true, "time": 922077, "tracks": {"codegen": 6, "turbofan": 11, "turboshaft": 7}}]
```

`run`'s compile inlined `point`, so the hot loop of the program runs in one piece of optimized code.

## 7. TurboFan's phases are stages

`--trace-turbo` writes one Turbolizer JSON file per compile, the file V8's graph viewer reads. It holds the graph after each phase of TurboFan, Turboshaft's graph after each of its phases, and text for the later steps. The domain reads each as a **stage** of one of three tracks:

```js
// capture: v8
["turbofan", "turboshaft", "codegen"].map(t => ({ track: t, stages: point.stages(t).names() }))
```

```json
[
  {"track": "turbofan", "stages": ["V8.TFBytecodeGraphBuilder", "V8.TFInlining", "V8.TFEarlyGraphTrimming", "V8.TFTyper", "V8.TFTypedLowering", "V8.TFLoopPeeling", "V8.TFLoadElimination", "V8.TFEscapeAnalysis", "V8.TFSimplifiedLowering", "V8.TFGenericLowering", "V8.TFEarlyOptimization"]},
  {"track": "turboshaft", "stages": ["V8.TFTurboshaftBuildGraph", "V8.TFTurboshaftMachineLowering", "V8.TFTurboshaftStoreStoreElim", "V8.TFTurboshaftOptimize", "V8.TFTurboshaftCodeEliminationAndSimplification", "V8.TFTurboshaftDecompressionOpt", "before instruction selection"]},
  {"track": "codegen", "stages": ["schedule", "after instruction selection", "before register allocation", "after register allocation", "code generation", "disassembly"]}
]
```

`fn.stages(track)` reads the function's last compile; `fn.stages(track, {compile: id})` names one. A function TurboFan never compiled has none, and asking answers `absent` (`notCompiled`). Each stage measures its nodes, edges and nodes per opcode:

```js
// capture: v8
q.run(point.stages("turbofan")).rows.map(s => s.name + " " + s.measures.nodes + (s.measures.dead ? " (+" + s.measures.dead + " dead)" : ""))
```

```json
[
  "V8.TFBytecodeGraphBuilder 60",
  "V8.TFInlining 57",
  "V8.TFEarlyGraphTrimming 57",
  "V8.TFTyper 58",
  "V8.TFTypedLowering 58",
  "V8.TFLoopPeeling 84",
  "V8.TFLoadElimination 60",
  "V8.TFEscapeAnalysis 60",
  "V8.TFSimplifiedLowering 71",
  "V8.TFGenericLowering 98",
  "V8.TFEarlyOptimization 91 (+2 dead)"
]
```

The graph shrinks as the graph builder's generic machinery is inlined or removed, grows when loop peeling copies the first iteration of the loop out of it (84 nodes), shrinks again when load elimination removes the copies' redundant work, and grows in simplified and generic lowering, which replace one high-level operation by several machine ones. Turbolizer also prints nodes that are no longer reachable from the graph's end; they are marked dead, left out of every node list and count, and counted in `measures.dead`.

The `codegen` track is text: the schedule, the instruction sequences, and the disassembly. Its stages have no nodes, and asking for them is `unsupported`, not empty:

```js
// capture: v8
q.run(point.stages("codegen").last().nodes())
```

```json
{
 "kind": "rows",
 "of": "a.variant(\"mandel\").function(\"point\").stages(\"codegen\").last().nodes()",
 "unit": "graph nodes",
 "status": "unsupported",
 "reason": "textStage",
 "why": "disassembly is a disassembly stage: text, not a graph (read it with .text())",
 "stage": "disassembly",
 "count": 0,
 "rows": []
}
```

```js
// capture: v8
q.run(point.stages("codegen").last().text()).text.split("\n").slice(0, 10)
```

```json
[
  "kind = TURBOFAN",
  "stack_slots = 11",
  "compiler = turbofan",
  "address = 0x250faebca819",
  "",
  "Instructions (size = 632)",
  "0x733a28004500     0  488b59e8             REX.W movq rbx,[rcx-0x18]",
  "0x733a28004504     4  f6433220             testb [rbx+0x32],0x20",
  "0x733a28004508     8  0f8532ade01f         jnz 0x733a47e0f240  (CompileLazyDeoptimizedCode)    ;; near builtin entry",
  "0x733a2800450e     e  55                   push rbp"
]
```

## 8. Nodes and where they came from

A **node** of a `turbofan` stage is one graph node: `op` is its opcode, `inputs` the ids of the nodes its edges come from, `attrs.edges` the kind of each edge, and `attrs.type` the type the typer gave it. Its `site` is the bytecode instruction it came from:

```js
// capture: v8
q.run(point.stages("turbofan").last().node(77))
```

```json
{
 "id": 77,
 "op": "Float64Mul",
 "label": "Float64Mul",
 "inputs": [20, 20],
 "site": {"key": "point#55160ecf8fad@21", "variant": "mandel", "function": "point", "offset": 21, "position": 288, "file": "mandel-900.js", "line": 8, "column": 33, "text": "Mul r1, [3]", "slot": 3, "feedback": "BinaryOp BinaryOp:Number"},
 "attrs": {"chain": [{"phase": "V8.TFTypedLowering", "node": 77, "op": "Float64Mul", "reducer": "TypedOptimization"}, {"phase": "V8.TFBytecodeGraphBuilder", "node": 38, "op": "SpeculativeNumberMultiply", "bytecode": 21}], "edges": ["value", "value"], "inlining": -1, "origin": {"nodeId": 38, "phase": "V8.TFTypedLowering", "reducer": "TypedOptimization"}, "position": 288, "type": "Number"}
}
```

How does the domain know that node 77 came from offset 21? From its **origin chain**, `attrs.chain`. TurboFan records, for every node, the node it was made from and the reducer that made it; the graph builder records the bytecode offset of each node it creates. Following the chain from the last phase back gives the instruction: node 77, a `Float64Mul`, was made by `TypedOptimization` during typed lowering from node 38, which the graph builder made from offset 21, `Mul r1, [3]`. Both inputs of node 77 are node 20, because `zi * zi` multiplies one value by itself. A node whose chain ends nowhere, such as a constant or the graph's start node, has `site: null`.

The chain continues across the switch from TurboFan's graph to Turboshaft. The first Turboshaft phase names the graph node each operation was made from, so Turboshaft's operations have sites too. In `point`'s last Turboshaft phase, every floating-point operation traces back to an arithmetic instruction:

```js
// capture: v8
q.run(point.stages("turboshaft").last().nodes({ op: "FloatBinop" }).select("id", "label", "site.offset", "site.text")).rows
```

```json
[
  {"id": 85, "label": "FloatBinop", "site.offset": 73, "site.text": "Add r4, [9]"},
  {"id": 86, "label": "FloatBinop", "site.offset": 52, "site.text": "Add r4, [5]"},
  {"id": 108, "label": "FloatBinop", "site.offset": 21, "site.text": "Mul r1, [3]"},
  {"id": 109, "label": "FloatBinop", "site.offset": 37, "site.text": "Mul r0, [7]"},
  {"id": 111, "label": "FloatBinop", "site.offset": 24, "site.text": "Add r4, [1]"},
  {"id": 115, "label": "FloatBinop", "site.offset": 61, "site.text": "Mul r4, [10]"},
  {"id": 116, "label": "FloatBinop", "site.offset": 67, "site.text": "Mul r4, [11]"},
  {"id": 117, "label": "FloatBinop", "site.offset": 46, "site.text": "Sub r4, [6]"},
  {"id": 119, "label": "FloatBinop", "site.offset": 73, "site.text": "Add r4, [9]"},
  {"id": 120, "label": "FloatBinop", "site.offset": 52, "site.text": "Add r4, [5]"}
]
```

Two operations trace back to each of the `Add`s at offsets 52 and 73: loop peeling copied the loop's first iteration out of the loop, and these adds survive in both copies.

When TurboFan inlines one function into another, the inlined nodes keep their own function's instructions. `run`'s compile inlined `point`, and the float operations of `run`'s last graph name sites in `point`:

```js
// capture: v8
q.run(runfn.stages("turbofan").last().nodes({ op: /^Float64/ }).select("op", "site.function", "site.offset")).rows.slice(0, 6)
```

```json
[
  {"op": "Float64Add", "site.function": "point", "site.offset": 73},
  {"op": "Float64Add", "site.function": "point", "site.offset": 73},
  {"op": "Float64Mul", "site.function": "point", "site.offset": 67},
  {"op": "Float64Mul", "site.function": "point", "site.offset": 43},
  {"op": "Float64Add", "site.function": "point", "site.offset": 52},
  {"op": "Float64Add", "site.function": "point", "site.offset": 52}
]
```

## 9. Following one instruction through the phases

With sites on every node, "what did TurboFan do with this instruction" is a query. Here are the nodes at `point`'s offset 21, `zi * zi`, after each phase:

```js
// capture: v8
point.stages("turbofan").names().map(name => ({ stage: name, ops: q.run(point.stages("turbofan").at(name).nodes({ site: 21 }).select("op")).rows.map(n => n.op) }))
```

```json
[
  {"stage": "V8.TFBytecodeGraphBuilder", "ops": ["SpeculativeNumberMultiply"]},
  {"stage": "V8.TFInlining", "ops": ["SpeculativeNumberMultiply"]},
  {"stage": "V8.TFEarlyGraphTrimming", "ops": ["SpeculativeNumberMultiply"]},
  {"stage": "V8.TFTyper", "ops": ["SpeculativeNumberMultiply"]},
  {"stage": "V8.TFTypedLowering", "ops": ["NumberMultiply"]},
  {"stage": "V8.TFLoopPeeling", "ops": ["NumberMultiply", "NumberMultiply"]},
  {"stage": "V8.TFLoadElimination", "ops": ["NumberMultiply"]},
  {"stage": "V8.TFEscapeAnalysis", "ops": ["NumberMultiply"]},
  {"stage": "V8.TFSimplifiedLowering", "ops": ["Float64Mul"]},
  {"stage": "V8.TFGenericLowering", "ops": ["Float64Mul"]},
  {"stage": "V8.TFEarlyOptimization", "ops": ["Float64Mul"]}
]
```

The graph builder made a `SpeculativeNumberMultiply`: a multiply that checks its operands against the feedback (`Number`) and deoptimizes if they fail it. Typed lowering, once the typer proved both operands are numbers, made it a `NumberMultiply`: a pure operation, with no check and no effect. Loop peeling copied it, the next phase removed the copy again, and simplified lowering chose a machine representation for it: `Float64Mul`, a multiply of two unboxed doubles.

A join does the same for a set of instructions. Which of `point`'s six multiplies survive load elimination?

```js
// capture: v8
q.run(point.sites().where({ text: /^Mul / }).join(point.stages("turbofan").at("V8.TFLoadElimination").nodes(), { on: "site", as: "after" })
  .select(s => ({ offset: s.offset, text: s.text, line: s.line, after: s.after.map(n => n.op + " #" + n.id) }))).rows
```

```json
[
  {"offset": 15, "text": "Mul r0, [2]", "line": 8, "after": []},
  {"offset": 21, "text": "Mul r1, [3]", "line": 8, "after": ["NumberMultiply #77"]},
  {"offset": 37, "text": "Mul r0, [7]", "line": 9, "after": ["NumberMultiply #79"]},
  {"offset": 43, "text": "Mul r1, [8]", "line": 9, "after": []},
  {"offset": 61, "text": "Mul r4, [10]", "line": 10, "after": ["NumberMultiply #73"]},
  {"offset": 67, "text": "Mul r4, [11]", "line": 10, "after": ["NumberMultiply #74"]}
]
```

Four. The multiplies at offsets 15 (`zr * zr` in the loop condition) and 43 (`zi * zi` in `t`) compute the same values as those at 37 and 21. Once typed lowering had made them pure, the load-elimination phase merged each pair of equal multiplies: its reducers include value numbering (`LoadEliminationPhase` in V8 12.4's `src/compiler/pipeline.cc` registers `ValueNumberingReducer`), so TurboFan computes each product once. `trace-repl help trace-repl-v8`, example 03, follows all six to the last phase, where `2 * zr` at offset 61 has become an add.

## 10. Inline caches and maps

The `probe` program in the same capture exercises property accesses and deoptimizations:

```js
function add(a, b) { return a + b; }
function pt(o) { return o.x + o.y; }
let s = 0;
for (let i = 0; i < 200000; i++) {
  s = add(s, i);
  s += pt({x: i, y: 1});
}
console.log(s);
console.log(add("a", "b"));
```

`pt`'s two property loads each have an inline cache. Events of kind `ic` record their state changes, at the instruction that owns the cache:

```js
// capture: v8
const probe = a.variant("probe")
```

```js
// capture: v8
q.run(probe.function("pt").events("ic").select("type", "site.offset", "site.text", "fromState", "toState", "map", "key")).rows
```

```json
[
  {"type": "LoadIC", "site.offset": 0, "site.text": "GetNamedProperty a0, [0], [1]", "fromState": "UNINITIALIZED", "toState": "MONOMORPHIC", "map": "0xaa910c18171", "key": "x"},
  {"type": "LoadIC", "site.offset": 5, "site.text": "GetNamedProperty a0, [1], [3]", "fromState": "UNINITIALIZED", "toState": "MONOMORPHIC", "map": "0xaa910c18171", "key": "y"}
]
```

Both caches went from `UNINITIALIZED` to `MONOMORPHIC`: every object `pt` saw had one map. Events of kind `map` record how that map was made. The object literal `{x: i, y: 1}` starts from an empty map and transitions twice, adding `x` and then `y`, at offset 31 of the top-level code:

```js
// capture: v8
q.run(probe.events("map").select("type", "function", "site.offset", "from", "to", "name")).rows
```

```json
[
  {"type": "Transition", "function": "(top)", "site.offset": 31, "from": "0x1159328e7e59", "to": "0xaa910c18129", "name": "x"},
  {"type": "Transition", "function": "(top)", "site.offset": 31, "from": "0xaa910c18129", "to": "0xaa910c18171", "name": "y"}
]
```

Joining the caches' `map` with the transitions' `to` connects each load to the transition that made the map it saw. The join is on an address, which is valid only because both sides come from the same run; across two variants it would be refused with `runLocalKey`, as the user guide shows:

```js
// capture: v8
q.run(probe.function("pt").events("ic").join(probe.events("map"), { on: { left: "map", right: "to" }, as: "madeBy" })
  .select(e => ({ key: e.key, map: e.map, madeBy: e.madeBy.map(m => "added " + m.name + " at " + m.site.function + "@" + m.site.offset) }))).rows
```

```json
[
  {"key": "x", "map": "0xaa910c18171", "madeBy": ["added y at (top)@31"]},
  {"key": "y", "map": "0xaa910c18171", "madeBy": ["added y at (top)@31"]}
]
```

An inline-cache or map record is placed at an instruction by its program counter: in an interpreted frame, V8 logs the address of the bytecode array plus the offset, and the array's start comes from its code-creation record. Records whose program counter lies in no function of the program, which are node's own, are not events.

## 11. Deoptimization

`add` is compiled twice, and both compiles are thrown away. Its deopts, with the feedback each compile had read at the failing instruction:

```js
// capture: v8
const add = probe.function("add")
```

```js
// capture: v8
q.run(add.events("deopt").select("compile", "type", "site.offset", "site.text", "reason", "feedbackAtCompile")).rows
```

```json
[
  {"compile": 0, "type": "deopt-eager", "site.offset": 2, "site.text": "Add a0, [0]", "reason": "not a Smi", "feedbackAtCompile": "BinaryOp BinaryOp:SignedSmall"},
  {"compile": 3, "type": "deopt-eager", "site.offset": 2, "site.text": "Add a0, [0]", "reason": "not a Number or Oddball", "feedbackAtCompile": "BinaryOp BinaryOp:Number"}
]
```

Each deopt is explained by its compile's feedback at the instruction it resumed at. The loop calls `add(s, i)` with small integers at first, so compile 0 speculated on `SignedSmall` and deoptimized with "not a Smi" once `s` outgrew a small integer and became a double. Compile 3 speculated on `Number` and deoptimized with "not a Number or Oddball" when `add("a", "b")` passed strings. The site's own `feedback` is the state at the last compile, `BinaryOp:Number`; `feedbackAtCompile` is the state each compile actually read, which is what explains its deopt.

A deopt event cites its evidence twice: `ref` points at the deoptimizer's trace in node's stdout, and `logRef` at the record in `v8.log`. Its `site` is the bytecode offset the deoptimizer resumed at.

## 12. Compiler-toolkit's apps/js beside V8

compiler-toolkit's `apps/js` compiles JavaScript from the same bytecode: it reads node's listing, translates each function into an SSA IR (`ign`), speculates (`tjs`) and lowers to `mid`, the IR its backends compile. Its `stages` command records what each of those steps made of each function, with every op keyed by the bytecode instruction it came from, and the `ctk` domain reads that record. Because both domains compute the same function ids from the same bytecode, a ctk variant joins a v8 variant of the same program on `site`:

```sh
trace-repl capture mandel.js --variant mandel --keep program -o /tmp/mandel
trace-repl capture mandel.js --domain ctk --ctk-js ~/code/compiler-toolkit/apps/js --variant mandel.ctk --into /tmp/mandel
```

```js
// capture: v8+ctk
const v8point = a.variant("mandel").function("point"), ours = a.variant("mandel.ctk").function("point")
```

```js
// capture: v8+ctk
a.variant("mandel.ctk").describe()
```

```json
{
 "compiled": 3,
 "domain": "ctk",
 "events": {"refused": 0},
 "functions": 3,
 "producer": "compiler-toolkit apps/js",
 "program": "mandel-900.js",
 "programSHA256": "f00289a0780773ff663eae1e458279935cd5e6545ba4d3129cb275158581631f",
 "sameProgram": ["mandel"],
 "stages": {"ign": 3, "mid": 12, "tjs": 3},
 "tools": {"compiler-toolkit": "0223a369a5a31d3df388699a0aeaf6a60edd99d3", "node": "v24.18.0", "v8": "12.4.254.21"},
 "v8": "12.4.254.21",
 "variant": "mandel.ctk"
}
```

`sameProgram` lists the variants of the same program text, the precondition of a join; `tools` records the compiler-toolkit revision that compiled it. `apps/js`'s stages of `point` in `mid`:

```js
// capture: v8+ctk
q.run(ours.stages("mid").select("ordinal", "name", "measures.nodes", "measures.sited", "measures.op:call")).rows
```

```json
[
  {"ordinal": 0, "name": "lower", "measures.nodes": 267, "measures.sited": 224, "measures.op:call": 15},
  {"ordinal": 1, "name": "inline", "measures.nodes": 1122, "measures.sited": 1036, "measures.op:call": 65},
  {"ordinal": 2, "name": "simplify", "measures.nodes": 1092, "measures.sited": 1021, "measures.op:call": 65},
  {"ordinal": 3, "name": "gvn", "measures.nodes": 1064, "measures.sited": 995, "measures.op:call": 65}
]
```

`lower` is the function as `apps/js` lowered it from `tjs`; each later stage is one of mid's passes that changed it. Mid's inliner copies the generic arithmetic builtins `point` calls into it, which quadruples it, and the calls left are their slow paths. `sited` counts the ops that carry an instruction. The **work list** puts the two compilers side by side, instruction by instruction: what V8's feedback said, what TurboFan made, and what `apps/js` calls there:

```js
// capture: v8+ctk
q.run(v8point.sites().where({ offset: [8, 15, 21, 24, 43, 61] })
  .join(v8point.stages("turbofan").last().nodes({ op: /^(Float64|Int32|Uint32)/ }), { on: "site", as: "turbofan" })
  .join(ours.stages("mid").at("lower").nodes({ op: "call" }), { on: "site", as: "ours" })
  .select(s => ({ offset: s.offset, text: s.text, feedback: s.feedback.replace(/^\w+ /, ""),
    turbofan: s.turbofan.map(n => n.op), ours: s.ours.map(n => n.label.replace(/^%\d+ = call (\w+).*/, "$1")) }))).rows
```

```json
[
  {"offset": 8, "text": "TestLessThan r2, [0]", "feedback": "CompareOp:SignedSmall", "turbofan": ["Uint32LessThan", "Int32Constant"], "ours": ["GenericLessThan"]},
  {"offset": 15, "text": "Mul r0, [2]", "feedback": "BinaryOp:Number", "turbofan": [], "ours": ["GenericMultiply"]},
  {"offset": 21, "text": "Mul r1, [3]", "feedback": "BinaryOp:Number", "turbofan": ["Float64Mul"], "ours": ["GenericMultiply"]},
  {"offset": 24, "text": "Add r4, [1]", "feedback": "BinaryOp:Number", "turbofan": ["Float64Add"], "ours": ["GenericAdd"]},
  {"offset": 43, "text": "Mul r1, [8]", "feedback": "BinaryOp:Number", "turbofan": [], "ours": ["GenericMultiply"]},
  {"offset": 61, "text": "Mul r4, [10]", "feedback": "BinaryOp:Number", "turbofan": ["Float64Add"], "ours": ["GenericMultiply"]}
]
```

Each row is a decision for `apps/js`:

- Where the feedback said `Number` and TurboFan made a `Float64` operation, `apps/js` calls a generic builtin that checks its operands' types at run time. Those rows are candidates for a speculated double operation.
- Where TurboFan kept no operation (offsets 15 and 43), it computes a product once that `apps/js` computes twice: candidates for value numbering across the speculation.
- At offset 61, TurboFan turned `2 * zr` into `zr + zr`.
- At offset 8, `SignedSmall` feedback became an integer compare (`Uint32LessThan`), not a float one.

`trace-repl help trace-repl-ctk` holds the full work list and two more examples, and compiler-toolkit's `apps/js/docs/trace-repl.md` explains the `stages` file and the recipes an `apps/js` developer uses.

## 13. Limits

- **One V8.** The log, the listing and the Turbolizer JSON are internal formats; the domain reads those of V8 12.4.254.21, node 22.23.5's. Another version needs its parsers checked on new captures.
- **Observing changes the run.** Tracing turns off concurrent recompilation, so compiles happen on the main thread, and it can move when feedback vectors are allocated. A capture says what V8 did in this run; time a program without these flags.
- **Run-local values.** Addresses, maps, code objects and optimization ids name things inside one run. Joins on them across variants are refused; joins on `site` are not.
- **Feedback slots.** Which operand of an instruction is its feedback slot comes from a table of V8 12.4's bytecodes; a test checks that every slot the table names exists in the logged vectors with a fitting kind.
- **Turboshaft origins** are followed through the input graph of the phase they name. This was checked on `point`, where every float operation reaches an arithmetic instruction, not proven for every phase V8 may run.

## Key points

- Every V8 record the domain reads is placed at a bytecode instruction, and a site key (`point#55160ecf8fad@21`) names that instruction by content, so it is the same in every run and in compiler-toolkit's records.
- Feedback is what TurboFan speculates on; `feedback` events show what each compile read, and `feedbackAtCompile` on a deopt shows the speculation that failed.
- TurboFan's phases are stages of the `turbofan` and `turboshaft` tracks; `codegen` stages are text, and their nodes are `unsupported`.
- Every graph node's `site` comes from its origin chain, which crosses inlining (an inlined node names its own function's instruction) and the switch to Turboshaft.
- Inline caches and map transitions are events at their instructions; joining them on addresses is valid within one run only.
- A ctk variant of the same program joins a v8 variant on `site`, which turns "what does V8 do that we do not" into one query per instruction.

## Troubleshooting

| Problem | Cause | Solution |
| --- | --- | --- |
| `capture` refuses node | Its V8 is not 12.4.254.21. | Install node 22.23.5 (compiler-toolkit's `apps/js` installs it under `~/.cache/ctk-js/`), or pass `--node`. |
| A function has no `turbofan` stages (`absent`, `notCompiled`) | TurboFan never compiled it in this run, or `--turbo-filter` left it out. | Check `fn.describe().codes`; run the program longer, or capture with `--turbo-filter='*'`. |
| A kind of event answers `unavailable` | The run was captured without its flag (`--v8-flags=--no-log-ic`). | `v.describe().unavailable` names the kind and the flag; capture again without turning it off. |
| `[unknownCompile]` | The function has no compile with that optimization id. | `fn.describe().compiles` lists them. |
| `nodes()` on a `codegen` stage is `unsupported` (`textStage`) | Schedules, instruction sequences and disassembly are text. | Read them with `.text()`. |
| `[runLocalKey]` on a join | The key is an address or id, meaningful in one run only. | Join on `site`, or within one variant. |
| `[notInDomain]` | A v8 shorthand (`ics`, `deopts`, `compiles`) on an LLVM handle, or `passes()`/`remarks()` on a v8 handle. | Use the grammar's form, which the error names. |
| A ctk join finds nothing | The two variants are not of the same program text, so their keys differ. | `a.variant(ctk).describe().sameProgram` must name the v8 variant; capture both from the same file. |

## See Also

- `trace-repl help trace-repl-user-guide`: sessions, plans, the grammar, statuses, jobs and results.
- `trace-repl help trace-repl-v8`: every flag a v8 capture passes to node, every field of sites, stages, nodes and events, and seven example scripts with their outputs.
- `trace-repl help trace-repl-ctk`: the ctk domain's capture, fields and three examples, including the full work list.
- `trace-repl help trace-repl-llvm-guide`: the same grammar over clang, opt and llc.
- compiler-toolkit's `apps/js/docs/trace-repl.md`: trace-repl from an `apps/js` developer's side.
