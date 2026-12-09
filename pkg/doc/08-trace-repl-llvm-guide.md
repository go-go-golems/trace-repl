---
Title: "The LLVM Domain: What Each Pass of opt and llc Did to a Function"
Slug: "trace-repl-llvm-guide"
Short: "How trace-repl records clang's pipeline (a print of the function after every pass of opt and llc, and the optimization remarks), what its stages, nodes, sites and events are, how to tell which pass changed what, and the PicoCalc workbench built on it."
Topics:
- trace-repl
- llvm
- compiler-evidence
- capture
Commands:
- capture
- serve
- passes
- remarks
- compare
- functions
Flags:
- function
- target
- level
- print
- module-scope
- debug-lines
- picocalc
IsTopLevel: true
IsTemplate: false
ShowPerDefault: true
SectionType: Tutorial
---

This guide explains what the `llvm` domain records of a compiler run and how to read it. LLVM's optimizer can print a function after every pass it runs, and that print is the most direct evidence there is of what a pass did: the function before, the function after, and nothing in between. The domain turns those prints into the grammar of `trace-repl help trace-repl-user-guide`: each print is a **stage**, each IR instruction a **node**, each source location a **site**, and each optimization remark an **event**. By the end you should be able to capture a C file or an LLVM module, find the pass that changed a function in the way you care about, read the function before and after it, and know which of its prints cannot be measured and why.

The cells run against the `sum` capture, `pkg/tracearchive/testdata/capture-sum`, and `pkg/doc`'s tests check every output shown after a cell. The capture holds `examples/capture/sum.c` compiled at `-O2` for x86-64 and wasm32:

```c
static int square(int x) { return x * x; }

int sum_squares(const int *a, int n) {
  int s = 0;
  for (int i = 0; i < n; i++)
    s += square(a[i]);
  return s;
}
```

The last chapter describes the PicoCalc workbench, the plugin trace-repl was first built for. Its outputs come from the PicoCalc captures of the ds-js-os repository, which this repository does not hold, so they are quoted, not checked here.

## 1. What LLVM prints, and why that is enough

clang compiles C in three steps, and a capture runs each step as its own process so that it can watch the two that optimize:

```text
 sum.c --clang -O2 -Xclang -disable-llvm-passes--> initial.ll   (the front end's IR, no pass has run)
       --opt -passes=default<O2> -print-after-all--> final.ll    (middle end: 118 prints of sum_squares)
       --llc -O2 -print-after-all-->                 final.s     (backend: 119 prints)
```

The front end runs with LLVM's passes disabled, so `initial.ll` is the IR exactly as clang produced it, carrying the `-O2` attributes but none of its transformations. `opt` then runs the `-O2` pipeline of the new pass manager, `llvm-dis` turns its bitcode into `final.ll`, and `llc` runs the code generator. Each of them takes `-print-after-all` (print the IR after every pass), `-filter-print-funcs` (only the functions named with `-f`), and `-pass-remarks-output` (write every optimization remark as YAML). A variant records the commands it ran:

```js
// capture: sum
const run = a.variant("x86_64-o2"), fn = run.function("sum_squares")
```

```js
// capture: sum
run.describe().capture.steps.map(s => s.name + ": " + s.command.join(" "))
```

```json
[
  "frontend: clang-18 --target=x86_64-unknown-linux-gnu -O2 -Xclang -disable-llvm-passes -fno-discard-value-names -S -emit-llvm sum.c -o input-0.ll",
  "middle: opt-18 -passes=default<O2> -print-after-all -filter-print-funcs=sum_squares -pass-remarks-output=middle-remarks.yaml raw.ll -o final.bc",
  "disassemble: llvm-dis-18 final.bc -o final.ll",
  "backend: llc-18 -O2 -print-after-all -filter-print-funcs=sum_squares -pass-remarks-output=backend-remarks.yaml final.bc -o final.s"
]
```

Why is a print after every pass enough evidence? Because a pass in LLVM is a function from IR to IR, and the print before it and the print after it are that function's input and output. Whatever a pass did to `sum_squares` is the difference between two consecutive prints. trace-repl adds no instrumentation to the compiler; it reads what the compiler already says about itself, in the order it said it.

## 2. Capturing a program

`trace-repl capture` runs the three steps for each target and level, and stores each variant's prints, remarks and modules, compressed and digested:

```sh
trace-repl capture sum.c -f sum_squares -t x86_64 -t wasm32 -o /tmp/sum        # two variants, -O2
trace-repl capture kernel.ll -f kernel -O3 -t riscv32 -o /tmp/kernel             # an LLVM module, -O3
trace-repl capture sum.c -f sum_squares -O2 --debug-lines --into /tmp/sum --variant x86_64-o2-g
```

The options that change what is recorded:

| Option | Effect |
| --- | --- |
| `-f NAME` | Print only this function. Without it every function prints after every pass, which is enormous for a large file. |
| `-t T`, `-O L` | One variant per target (`x86_64`, `wasm32`, `riscv32`, or a triple) and level (`O1` to `Oz`). |
| `--print changed` | Print only the passes that changed the function. The capture is smaller; passes that did nothing leave no trace. |
| `--module-scope` | Loop passes print the whole module instead of one loop, so their changes are attributed exactly (chapter 4). For small inputs only. |
| `--debug-lines` | Compile with line tables, so the IR and the remarks carry source locations, which become sites (chapter 8). |

`trace-repl help trace-repl-capture` lists every option, the capture's file layout, and measurements of a huge function (SQLite's `sqlite3VdbeExec`, 209 MB of prints in opt).

## 3. Stages: one print per pass

A function's **stages** in a track are its prints in that track, in order: track `middle` is opt's stream, track `backend` is llc's. A stage row has the grammar's fields and the domain's own:

```js
// capture: sum
q.run(fn.stages("middle").at("LoopVectorizePass"))
```

```json
{
 "track": "middle",
 "compile": null,
 "ordinal": 89,
 "name": "LoopVectorizePass",
 "changed": true,
 "measures": {"nodes": 46, "blocks": 9, "calls": 0, "intrinsics": 1, "vector": 10, "lines": 66, "op:add": 8, "op:br": 8, "op:call": 1, "op:getelementptr": 5, "op:icmp": 5, "op:load": 3, "op:mul": 3, "op:phi": 9, "op:ret": 1, "op:sub": 1, "op:urem": 1, "op:zext": 1},
 "delta": {"blocks": 4, "instructions": 29, "intrinsics": 1, "lines": 37, "op:add": 6, "op:br": 4, "op:call": 1, "op:getelementptr": 4, "op:icmp": 3, "op:load": 2, "op:mul": 2, "op:phi": 5, "op:sub": 1, "op:urem": 1, "vector": 10},
 "ref": {"variant": "x86_64-o2", "phase": "middle", "streamSHA": "13ec22a5d9ad3dd85925dfd1a1a0d2ab5a30bfafb00fc27b444af99d85103b69", "ordinal": 89, "start": 103015, "end": 106360},
 "variant": "x86_64-o2",
 "function": "sum_squares",
 "pass": "LoopVectorizePass",
 "header": "IR Dump After LoopVectorizePass on sum_squares",
 "printed": true,
 "first": false,
 "loopPasses": [],
 "scope": {"kind": "function", "function": "sum_squares"}
}
```

Read it from the top. `ordinal` 89 is the print's position in opt's stream, counted from 0; filtering never renumbers it, so it can be cited. `measures` are the counts the host computed from the print: `nodes` (instructions), `blocks`, `calls`, `vector` (instructions with a vector type) and one `op:NAME` per opcode; `delta` is what moved since the previous print. `ref` is the citation: the stream's SHA-256 and the byte range of this print in it, bytes the service verified at startup. `header` is opt's own line, and `scope` says what the print covers.

A print is not always a whole function, and the next chapter is about the prints that are not.

## 4. Print scopes and loop fragments

opt's pass manager runs passes at four granularities, and each prints at its own:

| Scope | Printed by | What the print holds |
| --- | --- | --- |
| `module` | module passes (`GlobalOptPass`, `IPSCCPPass`, ...) | every function of the module that `-filter-print-funcs` lets through |
| `cgscc` | call-graph passes (`InlinerPass`, `PostOrderFunctionAttrsPass`, ...) | the functions of one strongly connected component of the call graph |
| `function` | function passes (`SROAPass`, `InstCombinePass`, `LoopVectorizePass`, ...) | one function |
| `loop` | loop passes (`LICMPass`, `LoopRotatePass`, `IndVarSimplifyPass`, ...) | one loop: its preheader, its blocks and its exits |

`sum_squares`' 118 middle-end stages, by scope:

```js
// capture: sum
q.run(fn.stages("middle")).rows.reduce((n, s) => (n[s.scope.kind] = (n[s.scope.kind] ?? 0) + 1, n), {})
```

```json
{"module": 23, "function": 75, "cgscc": 5, "loop": 15}
```

Loop prints need care. A loop pass prints only the loop it ran on, and its header names only the loop's header block, not the function that owns it:

```js
// capture: sum
q.run(fn.stages("middle").at("LICMPass").text()).text.split("\n").slice(0, 8)
```

```json
[
  "; *** IR Dump After LICMPass on for.cond ***",
  "",
  "; Preheader:",
  "entry:",
  "  br label %for.cond",
  "",
  "; Loop:",
  "for.cond:                                         ; preds = %for.body, %entry"
]
```

The service does not guess an owner. A loop stage's `scope.function` is `null`; every function's track keeps it, because it might belong to any of them; and `scope.ownerHint` names the nearest earlier print of a single function, labelled as a tentative hint. A whole-function measurement of a loop print is `unavailable`, with reason `loopFragment`:

```js
// capture: sum
q.run(q.count(q.nodes({ op: "load" })).at(fn.stages("middle").at("LICMPass")))
```

```json
{
 "kind": "measurement",
 "metric": "q.count(q.nodes({ op: \"load\" }))",
 "definition": "nodes({ op: \"load\" }).count",
 "unit": "static instruction sites",
 "valueType": "count",
 "stage": {"track": "middle", "compile": null, "ordinal": 39, "name": "LICMPass", "ref": {"variant": "x86_64-o2", "phase": "middle", "streamSHA": "13ec22a5d9ad3dd85925dfd1a1a0d2ab5a30bfafb00fc27b444af99d85103b69", "ordinal": 39, "start": 42119, "end": 42992}},
 "status": "unavailable",
 "value": null,
 "reason": "loopFragment",
 "why": "the print is a loop fragment; whole-function metrics need a function or module print"
}
```

This is the price of reading what the compiler prints rather than instrumenting it. A loop pass that hoists a load out of the loop changes the function, but the evidence of the change appears only in the next whole-function print. That print's `loopPasses` lists the loop passes that ran since the previous whole-function print, so a reader knows its delta is theirs as well:

```js
// capture: sum
q.run(fn.stages("middle").where(s => s.loopPasses.length > 0).select("ordinal", "name", "loopPasses", "delta")).rows
```

```json
[
  {"ordinal": 43, "name": "SimplifyCFGPass", "loopPasses": ["LoopInstSimplifyPass", "LoopSimplifyCFGPass", "LICMPass", "LoopRotatePass", "SimpleLoopUnswitchPass"], "delta": {"blocks": -1, "lines": -2, "op:br": -1, "op:icmp": 1}},
  {"ordinal": 51, "name": "SROAPass", "loopPasses": ["LoopIdiomRecognizePass", "IndVarSimplifyPass", "LoopDeletionPass", "LoopFullUnrollPass"], "delta": {}},
  {"ordinal": 67, "name": "CoroElidePass", "loopPasses": ["LICMPass"], "delta": {}},
  {"ordinal": 87, "name": "LoopDistributePass", "loopPasses": ["LoopRotatePass", "LoopDeletionPass"], "delta": {}},
  {"ordinal": 106, "name": "AlignmentFromAssumptionsPass", "loopPasses": ["LICMPass"], "delta": {}}
]
```

The `SimplifyCFGPass` print at ordinal 43 shows one block and one branch fewer and one compare more, but five loop passes ran before it. Among them, `LoopRotatePass` moved the loop's exit test from the top of the loop to its bottom (its print shows the loop now entered at `for.body` and ending in `icmp slt i32 %inc, %n`) and put a copy of the test before the loop as a guard, which accounts for the extra compare. When attribution between loop passes matters, capture a small reproducer with `--module-scope`, which makes every loop pass print the whole module.

## 5. Which pass changed what

Two routes lead to the same answer. The grammar's route measures a metric at every stage (`trace-repl help trace-repl-user-guide`, chapter 9). The host's route is faster on huge functions, because it computes per-pass summaries in Go once, when a function is first asked about: `fn.passes(track)` lists every print with its measures and delta, and `fn.passTotals(track)` sums them per pass name:

```js
// capture: sum
fn.passTotals("middle").filter(r => r.changed > 0 && r.delta.instructions).map(r => ({ pass: r.pass, runs: r.runs, changed: r.changed, instructions: r.delta.instructions, ordinals: r.ordinals }))
```

```json
[
  {"pass": "SimplifyCFGPass", "runs": 8, "changed": 5, "instructions": -11, "ordinals": [5, 43, 68, 93, 111]},
  {"pass": "SROAPass", "runs": 4, "changed": 2, "instructions": -19, "ordinals": [6, 51]},
  {"pass": "InstCombinePass", "runs": 8, "changed": 6, "instructions": -8, "ordinals": [13, 28, 44, 57, 92, 101]},
  {"pass": "JumpThreadingPass", "runs": 2, "changed": 1, "instructions": -1, "ordinals": [58]},
  {"pass": "LoopSimplifyPass", "runs": 5, "changed": 3, "instructions": 4, "ordinals": [45, 64, 83]},
  {"pass": "LCSSAPass", "runs": 5, "changed": 5, "instructions": 7, "ordinals": [36, 46, 65, 84, 103]},
  {"pass": "GVNPass", "runs": 1, "changed": 1, "instructions": -1, "ordinals": [54]},
  {"pass": "LoopVectorizePass", "runs": 1, "changed": 1, "instructions": 29, "ordinals": [89]},
  {"pass": "LoopLoadEliminationPass", "runs": 1, "changed": 1, "instructions": 1, "ordinals": [91]},
  {"pass": "LoopUnrollPass", "runs": 1, "changed": 1, "instructions": 7, "ordinals": [97]},
  {"pass": "InstSimplifyPass", "runs": 1, "changed": 1, "instructions": -3, "ordinals": [108]}
]
```

`runs` counts the pass's prints and `changed` those that changed the function; `ordinals` are the prints that changed it, ready to read. `mixed` (not shown) counts changed prints whose delta also includes loop passes. The shell has the same summaries, as Glazed tables:

```sh
trace-repl passes -a /tmp/sum --variant x86_64-o2 -f sum_squares --output-fields ordinal,pass,instructions,delta
trace-repl passes -a /tmp/sum --variant x86_64-o2 -f sum_squares --by-pass
```

A pass "changed" the function when its print differs from the previous print of the function in the same stream. The printer's numbering of metadata (`!12`) and attribute groups (`#3`) is ignored, because it differs between module and function prints of the same IR.

## 6. Nodes, states and metrics

A **node** of an LLVM stage is one IR instruction: `id` is its position in the print, `op` its opcode, `label` its text, `inputs` its operands, and `attrs` its line, block and result name. `q.count(q.nodes(spec))` counts nodes in any domain. The LLVM domain also has a richer selector, `q.ir.instructions()`, whose filters understand IR: `opcode`, `resultType`, `pointer`, `operand`. A metric built from it returns **witnesses**, the lines it counted, so the reader can check the number by eye. The loads of `sum_squares` just before SROA:

```js
// capture: sum
q.run(q.ir.instructions().opcode("load").count().at(fn.stages("middle").at(5))).witnesses.map(w => w.block + ": " + w.text)
```

```json
[
  "for.cond: %0 = load i32, ptr %i, align 4, !tbaa !9",
  "for.cond: %1 = load i32, ptr %n.addr, align 4, !tbaa !9",
  "for.cond.cleanup: %2 = load i32, ptr %s, align 4, !tbaa !9",
  "for.body: %3 = load ptr, ptr %a.addr, align 8, !tbaa !5",
  "for.body: %4 = load i32, ptr %i, align 4, !tbaa !9",
  "for.body: %5 = load i32, ptr %arrayidx, align 4, !tbaa !9",
  "for.body: %6 = load i32, ptr %s, align 4, !tbaa !9",
  "for.body: %7 = load i32, ptr %i, align 4, !tbaa !9"
]
```

Seven of the eight loads read stack slots: `%i`, `%n.addr`, `%s` and `%a.addr` are the `alloca`s clang creates for every local variable and parameter. Only `%arrayidx` is a load of the program's data. SROA promotes the slots to SSA values, which is why it removes seven loads and keeps one.

A **state** is the function at one point of a track: `fn.timeline(track).at(ordinal).after` is the print an event wrote, and `.before` the previous print of the same function. Evaluating a state reports its coverage, its size and its arguments, and `state.instructions()` starts a selector bound to it whose `.uses()` follows def-use edges inside the print:

```js
// capture: sum
q.run(fn.timeline("middle").at(6).after.instructions().opcode("load").uses()).rows.map(u => u.def.text + "  →  " + u.user.text)
```

```json
["%0 = load i32, ptr %arrayidx, align 4, !tbaa !5  →  %call = call i32 @square(i32 noundef %0)"]
```

After SROA, the one load feeds the call of `square`, which the inliner will replace at ordinal 19 (`op:call -1, op:mul +1`).

Printed names are not identities. Passes rename values freely, and `%0` in one print and `%0` in the next can be different values. A filter that needs a particular value takes a handle that is resolved again in every print: `fn.argument(0)` is the function's first argument in whatever name each print gives it, and `q.ir.instructions().opcode("load").pointer(fn.argument(0))` counts loads whose pointer operand is that argument. (In `sum_squares` there are none: every access to `a` goes through a `getelementptr`.) The service refuses printed names such as `"%a"` as pointers, because a count keyed on them would silently change meaning from print to print.

The IR parser recognizes labels, `#dbg_*` records and the full instruction set in opaque-pointer form. A line it does not recognize makes the whole print `unsupported`; a partial count is never returned.

## 7. The backend

llc's prints follow the same rules with two differences. Its passes are those of the legacy pass manager, named by their command-line names (`pre-isel-intrinsic-lowering`, `greedy`, `virtregrewriter`), and after instruction selection the prints are machine functions, not IR. Machine-function properties are booleans the code generator tracks, and `q.machine.property(name)` reads them. `NoVRegs` becomes true when no virtual registers remain, which marks the end of register allocation:

```js
// capture: sum
q.run(fn.stages("backend").measure(q.machine.property("NoVRegs")).changes().where({ status: "known" }).where(c => c.before !== c.after).select("ordinal", "stage", "before", "after")).rows
```

```json
[{"ordinal": 77, "stage": "virtregrewriter", "before": false, "after": true}]
```

Metrics over machine instructions (spills, copies, MIR opcodes) are `unsupported` in this release: there is no MIR parser yet, and `q.capabilities()` says so.

## 8. Remarks as events

Passes explain some of their decisions in **remarks**: `passed` when they did something (inlined a call, vectorized a loop), `missed` when they tried and did not, and `analysis` for facts they computed (stack size, instruction mix). A capture keeps each function's remarks from both tools, and `fn.remarks(filter)` lists them:

```js
// capture: sum
fn.remarks().filter(r => r.kind !== "analysis").map(r => r.kind + " " + r.pass + " " + r.name + ": " + r.message)
```

```json
[
  "passed inline Inlined: 'square' inlined into 'sum_squares' with (cost=-15030, threshold=337)",
  "passed loop-vectorize Vectorized: vectorized loop (vectorization width: 4, interleaved count: 2)",
  "missed slp-vectorizer NotPossible: Cannot SLP vectorize list: vectorization was impossible with available vectorization factors",
  "missed regalloc SpillReloadCopies: 2 virtual registers copies 6.250000e-01 total copies cost generated in function"
]
```

The same remarks are events of kind `remark` in the grammar, whose `type` is the remark's kind and whose `ref` cites the remarks file and the entry's position in it. Remarks explain differences between targets. The x86-64 pipeline vectorized the loop; on wasm32 the vectorizer said why it did not:

```js
// capture: sum
q.run(a.variant("wasm32-o2").function("sum_squares").events("remark").where({ pass: "loop-vectorize" }).select("type", "name", "message")).rows
```

```json
[
  {"type": "missed", "name": "VectorizationNotBeneficial", "message": "the cost-model indicates that vectorization is not beneficial"},
  {"type": "missed", "name": "InterleavingNotBeneficial", "message": "the cost-model indicates that interleaving is not beneficial"}
]
```

Remarks carry no ordinal, so the domain matches them to a print by pass name: `q.run(run.remarks().forEvent(event))` returns the remarks of the pass that printed that event, on that function. A remark's site is its source location, which exists only in a capture made with `--debug-lines`; without it, `site` is `null` and `fn.sites()` answers `unavailable`.

## 9. Comparing targets, levels and versions

Two variants of one function, pass by pass, answer "what did one pipeline do that the other did not". `a.comparePasses` lines up the passes that changed the function on either side:

```js
// capture: sum
a.comparePasses({ left: "x86_64-o2", right: "wasm32-o2", function: "sum_squares" }).filter(r => r.only !== "both").map(r => ({ pass: r.pass, only: r.only, instructions: r.left && r.left.delta.instructions }))
```

```json
[
  {"pass": "TailCallElimPass", "only": "left"},
  {"pass": "LoopVectorizePass", "only": "left", "instructions": 29},
  {"pass": "LoopLoadEliminationPass", "only": "left", "instructions": 1}
]
```

The loop vectorizer acted on x86-64 only, and so did the loop-load elimination that follows it. The shell form compares two captures as well, for a change of source or compiler version:

```sh
trace-repl compare -a /tmp/sum --left x86_64-o2 --right wasm32-o2 -f sum_squares
trace-repl compare -a /tmp/before --right-archive /tmp/after --left x86_64-o2 --right x86_64-o2 -f sum_squares
trace-repl compare -a /tmp/sum --left x86_64-o2 --right wasm32-o2 -f sum_squares --remarks
```

`a.compareRemarks({left, right, function})` counts remarks by kind, pass and name on both sides, largest difference first.

## 10. The PicoCalc workbench

trace-repl was first built for the PicoCalc Typed compiler in the ds-js-os repository, which compiles a typed subset of JavaScript to RV32 for an ESP32-P4. Its LLVM captures were the C reference the Typed compiler was measured against, and the plugin that served that work is still here: `serve --picocalc` installs four more globals, which read the ds-js-os checkout given as `--repo`. Its 25 example scripts are in `examples/picocalc/`, and `trace-repl help trace-repl-query-examples` shows each with its output. The outputs in this chapter come from the `PICOCALC-ROW-IR` capture and the studies beside it in ds-js-os; this repository's tests check them only when `TRACE_REPL_PICOCALC_ROOT` names a ds-js-os checkout.

```sh
trace-repl serve --picocalc \
  --archive ttmp/2026/11/21/PICOCALC-ROW-IR--trace-the-ray-row-through-gcc-and-llvm-optimization-passes \
  --device-study ttmp/2026/11/21/PICOCALC-PIE-LOOPS--infer-and-lower-packed-loop-regions-in-unchanged-typed-programs
```

**The evidence.** `PICOCALC-ROW-IR` holds the ray tracer's row code in three variants: `checked` keeps the bounds checks, `unchecked` drops them, and `firmware` is the whole firmware build. Their middle-end streams hold 195, 195 and 2,061 prints. The running example of that work is `row` in the checked variant: its middle track has 144 stages. A metric over its loads through the row pointer finds the one pass that changed them:

```js
const row = a.variant("checked").function("row")
const loads = q.ir.instructions().opcode("load").resultType("i32").pointer(row.argument(0)).count()
q.run(row.stages("middle").measure(loads).changes().where(c => c.status === "known" && c.delta !== 0)
  .select("ordinal", "stage", "before", "after", "delta")).rows
// [{ordinal: 74, stage: "EarlyCSEPass", before: 11, after: 6, delta: -5}]
```

EarlyCSE at ordinal 74 merged five redundant loads of the same field. Its witnesses show what remains: loads through `%work` that feed `icmp ugt i32 %0, 16`, the row's bounds checks.

**Dynamic totals and their units.** Prints say what code exists, not how often it runs. Executed work comes from `profiles`, which holds totals per **arm** (one compiled program), summed over a workload (`opening-160-rows`) inside a region (`row`):

| Arm | executed instructions | direct stack loads |
| --- | ---: | ---: |
| `checked-gcc` | 1,136,142 | 1,120 |
| `checked-llc` | 1,233,611 | 320 |
| `checked-llc-nolsr` | 1,275,560 | 0 |
| `typed-stock` | 3,608,697 | 936,328 |
| `typed-pie` | 3,131,435 | 729,553 |

For C arms these are QEMU guest instructions inside the row symbol; for Typed arms, RV32 interpreter steps. Neither is cycles or board time, and the unit of every result says so. Comparisons check that their two sides measure the same thing:

```js
const t = arm => profiles.arm(arm).region("row").workload("opening-160-rows").total("instructions")
q.run(q.compare(t("checked-llc-nolsr"), t("checked-llc"))
  .matchOn("workload", "region", "checkedContract", "unit").percentChange({ denominator: "before" }))
// delta -41,949 executed guest instructions, percent -3.29 (denominator 1,275,560)
```

Loop strength reduction removes 3.3% of the checked row's executed instructions under llc. Had the sides differed in any `matchOn` key, the comparison would be `incomparable` with a `null` delta. `q.add(t1, t2)` sums disjoint categories of one dimension (stack loads and stack stores) and refuses different units (`incompatibleUnits`) or overlapping totals (`doubleCount`).

**Device time and SIMD decisions.** `hardware.pairs(baseline, candidate, phase)` returns within-block paired ESP32-P4 timings in microseconds and `hardware.loads(treatment)` on-device cold-compile costs, from `--device-study`. `simd.executions(decision, trace, role)` joins the compiler's SIMD decisions to complete per-PC execution counts, from `--simd-study`, and refuses a decision and a trace of different images. Each exists only when its study is mounted; without it, data calls fail with `missingDeviceStudy` or `missingSIMDStudy`, and no call turns an emulator count into a device time.

**The compiler at a revision.** `compiler.at(rev)` loads the Typed compiler's files at a git revision into the session, and `compiler.at("worktree")` from disk. Several revisions coexist, each in its own scope. `rv32` is the RV32 reference interpreter in Go, about 50 ms per opening frame. Example 17 compiles the ray tracer at `04b0854` and at the working tree and runs both frames:

| Revision | image bytes | frame steps | output digest |
| --- | ---: | ---: | --- |
| `04b0854` | 11,600 | 3,399,939 | `b3c26cc8` |
| worktree | 11,544 | 3,239,635 | `b3c26cc8` |

The equal digests show the two programs render the same frame; the working-tree compiler executes 4.7% fewer instructions for it. `typedRv32.compile` also accepts `observeTape(name, phase, code)` and `observePlan(name, plan)`, which see each function's tape after every transform and its operand-location plan. Example 19, a job, compiles the ray tracer under all five policies and runs each frame:

| Policy | frame steps | image bytes | host compile |
| --- | ---: | ---: | ---: |
| `stock` | 15,532,634 | 9,564 | 40 ms |
| `balanced` | 5,578,770 | 8,048 | 101 ms |
| `kernel` | 3,239,635 | 11,544 | 220 ms |

**Renames.** In `PICOCALC-SHADOW-LLVM`, `kernel` takes over the body of its alias `checked_shadow` at GlobalOpt. `run.renames()` lists such renames, and `timeline(track, {follow: true})` uses each earlier name before its rename, with rows that say which name they measured.

## Key points

- A capture runs clang's front end with no passes, then opt and llc with `-print-after-all`, `-filter-print-funcs` and remarks; whatever a pass did to a function is the difference between two consecutive prints.
- A stage's `ordinal` is its position in the stream and its `ref` the verified byte range of its print; both can be cited.
- Loop passes print one loop. Their stages have no owner, whole-function measurements of them are `unavailable` (`loopFragment`), and the next whole-function print lists them in `loopPasses`. `--module-scope` attributes them exactly on small inputs.
- `fn.passes()` and `fn.passTotals()` are the fast host route to per-pass changes; `stages().measure().changes()` is the grammar's route and works with any metric.
- Witnesses are the lines a metric counted. Value handles such as `fn.argument(0)` are resolved again in every print; printed names are refused.
- Remarks are events of kind `remark`; sites need `--debug-lines`.
- The PicoCalc workbench (`serve --picocalc`) adds dynamic totals, device timings, SIMD joins and the Typed compiler at any revision, each with its own units.

## Troubleshooting

| Problem | Cause | Solution |
| --- | --- | --- |
| A measurement is `unavailable` with reason `loopFragment` | The stage is a loop pass's print of one loop. | Measure the next whole-function stage and read its `loopPasses`, or capture a reproducer with `--module-scope`. |
| A change row lists `loopPasses` and looks too large | Loop passes ran between two whole-function prints. | As above; the delta is theirs as well. |
| `fn.sites()` is `unavailable` (`missingDebugLocations`) | The capture was made without debug information. | Capture with `--debug-lines`. |
| `[unknownStage]` for a pass name | The pass never printed this function, or its name differs (`LICMPass`, not `licm`). | `fn.stages(track).names()` lists the names. |
| A print is `unsupported` | The IR parser met a line it does not know. | Report the line; no partial count is returned. |
| Plans over a huge function hit the cell deadline | Parsing every print in JavaScript is slow on prints of a megabyte. | Use `fn.passes()` (host code), or run the plan as a job. |
| `missingDeviceStudy`, `missingSIMDStudy` | `serve` was started without that study. | Restart with `--device-study DIR` or `--simd-study FILE`. |

## See Also

- `trace-repl help trace-repl-user-guide`: sessions, plans, the grammar, statuses, jobs and results.
- `trace-repl help trace-repl-capture`: every capture option, the capture format, huge functions, and the eight examples in `examples/capture/`.
- `trace-repl help trace-repl-query-examples`: the 25 PicoCalc scripts with their outputs.
- `trace-repl help trace-repl-js-api`: the reference for `a`, timelines, states, instruction selectors, machine properties, `profiles` and the PicoCalc globals.
- `trace-repl help trace-repl-v8-guide`: the same grammar over V8.
