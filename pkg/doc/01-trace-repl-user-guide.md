---
Title: "Trace REPL User Guide"
Slug: "trace-repl-user-guide"
Short: "What trace-repl records of a compiler's run, how a persistent JavaScript session asks questions of it in one grammar for every compiler, and how to tell a measured answer from a missing one."
Topics:
- trace-repl
- compiler-evidence
- javascript
Commands:
- capture
- serve
- open
- eval
- job
- close
- sessions
- results
- info
Flags:
- archive
- session
- code
- job
- arg
- into
IsTopLevel: true
IsTemplate: false
ShowPerDefault: true
SectionType: Tutorial
---

`trace-repl` answers questions about what a compiler did to a program, and it answers them with evidence. It has two halves. `trace-repl capture` runs a compiler once with every trace the compiler can print turned on and stores what it printed, with a digest for every byte. `trace-repl serve` loads such a capture, verifies it, and gives each user a persistent JavaScript session in which one query grammar asks questions of it: what each pass or phase did to a function, which source instruction an operation came from, why code was thrown away, and how two runs differ.

Three compilers are read today, each by a **domain**: `llvm` reads clang, opt and llc; `v8` reads V8, the JavaScript engine of node; and `ctk` reads compiler-toolkit's `apps/js`, a JavaScript compiler that starts from V8's bytecode. This guide covers what the domains share: captures, sessions, the grammar, and the rules that keep an answer honest. Two companion guides cover each domain's evidence in its own terms:

- `trace-repl help trace-repl-llvm-guide`: opt's and llc's passes, IR metrics, remarks, and the PicoCalc workbench.
- `trace-repl help trace-repl-v8-guide`: V8's bytecode, feedback, TurboFan's phases, inline caches and deopts, and the join with compiler-toolkit.

## How to read this guide

The guide is built on cells you can send to a session yourself. Each code block that begins with a `// capture:` line is a cell, and the line names the capture it runs against. All three are in the repository:

| Name | Capture | What it holds |
| --- | --- | --- |
| `sum` | `pkg/tracearchive/testdata/capture-sum` | `examples/capture/sum.c` compiled by clang 18 at `-O2` for x86-64 and wasm32, printing `sum_squares` after every pass. It is what `trace-repl capture sum.c -f sum_squares -t x86_64 -t wasm32 -o DIR` makes. |
| `v8` | `pkg/v8/testdata/capture-v8` | Two JavaScript programs run under node 22.23.5: `mandel` (a Mandelbrot kernel) and `probe` (a small program that deoptimizes). Its `README.md` gives the two commands that made it. |
| `v8+ctk` | `capture-v8` with `pkg/ctk/testdata/capture-ctk` added | The same `mandel` program also compiled by compiler-toolkit's `apps/js`, as `capture --domain ctk --into` adds it to a capture. |

The cells of one capture run in the order they appear, in one session, so a later cell uses the names an earlier cell declared. A JSON block after a cell is the cell's value as the service returns it. `pkg/doc`'s tests run every cell against these captures and compare each value with the JSON shown, so the outputs on this page are what the code answers, not what it once answered.

## 1. What a question about a compiler needs

A question about compiler output rarely ends with its first query. You ask which pass removed the loads of a loop, then what the function looked like just before that pass, then whether another target's pipeline did the same, then whether the other compiler you are building does it at all. Each step uses names the previous step defined, and each answer is only as good as the bytes it was computed from.

Two habits fail here. A one-shot script re-reads and re-parses tens of megabytes of compiler output for every question and rebuilds every intermediate handle. A notebook of copied numbers loses track of where each number came from: which run, which pass, which line of which dump. trace-repl's design follows from refusing both.

The evidence lives in a long-running service, which reads and verifies a capture once, before it accepts any request. The investigation lives in a **session**, a JavaScript VM whose bindings persist between requests: you define a function handle once and every later cell uses it. And an answer is not a bare number. Every result carries its **unit** (`static instruction sites`, `graph nodes`, `events`), its **status** (`available`, `absent`, `unavailable`, `unsupported`), the expression that produced it (`of`), and a **reference** to the exact bytes it came from. Those fields make it hard to compare a static count with a dynamic one by accident, and impossible to report a measurement the capture does not contain as zero.

## 2. The pieces

The service is one process bound to a loopback address. Every `trace-repl` subcommand other than `capture`, `serve` and the offline LLVM queries is a thin HTTP client of it. Each session is an isolated goja VM with its own bindings; all sessions share the verified capture.

```text
 compiler run                capture directory                    trace-repl serve (127.0.0.1 only)
 ------------                -----------------                    ---------------------------------
 clang/opt/llc  --capture--> manifest.json (digests)  --verify--> +-------------------------------+
 node (V8)      --capture--> <variant>/streams, files   once      | session: one goja VM          |
 apps/js        --capture--> (--into adds a variant)              |   your bindings               |
                                                                  |   q  a  repo  results  stats  |
 trace-repl open | eval | job | close | results | info  --HTTP--> +-------------------------------+
```

Every session starts with the same globals, and each answers `.help()`:

| Global | What it is |
| --- | --- |
| `q` | The query engine: plans, metrics, comparisons, parameters, fragments, docs, help topics (`q.help()`, `q.help("grammar")`). |
| `a` | The capture: its variants, and the variant, function, stage, site and event handles the grammar starts from. |
| `repo`, `mounts` | Read-only files of the repository `serve` was given (`--repo`, default the git work tree containing the current directory) and files mounted with `--mount NAME=PATH`. |
| `results` | Named results that outlive the session, saved with provenance. |
| `stats` | Medians, quantiles and paired comparisons. |
| `args` | The parameters of the current cell or job. |
| `profiles` | Dynamic totals per compiler arm, which only the PicoCalc captures hold (the LLVM guide). |

`serve --picocalc` adds the PicoCalc workbench (`compiler`, `rv32`, `hardware`, `simd`), which the LLVM guide describes.

## 3. A first session

Install the binary, then start a service on the `sum` capture in a terminal multiplexer, so that the service outlives your shell:

```sh
go install github.com/go-go-golems/trace-repl/cmd/trace-repl@latest
tmux new-session -d -s trace-repl 'trace-repl serve --archive pkg/tracearchive/testdata/capture-sum'
tmux capture-pane -pt trace-repl -S -5     # the last line reads "trace REPL ready" with the address
trace-repl info | head -20                 # what this service mounted
```

The default address is `127.0.0.1:3791`. Several services often run side by side, one per capture; give each its own `--addr 127.0.0.1:PORT` and pass the same flag to every client command.

`open` allocates a session and prints its ID; `eval` sends one cell to it:

```sh
sid=$(trace-repl open)
trace-repl eval --session "$sid" --code 'const fn = a.variant("x86_64-o2").function("sum_squares")'
trace-repl eval --session "$sid" --code 'q.run(fn.stages("middle").count()).value'
```

```json
{"ok":true,"value":null,"kind":"undefined"}
{"ok":true,"value":118}
```

The first cell declares a binding and returns nothing; the second uses it and counts the 118 prints opt made of `sum_squares`, one after each pass that ran on it. The cells below show only `value`. For anything longer than one line, put the cell in a file and send it on stdin, and release the session when you are done:

```sh
trace-repl eval --session "$sid" < examples/capture/02-what-each-pass-did.js
trace-repl close --session "$sid"
```

## 4. Cells and what comes back

A **cell** is a JavaScript program in script syntax. The service evaluates it in the session's VM and returns the value of its last expression, serialized with `JSON.stringify`. That is all the protocol does; the rest of the API is ordinary JavaScript. The rules that matter in practice follow from the bindings persisting:

- **Top-level declarations last for the whole session.** Declaring `const fn` a second time is a `SyntaxError`. Declare names you intend to reassign with `let`. If a cell fails before a top-level `let`, `const` or `class` it declares has been initialized, that name stays unusable for the rest of the session; the error names it, and a new name or a new session recovers.
- **Wrap reusable scripts in a function.** Every file under `examples/` is one expression, `(() => { ... })()`, whose locals vanish when it returns, so it can be sent again and again to the same session.
- **End with `undefined` to keep a large value without sending it.** `const big = ...; undefined` stores the binding, and a later cell reads from it. A result larger than 512 KiB is refused.
- **Errors do not end the session.** A failing cell returns `{"ok":false,"error":"..."}`, `eval` exits with status 1, and the next cell runs normally.
- **Console output travels with the result.** `console.log("rows", 3); 3` returns `{"ok":true,"value":3,"console":[{"kind":"log","message":"rows 3"}]}`.
- **The API is synchronous.** Write `const r = q.run(plan)`, not `await`.

A cell must finish within 15 seconds. Work that needs longer runs as a job (chapter 15).

## 5. Captures, variants and domains

A **capture** is a directory with a `manifest.json` and one subdirectory per **variant**. A variant is one run of one compiler on one input: clang's `-O2` pipeline for x86-64, node running `mandel-900.js` with a given set of V8 flags, or `apps/js` compiling that same file. The manifest records, per variant, its **domain** (the `compiler` field), its inputs with their SHA-256, the tool versions, every command with its wall time and peak memory, and every file with its SHA-256 and length.

A variant's evidence comes in two forms. A **stream** is a long text output indexed at its entries, such as opt's dump with one entry per `IR Dump After` header, or node's stdout with one entry per bytecode listing. A **file** is anything else the domain reads whole, such as one Turbolizer JSON file per TurboFan compile, V8's log, or `apps/js`'s `stages.json`. `serve` inflates every stream and file before it listens and checks each against the manifest's digest, so a damaged capture fails at startup, never after you have cited one of its numbers.

`capture` chooses the domain by the input's extension and makes a new capture, or adds a variant to an existing one with `--into`:

```sh
trace-repl capture sum.c -f sum_squares -t x86_64 -t wasm32 -o /tmp/sum                # llvm: two variants
trace-repl capture mandel.js --variant mandel --keep program -o /tmp/mandel            # v8
trace-repl capture mandel.js --domain ctk --ctk-js ~/code/compiler-toolkit/apps/js \
  --variant mandel.ctk --into /tmp/mandel                                              # ctk, beside v8
```

A variant added with `--into` is captured beside the capture, moved in, and the whole capture is verified again. One capture can therefore hold several domains, which is what lets one query join them (chapter 11). `a.variants()` lists what a capture holds:

```js
// capture: sum
a.variants().map(v => ({ variant: v.variant, domain: v.domain, phases: v.phases.map(p => p.phase + ": " + p.events + " prints") }))
```

```json
[
  {"variant": "wasm32-o2", "domain": "llvm", "phases": ["backend: 92 prints", "middle: 118 prints"]},
  {"variant": "x86_64-o2", "domain": "llvm", "phases": ["backend: 119 prints", "middle: 118 prints"]}
]
```

```js
// capture: v8+ctk
a.variants().map(v => v.variant + " (" + v.domain + ")")
```

```json
["mandel (v8)", "mandel.ctk (ctk)", "probe (v8)"]
```

`trace-repl help trace-repl-capture` describes the directory layout and every option of the LLVM capture; the domain guides describe the others.

## 6. Plans: describing a question before answering it

Most calls in the grammar do not compute anything. They return a **plan**, a description of a question, and `q.run(plan)` (or `plan.run()`) evaluates it. Start with a function handle and a plan over its stages:

```js
// capture: sum
const fn = a.variant("x86_64-o2").function("sum_squares")
```

```js
// capture: sum
const changed = fn.stages("middle").where({ changed: true })
```

`changed` is the list of opt's prints of `sum_squares` that differ from the print before them. Counting it gives another plan, and the plan says what it is:

```js
// capture: sum
changed.count()
```

```json
{
 "plan": "a.variant(\"x86_64-o2\").function(\"sum_squares\").stages(\"middle\").where({ changed: true }).count()",
 "kind": "count",
 "note": "not evaluated yet: q.run(plan) or plan.run()"
}
```

```js
// capture: sum
q.run(changed.count())
```

```json
{
 "kind": "count",
 "value": 33,
 "unit": "stages",
 "of": "a.variant(\"x86_64-o2\").function(\"sum_squares\").stages(\"middle\").where({ changed: true })"
}
```

Why not compute at once? A plan knows its own definition, and several things follow from that. The result can say what it is: its `of` field holds the expression that produced it. A plan can take parameters and be evaluated again with other values (chapter 13), reusing what it already computed. `q.explain(plan)` lists a plan's nodes and the inputs they share before anything runs. And `q.run({name: plan, ...})` evaluates several plans in one call and keeps their outputs apart by name.

Calls that list or describe things return plain values at once: `a.variants()`, `fn.tracks()`, every `describe()`. The API reference marks every member as **plan**, **eager**, or **handle** (an object that builds plans, such as a variant or a function).

The most common mistake is to read a result field from a plan. The service refuses rather than returning `undefined`:

```js
// capture: sum
try { changed.count().value } catch (e) { e.message }
```

```json
"[notEvaluated] this is a plan (a.variant(\"x86_64-o2\").function(\"sum_squares\").stages(\"middle\").where({ changed: true }).count()); .value belongs to its result\n  fix: q.run(plan).value"
```

The opposite mistake is just as explicit: `q.run(42)` throws `[notAPlan]` with a fix. A refused call evaluated nothing; it is never a zero or an empty set.

## 7. The grammar's nouns

Every domain describes a compiler's work with the same five nouns, and supplies what each means for its compiler:

| Noun | What it is | LLVM | V8 | compiler-toolkit (`ctk`) |
| --- | --- | --- | --- | --- |
| **function** | One function of the program, named by `v.function(name)`. | An IR function. | A JavaScript function, named by its bytecode's digest. | The same functions, with the same names. |
| **stage** | The function after one step of one **track**, in order. | One print after a pass; tracks `middle` (opt) and `backend` (llc). | One TurboFan phase; tracks `turbofan`, `turboshaft`, `codegen`. | An IR step in `ign`, `tjs` or `mid`, or a Callgrind measurement in the optional `native` track. |
| **node** | One element of a stage. | An IR instruction. | A graph node or Turboshaft operation. | An IR operation or a native direct call. |
| **site** | A place in the source a node or event refers to. | A `!dbg` source location. | A bytecode instruction. | The same bytecode instruction. |
| **event** | A record at a site, of one **kind**. | `remark`. | `tier`, `compile`, `ic`, `map`, `feedback`, `deopt`. | `refused`. |

Every function also has events of kind `note` for what you record in the session (chapter 13). `fn.tracks()` lists the track names and event kinds you can query for the variant.

```js
// capture: sum
fn.tracks()
```

```json
{"stages": ["backend", "middle"], "events": ["remark", "note"]}
```

```js
// capture: v8+ctk
["mandel", "mandel.ctk"].map(v => ({ variant: v, tracks: a.variant(v).function("point").tracks() }))
```

```json
[
  {"variant": "mandel", "tracks": {"stages": ["turbofan", "turboshaft", "codegen"], "events": ["tier", "compile", "ic", "map", "feedback", "deopt", "note"]}},
  {"variant": "mandel.ctk", "tracks": {"stages": ["ign", "tjs", "mid", "native"], "events": ["refused", "note"]}}
]
```

For CTK, `fn.describe().tracks` lists the tracks with recorded stages for that function. This capture of `point` was made without `--ctk-native-costs`, so it contains only the three IR tracks.

```js
// capture: v8+ctk
a.variant("mandel.ctk").function("point").describe().tracks
```

```json
["ign", "tjs", "mid"]
```

The nouns are why one grammar serves three compilers. A question such as "which step changed the number of multiplies in this function" is a stage list, a node count and a difference between consecutive stages in every domain; only the track's name and the op's name change.

## 8. Rows and their verbs

A plan that lists things yields **rows**: stage rows, node rows, site rows, event rows. Every row list has the same verbs:

| Verb | Meaning |
| --- | --- |
| `where(spec)`, `where(row => bool)` | Keep matching rows. A spec maps fields to a value, a `/regex/`, an array (any of), a parameter, or a nested spec. |
| `select("a", "b.c", ...)`, `select(row => ({...}))` | Choose fields by name or dotted path, or compute new rows. |
| `count()`, `limit(n)` | Count the rows, or keep the first `n`. |
| `join(other, {on, as})` | Attach to each row the rows of `other` with the same key (chapter 11). |
| `measure(metric)`, `changes()` | Evaluate a metric at each stage, and take differences (chapter 9). |
| `cursor()` | An eager cursor for stepping through evaluated rows. |

A stage row carries its `ordinal` (its position in the stream, never renumbered by filtering), its `name` (the pass or phase), `measures` (the domain's counts at that stage) and `delta` (the measures that moved since the previous stage of the track). Here are the passes that changed the instruction count of `sum_squares` by at least three:

```js
// capture: sum
q.run(changed.where(s => Math.abs(s.delta.instructions ?? 0) >= 3).select("ordinal", "name", "measures.nodes", "delta.instructions")).rows
```

```json
[
  {"ordinal": 6, "name": "SROAPass", "measures.nodes": 13, "delta.instructions": -19},
  {"ordinal": 89, "name": "LoopVectorizePass", "measures.nodes": 46, "delta.instructions": 29},
  {"ordinal": 92, "name": "InstCombinePass", "measures.nodes": 42, "delta.instructions": -5},
  {"ordinal": 93, "name": "SimplifyCFGPass", "measures.nodes": 36, "delta.instructions": -6},
  {"ordinal": 97, "name": "LoopUnrollPass", "measures.nodes": 43, "delta.instructions": 7},
  {"ordinal": 101, "name": "InstCombinePass", "measures.nodes": 40, "delta.instructions": -3},
  {"ordinal": 103, "name": "LCSSAPass", "measures.nodes": 43, "delta.instructions": 3},
  {"ordinal": 108, "name": "InstSimplifyPass", "measures.nodes": 40, "delta.instructions": -3}
]
```

SROA turns the stack variables of the unoptimized function into SSA values, removing 19 instructions; the loop vectorizer adds 29 for a vector body and its remainder loop; later passes clean up. A stage picked with `at(name)`, `first()` or `last()` lists its nodes:

```js
// capture: sum
q.run(fn.stages("middle").at("SROAPass").nodes({ op: ["phi", "load", "mul", "add"] }).select("id", "op", "label")).rows
```

```json
[
  {"id": 1, "op": "phi", "label": "%s.0 = phi i32 [ 0, %entry ], [ %add, %for.body ]"},
  {"id": 2, "op": "phi", "label": "%i.0 = phi i32 [ 0, %entry ], [ %inc, %for.body ]"},
  {"id": 8, "op": "load", "label": "%0 = load i32, ptr %arrayidx, align 4, !tbaa !5"},
  {"id": 10, "op": "add", "label": "%add = add nsw i32 %s.0, %call"},
  {"id": 11, "op": "add", "label": "%inc = add nsw i32 %i.0, 1"}
]
```

A result holds at most 200 rows unless `q.run` is given `maxRows`. Its `count` is always the full number, and `truncated` and `note` say when rows were left out, so a cell that computes over every row, rather than showing them, passes `maxRows`:

```js
// capture: sum
const all = q.run(a.events()); ({ count: all.count, shown: all.rows.length, truncated: all.truncated, note: all.note })
```

```json
{
 "count": 447,
 "shown": 200,
 "truncated": true,
 "note": "showing 200 of 447; q.run(plan, { maxRows: n }) shows more"
}
```

```js
// capture: sum
q.run(a.events(), { maxRows: 1000 }).rows.length
```

```json
447
```

A cursor steps through evaluated rows. A stage cursor also reports how the node counts changed since the previous stage, by op:

```js
// capture: sum
const c = changed.cursor()
```

```js
// capture: sum
c.seek({ name: "LoopVectorizePass" }); ({ index: c.index, of: c.length, stage: c.row.name, ops: c.diff() })
```

```json
{
 "index": 23,
 "of": 33,
 "stage": "LoopVectorizePass",
 "ops": {"op:icmp": 3, "op:br": 4, "op:urem": 1, "op:sub": 1, "op:phi": 5, "op:add": 6, "op:getelementptr": 4, "op:load": 2, "op:mul": 2, "op:call": 1}
}
```

## 9. Measuring across stages: which step did it?

A **metric** is a number computed at one stage. `q.count(q.nodes(spec))` counts the nodes that match a spec, in any domain, and `q.metric(name, g => ...)` computes anything from a stage's nodes and text. `stages.measure(metric)` evaluates a metric at every stage of a track, and `.changes()` takes the difference between consecutive stages. Which passes changed the number of loads in `sum_squares`?

```js
// capture: sum
const loads = fn.stages("middle").measure(q.count(q.nodes({ op: "load" }))).changes()
```

```js
// capture: sum
q.run(loads.where({ status: "known" }).where(c => c.delta !== 0).select("ordinal", "stage", "before", "after", "delta")).rows
```

```json
[
  {"ordinal": 6, "stage": "SROAPass", "before": 8, "after": 1, "delta": -7},
  {"ordinal": 89, "stage": "LoopVectorizePass", "before": 1, "after": 3, "delta": 2}
]
```

Two passes did. SROA removed seven of the eight loads: they read stack slots that became SSA values, and only the load of `a[i]` remains. The loop vectorizer added two: its vector body loads `<4 x i32>` twice per iteration (it also interleaves the loop by two), and the scalar loop it keeps for the remaining elements still has its own load. The `status` of each change row decides whether its delta can be credited to a single pass:

| Status | Meaning |
| --- | --- |
| `known` | Both stages were measured and are consecutive. The delta belongs to this stage. |
| `first` | The first stage, with nothing before it. |
| `unavailable` | This stage cannot be measured, for example a loop pass's print of one loop. |
| `unknown` | The previous stage was unavailable, so the difference restarts here. |
| `gap` | The two stages are not adjacent in the track, because the track was filtered before measuring. `skipped` lists what lies between them. |

The other change rows of the same measurement are not zeros; they are stages the evidence cannot attribute:

```js
// capture: sum
q.run(loads).rows.reduce((n, c) => (n[c.status] = (n[c.status] ?? 0) + 1, n), {})
```

```json
{"first": 1, "known": 97, "unavailable": 15, "unknown": 5}
```

Fifteen of opt's prints show one loop, not the function (the LLVM guide explains why), so a count of the function's loads at those stages is `unavailable`, and the stage after each of the five runs of them is `unknown`. The `gap` status exists because filtering before differencing changes the question: `fn.stages("middle").where({name: "LoopVectorizePass"}).measure(m).changes()` compares one vectorizer print with the next one, and every pass in between contributed to that delta. Filter the change rows, as above, not the stages.

## 10. The same verbs in another domain

The grammar does not change with the compiler. Here is the same question about V8: in which of TurboFan's phases did the number of machine float multiplies in `point`, the inner function of the Mandelbrot kernel, change?

```js
// capture: v8
const point = a.variant("mandel").function("point")
```

```js
// capture: v8
q.run(point.stages("turbofan").measure(q.count(q.nodes({ op: "Float64Mul" }))).changes().where({ status: "known" })
  .where(c => c.delta !== 0).select("stage", "before", "after", "delta")).rows
```

```json
[
  {"stage": "V8.TFSimplifiedLowering", "before": 0, "after": 4, "delta": 4},
  {"stage": "V8.TFEarlyOptimization", "before": 4, "after": 3, "delta": -1}
]
```

The load-elimination phase, which also runs value numbering, had already merged two of the six multiplies in the source with equal ones; simplified lowering chooses machine representations and turns the four left into `Float64Mul` nodes, and early optimization turns one of them, `2 * zr`, into an add. The V8 guide follows these multiplies one by one.

## 11. Events, sites and joins

An **event** is a record at a site: a remark of LLVM, a deoptimization of V8, a function `apps/js` refused to compile. `fn.events(kind)`, `v.events(kind)` and `a.events(kind)` select events of one kind, and every event has `kind`, `type`, `variant`, `function`, `site` and a `ref` to its evidence. V8's deoptimizations in the `v8` capture:

```js
// capture: v8
q.run(a.events("deopt").select("variant", "function", "site.key", "site.text", "reason")).rows
```

```json
[
  {"variant": "probe", "function": "(top)", "site.key": "#80ef5560ffff@46", "site.text": "Add r2, [3]", "reason": "overflow"},
  {"variant": "probe", "function": "add", "site.key": "add#1b8c75ed6ca1@2", "site.text": "Add a0, [0]", "reason": "not a Smi"},
  {"variant": "probe", "function": "(top)", "site.key": "#80ef5560ffff@66", "site.text": "GetNamedProperty r5, [5], [13]", "reason": "Insufficient type feedback for generic named access"},
  {"variant": "probe", "function": "add", "site.key": "add#1b8c75ed6ca1@2", "site.text": "Add a0, [0]", "reason": "not a Number or Oddball"}
]
```

A **site key** names a site across runs and across tools. For V8 and `apps/js` it is the function's name, `#`, the first 12 hex digits of the SHA-256 of the function's bytecode, `@`, and the instruction's offset. Both domains compute it the same way from the same bytecode, so a join on `site` lines them up without any table of names. `rows.join(other, {on, as})` attaches to each row the array of `other`'s rows with the same key; nothing is dropped or repeated. Here are two instructions of `point`, with the last TurboFan graph's nodes and `apps/js`'s calls at each:

```js
// capture: v8+ctk
const v8point = a.variant("mandel").function("point"), ctkpoint = a.variant("mandel.ctk").function("point")
```

```js
// capture: v8+ctk
q.run(v8point.sites().where({ offset: [21, 24] })
  .join(v8point.stages("turbofan").last().nodes(), { on: "site", as: "turbofan" })
  .join(ctkpoint.stages("mid").at("lower").nodes({ op: "call" }), { on: "site", as: "ours" })
  .select(s => ({ key: s.key, text: s.text, turbofan: s.turbofan.map(n => n.op), ours: s.ours.map(n => n.label) }))).rows
```

```json
[
  {"key": "point#55160ecf8fad@21", "text": "Mul r1, [3]", "turbofan": ["Float64Mul"], "ours": ["%39 = call GenericMultiply(%93, %93)"]},
  {"key": "point#55160ecf8fad@24", "text": "Add r4, [1]", "turbofan": ["Float64Add"], "ours": ["%42 = call GenericAdd(%107, %39)"]}
]
```

TurboFan made one machine operation of each instruction; `apps/js` calls a generic builtin at each. That difference is the subject of the V8 guide's last chapter.

Some fields name things that exist only inside one run: a heap address, a map, an optimization id. A join on such a field across two variants would pair unrelated objects, so it is refused:

```js
// capture: v8
try { q.run(a.variant("mandel").events("map").join(a.variant("probe").events("map"), { on: "to" })) } catch (e) { e.message }
```

```json
"[runLocalKey] join on to, which is meaningful only inside one run, across the variants mandel and probe\n  fix: join on a key valid across runs: { on: \"site\" } (site keys hold the bytecode or input digest)"
```

Within one variant the same join is valid; the V8 guide uses it to find the transition that made the map an inline cache saw.

## 12. Comparisons and bundles

`q.compare(left, right).matchOn(field)` pairs two row lists by a field and says, for each key, which side has it. Which passes changed `sum_squares` on x86-64 but not on wasm32?

```js
// capture: sum
const wasm = a.variant("wasm32-o2").function("sum_squares")
```

```js
// capture: sum
q.run(q.compare(changed, wasm.stages("middle").where({ changed: true })).matchOn("name").where(r => r.only !== "both").select("name", "only")).rows
```

```json
[
  {"name": "LoopVectorizePass", "only": "left"},
  {"name": "LoopLoadEliminationPass", "only": "left"},
  {"name": "TailCallElimPass", "only": "left"}
]
```

The loop vectorizer acted on x86-64 only: wasm32 without `-msimd128` has no vector instructions, and its cost model said so (the LLVM guide reads the remark). Two values of one kind compare too: `q.compare(before, after).percentChange()` gives a delta and a percentage, and refuses two values of different units.

`q.run({name: plan, ...})` evaluates several plans in one call and returns a bundle that keeps their outputs apart:

```js
// capture: sum
q.run({ x86: fn.stages("backend").count(), wasm: wasm.stages("backend").count() })
```

```json
{
 "kind": "bundle",
 "outputs": {"x86": {"kind": "count", "value": 115, "unit": "stages", "of": "a.variant(\"x86_64-o2\").function(\"sum_squares\").stages(\"backend\")"}, "wasm": {"kind": "count", "value": 88, "unit": "stages", "of": "a.variant(\"wasm32-o2\").function(\"sum_squares\").stages(\"backend\")"}},
 "keys": ["x86", "wasm"]
}
```

## 13. Parameters, fragments, docs and notes

**Parameters.** A plan can hold a parameter instead of a value, and be evaluated with different bindings. `q.param.choice(name, values)`, `q.param.int(name, {min, max, default})`, `q.param.regex`, `q.param.text` and `q.param.bool` declare one; `stages.names()` gives the choices for a stage parameter:

```js
// capture: sum
const pass = q.param.choice("pass", fn.stages("middle").names())
```

```js
// capture: sum
const phis = fn.stages("middle").at(pass).nodes({ op: "phi" }).count()
```

```js
// capture: sum
["SROAPass", "LoopVectorizePass"].map(p => q.run(phis, { bindings: { pass: p } }).value)
```

```json
[2, 9]
```

`plan.params()` lists the parameters anywhere in a plan with their kind and choices, which is what a user interface needs to draw a control for each. Handles are created at once, so a parameter cannot stand where a variant's name goes; `q.choose(param, {value: plan, ...})` picks between plans built in advance.

**Fragments.** A fragment adds methods to handles, named and versioned so that a session can say which definitions it used. `q.fragment(name).on(target, {method: (handle, ...args) => plan})` defines one, `handle.use(fragment)` returns a copy of the handle with its methods, and `q.use(fragment)` installs it for the whole session:

```js
// capture: sum
const sizes = q.fragment("guide.sizes.v1").on("function", {
  grew: (f, track) => f.stages(track ?? "middle").where(s => s.delta && s.delta.instructions > 5).select("name", "delta.instructions"),
})
```

```js
// capture: sum
q.run(fn.use(sizes).grew()).rows
```

```json
[{"name": "LoopVectorizePass", "delta.instructions": 29}, {"name": "LoopUnrollPass", "delta.instructions": 7}]
```

Each domain ships fragments of shorthands this way (`llvm.v1`, `v8.v1`, `ctk.v1`). A fragment member that would hide a core member is refused, and so are two fragments that define the same member.

**Docs and completion.** Every handle, plan, metric, parameter and fragment takes `doc({title, summary, ...})` or `doc((x, env) => {...})`, and `q.complete(x, prefix)` lists the members of `x` that start with a prefix, with their signatures and choices. A misspelled member is refused with the nearest one:

```js
// capture: sum
q.complete(fn, "st")
```

```json
[
  {"insert": "stages(", "signature": "stages(track, options?)", "summary": "the function's stages in one track, in order", "from": "core", "choices": ["backend", "middle"]},
  {"insert": "stats(", "signature": "stats(phase, ordinal?)", "summary": "the function's size at its last print (eager)", "from": "llvm.v1", "legacy": true, "grammar": "stages(track).last() → measures"}
]
```

```js
// capture: sum
try { fn.stagez("middle") } catch (e) { e.message }
```

```json
"[unknownMethod] a llvm function has no member stagez; did you mean stages(track, options?)?\n  fix: a.variant(\"x86_64-o2\").function(\"sum_squares\").stages(…)"
```

**Notes.** `q.session.note(site, text, attrs)` records a note at a site. A note is an event of kind `note` on that function, queryable like any other event, and it belongs to the session, never to the capture:

```js
// capture: v8
q.session.note(point.site(21), "zi * zi: TurboFan keeps it as Float64Mul #77", { tag: "fmul" })
```

```json
{"note": 1}
```

```js
// capture: v8
q.run(point.events("note").select("site.key", "text", "tag")).rows
```

```json
[{"site.key": "point#55160ecf8fad@21", "text": "zi * zi: TurboFan keeps it as Float64Mul #77", "tag": "fmul"}]
```

## 14. When the evidence cannot answer

The API distinguishes two kinds of "no", and treats them differently on purpose.

A **refusal** means the question was malformed: an unknown variant, an ordinal out of range, a plan read as a value, a join on a run-local key. Refusals are thrown as `[code] message`, with a `fix:` line, and `err.code` carries the code:

```js
// capture: sum
try { a.variant("x86_64-o3") } catch (e) { ({ code: e.code, message: e.message }) }
```

```json
{
 "code": "unknownVariant",
 "message": "[unknownVariant] variant \"x86_64-o3\" is unknown. Did you mean \"x86_64-o2\"? Valid: wasm32-o2, x86_64-o2\n  fix: use \"x86_64-o2\""
}
```

An **evidence gap** means the question was well formed but the capture cannot answer it. Gaps come back as ordinary results with a status and a reason. `sum.c` was captured without debug information, so its functions have no source locations:

```js
// capture: sum
q.run(fn.sites())
```

```json
{
 "kind": "rows",
 "of": "a.variant(\"x86_64-o2\").function(\"sum_squares\").sites()",
 "unit": "sites",
 "status": "unavailable",
 "reason": "missingDebugLocations",
 "why": "the module given to the pipeline has no debug locations in sum_squares (capture with --debug-lines)",
 "count": 0,
 "rows": []
}
```

| Status | Meaning | Example |
| --- | --- | --- |
| `absent` | The thing does not exist in this evidence. | A function TurboFan never compiled has no `turbofan` stages (`notCompiled`). |
| `unavailable` | It may exist, but this capture did not record what answers it. | Sites without `--debug-lines`; IR metrics on a loop fragment; V8 inline caches captured with `--no-log-ic`. |
| `unsupported` | The capture holds it, but this release cannot read it. | Nodes of a V8 text-only stage; an LLVM IR line the parser does not know. |

The reason for the split is that a zero, an empty list or `undefined` would be indistinguishable from a real measurement of nothing. `q.capabilities()` lists what the mounted capture can answer before you build on it:

```js
// capture: sum
q.capabilities().filter(c => !c.status.startsWith("available")).map(c => c.capability + ": " + c.status)
```

```json
[
  "IR metrics on loop fragments: unavailable",
  "machine instruction metrics (spills, copies, MIR opcodes): unsupported",
  "dynamic totals per arm (execution, typed): unavailable",
  "per-row samples: inspect",
  "PC samples and PC joins: unavailable",
  "source locations: unavailable unless the module has debug info"
]
```

## 15. Long work, inputs and results

**Jobs.** Anything longer than the 15-second cell deadline runs as a **job**: a cell with its own deadline, up to the service's `--max-job` (10 minutes by default), in the same VM, so it sees every binding.

```sh
trace-repl eval --session "$sid" --job --job-timeout 300 < sweep.js
job=$(trace-repl eval --session "$sid" --job --detach --code 'longWork()')
trace-repl job --session "$sid" --job-id "$job"          # state, and the result once finished
trace-repl job --session "$sid" --job-id "$job" --stop   # interrupt it
```

While a job holds a session, cells and other jobs sent to it are refused at once with HTTP 409 and the job's ID, so they never wait out their own deadlines.

**Parameters from the shell.** A reusable script takes its parameters from `args`, a fresh object in every cell (`{}` when none are given). Values are JSON, so a string needs its quotes:

```sh
trace-repl eval --session "$sid" --arg variant='"wasm32-o2"' < examples/capture/02-what-each-pass-did.js
trace-repl eval --session "$sid" --args-file params.json < sweep.js
```

**Inputs.** A session reads its own inputs instead of receiving them through `eval`: `repo.read(path)` returns a working-tree file as `{path, revision, sha256, bytes, text}`, `repo.show(rev, path)` the same file at a commit, `repo.list(dir)` a directory, and `mounts.NAME` a file given to `serve` with `--mount NAME=PATH`. Paths cannot leave the repository, and `.git` is not readable.

**Results.** A value worth keeping goes to `results.save(name, value)`, which writes `NAME.json` in the service's results directory (`--results`, by default the user cache directory, never the repository). The record names what produced the value: the session, whether a cell or a job saved it, the SHA-256 and size of that cell's source, its `args`, and the repository's commit. `trace-repl results --name NAME` prints it from the shell.

**Statistics.** `stats.median`, `stats.quantile` and `stats.paired(rows, {key, control, candidate, value})` answer the questions timing studies ask: is the candidate faster than the control within each block, and by how much. `stats.paired` refuses rows that match both arms, duplicate keys within an arm and keys present in only one arm.

## 16. Sessions, limits and trust

A service holds at most 32 sessions. A session nobody has used for `--idle` (two hours by default; `0` disables it) is unloaded with its bindings, unless it is running or queueing work; a later request gets HTTP 404 with the reason. `trace-repl sessions` lists open sessions with their creation and last-use times, cell and job counts, and any running job. The per-request limits are 64 KiB of source, 64 KiB of `args`, 512 KiB of result and 15 seconds per cell; a session remembers its last 16 finished jobs.

The service is for trusted users on one machine. It binds only loopback addresses, offers no module loader, and reads files only inside the repository and the mounts. JavaScript can still allocate memory in the host process; for a hard memory limit, run the service under an operating-system resource boundary.

## Key points

- A capture is a compiler's run, recorded once, with a digest for every byte; `serve` verifies all of it before it listens, so every reference a session hands out points at checked bytes.
- A session keeps its bindings, so an investigation grows one cell at a time. Wrap reusable scripts in a function so they can be sent again.
- Grammar calls build plans and `q.run` evaluates them. A result carries its unit, status, definition (`of`) and references.
- Five nouns serve every compiler: functions, stages of a track, nodes, sites and events. Each domain says what they mean for its compiler; the verbs (`where`, `select`, `join`, `measure`, `changes`, `compare`) are the same everywhere.
- Credit a change to a step only when its status is `known`. Filter the change rows, not the stages.
- Site keys are built from content, not addresses, so they join across runs and across compilers. Keys that are meaningful in one run only are refused in a join across runs.
- A malformed question is refused with a code and a fix. A question the evidence cannot answer returns `absent`, `unavailable` or `unsupported` with a reason, never zero.

## Troubleshooting

| Problem | Cause | Solution |
| --- | --- | --- |
| `[notEvaluated] this is a plan ...` | A result field such as `.value` was read on a plan. | Evaluate first: `q.run(plan).value`. |
| `SyntaxError: Identifier 'fn' has already been declared` | Top-level names last for the whole session. | Reuse the binding, declare it with `let`, or wrap the script in `(() => { ... })()`. |
| `Cannot access a variable before initialization` | An earlier cell failed before initializing that `let`, `const` or `class`. | Use a new name, or open a new session. |
| `cell stopped at its evaluation deadline` | The cell ran longer than 15 seconds. | Send it as a job: `eval --job --job-timeout 300`. |
| HTTP 409 `session is busy with job ...` | A job holds the session. | Wait with `trace-repl job --job-id ID`, stop it with `--stop`, or use another session. |
| HTTP 404 `session ... expired after 2h0m0s idle` | The session was unloaded after `--idle`. | Open a new session and send your setup cells again. |
| A count computed from `q.run(plan).rows` is too small | A result holds at most 200 rows by default (`truncated: true`). | Pass `q.run(plan, { maxRows: n })`, or count in the plan with `.count()`. |
| A change row has status `gap` | The stages were filtered before measuring. | Filter the change rows (`.changes().where(...)`), not the stages. |
| `[runLocalKey] join on ...` | The join's key is an address or id that means something inside one run only. | Join on `site`, or join within one variant. |
| `[unknownMethod] ... did you mean ...` | A misspelled member, or a domain's member on another domain's handle (`notInDomain`). | Use the member the message names; `q.complete(handle, "")` lists them. |
| `--arg rev=worktree` is refused as not JSON | `--arg` values are JSON. | Quote strings: `--arg rev='"worktree"'`. |
| `dial tcp 127.0.0.1:3791: connect: connection refused` | No service on that address, or it is still verifying the capture. | Wait for "trace REPL ready" in the service's output, and use the same `--addr` as `serve`. |

## See Also

- `trace-repl help trace-repl-llvm-guide`: the LLVM domain: opt and llc, IR metrics, loop fragments, remarks, comparisons, and the PicoCalc workbench.
- `trace-repl help trace-repl-v8-guide`: the V8 domain: bytecode, feedback, TurboFan, inline caches, deopts, and the join with compiler-toolkit's `apps/js`.
- `trace-repl help trace-repl-js-api`: every global, method, result shape, status and error code.
- `trace-repl help trace-repl-cli-and-http`: commands, flags, logging, limits and the HTTP protocol.
- `trace-repl help trace-repl-capture`, `trace-repl-v8`, `trace-repl-ctk`: each domain's capture options and example scripts with their outputs.
