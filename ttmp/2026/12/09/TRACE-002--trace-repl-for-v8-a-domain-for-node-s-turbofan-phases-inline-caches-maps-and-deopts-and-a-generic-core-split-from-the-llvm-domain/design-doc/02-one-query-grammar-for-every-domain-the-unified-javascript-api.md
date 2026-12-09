---
Title: 'One query grammar for every domain: the unified JavaScript API'
Ticket: TRACE-002
Status: active
Topics:
    - v8
    - javascript
    - compilers
    - tooling
DocType: design-doc
Intent: long-term
Owners: []
RelatedFiles:
    - Path: repo://pkg/traceapi/query/10-plans-and-scopes.js
      Note: 'Plans, q.run and strict views: the core the grammar keeps'
    - Path: repo://pkg/traceapi/query/20-rows-prints-timelines.js
      Note: Row plans and their verbs
    - Path: repo://pkg/traceapi/query/30-archive-and-ir.js
      Note: Handles and today's events(phase), which the events dispatch must keep
    - Path: repo://pkg/traceapi/query/40-snapshots-states-metrics.js
      Note: 'States and snapshots: the LLVM side of the snapshot seam'
    - Path: repo://pkg/traceapi/query/60-compare-params-module.js
      Note: Comparisons and parameters, extended by the grammar
    - Path: repo://pkg/traceapi/query/70-fragments-and-sessions.js
      Note: Fragments, explain and session pins, generalized by the grammar
    - Path: repo://pkg/v8/query/82-v8-domain.js
      Note: the v8 domain's core.domain registration and v8.v1 fragment
    - Path: repo://pkg/v8/query_test.go
      Note: §3's examples run on the v8 fixture
ExternalSources: []
Summary: 'The JavaScript API once trace-repl has domains: four nouns (stage, node, site, event) under the plan verbs that exist today, nested joins, parameters as controls, fragments for domain shorthands, docs on every construct, proxy diagnostics, and cursors and notes for agents. Examples from simple to complex, then semantics, decisions and a plan.'
LastUpdated: 2026-12-09T13:05:33-05:00
WhatFor: Building phase 2 (the core query surface, on LLVM) and the query side of phases 3 and 4
WhenToUse: Before writing query-library code, or before adding a domain or a fragment
---

# One query grammar for every domain: the unified JavaScript API

## How to read this document

This document is the companion of design-doc 01, `01-a-v8-domain-for-trace-repl-analysis-design-and-implementation-guide.md`
(cited below as **doc 01**). Doc 01 explains what LLVM and V8 record, and how trace-repl is split into a core and
domains. This document is the JavaScript a user writes against them. Section 1 says what the query library already has
and what it lacks. Section 2 is the grammar, section 3 a series of examples from simple to complex, and section 4 the
semantics of each part. Sections 5 to 9 are decisions, alternatives, the plan, open questions and references.

Doc 01's three labels apply. **Observed** values come from captures run for this ticket; **from source** cites
trace-repl at commit f51aa55 as `path:line` (query files are under `pkg/traceapi/query/`); everything else is
**proposed**. Every method in this document that §1.1 does not list is proposed. Example results are facts doc 01
observed, cited by its section; a value doc 01 does not contain is left out (`…`) or marked *illustrative*.

The examples assume one capture holding five variants, which doc 01's decision D6 allows:

| variant | domain | program |
| --- | --- | --- |
| `full` | v8 | mandel, `N = 900`, default tiers (doc 01 §2) |
| `probe` | v8 | the probe (doc 01 §2) |
| `x86_64-o2`, `wasm32-o2` | llvm | `sum.c`, the `capture-sum` fixture (doc 01 §1.1) |
| `ctk` | ctk | mandel through compiler-toolkit's apps/js (doc 01 §6, phase 4) |

and these bindings:

```js
const full = a.variant("full"), probe = a.variant("probe")
const point = full.function("point"), run = full.function("run")
const pt = probe.function("pt"), add = probe.function("add")
const sum = a.variant("x86_64-o2").function("sum_squares")
```

---

## 1. Where the query library stands

### 1.1 What exists

The machinery of today's query library is already independent of LLVM. These are the parts this design keeps:

| part | what it does | from source |
| --- | --- | --- |
| plans | lazy queries; every method returns a new plan; `q.run` evaluates one plan, or an object of named plans (a bundle) whose shared parts run once | `10-plans-and-scopes.js:11-81` |
| row plans | `where`, `limit`, `select`, `count`, `first`, `last`, `one`, `list`; evaluation stops as soon as an answer is known | `20-rows-prints-timelines.js:5-63` |
| timelines | `measure(metric)` per stage, `changes()` between adjacent stages, gaps marked | `40-snapshots-states-metrics.js:387-400` |
| metrics | definitions evaluated at a state: `metric.at(state)`, `q.ir.instructions().opcode("load").count()` | `40-snapshots-states-metrics.js:234-362` |
| parameters | `q.param.int`, `q.param.choice`; values bound by `q.run(plan, {bindings})`; a lambda names the parameters it reads with `dependsOn` | `60-compare-params-module.js:123-161` |
| fragments | `q.fragment("name.v1").on("irFunction", {member: fn => metric})`, then `fn.with(fragment)` | `70-fragments-and-sessions.js:60-93` |
| explain | the plan as a DAG: nodes, inputs, shared subplans | `70-fragments-and-sessions.js:95-120` |
| strict views | a lambda's argument is a Proxy that throws on an unknown field | `10-plans-and-scopes.js:314-324` |
| errors with fixes | `QueryError(code, message, {fix})`; `q.run` says what it received instead of a plan, and what to call | `10-plans-and-scopes.js:39-139` |
| pins and results | `q.session.pin(result)`; `results.save(name, value)` with provenance | `70-fragments-and-sessions.js:121-128`, `pkg/tracerepl` |

### 1.2 What is missing

1. **Below the verbs, everything is LLVM.** A stage is a dump in a stream, and its state is that dump parsed as LLVM IR
   (`StatePlan._snapshot`, `40-snapshots-states-metrics.js:124-131`). TurboFan's phases are entries of JSON files.
2. **Domain knowledge lives in method names.** `passes()`, `remarks()` and `comparePasses()` are LLVM's. The first
   revision of doc 01 added `ics()`, `deopts()`, `phases()`, `graph()`, `origin()` and `survivors()` for V8. Each
   domain would grow the surface, and nothing one domain returns would combine with another's.
3. **There is no join.** `q.compare` compares two values and `comparePasses` two pass lists; nothing relates the
   records of one kind to the records of another.
4. **Help is text, by topic** (`q.help("plans")`). It is not attached to the objects it describes, not computed from
   them, and cannot drive completion or mark up a source.
5. **`events` already means dumps**: `a.events()`, `run.events(phase)`, and `fn.events(phase)`, another name for
   `fn.timeline(phase)` (`30-archive-and-ir.js:62, 71, 95`). V8's records are events at sites in doc 01's sense.

---

## 2. The grammar

```text
handles    a · a.variant(name) · v.function(name) · fn.site(at)        eager values:
           navigate, list, doc()
sources    fn.stages(track, {compile}) · fn.events(kind, spec)          lazy rows
           fn.sites(spec) · v.events(kind) · a.events(kind)
picks      stages.at(name) · .first() · .last()                         one stage:
           stage.nodes(spec) · stage.node(id) · stage.before · .text()  its contents
verbs      where(spec | row => bool) · select(fields | row => object)   rows → rows
           measure(metric) · changes() · join(rows, {on, as}) · limit(n)
terminals  count() · first() · last() · one() · list()
           q.run(plan | {name: plan}, {bindings, maxRows})
values     q.nodes(spec) · q.count(selector) · q.metric(name, snapshot => value)
           q.param.int | choice | regex | text | bool (name, spec)
           q.choose(param, cases)
           q.compare(left, right).matchOn(key)
extend     q.fragment(name).on(target, methods).fields(target, fields)
           q.use(fragment) · handle.use(fragment)
docs       x.doc(spec) · x.doc((x, env) => spec) · x.doc() · q.complete(x, prefix)
direct     rows.cursor() · q.session.note(site, text, attrs) · results.save(name, value)
```

### 2.1 Five rules

1. **Every domain fills the same four nouns.**

   | noun | LLVM | V8 | compiler-toolkit |
   | --- | --- | --- | --- |
   | stage | a function after a pass | a function's graph after a TurboFan phase | a function after ign, tjs or a mid pass |
   | node | an IR instruction | a graph node, or a Turboshaft operation | an op |
   | site | a source location (`!dbg`) | a bytecode instruction | a bytecode instruction (its `loc`) |
   | event | an optimization remark | a tier, compile, IC, map, feedback or deopt record | a refusal or a bailout |

2. **Domain names are fragments, not core.** `ics()` is `events("ic")`, `passes()` is `stages("middle")`. The core
   never grows a method for one compiler; a domain ships its shorthands as a fragment written in the grammar above.
3. **Outside a run-time lambda, everything is a plan; inside one, everything is a value.** Lambdas given to fragment
   methods and to `doc` run when you build or read; lambdas given to `where`, `select`, `q.metric`, `fields` and join
   keys run inside `q.run` and receive strict views (§4.1).
4. **Plans are pure; changes are an overlay.** The capture is shared, verified and read-only. The only things a
   session writes are notes, which stay in the session and come back as events of kind `note` (§4.9).
5. **One registry of docs.** `doc()`, `q.help`, `q.complete`, the fixes in error messages and the highlights a UI
   draws all read the same entries (§4.7).

### 2.2 The nouns' fields

The Go shapes are in doc 01 §4.2; these are their JavaScript fields.

| noun | fields |
| --- | --- |
| stage | `track`, `compile`, `ordinal`, `name`, `changed`, `measures` (`{nodes: 60, "op:Phi": 4, …}`), `delta`, `ref` |
| node | `id`, `op`, `label`, `inputs` (ids), `site` (or `null`), `attrs` (the compiler's own fields, unchanged) |
| site | `key`, `function`, `offset`, `position`, `file`, `line`, `column`, `text`; V8 adds `slot` and `feedback` |
| event | `kind`, `type`, `function`, `site`, `time`, `ref`, then the fields of its kind |

`kind` is where an event comes from (`ic`, `deopt`, `remark`); `type` is its subtype within that source (`LoadIC`,
`deopt-eager`, `missed`). A core field a domain cannot fill is `null` (an LLVM site has no `offset`); a domain's own
field read on another domain's record is an error (`notInDomain`, §4.8).

### 2.3 What each domain supplies

| | llvm | v8 | ctk |
| --- | --- | --- | --- |
| tracks | `middle`, `backend` | `turbofan`, `turboshaft`, `codegen`, per compile (doc 01 §5.5) | `ign`, `tjs`, `mid` |
| event kinds | `remark` | `tier`, `compile`, `ic`, `map`, `feedback`, `deopt` | `refused`, `bailout` |
| node `op` | the opcode (`alloca`) | the opcode (`Float64Mul`); Turboshaft's title (`FloatBinop`) | the op (`mul`, `call`) |
| site key | input digest, line, column | function id, bytecode offset (doc 01 §5.4) | function id, offset from `loc` |
| fragment | `llvm.v1`: today's names (§4.10) | `v8.v1`: `ics`, `deopts`, `feedback`, `history`, `compiles` | `ctk.v1` (phase 4) |

Every domain also has the event kind `note` (§4.9).

---

## 3. Examples, from simple to complex

The outputs below were checked in phase 3 on the fixture `pkg/v8/testdata/capture-v8`, where the variant called `full`
here is named `mandel`, and on the LLVM fixture `capture-sum`; `pkg/v8/query_test.go` runs §3.1 to §3.13 (diary Step
12). Outputs that need compiler-toolkit (§3.12's work list) or a variant the fixture does not have are marked.
Addresses differ from run to run.

### 3.1 Navigating: eager handles

```js
a.variants()
// [{variant: "ctk", domain: "ctk", …}, {variant: "full", domain: "v8", …},
//  {variant: "probe", domain: "v8", …}, {variant: "wasm32-o2", domain: "llvm", …},
//  {variant: "x86_64-o2", domain: "llvm", …}]
full.functions()                // the names full.function(name) takes
// ["(top)", "point", "run"]
full.functions({compiled: true})  // the functions TurboFan compiled
// ["point", "run"]
point.describe()                  // v8.v1: extent, bytecode, compiles, code objects
point.tracks()
// {stages: ["turbofan", "turboshaft", "codegen"],
//  events: ["tier", "compile", "ic", "map", "feedback", "deopt", "note"]}
sum.tracks()
// {stages: ["middle", "backend"], events: ["remark", "note"]}
```

A handle is a value that can be looked at at once. It builds plans; it is not one. (Tiers and compiles: doc 01 §2.6.)
The `ctk` variant arrives in phase 4.

### 3.2 A first plan: a stage, its nodes, a count

```js
const lowering = point.stages("turbofan").at("V8.TFSimplifiedLowering")
q.run(lowering.nodes({op: "Float64Mul"}).count())        // → 4

// The same three steps on LLVM; before is the previous stage of the same track.
const sroa = sum.stages("middle").at("SROAPass")
q.run(sroa.before.nodes({op: "alloca"}).count())          // → 4
q.run(sroa.nodes({op: "alloca"}).count())                 // → 0
```

(Doc 01 §2.7 and §1.1.)

### 3.3 Measuring a track

```js
const fmul = q.count(q.nodes({op: "Float64Mul"}))
const allocas = q.count(q.nodes({op: "alloca"}))

q.run(point.stages("turbofan").measure(fmul).changes())
// [{stage: "V8.TFSimplifiedLowering", before: 0, after: 4, delta: 4, …},
//  {stage: "V8.TFEarlyOptimization", before: 4, after: 3, delta: -1, …}]
q.run(sum.stages("middle").measure(allocas).changes())
// [{stage: "SROAPass", ordinal: 6, before: 4, after: 0, delta: -4, …}]
```

One metric definition, one chain of verbs, two compilers. The rows are today's change rows (`ChangeRows`), so a gap
between two measured stages is still marked as one.

### 3.4 Events: the same row verbs

```js
q.run(pt.events("ic").select("type", "site.offset", "site.text", "from", "to", "key"))
// [{type: "LoadIC", "site.offset": 0, "site.text": "GetNamedProperty a0, [0], [1]",
//   from: "0", to: "1", key: "x"},
//  {type: "LoadIC", "site.offset": 5, "site.text": "GetNamedProperty a0, [1], [3]",
//   from: "0", to: "1", key: "y"}]

q.run(add.events("deopt").select("compile", "reason", "site.offset", "feedbackAtCompile"))
// [{compile: 0, reason: "not a Smi", "site.offset": 2,
//   feedbackAtCompile: "BinaryOp BinaryOp:SignedSmall"},
//  {compile: 3, reason: "not a Number or Oddball", "site.offset": 2,
//   feedbackAtCompile: "BinaryOp BinaryOp:Number"}]

const wasm = a.variant("wasm32-o2").function("sum_squares")
q.run(wasm.events("remark").where({type: "missed"}).first())
// {kind: "remark", type: "missed", pass: "loop-vectorize",
//  message: "the cost-model indicates that vectorization is not beneficial",
//  site: {file: "sum.c", …}, …}
```

(Doc 01 §2.4, §2.8, §1.1.)

### 3.5 Sites: the noun that joins

```js
q.run(point.sites().where(s => s.offset >= 13 && s.offset <= 18))
// [{offset: 13, text: "Ldar r0", slot: -1, position: -1, …},
//  {offset: 15, text: "Mul r0, [2]", slot: 2, position: 278, …},
//  {offset: 18, text: "Star4", slot: -1, position: -1, …}]
point.site(37)                                   // eager: one site
// {key: "point#55160ecf8fad@37", offset: 37, text: "Mul r0, [7]", slot: 7,
//  feedback: "BinaryOp BinaryOp:Number", line: 9, column: 18, …}

// Nodes are placed at sites; a TurboFan node through its origin chain (doc 01 §2.7).
q.run(point.stages("turbofan").at("V8.TFLoadElimination").nodes({site: 37}))
// [{id: 79, op: "NumberMultiply", …}]

// The chain itself: from one node back to its site, one origin step per entry.
const n77 = q.run(point.stages("turbofan").last().node(77))
n77.attrs.chain
// [{phase: "V8.TFTypedLowering", node: 77, op: "Float64Mul",
//   reducer: "TypedOptimization"},
//  {phase: "V8.TFBytecodeGraphBuilder", node: 38, op: "SpeculativeNumberMultiply",
//   bytecode: 21}]
n77.site
// {key: "point#55160ecf8fad@21", offset: 21, text: "Mul r1, [3]", slot: 3,
//  feedback: "BinaryOp BinaryOp:Number", …}
```

A V8 function's sites are its bytecode instructions. The first revision proposed a `trace()` verb for the chain; phase
3 keeps the chain as a node attribute (`attrs.chain`) and its end as the node's `site`, which a plan reads like any
other field.

### 3.6 Specs first, lambdas when needed

```js
// A spec is data: explain() shows it, params() finds parameters in it,
// and an unknown field in it is an error when the plan is built.
q.run(pt.events("ic").where({type: "LoadIC", to: "1"}).count())            // → 2
// A lambda is the escape hatch: anything JavaScript can test.
q.run(pt.events("ic").where(e => e.from !== e.to && e.key.length === 1).count())

// q.metric: a run-time lambda over one snapshot; inside it, g.nodes(…) is an array.
const realCalls = q.metric("calls other than interrupt checks", g =>
  g.nodes({op: "Call"}).filter(n => !/Interrupt|StackGuard/.test(n.label)).length)
q.run(realCalls.at(run.stages("turbofan").last()))                          // → 0
q.run(run.stages("turbofan").measure(q.count(q.nodes({op: "Allocate"})))
        .where(m => m.value > 0).count())                                   // → 0
```

The last two answer doc 01 §5.6's first question: the five calls left in `run`'s final graph are interrupt checks, and
no phase holds an allocation (doc 01 §2.7).

### 3.7 Parameters become controls

```js
const phase = q.param.choice("phase", point.stages("turbofan").names(),
                             {default: "V8.TFSimplifiedLowering"})
  .doc({label: "TurboFan phase", widget: "select"})
const ops = q.param.regex("ops", {default: "^Float64"})
  .doc({label: "node operations", widget: "text"})
const minDelta = q.param.int("minDelta", {min: 1, max: 20, default: 1})
  .doc({label: "smallest change", widget: "slider"})

// A parameter stands where a value stands in a plan; it gets its value at q.run.
const nodesAt = point.stages("turbofan").at(phase).nodes({op: ops})
  .select("id", "op", "site.offset", "site.text")
const moves = point.stages("turbofan").measure(q.count(q.nodes({op: ops}))).changes()
  .where((c, ctx) => Math.abs(c.delta) >= ctx.param(minDelta), {dependsOn: [minDelta]})
const view = q.bundle({nodesAt, moves})
  .doc({title: "Where do the float operations come from?"})

view.params()                // in the order the plan reaches them
// [{name: "ops", kind: "regex", default: "^Float64", widget: "text", …},
//  {name: "phase", kind: "choice", choices: [11 turbofan phases], widget: "select", …},
//  {name: "minDelta", kind: "int", min: 1, max: 20, default: 1, widget: "slider", …}]
q.run(view, {bindings: {phase: "V8.TFEarlyOptimization", ops: "Mul$"}})

// Handles are eager, so the function is chosen between plans built in advance.
const which = q.param.choice("function", ["point", "run"])
const perFunction = q.choose(which, {
  point: point.stages("turbofan").measure(fmul).changes(),
  run:   run.stages("turbofan").measure(fmul).changes(),
})
q.run(perFunction, {bindings: {function: "run"}})
// run's own changes: Float64Mul +6 at SimplifiedLowering (point's four, inlined, and
// two of run's), +1 at EarlyOptimization
```

### 3.8 Docs: static, computed, on results, for completion

```js
// Static. doc(spec) returns a documented copy: plans, metrics and params never change.
const fmulDoc = fmul.doc({title: "machine float multiplies", unit: "nodes",
                          summary: "Float64Mul nodes in a TurboFan graph"})

// Supplied by the domain and computed from the live handle when read.
point.doc()
// {title: "point · v8 · full",
//  summary: "compiled by TurboFan 1 time (opt ids 0) · mandel-900.js under node v22.23.5
//            (V8 12.4.254.21-node.57) · tracks turbofan, turboshaft, codegen
//            · events compile 6, feedback 30, ic 2, tier 17",
//  members: [{name: "tracks", signature: "tracks()", from: "core", …}, …,
//            {name: "ics", from: "v8.v1", signature: "ics(spec?)",
//             summary: "the function's inline-cache events"}, …],
//  unavailable: []}

// Computed from a result: env.result is set when the doc of a result is read.
const deopts = add.events("deopt").doc((plan, env) => ({
  title: "deopts of add",
  summary: env.result ? env.result.rows.map(r => r.reason).join("; ") : "not run yet",
  highlights: env.result
    ? env.result.rows.map(r => ({site: r.site, tone: "warn", note: r.reason}))
    : [],
}))
q.run(deopts).doc()
// {title: "deopts of add", summary: "not a Smi; not a Number or Oddball",
//  highlights: [{site: {key: "add#…@2", text: "Add a0, [0]", line: 1, column: 31},
//                tone: "warn", note: "not a Smi"}, …]}

// Completion reads the same registry: an object and a prefix, no parser.
q.complete(point, "st")
// [{insert: "stages(", signature: "stages(track, options?)",
//   summary: "the function's stages in one track, in order", from: "core",
//   choices: ["turbofan", "turboshaft", "codegen"]}]
q.complete(point.stages("turbofan"), "me")
// [{insert: "measure(", signature: "measure(metric)", summary: "…"}]
```

A highlight names a site, and every site resolves to a position in the program's text, so a UI can mark the source
(add's deopt location `probe.js:1:31`: doc 01 §2.8).

### 3.9 Diagnostics

```js
point.stage("turbofan")
// QueryError [unknownMethod] a v8 function has no member stage; did you mean
//   stages(track, options?)?
//   fix: a.variant("full").function("point").stages(…)

sum.ics()
// QueryError [notInDomain] ics() belongs to fragment v8.v1, and
//   a.variant("x86_64-o2").function("sum_squares") is a llvm function; its tracks are
//   backend, middle and its event kinds are remark, note
//   fix: the grammar form is events("ic"); here:
//   a.variant("x86_64-o2").function("sum_squares").events("remark")

point.stages("turbofan").nodes({op: "Phi"})
// QueryError [needStage] nodes() selects inside one stage;
//   a.variant("full").function("point").stages("turbofan") is a list of stages
//   fix: .at("<stage>").nodes(…), .last().nodes(…), or .measure(q.count(q.nodes({ … })))

q.run(point.stages("turbofan").last().nodes().where(n => n.opcode === "Phi"))
// QueryError [unknownField] node field "opcode" is unknown.
//   Valid: id, op, label, inputs, site, attrs

q.run(point.stages("turbofan").where(s => s.nodes().length > 60))
// QueryError [valueInLambda] inside a run-time lambda a stage is a value, without nodes()
//   fix: .where(s => s.measures.nodes > 60), or measure a metric:
//   .measure(q.count(q.nodes({ … })))

point.events("deopt").count().value
// QueryError [notEvaluated] this is a plan
//   (a.variant("full").function("point").events("deopt").count()); .value belongs to
//   its result   fix: q.run(plan).value

// a variant captured with --v8-flags=--no-log-ic:
q.run(a.variant("full-nolog").function("pt").events("ic"))
// {kind: "rows", unit: "events", status: "unavailable", reason: "missingLogIC",
//  why: "full-nolog was captured without --log-ic, so it has no ic events
//        (that is not zero events)", count: 0, rows: []}
a.variant("full-nolog").doc().unavailable
// [{kind: "ic", flag: "--log-ic"}]
```

### 3.10 Fragments: shorthands and extensions

```js
// A plain function that returns a plan is already a build-time abstraction.
const floatMoves = fn =>
  fn.stages("turbofan").measure(q.count(q.nodes({op: /^Float64/}))).changes()
q.run(floatMoves(run))

// A fragment adds a name, a version, docs, and a place on handles and rows.
// The v8 domain ships its shorthands this way (doc 01 §5.5; an excerpt: v8.v1 also has
// feedback, compiles and describe):
q.fragment("v8.v1").on("v8.function", {
  ics:     (fn, spec) => fn.events("ic").where(spec || {}),
  deopts:  fn => fn.events("deopt"),
  history: fn => fn.events("tier"),
})

// A user's fragment. Methods run at build time; fields run at run time, per row.
const speculation = q.fragment("ctk.speculation.v1")
  .on("v8.function", {
    hotCalls: fn => fn.stages("turbofan").last().nodes({op: "Call"})
                      .where({interruptCheck: false}),
  })
  .fields("v8.node", {
    interruptCheck: n => /Interrupt|StackGuard/.test(n.label),
    machine:        n => /^(Float64|Int32|Int64|Word)/.test(n.op),
  })
  .doc({summary: "what speculation bought, per function",
        members: {hotCalls: "calls in the final graph other than interrupt checks",
                  machine: "the node is a machine operation"}})

q.use(speculation)                                   // for the whole session
q.run(run.hotCalls().count())                        // → 0
q.run(point.stages("turbofan").last().nodes().where({machine: true}).count())
point.use(speculation).hotCalls()                    // for one handle only
```

### 3.11 Comparing runs

```js
const x86 = sum
const changed = fn => fn.stages("middle").where({changed: true})
q.run(q.compare(changed(x86), changed(wasm)).matchOn("name")
        .where(r => r.only !== "both").select("name", "only"))
// [{name: "TailCallElimPass", only: "left"}, {name: "LoopVectorizePass", only: "left"},
//  {name: "LoopLoadEliminationPass", only: "left"}]

// The same verb on two V8 runs (illustrative: a variant run with
// --max-inlined-bytecode-size=0, doc 01 §5.1), with a measure on each side.
const noInline = a.variant("full-noinline").function("run")
q.run(q.compare(run.stages("turbofan").measure(fmul),
                noInline.stages("turbofan").measure(fmul)).matchOn("stage"))
// one row per phase: {stage, only, left: [{value, …}], right: [{value, …}]}
```

The first query is today's `a.comparePasses` (doc 01 §1.1) written in the grammar.

### 3.12 Joins: within a run, and across compilers

```js
// A join nests: each left row receives the array of right rows with the same key.
// Which transition made the map each of pt's loads saw? (doc 01 §2.5, §5.6)
q.run(pt.events("ic")
  .join(probe.events("map").where({type: "Transition"}),
        {on: {left: "map", right: "to"}, as: "madeBy"})
  .select(e => ({key: e.key, map: e.map, madeBy: e.madeBy.map(m => m.name)})))
// [{key: "x", map: "0xaa910c18171", madeBy: ["y"]},
//  {key: "y", map: "0xaa910c18171", madeBy: ["y"]}]

// apps/js's work list: per instruction with feedback, V8's feedback, what TurboFan
// made of it, and what apps/js made of it (doc 01 §6.4).
const ours = a.variant("ctk").function("point")
const worklist = point.sites().where(s => s.slot >= 0)
  .join(point.stages("turbofan").last().nodes({op: /^Float64/}),
        {on: "site", as: "turbofan"})
  .join(ours.stages("mid").last().nodes(), {on: "site", as: "ours"})
  .select(s => ({
    offset: s.offset, text: s.text, feedback: s.feedback,
    turbofan: s.turbofan.map(n => n.op + " #" + n.id),
    ours: s.ours.map(n => n.label),
  }))
q.run(worklist)
// [{offset: 15, text: "Mul r0, [2]", feedback: "BinaryOp:Number",
//   turbofan: [], ours: ["call GenericMultiply"]},
//  {offset: 21, text: "Mul r1, [3]", feedback: "BinaryOp:Number",
//   turbofan: ["Float64Mul #77"], ours: ["call GenericMultiply"]}, …]

q.explain(worklist)
// {nodes: [{id: 1, kind: "rows", label: "….select(…)", inputs: [2]},
//          {id: 2, kind: "join", label: "….join(…, {on: site, as: ours})",
//           inputs: [3, 6]},
//          {id: 3, kind: "join", label: "….join(…, {on: site, as: turbofan})",
//           inputs: [4, 5]},
//          {id: 4, kind: "sites", label: "full/point.sites().where(…)"},
//          {id: 5, kind: "nodes", label: "full/point.stages(turbofan).last()…"},
//          {id: 6, kind: "nodes", label: "ctk/point.stages(mid).last().nodes()"}],
//  shared: [], params: [], sources: ["v8 full", "ctk ctk"]}
```

The `ours` column follows the sketch of doc 01 §6.3: compiler-toolkit does not write its stages yet. The map
addresses in the first join are keys within one run; §4.3 says why that is allowed there and refused across runs.

### 3.13 Direct mode: stepping through a track, and writing notes

```js
const c = point.stages("turbofan").cursor()       // eager and stateful; no q.run
c.stage
// {track: "turbofan", compile: 0, ordinal: 0, name: "V8.TFBytecodeGraphBuilder",
//  measures: {nodes: 60, …}, …}
c.seek(s => s.delta["op:Float64Mul"] > 0)         // forward to the first match
// {ordinal: 8, name: "V8.TFSimplifiedLowering", …}
c.diff({op: /^Float64|^Checked/})
// {"op:Float64Add": 5, "op:Float64Mul": 4, "op:CheckedTaggedToFloat64": 4, …}
c.nodes({op: "Float64Mul"}).forEach(n =>
  q.session.note(n.site, "machine multiply from " + c.stage.name, {tag: "fmul"}))

// A note is an event of kind "note": the next plan reads what was written.
q.run(point.events("note").where({tag: "fmul"}).select("site.offset", "text", "by"))
// [{"site.offset": 21, text: "machine multiply from V8.TFSimplifiedLowering",
//   by: {session: "…", cell: …, time: "…"}}, …]
```

(The phase and its changes: doc 01 §2.7.)

### 3.14 An agent's sweep, saved with provenance

```js
q.use(speculation)
a.variants({domain: "v8"}).forEach(d => {
  const v = a.variant(d.variant)
  v.functions({compiled: true}).forEach(name => {
    const c = v.function(name).stages("turbofan").cursor()
    const speculative = c.nodes({op: /^Speculative/})   // in the first phase
    c.last()
    speculative.forEach(n => {
      const now = c.nodes({site: n.site})               // what that site became
      q.session.note(n.site, n.op + " → " + (now.map(m => m.op).join(", ") || "none"),
                     {tag: "lowering"})
    })
  })
})

const report = q.bundle({
  lowering: q.session.notes({tag: "lowering"})
              .select("site.function", "site.offset", "text"),
  deopts:   a.events("deopt").select("variant", "site.function", "reason",
                                     "feedbackAtCompile"),
}).doc((plan, env) => ({
  title: "What TurboFan did with every speculation",
  summary: env.result
    ? env.result.outputs.lowering.count + " speculative operations followed" : "",
}))
results.save("v8-lowering-sweep", q.run(report))
```

The sweep moves through evidence directly; what it learns becomes events; the report is an ordinary plan over them,
saved with the session, the source digest and the repository's HEAD, as `results.save` does today.

---

## 4. Semantics

### 4.1 Plans, values, and when a lambda runs

| a lambda given to | runs | receives | returns |
| --- | --- | --- | --- |
| a fragment method, `.on(target, {m: (h, …args) => …})` | when the member is called: build time | the handle and the arguments | a plan, a handle or a value |
| `doc(fn)` | each time the doc is read | the object and `env` = `{bindings, result}` | a doc spec |
| a plain helper, `fn => plan` | when called | anything | anything |
| `where`, `select`, a join key | inside `q.run`, once per row | a strict view of the row, and `ctx` (`ctx.param`) | a boolean, an object, a key |
| `q.metric(name, g => …)` | inside `q.run`, once per stage | a snapshot: `g.stage`, `g.nodes(spec)`, `g.node(id)`, `g.text()` | a number |
| `.fields(target, {f: row => …})` | inside `q.run`, when the field is first read | a strict view of the row | the field's value |
| a cursor's `seek(pred)` | at once | a stage value | a boolean |

A run-time lambda receives values: the plan-building methods do not exist on them, and calling one raises
`valueInLambda` with the plan to build outside instead (§3.9). A build-time lambda can build anything, but sees no
rows. Run-time lambdas must be pure: `q.run` memoizes results, and a lambda that reads changing session state makes
two runs of one plan disagree.

### 4.2 Specs before lambdas

A **spec** is an object of field matchers, accepted by `where`, `nodes`, `sites`, `events(kind, spec)` and `q.nodes`.
A matcher is a value (equal), a RegExp (tested against a string), an array (any of), a parameter (bound at run time),
or a nested spec for an object field (`{site: {function: "point"}}`). For a site, a number means the offset and a
string the key.

Specs are data. `q.explain` prints them, `params()` finds the parameters in them, completion knows their fields, and
an unknown field in a spec is an error when the plan is built rather than when a row reaches a lambda. Lambdas remain
for anything a spec cannot say; a lambda that reads a parameter names it in `dependsOn`, as today
(`60-compare-params-module.js:152-161`).

### 4.3 Joins

`left.join(right, {on, as})`:

- **`on`** is `"site"` (the site keys of doc 01 §5.4: a row's `site.key`, or its own `key` when the row is a site), a
  field path present on both sides, or `{left, right}`, each a field path or a run-time key lambda.
- **`as`** names the field that receives the matches; the default is `matches`. A name the left rows already have is
  an error.
- **The join nests.** Every left row comes out once, in order, with the array of matching right rows, in the right
  side's order; a row without matches gets `[]`. An inner join is `.where(r => r.ours.length > 0)`; a flat table is a
  `select` over the array. Nothing is dropped and nothing is multiplied, so a second join composes with the first.
- **Cost.** The right side is evaluated once per `q.run` and indexed by key: one pass over each side.
- **Keys from one run.** Addresses (maps, code objects) and optimization ids mean something only inside one run (doc
  01 §5.4). A domain marks such fields run-local in its docs; a join on a run-local key whose two sides come from
  different variants raises `runLocalKey`.
- **Across programs.** Site keys contain the bytecode digest (V8 and compiler-toolkit) or the input file's digest
  (LLVM), so a site join cannot pair two different instructions, even across different program texts. The result's
  provenance records whether the programs' digests are equal.

### 4.4 Comparisons

`q.compare(left, right)` keeps today's meaning when both arguments are value plans (`60-compare-params-module.js:57-120`).
When both are row plans, it matches the two lists by `.matchOn(key)` (field paths; the default for stage rows is
`name`, for measurements `stage`) and returns one row per key: `{<key>, only: "left" | "right" | "both", left, right}`,
in the left side's order, then the keys found only on the right. `left` and `right` are arrays of the rows with that
key on each side, as a join nests them (§4.3), so a key repeated on one side loses nothing. `percentChange` and `asEndpoints` apply to value
comparisons only.

### 4.5 Parameters

- **Kinds**: `int` (`min`, `max`, `default`), `choice` (a list of values), `regex` (bound as a string, compiled when
  the plan runs), `text`, `bool`.
- **Where a parameter stands**: any spec value; `at(param)`; options such as `{compile: param}`; `limit(param)`; the
  first argument of `q.choose`. Not in navigation: `a.variant(param)` is refused, because handles are eager. To vary a
  handle, build one plan per value and choose with `q.choose(param, {value: plan, …})`; only the chosen case runs.
- **`plan.params()`** lists every parameter reachable in the plan's DAG (in specs, picks, options, `dependsOn` and
  every case of `q.choose`) with its doc (`label`, `widget`, `hint`). A UI renders them as controls, and
  `q.run(plan, {bindings})` binds them. An unbound parameter takes its default; one without a default raises
  `unboundParam`, as today (`60-compare-params-module.js:144-151`).

### 4.6 Fragments

- `q.fragment(name)`: the name is dotted and ends in a version, `.vN`, as today.
- **`.on(target, methods)`** adds build-time methods. Targets are the handles: `archive`, `variant`, `function`,
  `stage` (a picked stage) and `site`, optionally with a domain: `v8.function`. A method is `(handle, ...args) => …`.
- **`.fields(target, fields)`** adds run-time fields to rows. Targets are `stage`, `node`, `site` and `event`, with an
  optional domain, and for events an optional kind (`v8.event.ic`). A field is `row => value`, computed when first
  read, at most once per row per run, and usable in specs, in `select` and in docs.
- **`.doc(spec | fn)`** documents the fragment; `members: {name: text}` documents each member.
- **Installation.** A domain's fragments are installed on its handles when a session starts. `q.use(f)` installs a
  user's fragment for the session; `handle.use(f)` returns a copy of the handle with it.
- **Collisions.** A fragment may not define a core member (`fragmentShadowsCore`), and two installed fragments may not
  define the same member on the same target (`fragmentCollision`, naming both). A member called on a handle of another
  domain raises `notInDomain`.

### 4.7 Docs

- **Attaching.** `x.doc(spec)` and `x.doc(fn)` return a documented copy; nothing is changed in place, as
  `metric.label(text)` does today (`40-snapshots-states-metrics.js:243`). Handles, plans, results, metrics, selectors,
  parameters and fragments all take docs.
- **Reading.** `x.doc()` returns the resolved entry.
- **Fields**: `title`, `summary`, `signature`, `unit`, `label`, `widget`, `hint`, `choices`, `members`, `highlights`,
  `see`, `examples`, and `x`, a free object for anything else. Any other field is an error (`unknownDocField`), so a
  misspelt `sumary` is caught instead of silently lost.
- **Computed docs.** `fn(self, env)` runs on every read, with `env = {bindings, result}`; `result` is set only when the
  doc of a result is read, so reading a doc never runs a plan. A doc function that throws yields
  `{title, docError: message}`: reading docs never throws, because completion and UIs read them constantly.
- **Highlights**: `{site, tone, note}` with `tone` one of `info`, `good`, `warn`, `error`. Each site is resolved to
  `{key, function, position, line, column, text}`.
- **The registry.** Core entries (every core member: signature, summary, one runnable example), the entries each
  domain registers (doc 01 §4.3), fragment entries, and docs attached by users. `q.help(x)` renders an entry as text,
  and today's help topics become entries. `q.complete(x, prefix)` lists the members of `x` that start with `prefix`,
  each with its entry. The diagnostics of §4.8 take their suggestions from the same entries.

### 4.8 Diagnostics

Every public object (handles, plans, selectors, fragments) is returned through one Proxy factory. Its `get` trap
returns a known member; returns `undefined` for symbols, `then`, `toJSON` and `inspect`, as the strict views do today
(`10-plans-and-scopes.js:320`); and otherwise throws a `QueryError` whose code says what went wrong and whose `fix` is
the call to make instead:

| code | when | fix built from |
| --- | --- | --- |
| `unknownMethod` | a member that exists nowhere | the nearest member names in the registry |
| `notInDomain` | a member or field of another domain's fragment | that domain's equivalent core expression |
| `needStage` | `nodes`, `node`, `text` on a list of stages | `at`, `first`, `last`, or a metric |
| `valueInLambda` | a plan method called on a value inside a run-time lambda | the plan to build outside |
| `unknownField` (today) | a field a row does not have, in a lambda or a spec | the row's fields |
| `notEvaluated` (today) | a result field read on a plan | `q.run(plan).field` |
| `notAPlan` (today) | `q.run` given something else | what it received, and the call |
| `unboundParam` (today) | a parameter without binding or default | the `bindings` to pass |
| `runLocalKey` | a join across variants on an address or id | a key valid across runs |
| `fragmentCollision`, `fragmentShadowsCore` | an extension that hides another member | the two definitions |
| `unknownDocField` | a doc spec with a field docs do not have | the doc fields, and `x` |

Missing evidence is not an error. A query whose records were not captured answers with a status,
`{status: "unavailable", reason, why}`, as `remarks` does today (`65-passes-remarks-capture.js:32-38`), so an empty
list always means "captured, and none".

### 4.9 Direct mode: cursors and notes

- **Cursors.** `rows.cursor()` on stage rows or event rows returns an eager object: `stage` (or `event`), the current
  value; `index`, `length`; `next()`, `prev()`, `first()`, `last()`, `at(nameOrOrdinal)`; `seek(pred)`, which moves
  forward to the first value after the current one that satisfies `pred`; `nodes(spec)`, `node(id)`, `text()` and
  `diff(spec)` for stages. A move returns the new current value, or `null` at an end without moving. A cursor runs
  the same plans `q.run` does, so its values, references included, are the values the matching plan returns.
- **Notes.** `q.session.note(site, text, attrs)` records a note at a site (a site value or handle, or a node, whose
  site is used) with optional JSON attributes, and returns `{note: id}`. Notes are events of kind `note` on the site's
  function: `fn.events("note")`, `v.events("note")` and `q.session.notes(spec)` read them. A note's fields are
  `kind`, `type` (`"note"`), `site`, `text`, its attributes, and `by: {session, cell, time}`.
- **Lifetime.** Notes belong to the session and never change the capture; their reference is `{session, cell}`, not
  a byte range (doc 01 §4.2). `results.save` keeps them, with their provenance. A new session starts without notes.
  `q.session.pin` stays as it is.

### 4.10 Today's names

Every name below keeps working; phase 1's rule (every LLVM query answers exactly as before) holds through phase 2.
The legacy names are the `llvm.v1` fragment, and the docs mark them legacy and show the grammar's form.

| today | in the grammar |
| --- | --- |
| `fn.timeline(phase, {follow})` | `fn.stages(track, {follow})`; `follow` stays an llvm option |
| `fn.events(phase)`, `run.events(phase)`, `a.events(phase)`, `a.events()` | `stages(track)` (see below) |
| `run.phases()` | `v.tracks()` |
| `fn.passes()` | `fn.stages("middle")`, whose rows carry `PassStep`'s fields |
| `fn.remarks({kind})`, `run.remarks()…` | `fn.events("remark").where({type})` |
| `a.comparePasses({left, right, function})` | `q.compare(l.stages(t).where({changed: true}), r…).matchOn("name")` |
| `q.ir.instructions().opcode(x).count()` | `q.count(q.nodes({op: x}))`; `q.ir` stays for its type and pointer filters |
| `q.fragment(n).on("irFunction", m)`, `fn.with(f)` | `.on("llvm.function", m)`, `fn.use(f)` |
| `q.help("plans")` and the other topics | the same text, rendered from the registry |

**`events` with an argument that names a track.** Today `events(phase)` selects dumps, and in the grammar
`events(kind)` selects events at sites. The two never meet: an argument that names a track of the domain, or no
argument at all, keeps today's meaning; an argument that names an event kind selects events. `core.domain` refuses a
domain whose track and event-kind names overlap (doc 01 §4.3). The archive-wide form therefore always needs a kind:
`a.events("deopt")`. The rename that would remove the overlap is discussed in §6.

---

## 5. Design decisions

**A1. Four nouns and one grammar for every domain.** Context: LLVM's API and the first revision's V8 API differed in
every name. Alternatives: a V8 API beside LLVM's; a generic API with domain-specific escape methods. Decision: stage,
node, site and event, the plan verbs of today, joins, comparisons, parameters, fragments and docs; a domain supplies
tracks, kinds, fields and a fragment. Rationale: the surface does not grow with each domain, and what one domain
records composes with another's. Status: proposed (doc 01 D9).

**A2. Sites are the join key.** Alternatives: joins by function and offset per pair of domains; joins by script
position. Decision: every node and event that can be placed carries a site with a canonical key (doc 01 §5.4, D8).
Rationale: one rule for every join, including joins across compilers, and a key that cannot pair different
instructions. Status: proposed.

**A3. Plans outside lambdas, values inside; specs before lambdas.** Alternatives: lambdas that may build and run
plans; a lambda-only filter API (today's `where`). Decision: §4.1 and §4.2. Rationale: a plan stays a DAG that can be
explained, memoized and parameterized, and the data parts of a query (specs) can be inspected, completed and
documented. Status: proposed.

**A4. Joins nest.** Alternatives: flat inner joins; flat outer joins. Decision: each left row with an array of matches.
Rationale: nothing is lost or multiplied, joins compose, and both flat forms are one verb away. Status: proposed.

**A5. Docs are attached, immutable, computed when read, and never throw; one registry feeds help, completion,
diagnostics and highlights.** Alternative: help topics as today plus a separate completion table. Rationale: one
source per fact, and docs that can describe a result. Status: proposed.

**A6. The only writes are session notes, and notes are events.** Alternatives: an annotation API beside the query API;
writing annotations into the capture. Rationale: the capture stays verified evidence (doc 01 §3.4), and what an agent
writes is queried with the grammar it already uses. Status: proposed.

**A7. Today's names stay, as the `llvm.v1` fragment; `events` dispatches on its argument.** Alternatives: rename
today's names (breaking saved scripts and the 25 examples of `pkg/doc/doc_test.go`); a new word for events at sites.
Rationale: phase 1's rule carries through phase 2, and the dispatch is unambiguous because `core.domain` keeps track
and kind names apart. Status: proposed; the rename is revisited before phase 3 (§8).

---

## 6. Alternatives considered

- **A V8 API beside the LLVM one** (the first revision of doc 01, §5.5): `ics()`, `phases()`, `graph()`, `origin()`,
  `survivors()`. Rejected: each domain grows the surface, and the V8 results could not be joined with compiler-toolkit's
  or measured with the plan engine without a second, parallel set of verbs.
- **A query language with its own parser** (SQL, Datalog). Rejected: JavaScript is already the language of the
  session, lambdas are its escape hatch, and a parser would be one more thing to document and diagnose.
- **Mutable builders.** Rejected: plans are shared between bundle members and between cells; a builder that changes
  in place would change every plan built from it.
- **A new word for events at sites** (`records`, `log`). Kept open (§8): `events` is the word both domains use, and
  the dispatch of §4.10 is unambiguous; renaming before phase 3 publishes the verb costs nothing.
- **An asynchronous or streaming API.** Rejected: a cell is synchronous with a deadline, and long work already has
  jobs (doc 01 §3.6).

---

## 7. Implementation plan

The work is doc 01's phase 2 (the core query surface, on LLVM), with the query side of phases 3 and 4.

### 7.1 Phase 2: the core surface, on LLVM

New core query files, concatenated with today's in file-name order (doc 01 §4.5). As built, they are
`45-domains-and-nouns.js`, `62-joins-compare-choose.js`, `72-fragments-docs-diagnostics.js` and
`76-cursors-and-notes.js` in `pkg/traceapi/query/`, numbered after the files whose classes they use (a class is not
hoisted); the llvm domain's files are `pkg/llvm/query/65-passes-remarks-capture.js` and `74-llvm-domain.js`, and the v8
domain's is `pkg/v8/query/82-v8-domain.js`. The plan was:

| file | contents |
| --- | --- |
| `12-domains-and-nouns.js` | `core.domain`; the four nouns and their views; `stages`, `events`, `sites`, `nodes`; `q.nodes`, `q.count`, `q.metric` over snapshots |
| `22-joins-and-compare.js` | `join`, row comparison, `q.choose` |
| `60-compare-params-module.js` (extended) | the `regex`, `text` and `bool` parameter kinds; `plan.params()` |
| `72-fragments-docs-diagnostics.js` | fragments with targets and fields, `q.use`, `handle.use`; `doc()`, the registry, `q.complete`; the Proxy factory and the new error codes |
| `76-cursors-and-notes.js` | cursors; `q.session.note`, `q.session.notes`; notes as events |

The llvm domain registers itself: stages are today's timelines with `PassStep`'s fields joined by ordinal; snapshots
are `irSnapshot` and `machineSnapshot` mapped to nodes; sites are debug locations; events are remarks. Today's names
become the `llvm.v1` fragment (§4.10).

Tests:

- **Golden pairs** on the `capture-sum` fixture: each pair must give equal results.

  | legacy | grammar |
  | --- | --- |
  | `fn.timeline("middle").measure(q.ir.instructions().opcode("alloca").count()).changes()` | `fn.stages("middle").measure(q.count(q.nodes({op: "alloca"}))).changes()` |
  | `fn.passes()` | `fn.stages("middle")`, `PassStep` fields |
  | `fn.remarks({kind: "missed"})` | `fn.events("remark").where({type: "missed"})` |
  | `a.comparePasses({left, right, function})` | `q.compare(…).matchOn("name")` (§3.11) |

- **Unchanged legacy behaviour**: doc 01 §4.6's checks, `pkg/doc/doc_test.go` included.
- **Diagnostics**: one test per error code of §4.8, asserting the code and the fix.
- **Docs**: every core member has a registry entry with a signature, a summary and an example; a test runs every
  example. Reading a doc whose function throws returns `docError`.
- **Parameters**: `params()` finds parameters in specs, picks, options, `dependsOn` and every `q.choose` case.
- **Cursors and notes**: a cursor's values equal the matching plan's; notes appear in `events("note")`; the capture
  verifies identically after a session that wrote notes.
- **Cost of the proxies**: time a 10,000-row `where` with and without the Proxy factory; record the result in the
  diary before deciding whether plans, and not only handles, go through it.

### 7.2 Phase 3: the v8 domain's query side

The v8 domain's query files register it (tracks, sites, event kinds, snapshots read through its bridge), ship the
`v8.v1` fragment and register its docs and run-local fields (doc 01 §5.5). Doc 01 §8.3's golden queries are written in
the grammar, and §3.2 to §3.9 of this document run as tests on the probe and mandel fixtures.

*As built* (commits a9cc977, f79464b and 4c30702): `pkg/v8/query_test.go` runs §3.1 to §3.11 and §3.13 on the fixture, with
the outputs above. Two changes came from running them: `functions()` returns names, with `{compiled: true}` added,
and the origin chain is `attrs.chain` instead of a `trace()` verb (§3.5).

### 7.3 Phase 4: the ctk domain and the cross-domain join

The ctk domain registers tracks `ign`, `tjs` and `mid` and sites from `loc`. §3.12's work list is a golden query: every
op of `point` with a slot joins to exactly one site, and the six multiplies appear with V8's outcome for each.

---

## 8. Open questions

- **Proxy cost in goja**: measured in phase 2 (diary Step 11), about 4 µs per call while a plan is built and nothing
  per row; plans go through the Proxy factory.
- **`events` or a new word** for events at sites: phase 3 kept `events`. A v8 handle has no dumps, so the word has one
  meaning there, and a track name given to it is an `unknownKind` that lists the v8 kinds (A7).
- **Which debug location is an LLVM site** when an instruction was inlined: the innermost location or the outermost
  `inlinedAt`. Decided in phase 2, with the fixture.
- **Sites of inlined TurboFan nodes**: answered in phase 3. `origin.bytecodePosition` of a node from an inlined
  function is an offset in the inlined function's bytecode, so such a node's site names the inlined function (doc 01
  §8.6; a golden test on `run`, which inlines `point`).
- **Notes beyond a session**: an overlay file per capture would let several sessions share notes. Not now;
  `results.save` covers it.
- **`codegen` stages as nodes**: the instruction sequences could become nodes; for now they are text.

---

## 9. References

- Doc 01: §1.2 (the two shapes), §2 (what V8 records), §3.5 (today's query side and its snapshot seam), §4.2 and §4.3
  (the core's records and the domain interface), §5.4 (canonical keys), §5.5 (what the v8 domain supplies), §6 (the
  compiler-toolkit join), §8 (the phases).
- `pkg/traceapi/query/10-plans-and-scopes.js`: plans, `q.run`, `runArgument`, strict views.
- `pkg/traceapi/query/20-rows-prints-timelines.js`: row plans and their verbs.
- `pkg/traceapi/query/30-archive-and-ir.js`: the archive, runs, function handles, today's `events`.
- `pkg/traceapi/query/40-snapshots-states-metrics.js`: states, snapshots, metrics, measured timelines.
- `pkg/traceapi/query/60-compare-params-module.js`: comparisons and parameters.
- `pkg/traceapi/query/70-fragments-and-sessions.js`: fragments, explain, session pins.
- `pkg/doc/03-trace-repl-js-api.md`: today's API reference, which phase 2 regenerates from the registry.
