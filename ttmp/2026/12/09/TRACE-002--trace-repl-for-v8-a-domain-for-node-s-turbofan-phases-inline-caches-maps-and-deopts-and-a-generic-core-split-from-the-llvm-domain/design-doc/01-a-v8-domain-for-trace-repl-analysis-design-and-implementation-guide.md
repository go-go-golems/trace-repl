---
Title: 'A V8 domain for trace-repl: analysis, design and implementation guide'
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
    - Path: repo://cmd/trace-repl/serve.go
      Note: 'newService: where archive, plugins and installers are wired'
    - Path: repo://pkg/traceapi/install.go
      Note: The bridge and query library that phase 1 splits into core and llvm
    - Path: repo://pkg/tracearchive/archive.go
      Note: Open, Verify, dialect parsing that phase 1 makes domain-driven
    - Path: repo://pkg/tracearchive/manifest.go
      Note: The capture format; Compiler becomes the domain key, Files is proposed
    - Path: repo://pkg/tracecapture/capture.go
      Note: The LLVM capture runner that moves behind the domain interface
    - Path: repo://pkg/traceplugin/plugin.go
      Note: The plugin boundary a domain extends
    - Path: repo://pkg/v8/capture.go
      Note: '§5.2 as built: the node run, flags, stdout stream, --keep program'
    - Path: repo://pkg/v8/model.go
      Note: '§5.3-5.4 as built: function ids, sites, compiles, origin chains'
ExternalSources: []
Summary: 'How trace-repl works today, what V8 (node 22.23.5) exposes about a function''s way through Ignition, inline caches, maps, TurboFan''s phases and deoptimization, and how to add a v8 domain beside the LLVM code by splitting trace-repl into a generic core and domains, with joins to compiler-toolkit''s apps/js. Second revision: snapshots, tracks, sites and file references in the core; canonical keys; the query API moved to design-doc 02.'
LastUpdated: 2026-12-09T13:05:33-05:00
WhatFor: Starting the core/domain split or the v8 domain; understanding what V8's traces contain and how they join
WhenToUse: Before writing code in phases 1 to 5 of TRACE-002, or before reading a V8 capture by hand
---

# A V8 domain for trace-repl: analysis, design and implementation guide

## How to read this document

This guide is for an engineer who knows Go and JavaScript but has not worked on trace-repl or inside V8. It explains
what trace-repl does today, what V8 can be made to print about a JavaScript function, and how to extend trace-repl so
that it answers questions about V8 the way it answers them about LLVM. Sections 1 to 3 describe what exists. Sections
4 to 7 are the design. Section 8 is the plan, and section 9 the glossary and references. The JavaScript API that sits
on top of the design is a document of its own, `design-doc/02-one-query-grammar-for-every-domain-the-unified-javascript-api.md`
(cited as **design-doc 02**); §5.5 here lists only what the v8 domain supplies to it.

**Second revision.** After review, the design changed in six places: the core's snapshot seam (§3.5, §4.2, §4.3),
references into files (§4.2, §4.4), tracks per IR and per compile (§4.2, D7), a variant as one run of one program
(§5.1, D6), canonical function and site keys (§5.4, D8), and the query API, which moved to design-doc 02 (§5.5, §5.6,
§6.4, D9). The plan gained a phase (§8.2): the core's query surface, built on LLVM before V8 arrives, so the phases
are now five. The first revision is commit 7e7924c.

Three kinds of statement appear, and they are kept apart:

- **Observed**: the output of a command run for this ticket. The commands are in the diary (`log/01-diary.md`), the
  scripts in `scripts/`, and verbatim excerpts in `sources/01-capture-excerpts.txt`.
- **From source**: read in trace-repl (`path:line`, at commit f51aa55), in compiler-toolkit (`apps/js/...` at
  `origin/main` b50fa0a; the benchmarks at branch `ctk-js-008/bench`, 5cc5441), or in V8 12.4.254.21 as node v22.23.5
  ships it under `deps/v8/` (cited as `log.cc:1917` and so on; §9.2 has the full paths).
- **Proposed**: the design. Every Go type, JavaScript API and file format in sections 4 to 7 that does not exist yet is
  marked *Proposed* or *Sketch*. Example results shown for a proposed API were computed from real captures by the
  prototype scripts in `scripts/`; the API around them does not exist.

All V8 observations come from node v22.23.5 (`process.versions.v8` is `12.4.254.21-node.57`) at
`~/.cache/ctk-js/node-v22.23.5-linux-x64/bin/node`, on an x86-64 laptop, on 2026-12-09.

---

## 1. What trace-repl is, and why it needs V8

### 1.1 The question trace-repl answers

An optimizing compiler runs a program through a long sequence of transformations. When the output is slow, or fast in
one setting and slow in another, the useful question is rarely "is the output slow" (a benchmark says that) but "which
transformation did, or failed to do, the thing that matters". trace-repl answers that question for LLVM. It records the
program after every pass of the pipeline, and then lets you ask, from the shell or from a JavaScript session, what each
pass changed.

Here is what that looks like on the 128 KB capture the repository uses as its test fixture
(`pkg/tracearchive/testdata/capture-sum`: `sum_squares` from `sum.c`, compiled for x86-64 and wasm32 at `-O2`):

```text
$ trace-repl passes -a pkg/tracearchive/testdata/capture-sum --variant x86_64-o2 \
    -f sum_squares --output-fields ordinal,pass,instructions,delta
| ordinal | pass                    | instructions | delta                     |
| 0       | Annotation2MetadataPass | 34           |                           |
| 5       | SimplifyCFGPass         | 32           | op:br -2                  |
| 6       | SROAPass                | 13           | op:load -7, op:store -6,  |
|         |                         |              | intrinsics -4,            |
|         |                         |              | op:alloca -4, op:call -4, |
|         |                         |              | op:phi +2                 |
| 19      | InlinerPass             | 13           | op:call -1, op:mul +1     |
...
```

(Observed, abridged and re-wrapped.) Ordinal 6 answers "where did the stack slots go": SROA removed the four `alloca`s
and the loads and stores through them. The same questions can be asked from a persistent JavaScript session, whose
bindings survive between requests:

```text
$ trace-repl serve --archive pkg/tracearchive/testdata/capture-sum \
    --addr 127.0.0.1:38911 &
$ sid=$(trace-repl open --addr 127.0.0.1:38911)
$ trace-repl eval --addr ... --session "$sid" \
    --code 'f = a.variant("x86_64-o2").function("sum_squares")'
$ trace-repl eval --addr ... --session "$sid" --code \
    'a.comparePasses({left: "x86_64-o2", right: "wasm32-o2", function: "sum_squares"})
       .filter(r => r.only !== "both").map(r => r.pass + " " + r.only)'
{"ok":true,"value":["TailCallElimPass left","LoopVectorizePass left",
                    "LoopLoadEliminationPass left"]}
$ trace-repl eval --addr ... --session "$sid" --code \
    'a.variant("wasm32-o2").function("sum_squares").remarks({kind: "missed"})
       .map(r => r.pass + ": " + r.message).slice(0, 1)'
{"ok":true,"value":["loop-vectorize: the cost-model indicates that vectorization
                     is not beneficial"]}
```

(Observed; long values wrapped.) LoopVectorizePass changed the function on x86-64 only, and on wasm32 the vectorizer's
remark says why it did not. That pairing, what changed stage by stage together with the compiler's own account of a
decision, is the whole product.

### 1.2 Two shapes of evidence

Everything trace-repl stores has one of two shapes. Naming them now makes the rest of the guide easier to follow,
because the generic core proposed in §4 is built from these two shapes and from the site that ties them together.

1. **An entity seen through ordered stages.** One function, printed after pass 0, pass 1, pass 2 and so on. The
   questions are about the differences between consecutive stages ("which pass removed the allocas") and about the
   first or last stage where a property holds.
2. **Events at sites.** Records that something happened at a place in the program: an LLVM optimization remark ("loop
   not vectorized" at `sum.c:5:3`). The questions are about which events happened where, and how they relate to the
   stages.

The same two shapes describe V8 and compiler-toolkit:

| | entity through stages | events at sites |
| --- | --- | --- |
| LLVM (today) | a function after each opt/llc pass | optimization remarks at source lines |
| V8 (this ticket) | a function after each TurboFan phase | IC and map transitions, deopts, at bytecode offsets |
| compiler-toolkit apps/js (later) | a function as ign → tjs → mid, then mid pass by pass | bailouts and refusals at ops |

Both shapes meet at a **site**, a place in the program: a source line for LLVM, a bytecode offset for V8 and
compiler-toolkit. A remark has a site; so does an IR instruction (its debug location) and a TurboFan node (the bytecode
offset its origin leads back to, §2.7). Sites are how records of different kinds, runs and compilers are joined (§5.4,
§6).

### 1.3 Why V8, and why now

compiler-toolkit's `apps/js` is a JavaScript engine built in V8's shape. It takes the bytecode that node 22.23.5's V8
prints (`--print-bytecode`), turns it into an SSA IR called **ign**, types it into **tjs**, and lowers it to the
toolkit's IR **mid**, which compiles to WebAssembly and native code (`apps/js/README.md`). Its benchmark ticket
CTK-JS-008 timed twelve kernels against node at each of V8's tiers. On uu, mandel (the Mandelbrot set in doubles) ran:

| build | run time (ms) | relative to full node |
| --- | ---: | ---: |
| node (Ignition, Sparkplug, TurboFan) | 17.5 | 1 |
| node --max-opt=1 (Ignition, Sparkplug) | 220 | 12.6 |
| node --jitless (Ignition only) | 327 | 18.7 |
| apps/js, native | 733 | 42.0 |
| apps/js, Wasm on V8 | 2350 | 134.6 |

(From source: the CTK-JS-008 diary, uu run 2.) The diary explains the gap this way: "TurboFan speculates on the types
it has seen and keeps int32s and doubles unboxed in registers; ours keeps every value tagged and every `+`, `*`, `<` is
a call of an rtq builtin", and "TurboFan runs mandel in 17.5 ms with no allocation in the loop at all". Those are claims
about TurboFan's work, made without looking at it. The next steps of apps/js (roadmap steps 9 and 10, "feedback and
inline caches" and "optimizer and deopt", in the CTK-038 analysis) need the reference answers to questions such as:

- Which feedback did V8 collect for each operation of `point`, and which of it did TurboFan use?
- In which phase did each multiply become a machine `Float64Mul`, and which multiplies disappeared?
- Does anything in the hot loop allocate, or call out of compiled code?
- Where would TurboFan have deoptimized, and why?

V8 can print all of this. Nothing collects it into one place that can be queried, and nothing joins it to apps/js's own
stages. That is the job of the `v8` domain.

---

## 2. V8's execution pipeline, as far as this tool needs it

This section explains the parts of V8 the domain records, each tied to the flag that exposes it and to real output. It
uses two programs. The **probe** (`sources/probe.js`) is small enough to show every record:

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

**mandel** is compiler-toolkit's benchmark kernel, run as the benchmark runs it: `const N = 900;` followed by
`apps/js/bench/mandel.js` (`sources/mandel-900.js`):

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
console.log(run(N));
```

### 2.1 The map of the pipeline

```text
 source text
     |  parser (lazy: a function is compiled when first called)
     v
 Ignition bytecode  -----------------------------------  --print-bytecode
     |  operations that can see many types have a feedback slot;
     |  the interpreter records types and maps in the function's
     |  feedback vector  ------------------------------  --log-feedback-vector
     |  inline caches (ICs) change state as they learn -----  --log-ic
     |  objects get hidden classes (maps) and transitions -  --log-maps
     |
     |  hot                                   tier events:
     v                                        --log-function-events
 Sparkplug (baseline): bytecode -> machine code, same frames, no speculation
     |
     |  hot and stable feedback
     v
 TurboFan: a graph built from bytecode + feedback  ------  --trace-turbo
     BytecodeGraphBuilder, Inlining, Typer, TypedLowering, LoopPeeling,
     LoadElimination, EscapeAnalysis, SimplifiedLowering, GenericLowering,
     EarlyOptimization, schedule, Turboshaft phases, instruction
     selection, register allocation, code generation
     |
     |  a speculation fails at run time
     v
 deoptimization: back to Ignition at a bytecode offset  --  --log-deopt,
                                                           --trace-deopt-verbose

 Maglev, the tier between Sparkplug and TurboFan, is not built into this
 node: process.config.variables.v8_enable_maglev is 0.
```

The rest of the section walks this map from top to bottom.

### 2.2 Ignition bytecode, and the three numbers on every line

V8 compiles each function to bytecode for its interpreter, Ignition, the first time the function is called.
`--print-bytecode` prints the bytecode of every function compiled (narrowed with `--print-bytecode-filter`). Here is
`pt` (observed):

```text
[generated bytecode for function: pt (0x3041e6c92589 <SharedFunctionInfo pt>)]
Bytecode length: 13
Parameter count 2
Register count 1
Frame size 8
   63 S> 0x28a9a2b01610 @    0 : 2f 03 00 01       GetNamedProperty a0, [0], [1]
         0x28a9a2b01614 @    4 : c9                Star0
   69 E> 0x28a9a2b01615 @    5 : 2f 03 01 03       GetNamedProperty a0, [1], [3]
   65 E> 0x28a9a2b01619 @    9 : 3b f9 00          Add r0, [0]
   71 S> 0x28a9a2b0161c @   12 : ae                Return
Constant pool (size = 2)
           0: 0x302b84f84d71 <String[1]: #x>
           1: 0x302b84f84d89 <String[1]: #y>
```

Read one line from left to right. `63 S>` is a **source position**: the character offset in the script of the statement
(`S`) or expression (`E`) this instruction starts. `0x28a9a2b01610` is the instruction's address in memory. `@ 0` is the
**bytecode offset**, the instruction's position from the start of the function's bytecode. `2f 03 00 01` are its bytes.
`GetNamedProperty a0, [0], [1]` is the instruction: read, from the object in `a0` (the first parameter, `o`), the
property named by constant-pool entry 0 (`#x`), using **feedback slot** 1.

Three of these numbers carry the rest of this guide:

- The **bytecode offset** names an instruction inside a function. It is the same in every run of the same V8 on the same
  source, it is where V8's deoptimizer resumes, and it is what compiler-toolkit's ign records for every value it creates
  (`translate.ts` header: "the function, the bytecode offset and the instruction's text").
- The **feedback slot** names the place in the function's feedback vector where V8 records what this instruction saw.
  An instruction that behaves differently by type (a property access, an arithmetic operator, a call) has one. ign keeps
  it on each op as the attribute `slot` (`ir.ts:16-17`: "Nothing reads it yet; the optimizing tier will find the
  recorded types by it").
- The **source position** is a character offset into the script. V8's logs report locations as positions or as
  line:column; positions map to bytecode offsets through the function's source position table (§2.6).

Two practical facts about the flag (observed and from source):

- The filter is one pattern, not a list. `PassesFilter` (`utils.cc:238-268`) accepts `*` (all), a name, a name with a
  trailing `*` (a prefix), a leading `-` (negation), or the empty string (anonymous functions only).
  `--print-bytecode-filter='add,pt'` matches nothing.
- The listing goes to stdout through C stdio, so it mixes with the program's own output. compiler-toolkit's capture
  avoids this by running the program under a driver that redirects `process.stdout.write` to a file
  (`apps/js/src/driver.cjs`), and by sending V8's stdout to a file rather than a pipe (`capture.ts`: "stdio drops what a
  full non-blocking pipe refuses").

### 2.3 Feedback vectors

A function's **feedback vector** is an array with one entry (sometimes two) per feedback slot. Ignition and Sparkplug
write to it as the function runs; TurboFan reads it when it compiles the function. Feedback vectors are allocated
lazily (`--lazy-feedback-allocation`, default true, `flag-definitions.h:905`), so a function runs a few times without
one.

`--log-feedback-vector` writes a `feedback-vector` record to the log. Despite its help text ("on first creation"), it is
written from `Compiler::LogFunctionCompilation` (`compiler.cc:310-338`) after each code creation that has a vector. In
practice there is one right before each TurboFan compile is logged, and it shows the feedback TurboFan just used. The
record's fixed fields are followed by the vector printed in full, because this node is built with object printing
(`process.config.variables.v8_enable_object_print` is 1; `log.cc:1522-1530`). Here is the record for mandel's `point`,
with V8's `\n` escapes expanded and some lines dropped (observed):

```text
feedback-vector,495050,0x68503c92db8,14,0x7ba42efc4480,TieringState::kNone,0,0,664
  0x68503c92db9: [FeedbackVector] in OldSpace
 - shared function info: 0x068503c92621 <SharedFunctionInfo point>
 - invocation count: 664
 - slot #0 CompareOp CompareOp:SignedSmall {
     [0]: 1
  }
 - slot #1 BinaryOp BinaryOp:Number {
     [1]: 7
  }
 ... slots #2, #3 and #5 to #11 are BinaryOp:Number as well; #4 is CompareOp:Number ...
 - slot #12 BinaryOp BinaryOp:SignedSmall {
     [12]: 1
  }
 - slot #13 JumpLoop JumpLoop {
     [13]: [cleared]
  }
```

The fields before the printed vector are, in order (`log.cc:1507-1531`): the time in microseconds, the vector's address,
its length, the start of the code just created (`0x7ba42efc4480`, `point`'s TurboFan code), the tiering state, "maybe
has Maglev code", "maybe has TurboFan code", and the invocation count (`664`). The invocation count is followed directly
by the printed vector, with no comma between them: a parser must split at `0x…: [FeedbackVector]`.

What the slots say: `k < 50` compared small integers (`CompareOp:SignedSmall`, slot 0; a **Smi** is a small integer
stored inside the tagged value itself rather than in a heap object, 32 bits wide in this build); every other arithmetic operation
and comparison saw doubles (`BinaryOp:Number`); `k++` saw small integers (slot 12). For `pt` in the probe, the property
slots hold the map and the handler (observed):

```text
 - slot #1 LoadProperty MONOMORPHIC
   [weak] 0x3041e6c92c89 <Map[40](HOLEY_ELEMENTS)>: LoadHandler(Smi)(kind = kField,
     is in object = 1, is double = 0, field index = 3)
```

The load at slot 1 (`o.x`) has seen one map, and loads a field stored inside the object at field index 3.

### 2.4 Inline caches and their log records

An **inline cache** (IC) is the mechanism behind a property access or a call. It remembers, in the instruction's
feedback slot, what it has seen (which maps, which handler) so that the next execution can take a fast path. Its
**state** says how much it has seen. With `--log-ic`, V8 logs each IC it handles in the runtime. The state letters
are (`ic.cc:62-82`):

| mark | state | meaning |
| --- | --- | --- |
| `X` | NO_FEEDBACK | the function has no feedback vector yet |
| `0` | UNINITIALIZED | not executed since the vector exists |
| `1` | MONOMORPHIC | one map seen |
| `^` | RECOMPUTE_HANDLER | same map, the handler must be recomputed |
| `P` | POLYMORPHIC | a few maps (at most `--max-valid-polymorphic-map-count`, 4) |
| `N` | MEGAMORPHIC | too many maps: a generic lookup |
| `D` | MEGADOM | megamorphic on DOM API objects |
| `G` | GENERIC | generic (keyed accesses) |

The record is written by `V8FileLogger::ICEvent` (`log.cc:1917-1944`):

```text
<Keyed?><type>,<pc>,<time>,<line>,<column>,<old>,<new>,<map>,<key>,
    <modifier>,<slow reason>
```

The two IC records of `pt` (observed):

```text
LoadIC,0x28a9a2b01610,457123,2,27,0,1,0x3041e6c92c89,x,,
LoadIC,0x28a9a2b01615,457125,2,33,0,1,0x3041e6c92c89,y,,
```

`type` is `LoadIC`, `StoreIC`, `LoadGlobalIC`, `StoreInArrayLiteralIC` and so on, with `Keyed` in front for keyed
accesses (`o[k]`). `line` and `column` are 1-based. `old` and `new` are the marks above. `map` is the map seen, `key`
the property name or index, `modifier` the access mode of a keyed IC, and `slow reason` why a slow stub was chosen, when
one was.

**The pc is the join key.** When the IC ran in the interpreter, `pc` is not a machine address. `ICEvent` gets it from
`Isolate::GetAbstractPC` (`isolate.cc:1386-1421`), which for an unoptimized frame returns
`GetFirstBytecodeAddress() + GetBytecodeOffset()`: the address of the bytecode array's first byte plus the bytecode
offset. With `--log-code` (implied by `--log-ic` and `--log-maps`, `flag-definitions.h:2271, 2301`) every bytecode array
is logged when it is created, with its start and length:

```text
code-creation,JS,9,457109,0x28a9a2b01610,13,pt .../probe.js:2:12,0x3041e6c92588,~
```

`pt`'s bytecode starts at `0x28a9a2b01610` and is 13 bytes long. So the first IC is at offset
`0x28a9a2b01610 - 0x28a9a2b01610 = 0` (`GetNamedProperty a0, [0], [1]`, slot 1) and the second at offset 5
(`GetNamedProperty a0, [1], [3]`, slot 3). The prototype `scripts/03-ic-join.py` does this for every IC record of a
capture. On the probe, every IC of the program's own functions joined (observed, one line per IC site):

```text
LoadIC  pt    @0  2:27 0->1 0x3041e6c92c89 'x'   | GetNamedProperty a0, [0], [1]
LoadIC  pt    @5  2:33 0->1 0x3041e6c92c89 'y'   | GetNamedProperty a0, [1], [3]
StoreIC (top) @38 6:15 0->1 0x3041e6c92c89 'x'   | DefineNamedOwnProperty r6, [3], [5]
LoadIC  (top) @66 8:9  0->1 0x03cef0e10b11 'log' | GetNamedProperty r5, [5], [13]
```

Three cautions for the parser:

- IC records come only from ICs handled in V8's runtime (a miss or a state change), not from every execution. In the
  first probe run, the top-level function's `StoreIC` at 6:15 was logged twenty times as `X,X` (no feedback vector yet,
  so every execution went to the runtime) before `0,1`. In the second run, with more flags, it was logged once, as
  `0,1`. Why the flags moved the vector's allocation was not investigated.
- IC records from code the log never described (node's own functions compiled before logging started, builtins) do not
  fall inside any logged bytecode array: 595 of the probe's IC records. They are not errors.
- `code-creation` prints the SharedFunctionInfo's address (`0x3041e6c92588`); the bytecode listing prints the tagged
  pointer to it (`0x3041e6c92589`, one more). Joining the two needs the `+1`.

### 2.5 Maps and transitions

Every JavaScript object has a **map** (V8's name for a hidden class): the description of its layout, of which
properties it has and where they are stored, and of its prototype. Adding a property moves an object to another map
along a **transition**. Code optimized for one map is wrong for another, so maps are what IC feedback and TurboFan's
checks are about.

`--log-maps` writes three records (`log.cc:1946-1997`):

```text
map-create,<time>,<map>
map-details,<time>,<map>,<the map, printed, with \n escapes>
                                      (with --log-maps-details, on by default)
map,<type>,<time>,<from>,<to>,<pc>,<line>,<column>,<reason>,<name or function>
```

The probe's object literal `{x: i, y: 1}` makes two transitions, one adding `x` and then one adding `y`. The second
is (observed, second run):

```text
map,Transition,456992,0x3041e6c92c41,0x3041e6c92c89,0x28a9a2b014c7,6,8,,y
```

The target `0x3041e6c92c89` is the map that `pt`'s two `LoadIC` records name: the object `pt` reads is the one the
literal made. The `pc` field is computed as an IC's is, so it joins to a bytecode offset the same way. Maps are
numerous: the probe logged 3966 `map-create` and 3984 `map-details` records, almost all of them from node's own
startup. A capture keeps them all, and queries filter by the program's script and code ranges.

### 2.6 Tiers, code objects and function events

Each compiled form of a function is a **code object**, logged by `code-creation` (`log.cc:1326-1345` for the header,
`log.cc:1537-1553` for the rest):

```text
code-creation,<tag>,<kind>,<time>,<start>,<size>,
    <name> <script>:<line>:<column>,<sfi>,<marker>
```

`kind` is V8's `CodeKind` (`code-kind.h`, CODE_KIND_LIST): 9 interpreted function (a bytecode array), 10 baseline
(Sparkplug), 11 Maglev, 12 TurboFan, 2 builtin. The marker repeats it (`code-kind.cc:21-34`): `~` interpreted, `^`
baseline, `+` Maglev, `*` TurboFan. With `--log-code`, each code object is followed by a `code-source-info` record, its
**source position table** (format comment at `log.cc:1348-1366`):

```text
code-source-info,<code start>,<script id>,<start>,<end>,<positions>,
    <inlining positions>,<inlined functions>
code-source-info,0x28a9a2b01610,78,48,73,C0O63C5O69C9O65C12O71,,
```

`<positions>` is a sequence of `C<code offset>O<script offset>[I<inlining id>]`. For a bytecode array the code offset is
the bytecode offset, so `pt`'s table says offset 0 is at script offset 63, 5 at 69, 9 at 65 and 12 at 71: the positions
the listing prints in its left column. For TurboFan code the code offset is a machine-code offset, and `I<n>` names an
inlined function. `<start>` and `<end>` (48, 73) are the function's extent in the script. With the script's identity,
they are the most stable way to name a function across runs.

`--log-function-events` adds one `function` record per step of a function's life (`log.cc:1745-1758`:
`function,<reason>,<script>,<start>,<end>,<time delta ms>,<time>,<name>`). mandel's `point` (observed):

```text
function,preparse-resolution,78,204,404,0.017,483804,point
function,full-parse,78,204,404,0.009,485300,point
function,interpreter,78,204,404,0.489,485809,point
function,first-execution,78,204,404,0,485812,point
function,baseline,78,204,404,0.063,485890,point
function,turbofan,78,204,404,8.408,495091,point
```

That is the tier timeline of one function: parsed, compiled to bytecode, run, compiled by Sparkplug, compiled by
TurboFan (8.4 ms of compile time). `run` has no `baseline` record and reaches TurboFan by **on-stack replacement**
(OSR): its loop was hot while `run` was still executing, so TurboFan compiled it and V8 switched into the new code in the
middle of the loop (`--trace-opt-verbose`: `[compiling method ... run ... (target TURBOFAN) OSR ...]`).

### 2.7 TurboFan's phases: the Turbolizer JSON

`--trace-turbo` makes TurboFan write one JSON file per compilation, in the format the Turbolizer viewer reads. With
`--trace-turbo-path=DIR` the files go to DIR. A file is named `turbo-<function name>-<optimization id>.json`, or
`turbo-<SharedFunctionInfo address>-<id>.json` for an anonymous function (`graph-visualizer.cc:309-331`). The
**optimization id** counts TurboFan compilations in the process, and deoptimization traces name it too (§2.8). The
filter `--trace-turbo-filter` takes one pattern, as `--print-bytecode-filter` does. TurboFan also writes
`turbo-<pid>-*.cfg` files (the C1 visualizer's format) into the working directory; with these flags they held only
compilation headers, and the design ignores them.

The probe with filter `*` produced `turbo-add-0.json`, `turbo-pt-1.json`, `turbo-0x3041e6c924c8-2.json` (the
program's top-level function), `turbo-add-3.json` and `turbo-0x3041e6c924c8-4.json`. mandel produced
`turbo-point-0.json` (859 KB) and `turbo-run-1.json` (1.5 MB). In these short runs no function of node's own reached
TurboFan.

A file has six top-level keys (observed):

| key | contents |
| --- | --- |
| `function` | `{sourceId, functionName, sourceName, sourceText, startPosition, endPosition}` |
| `phases` | the phase entries, in pipeline order |
| `sources` | the source of the function and of every inlined function, by source id |
| `inlinings` | `{id: {inliningId, sourceId, inliningPosition: {scriptOffset, inliningId}}}` |
| `bytecodeSources` | the bytecode of each source: `[{offset, disassembly}]` |
| `nodePositions` | `{}` in every file of these captures |

`bytecodeSources` alone already joins TurboFan to the bytecode. For `add` (observed):

```json
{"-1": {"sourceId": -1, "functionName": "add", "bytecodeSource": {"data": [
  {"offset": 0, "disassembly": "Ldar a1"},
  {"offset": 2, "disassembly": "Add a0, [0]"},
  {"offset": 5, "disassembly": "Return"}]}}}
```

`phases` held 52 entries in every file of the probe and of mandel. Each has a `name` and a `type`:

| type | entries | what it holds |
| --- | ---: | --- |
| `graph` | 11 | the sea-of-nodes graph after a phase: `data: {nodes, edges}` |
| `schedule` | 1 | the scheduled graph as text, block by block |
| `turboshaft_graph` | 7 | Turboshaft's graph: `data: {nodes, edges, blocks}` |
| `turboshaft_custom_data` | 28 | four side tables per Turboshaft phase: Properties, Types, Representations, Use Count |
| `sequence` | 3 | instructions after selection, before and after register allocation |
| `instructions` | 1 | `code generation`: instruction offsets to machine-code offsets |
| `disassembly` | 1 | the machine code, with block offsets |

A **sea-of-nodes** graph is TurboFan's IR: nodes are operations, and edges are value, effect and control dependencies,
with no fixed order of instructions until the `schedule` phase places nodes into basic blocks. **Turboshaft** is
TurboFan's newer IR, operations in basic blocks; in this V8 it takes over after scheduling. The eleven `graph` phases,
in order, are `V8.TFBytecodeGraphBuilder`, `V8.TFInlining`, `V8.TFEarlyGraphTrimming`,
`V8.TFTyper`, `V8.TFTypedLowering`, `V8.TFLoopPeeling`, `V8.TFLoadElimination`, `V8.TFEscapeAnalysis`,
`V8.TFSimplifiedLowering`, `V8.TFGenericLowering` and `V8.TFEarlyOptimization`. Then come `schedule`, the Turboshaft
phases `V8.TFTurboshaftBuildGraph`, `…MachineLowering`, `…StoreStoreElim`, `…Optimize`,
`…CodeEliminationAndSimplification`, `…DecompressionOpt` and `before instruction selection`, then the three sequences,
code generation and disassembly. Another program could take another path through the pipeline, so a parser must read
the names rather than assume them.

A graph node, from `point` (observed):

```json
{"id": 38, "label": "SpeculativeNumberMultiply[Number]",
 "opcode": "SpeculativeNumberMultiply",
 "sourcePosition": {"scriptOffset": 288, "inliningId": -1},
 "origin": {"bytecodePosition": 21, "reducer": "", "phase": "V8.TFBytecodeGraphBuilder"}}
```

(other fields omitted), and an edge is `{"source": 19, "target": 20, "index": 0, "type": "control"}`, the type being
one of `value`, `effect`, `control`, `context` and `frame-state` (all five occur in `point`). The field that makes
TurboFan queryable is **`origin`**. A node made by the graph builder names the bytecode offset it came from
(`bytecodePosition`). A node made by a later phase names the node it was made from (`nodeId`), the reducer and the
phase. Following `origin` from any node therefore leads back to a bytecode offset, and through it to a feedback slot.
For example (observed, `scripts/05-origin-chains.py`):

```text
Float64Mul #77 <- TypedOptimization/TypedLowering #38 <- bytecode@21
```

Node #77, a machine multiply in the last graph phase, was made by TypedLowering from node #38, which the graph builder
made from bytecode offset 21: `Mul r1, [3]`, that is `zi * zi`, whose feedback slot 3 said `BinaryOp:Number`.

Turboshaft nodes have `title` instead of `opcode`, a `block_id`, and an `origin: {nodeId, reducer, phase}`. In
`V8.TFTurboshaftBuildGraph` the `nodeId` is the graph node the operation was built from: `point`'s `FloatBinop`
operations name nodes #97, #98, #77, #79, #78 and #73 (observed). The chain therefore continues across the switch from
TurboFan's graph to Turboshaft.

#### What TurboFan did to mandel, phase by phase

`scripts/02-turbo-phases.py` prints, for each graph phase, the node count and the opcodes whose counts changed since the
previous phase. It counts live nodes: Turbolizer also prints nodes no longer reachable from the graph's end, with
`"live": false`, and EarlyOptimization has two of them, so it holds 93 nodes in all. The v8 domain counts and queries
live nodes only, and gives the dead ones' number as `measures.dead` (phase 3). For `point` (observed, lists
shortened):

```text
 0 graph V8.TFBytecodeGraphBuilder    nodes= 60
          SpeculativeNumberMultiply +6, NumberConstant +5, ...
 1 graph V8.TFInlining                nodes= 57
          Phi -2, EffectPhi -1, HeapConstant +1, Return +1, ...
 3 graph V8.TFTyper                   nodes= 58  TypeGuard +1
 4 graph V8.TFTypedLowering           nodes= 58
          NumberMultiply +6, SpeculativeNumberMultiply -6, ...
 5 graph V8.TFLoopPeeling             nodes= 84
          NumberMultiply +6, Branch +2, EffectPhi +2, ...
 6 graph V8.TFLoadElimination         nodes= 60
          NumberMultiply -8, Branch -2, EffectPhi -2, ...
 7 graph V8.TFEscapeAnalysis          nodes= 60
 8 graph V8.TFSimplifiedLowering      nodes= 71
          Float64Add +5, CheckedTaggedToFloat64 +4, Float64Mul +4, ...
 9 graph V8.TFGenericLowering         nodes= 98
          ExternalConstant +4, Call +3, JSStackCheck -3, ...
10 graph V8.TFEarlyOptimization       nodes= 91
          CheckedTaggedToFloat64 -2, Float64Add +1, Float64Mul -1, ...
12 turboshaft_graph V8.TFTurboshaftBuildGraph       nodes= 69 blocks=15
          FloatBinop +10, ...
17 turboshaft_graph V8.TFTurboshaftMachineLowering  nodes=120 blocks=27
          Change +6, Load +6, ...
```

Read together with the feedback of §2.3, this is the story of mandel's inner loop:

1. **BytecodeGraphBuilder** makes one `SpeculativeNumberMultiply[Number]` per `*` in the source: six, at bytecode
   offsets 15, 21, 37, 43, 61 and 67. The `[Number]` hint is the feedback slot's `BinaryOp:Number`. `k < 50` becomes
   `SpeculativeNumberLessThan[SignedSmall]` and `k++` becomes `SpeculativeSafeIntegerAdd[SignedSmall]`.
2. **TypedLowering** proves the operands are numbers and drops the speculation: six `NumberMultiply`.
3. **LoopPeeling** copies the loop's first iteration in front of the loop (nodes 58 → 84).
4. **LoadElimination** leaves four `NumberMultiply`, from offsets 21, 37, 61 and 67 (`scripts/05-origin-chains.py`);
   the peeled copies are gone as well. The products at 15 (`zr * zr` in the loop condition) and at 43 (`zi * zi` in
   `t`) have no node of their own any more. They compute the same products of the same values as those at 37 and 21,
   so the reading is that the phase merged them; the JSON records the outcome, not the reducer that did it.
5. **SimplifiedLowering** chooses machine representations: the numbers become `Float64Mul` and `Float64Add`, and the
   parameters `cr` and `ci` get `CheckedTaggedToFloat64`, the check that deoptimizes if a caller ever passes something
   other than a number.
6. **GenericLowering** turns the three `JSStackCheck`s into `Call`s (stack and interrupt checks).
7. **EarlyOptimization** leaves three `Float64Mul`. Node #73, from offset 61 (`2 * zr`), keeps its id and is a
   `Float64Add` there.

`run` inlines `point`: its `inlinings` has one entry, at script offset 562 (the call `point(…)`), and the `JSCall` node
disappears in `V8.TFInlining`. No graph phase of `point` or `run` contains an `Allocate` node, and the five `Call` nodes
left in `run`'s last graph phase all call stack or interrupt handlers (observed):

```text
 91  Call[Code:HandleNoHeapWritesInterrupts:r1s0i4f1]  position 438
 84  Call[Code:HandleNoHeapWritesInterrupts:r1s0i4f1]  position 527
151  Call[Code:HandleNoHeapWritesInterrupts:r1s0i4f1]  position 258 (in inlined point)
198  Call[Code:HandleNoHeapWritesInterrupts:r1s0i4f1]  position 258 (in inlined point)
 20  Call[Code:StackGuardWithGap:r1s1i5f1]            position 417
```

So the CTK-JS-008 claim holds in V8's own graphs: the loop computes in unboxed doubles and calls nothing but the
interrupt checks. That is the code apps/js is 42 times slower than, and the v8 domain must give this answer in one query
(§5.6).

### 2.8 Deoptimization

TurboFan's code is correct only for the types its feedback showed. Every speculation is guarded by a check, and a
failing check **deoptimizes**: V8 discards the optimized frame, rebuilds the interpreter's frame (registers and
accumulator) and continues in Ignition at a bytecode offset. Two outputs describe deopts.

`--trace-deopt-verbose` prints a header per deopt, and then the frame translation, to stdout (observed, probe, wrapped):

```text
[bailout (kind: deopt-eager, reason: not a Smi): begin. deoptimizing
 0x0f33fa366b01 <JSFunction add (sfi = 0x3041e6c92531)>,
 0x28a9a2b01dc1 <Code TURBOFAN>, opt id 0, bytecode offset 2, deopt exit 0,
 FP to SP delta 32, caller SP 0x7ffcc58c1dc0, pc 0x77265c0046f5]
            ;;; deoptimize at </tmp/.../probe.js:1:31>
```

`--log-deopt` writes a `code-deopt` record (`log.cc:1650-1679`):

```text
code-deopt,<time>,<code size>,<code start>,<inlining id>,<script offset>,
    <kind>,<location>,<reason>
code-deopt,477189,256,0x77265c004640,-1,30,deopt-eager,</tmp/.../probe.js:1:31>,not a Smi
```

The two join to everything else:

- `opt id 0` names the Turbolizer file `turbo-add-0.json`, the graph that contains the failing check.
- `code start` `0x77265c004640` is the TurboFan code object of
  `code-creation,JS,12,460845,0x77265c004640,196,add ...`, and the trace's `pc 0x77265c0046f5` lies inside it.
- `bytecode offset 2` is `Add a0, [0]` in `add`, and slot 0 is the `BinaryOp` feedback that had said `SignedSmall` when
  TurboFan compiled.

The probe deoptimized four times. Each reason is explained by the feedback of the instruction at the bytecode offset,
in the vector logged with that compile (observed):

| opt id | function | offset | instruction | reason | feedback at compile |
| ---: | --- | ---: | --- | --- | --- |
| 2 | top level | 46 | `Add r2, [3]` (`s += …`) | overflow | slot 3 `BinaryOp:SignedSmall`; `s` passed 2^31 |
| 0 | add | 2 | `Add a0, [0]` | not a Smi | slot 0 `BinaryOp:SignedSmall`; `s` is now a double |
| 4 | top level | 66 | `GetNamedProperty r5, [5], [13]` | Insufficient type feedback for generic named access | slot 13 `LoadProperty UNINITIALIZED` (`console.log` had not run) |
| 3 | add | 2 | `Add a0, [0]` | not a Number or Oddball | slot 0 `BinaryOp:Number`; then `add("a", "b")` |

Use the bytecode offset from `--trace-deopt-verbose`, not the script offset in `code-deopt`. Offset 46 (`Add r2, [3]`)
has no source position of its own, so `code-deopt` reported script offset 144, the position of the preceding call
`pt(...)` at 6:8. A script offset names a statement or an expression; a bytecode offset names the instruction. mandel
did not deoptimize.

### 2.9 The flag set for a capture

The flags below were run together on both programs (`scripts/01-capture-probe.sh`). Each line says what the flag adds
and where it goes.

| flag | output | where |
| --- | --- | --- |
| `--no-logfile-per-isolate --logfile=v8.log` | the log, under exactly this name | file |
| `--log-ic` | IC records (implies `--log-code`) | v8.log |
| `--log-maps` (with `--log-maps-details`, on by default) | map, map-create, map-details | v8.log |
| `--log-deopt` | code-deopt | v8.log |
| `--log-feedback-vector` | feedback-vector, at each compile | v8.log |
| `--log-function-events` | function: parse, compile, first execution, tiers | v8.log |
| (implied by `--log-code`) | code-creation, code-source-info, script-source, script-details | v8.log |
| `--trace-turbo --trace-turbo-path=DIR --trace-turbo-filter=*` | one JSON file per TurboFan compile | DIR |
| `--print-bytecode --print-bytecode-filter=*` | the bytecode listing | stdout |
| `--trace-deopt-verbose` | bailout headers and frames | stdout |
| `--trace-opt-verbose` | marking, compiling, completed, OSR | stdout |

Without `--no-logfile-per-isolate`, the log goes to `isolate-<address>-<pid>-v8.log`: `PrepareLogFileName` inserts the
prefix whenever `--logfile-per-isolate` is on, which is its default (`log.cc:2174-2228`, `flag-definitions.h:2733`).
This is why `--logfile=v8.log` seemed to be ignored in the first probe.

The cost on the two programs (observed):

| program | wall | max RSS | v8.log | stdout | Turbolizer JSON |
| --- | ---: | ---: | ---: | ---: | --- |
| probe | 0.61 s | 54,912 KiB | 18.3 MB | 0.58 MB | 5 files |
| mandel, N = 900 | 0.64 s | 54,484 KiB | 18.2 MB | 0.57 MB | 0.86 MB + 1.5 MB |

Most of v8.log is node's own startup (map-details alone is 4054 records in the probe). Tracing also changes how V8
runs: the first line of stdout is "Concurrent recompilation has been disabled for tracing.", so TurboFan compiles on the
main thread. Times measured under these flags are not benchmark times.

---

## 3. trace-repl's architecture today

trace-repl is 10,340 lines of non-test Go (17,349 with tests) and 2,738 lines of JavaScript query library, at commit
f51aa55. This section describes the parts the split will move, with file references.

### 3.1 The flow

```text
  trace-repl capture sum.c -f F -t x86_64 -t wasm32 -o DIR
        |  pkg/tracecapture: clang -> opt (-print-after-all) -> llc
        v
  DIR/manifest.json                (format trace-repl-capture/v1)
  DIR/<variant>/middle.log.gz, backend.log.gz       pass-dump streams
  DIR/<variant>/middle.index.json.gz, ...           byte offset per dump
  DIR/<variant>/initial.ll.gz, final.ll.gz, final.s.gz, *-remarks.yaml.gz
        |
        |  tracearchive.Open + Verify: digests, index against headers
        v
  *tracearchive.Archive   shared, read-only, by every session
        |                        offline commands: functions, passes,
        |                        remarks, compare (cmd/trace-repl/query.go)
        v
  trace-repl serve   (cmd/trace-repl/serve.go: newService)
        |  tracerepl.Service: one goja VM per session; cells and jobs
        |  each new VM runs the Installer:
        |     traceapi.Install(vm, archive)    q, a, profiles
        |     traceapi.InstallRepo(vm, repo)   repo, mounts
        |     plugin.Install(vm)               picocalc: compiler, rv32, ...
        |     traceapi.InstallStats(vm)        stats
        |  then results (tracerepl.WithResults)
        v
  HTTP on loopback: POST /sessions, POST /sessions/{id}/eval, jobs, results
        ^
        |  trace-repl open, eval, close, job, results  (cmd/trace-repl/client.go)
```

### 3.2 The packages

| package | non-test lines | responsibility | generic or LLVM |
| --- | ---: | --- | --- |
| `cmd/trace-repl` | 1,411 | CLI: capture, offline queries, serve, HTTP client | mixed |
| `pkg/tracecapture` | 941 | runs clang, opt and llc; writes and verifies a capture | LLVM |
| `pkg/tracearchive` | 2,049 | opens and verifies captures; events and text; pass summaries; remarks; renames | container generic, parsing LLVM |
| `pkg/traceapi` (Go) | 834 | installs the query language and the repo, stats, rv32, compiler, hardware and simd bridges | mixed |
| `pkg/traceapi/query/*.js` | 2,738 | the query language: plans, rows, timelines, IR parsing, metrics, help | mixed |
| `pkg/tracerepl` | 1,446 | session VMs, cells, jobs, idle reaping, the HTTP handler, the results global | generic |
| `pkg/traceresults` | 168 | saved results with provenance | generic |
| `pkg/tracerepo` | 483 | read-only repository files and mounts | generic |
| `pkg/traceplugin` | 23 | the plugin interface | generic |
| `pkg/picocalc` and its packages | about 2,800 | the PicoCalc workbench: compiler, rv32, hardware, simd | a plugin |

(Line counts from `wc -l` on non-test `.go` files, without the generated `logcopter.go` files; "its packages" are
`tracecompiler`, `tracerv32`, `tracehardware` and `tracesimd`.)

### 3.3 The capture format

A capture is a directory with a `manifest.json`. Its Go types are in `pkg/tracearchive/manifest.go` (shown here with
fields grouped and comments shortened):

```go
const Format = "trace-repl-capture/v1"                                  // manifest.go:15

type Manifest struct {                                                  // manifest.go:31
    Format, Name, Title, Created string
    Producer map[string]any
    Variants map[string]*VariantManifest
    Profiles map[string]FileSpec   // optional JSON files served by profiles.source
}
type VariantManifest struct {                                           // manifest.go:44
    Compiler, Target, Level string
    Functions []string             // functions printed; empty = all
    Print     string               // "after-all" or "changed"
    Inputs    []InputFile          // path, sha256, bytes
    Tools     map[string]string    // tool versions
    Steps     []Step               // name, command, seconds, maxRSSKiB, output
    Modules   map[string]FileSpec  // "initial" (required), "final", "assembly"
    Streams   map[string]StreamManifest   // by phase: "middle", "backend", ...
    Remarks   map[string]FileSpec
}
type FileSpec struct {                                                  // manifest.go:66
    Path, SHA256 string
    RawBytes, Count int
    Note string
}
type StreamManifest struct {                                            // manifest.go:78
    FileSpec
    Index   string    // gzip JSON: [{offset, header, pass?, function?}]
    Dialect string    // "llvm-new-pm", "llvm-legacy-pm" or "generic"
    Dumps   int
    Command []string
}
```

The fixture's x86-64 variant (observed, abridged):

```json
{"compiler": "llvm", "target": "x86_64-unknown-linux-gnu", "level": "O2",
 "functions": ["sum_squares"], "print": "after-all",
 "streams": {"middle": {
   "path": "x86_64-o2/middle.log.gz", "index": "x86_64-o2/middle.index.json.gz",
   "sha256": "13ec22a5d9ad3dd8…", "rawBytes": 189519,
   "dialect": "llvm-new-pm", "dumps": 118,
   "command": ["opt-18", "-passes=default<O2>", "-print-after-all",
               "-filter-print-funcs=sum_squares",
               "-pass-remarks-output=middle-remarks.yaml", "raw.ll", "-o", "final.bc"]},
   "backend": {"…": "…"}},
 "steps": [{"name": "frontend"}, {"name": "middle", "seconds": 0.066, "maxRSSKiB": 64948},
           {"name": "disassemble"}, {"name": "backend"}]}
```

A **stream** is one tool's dump output, stored gzipped beside a separate **index** that gives the byte offset and
header line of each dump. A **dialect** says how to read a header: `llvm-new-pm` (`IR Dump After <Pass> on <scope>`),
`llvm-legacy-pm` (`IR Dump After <Name> (<pass-id>)`), or `generic`, where each index entry carries its own `pass` and
optionally `function`, and the header is the dump's first line verbatim (`manifest.go:17-28`, `archive.go:370-395`).
The `generic` dialect exists today and has no producer yet; §5 gives it one.

### 3.4 Opening and verifying

`tracearchive.Open(dir)` (`archive.go:123`) reads the manifest (`openCapture`, `archive.go:202-285`), checks that every
path stays inside the capture (`within`), and opens each stream's index (`openStream`, `archive.go:319-364`). Each dump
becomes an `Event` with a `Ref`, the half-open byte range of the dump in the decompressed stream:

```go
type Ref struct {                       // archive.go:29
    Variant, Phase, StreamSHA string
    Ordinal, Start, End       int
}
type Event struct {                     // archive.go:38
    Variant, Phase string
    Ordinal        int
    Pass, Header   string
    Ref            Ref
    Omitted        bool    // -print-changed: "omitted because no change"
    Function       string  // generic dialect: the function an index entry names
}
```

`Verify` (`archive.go:461`) inflates every stream once, checks its length and SHA-256 against the manifest, and checks
that every index entry starts at a line whose header matches (`inflate`, `archive.go:470-503`). `serve` calls it before
listening (`serve.go:48-56`), so every `Ref` a session hands out cites verified bytes. That property, "every number
cites checked bytes", is the product's main promise, and the v8 domain must keep it.

### 3.5 The query side

Per-function pass summaries are computed in Go, once per (variant, phase, function), because parsing every print in
JavaScript would not fit a cell's 15-second deadline (`summary.go` header):

```go
// summary.go:83
func (a *Archive) FunctionTimeline(variant, phase, function string) ([]PassStep, error)


type PassStep struct {                                       // summary.go:42, abridged
    Variant, Phase          string
    Ordinal                 int
    Pass, Header            string
    Printed, Changed, First bool
    Stats      *FunctionStats  // lines, blocks, instructions, calls, opcodes, body digest
    Delta      map[string]int  // this step's stats minus the previous step's
    Ref        Ref
    LoopPasses []string
    LoopEvents int
}
func TotalsByPass(steps []PassStep) []PassTotal              // summary.go:487
func ComparePasses(left, right []PassStep) []PassComparison  // summary.go:532
// remarks.go:102
func (a *Archive) Remarks(variant, phase string, f RemarkFilter) ([]Remark, error)
```

`traceapi.Install(vm, archive)` (`install.go:42-144`) builds a **bridge** object, `__trace`, whose methods call the
archive (`events`, `text`, `timeline`, `passTotals`, `comparePasses`, `remarks`, `renames`, `module`, `manifest` and
others). It runs the query library with the bridge and then deletes `__trace` from the global object. Every result
crosses the boundary as JSON (`importer`, `install.go:146-167`), so a session can change what it receives without
touching shared Go data.

The library is the ten files of `pkg/traceapi/query/`, concatenated in file-name order inside one function scope
(`install.go:20-36`); each file uses names the others declare. Their header comments say what each holds:

| file | contents | domain |
| --- | --- | --- |
| `00-errors-bridge-caches.js` | errors, the bridge, bounded caches | generic |
| `10-plans-and-scopes.js` | plans, `q.run`, event headers and scopes | generic engine; LLVM header scopes |
| `20-rows-prints-timelines.js` | row plans, prints, event selections, timelines | mostly generic |
| `30-archive-and-ir.js` | the archive `a`, runs, functions, the LLVM IR parser | LLVM |
| `40-snapshots-states-metrics.js` | snapshots of IR prints, states, metrics, measured timelines | LLVM prints; generic metrics |
| `50-machine-and-profiles.js` | machine-function properties, execution summaries | LLVM MIR; generic profiles |
| `60-compare-params-module.js` | compare, parameters, the initial module | mixed |
| `65-passes-remarks-capture.js` | `fn.passes()`, remarks, capture metadata | LLVM |
| `70-fragments-and-sessions.js` | def-use edges, fragments, explain, session pins | mixed |
| `80-help-and-surface.js` | help, capabilities, the globals `q`, `a`, `profiles` | generic |

(The classification comes from the headers and a grep for LLVM syntax; phase 1 confirms it file by file.)

A **plan** is a lazy query that `q.run` executes. The README's example follows a function across a rename and measures
its allocas pass by pass:

```js
const kernel = a.variant("checked").function("kernel")
const allocas = q.ir.instructions().opcode("alloca").count()
q.run(kernel.timeline("middle", { follow: true }).measure(allocas).changes()
        .where(c => c.status === "known" && c.delta < 0))
```

`timeline(phase)`, `measure(metric)` and `changes()` are the stage-timeline operations of §1.2. They are tied to LLVM
in two places, not one. A stage is an event of a dump stream, and its **state** is that dump parsed as LLVM IR in
JavaScript: `StatePlan._snapshot` calls `irSnapshot` or `machineSnapshot` (`40-snapshots-states-metrics.js:108-140`),
and only then does the metric count the parsed instructions. A TurboFan phase is neither a stream event nor LLVM text:
it is an entry of a JSON file. So the seam §4 cuts along is the snapshot: what a stage is, how its contents are read,
and what the things inside it are called.

Two more facts about today's surface shape the API of design-doc 02:

- The verbs and the machinery around them are already free of LLVM: lazy plans and `q.run`
  (`10-plans-and-scopes.js:11-81`), row plans with `where`, `select`, `count` and `first`
  (`20-rows-prints-timelines.js:5-63`), parameters with bindings (`60-compare-params-module.js:123-161`), fragments
  (`70-fragments-and-sessions.js:60-93`), `q.explain` over the plan's DAG (`70-fragments-and-sessions.js:95-120`) and
  strict proxies around a lambda's argument (`10-plans-and-scopes.js:314-324`).
- The word `events` already names dumps: `a.events()`, `run.events(phase)`, and `fn.events(phase)` as another name for
  `fn.timeline(phase)` (`30-archive-and-ir.js:62, 71, 95`). The records this guide calls events at sites need a rule
  that keeps the two meanings apart (design-doc 02, §4.10).

### 3.6 Sessions, cells and jobs

`tracerepl.New(ctx, install, logger, opts...)` (`service.go:217`) builds a goja runtime factory whose initializers are
the `Installer` (`service.go:98-104`) and the results store. A **session** is one VM. A **cell** is one evaluation, with
at most 64 KiB of source, a 512 KiB result and 15 seconds. A **job** is a cell with its own deadline, up to `--max-job`
(default 10 minutes). Cells and jobs see a fresh `args` object. `results.save(name, value)` writes a record with its
provenance (session, source digest, args, repository HEAD). The README's table lists the HTTP protocol. None of this
knows LLVM, and none of it changes in this design.

### 3.7 The plugin boundary

```go
// pkg/traceplugin/plugin.go:14-23
type Plugin interface {
    Name() string                        // key in GET /info
    Install(vm *goja.Runtime) error      // binds the plugin's globals in one session VM
    Info() map[string]any                // what it mounted; read concurrently
}
```

`pkg/picocalc` implements it (`picocalc.go:36-109`): `Open` verifies its studies before `serve` listens, and `Install`
binds `rv32`, `compiler`, `hardware` and `simd`. `serve --picocalc` enables it; without the flag those globals do not
exist (`typeof hardware === "undefined"`). TRACE-001's design doc explains why it stayed in this repository. A plugin
adds globals. It does not add capture steps, stream kinds or parsers, and that is the difference between a plugin and
the **domain** proposed next.

---

## 4. The generic core and the domain interface

### 4.1 Why split, and why not a separate module yet

Adding V8 by copying `tracecapture` and `tracearchive` would give two tools that differ in every detail of
verification, sessions and plans, and compiler-toolkit's stages would make three. Adding V8 inside the LLVM code would
make every LLVM function branch on the compiler. The proposal is the course decided with the user: one tool; a
**core** that knows the two shapes of evidence, captures, verification, sessions and plans; and **domains** behind one
interface, each knowing one compiler's flags, files and syntax. `llvm` is today's code moved behind the interface, `v8`
is new, and `ctk` comes later. Domains join through shared keys (§5.4, §6).

The core stays inside this module. It becomes a module of its own only when a second, independent tool needs it; until
then a module boundary would add versioning work and serve no user.

### 4.2 What the core knows

The core knows the following and nothing about any compiler:

- **Captures**: a directory, a manifest, variants, files with digests, streams with indexes, and verification before
  serving (today's `tracearchive` container).
- **Stages in tracks**: an entity (a function) seen through an ordered list of stages. A **track** is one such list in
  one IR: LLVM's `middle` and `backend`; V8's `turbofan` (the sea-of-nodes phases), `turboshaft` and `codegen`, once
  per TurboFan compile; compiler-toolkit's `ign`, `tjs` and `mid`. Changes are computed between consecutive stages of
  one track only (D7).
- **Snapshots and nodes**: what a stage contains. A snapshot is a list of **nodes**, each with an id, an operation, a
  label, the ids of its inputs and a site. An LLVM instruction, a TurboFan node, a Turboshaft operation and a
  compiler-toolkit op are all nodes. A metric is a function of a snapshot.
- **Sites**: places in the program, each with a canonical key (§5.4). Nodes and events carry sites, and joins compare
  their keys.
- **Events at sites**: records with a kind, a type, a site and attributes, which can be filtered and counted (today's
  `Remark`, made general).
- **Sessions, plans, results, repository access, statistics and plugins** (unchanged).

*Proposed* shapes. They are the JSON records that cross the bridge, defined once in Go (`pkg/tracecore`) so that
every domain that builds them in Go builds the same ones; the query library composes them in JavaScript (§4.3).

```go
// Proposed: pkg/tracecore.

// A Stage is one snapshot of a function: after an LLVM pass, after a TurboFan phase.
type Stage struct {
    Domain   string         `json:"domain"`   // "llvm", "v8", "ctk"
    Variant  string         `json:"variant"`
    Function string         `json:"function"` // function id (5.4)
    Track    string         `json:"track"`    // "middle"; "turbofan", "turboshaft"; "mid"
    Compile  int            `json:"compile"`  // V8 optimization id; -1 where none
    Ordinal  int            `json:"ordinal"`  // in the stream, or the file's phases
    Name     string         `json:"name"`     // pass or phase name
    Changed  bool           `json:"changed"`
    Measures map[string]int `json:"measures"` // instructions, nodes, "op:Float64Mul", ...
    Delta    map[string]int `json:"delta"`    // minus the previous stage of the track
    Ref      Ref            `json:"ref"`      // the verified bytes this stage cites
}

// A Node is one element of a snapshot.
type Node struct {
    ID     string         `json:"id"`     // "%7" in LLVM, "77" in TurboFan
    Op     string         `json:"op"`     // "alloca", "Float64Mul", "FloatBinop", "mul"
    Label  string         `json:"label"`  // as the compiler printed it
    Inputs []string       `json:"inputs"` // ids of the nodes it uses
    Site   *Site          `json:"site"`   // nil when the domain cannot place it
    Attrs  map[string]any `json:"attrs"`  // the compiler's own fields, unchanged
}

// A Site is a place in the program.
type Site struct {
    Key      string `json:"key"`      // canonical; what joins compare (5.4)
    Function string `json:"function"` // function id
    Offset   int    `json:"offset"`   // bytecode offset, -1 if none
    Position int    `json:"position"` // script offset, -1 if none
    File     string `json:"file,omitempty"`
    Line     int    `json:"line"`
    Column   int    `json:"column"`
    Text     string `json:"text"`     // the instruction, or the source line
}

// An Event is one thing that happened at a place: a remark, an IC transition, a deopt.
type Event struct {
    Domain, Variant string
    Kind     string         // "remark", "ic", "map", "feedback", "deopt", "tier", ...
    Type     string         // "missed", "LoadIC", "Transition", "deopt-eager", ...
    Function string         // function id, when known
    Site     *Site          // where it happened, when known
    Time     int64          // microseconds since start, when the domain has it
    Attrs    map[string]any // the record's own fields
    Ref      Ref
}
```

A `Ref` today names a byte range of a verified stream (§3.4). V8's stages live in files, the Turbolizer JSON, so `Ref`
gains a second form:

```go
// Proposed addition to Ref (archive.go:29). A Ref has the stream
// fields or the file fields, never both.
File    string `json:"file,omitempty"`    // files{} key: "turbo/turbo-point-0.json"
FileSHA string `json:"fileSHA,omitempty"` // the manifest's digest of that file
Entry   int    `json:"entry,omitempty"`   // the phase's index in the file's "phases"
```

A session note (design-doc 02, §4.9) is not capture evidence and has neither form: it cites the session and cell that
wrote it.

LLVM's `PassStep` maps onto `Stage` (the pass is `Name`, `FunctionStats` is flattened into `Measures`), an LLVM
instruction onto `Node` (its `!dbg` location is the site), and LLVM's `Remark` onto `Event` (kind `remark`, type
`passed`, `missed` or `analysis`). Nothing is lost: a domain keeps its own richer types and converts them at the bridge
or in its query files.

### 4.3 The domain interface

The interface has two halves (D5). The Go half captures, verifies, parses and bridges; it is small, because the
composition happens in JavaScript. The JavaScript half tells the core's query library how to read one domain's
stages, snapshots, sites and events; every verb of the API (design-doc 02) is written once, against it.

*Proposed*, the Go half:

```go
// Package tracedomain is the boundary between trace-repl's core
// and one compiler's knowledge.
package tracedomain

type Domain interface {
    // Name is the VariantManifest.Compiler value this domain reads: "llvm", "v8", "ctk".
    Name() string

    // Capture runs the compiler and writes one or more variants into dir: files,
    // streams with indexes, the variant manifests. The core then writes or extends
    // manifest.json, reopens the capture and verifies it, as tracecapture.Capture's
    // tail does today (capture.go:369-388).
    Capture(ctx context.Context, opts CaptureOptions, dir string) (
        map[string]*tracearchive.VariantManifest, error)

    // Dialects are the stream dialects this domain's streams use, by name. The core
    // verifies each stream's index against its bytes with them, as Verify does today.
    Dialects() map[string]Dialect

    // Open parses every variant of this domain in the capture, once, after the core
    // has verified them. The result is shared, read-only, by every session.
    Open(a *tracearchive.Archive, variants []string) (Data, error)
}

type Dialect interface {
    Header(line string) (header string, ok bool)                   // today's HeaderOf
    Pass(entry IndexEntry) (pass string, omitted bool, err error)   // today's parsePass
}

type Data interface {
    // Bridge returns this domain's bridge methods for one session VM, over all of
    // its variants; QueryFiles its query library, appended after the core's (4.5).
    Bridge(vm *goja.Runtime, copyJSON func(any, error) goja.Value) map[string]any
    QueryFiles() fs.FS
}
```

*Proposed*, the JavaScript half: a domain's query files register the domain with the core.

```js
core.domain({
  name: "v8",
  tracks: ["turbofan", "turboshaft", "codegen"],
  events: ["tier", "compile", "ic", "map", "feedback", "deopt"],
  functions(variant, spec) {},          // [{id, name, ...}]: v.functions()
  stages(variant, fn, track, opts) {},  // [Stage]: fn.stages(track)
  snapshot(stage) {},                   // {status, nodes: [Node], text}: stage.nodes()
  sites(variant, fn) {},                // [Site]: fn.sites()
  events(variant, fn, kind, spec) {},   // [Event]; fn null for v.events(kind)
  fragments: [],                        // shorthands (design-doc 02, 4.6)
  docs: {},                             // doc registry entries (design-doc 02, 4.7)
})
```

For LLVM, `stages` is today's timeline, `snapshot` maps `irSnapshot` and `machineSnapshot` to nodes, and `events`
reads remarks, all in JavaScript as today. For V8, each method calls the domain's bridge, and Go has done the parsing
at `Open`. The registration also keeps the two meanings of `events` apart (§3.5): a domain may not give a track and an
event kind the same name.

The Go half returns one `Data` for all of a domain's variants, not one per variant, because the bridge and the query
files are installed once per session. With one object per variant, a capture with two V8 runs would install the v8
library twice.

`CaptureOptions` holds the inputs, the output and the common settings (name, title, jobs, keep, force, into) plus a
domain-specific value. The CLI keeps one `capture` command: the input's extension chooses the domain (`.c`, `.cc`,
`.ll`, `.bc` → `llvm`; `.js`, `.cjs`, `.mjs` → `v8`), and `--domain` overrides the choice (decision D4, §4.7).
`--into DIR` adds the new variants to an existing capture (§4.4, D6).

### 4.4 The manifest stays `trace-repl-capture/v1`

`VariantManifest.Compiler` already records which compiler made a variant (`"llvm"` in every capture so far). It becomes
the domain key. A capture may then hold variants of several domains, for example a V8 variant and a ctk variant of the
same program, which is what joins need. The v8 domain needs one more field, for plain files that are not dump streams
(the Turbolizer JSON files):

```go
// Proposed addition to VariantManifest (manifest.go:44): optional, absent in LLVM
// captures. Keyed by name, e.g. "turbo/turbo-point-0.json".
Files map[string]FileSpec `json:"files,omitempty"`
```

An optional field keeps every existing capture readable without a format bump and without a compatibility path: an
LLVM capture simply has no `files`.

A file must be verified before a session can cite it, as a stream is. Today `Verify` inflates streams only
(`archive.go:461-468`); modules and profiles are checked when first read (`readGzipChecked`, `profiles.go:153-175`).
`Verify` gains a pass over `files` that checks each file's length and SHA-256 with that same reader, so that every
`Ref` of the file form (§4.2) cites checked bytes.

**Several programs and domains in one capture.** `VariantManifest.Inputs` is already per variant, so one capture can
hold runs of different programs and of different compilers: a v8 run of mandel, a v8 run of the probe, a ctk run of
mandel. `capture --into DIR` adds variants to an existing capture: the core merges the new variant manifests into
`manifest.json`, refuses a variant name that exists, and verifies the whole capture again (D6). Two checks of
`openCapture` assume LLVM today, an initial module and at least one stream per variant, and a dialect from a fixed list
(`archive.go:229-249`); phase 1 makes both the domain's to state.

### 4.5 What moves where

| today | after phase 1 |
| --- | --- |
| `tracearchive/manifest.go`, `label.go`, `archive.go` (open, verify, events, text, streams) | core; `parsePass` and `HeaderOf` dispatch to the domain's `Dialect` (the `generic` dialect stays in the core) |
| `tracearchive/profiles.go` (profiles, initial module) | core |
| `tracearchive/summary.go`, `renames.go`, `remarks.go` | `llvm` domain |
| `tracecapture/` | `llvm` domain; its tail (manifest, reopen, verify) moves to the core |
| `traceapi/install.go` bridge methods `events`, `text`, `manifest`, `describe`, `stats`, `profile`, `profileSHA` | core |
| bridge methods `timeline`, `passTotals`, `comparePasses`, `remarks`, `remarkPhases`, `renames`, `module`, `initialModule`, `variantInfo` | `llvm` domain |
| `query/00`, `10`, `20`, `70`, `80` | core (LLVM header scopes in `10` move to the domain) |
| `query/30`, `40`, `50`, `65` and the LLVM parts of `60` | `llvm` domain |
| `tracerepl`, `traceresults`, `tracerepo`, `traceplugin`, `picocalc` | unchanged |
| `cmd/trace-repl/query.go` (functions, passes, remarks, compare) | the `llvm` domain's commands, registered by the CLI |

**How the JavaScript splits.** Today the ten files share one function scope. Phase 1 keeps that: the installed library
becomes the core's files followed by the files of each domain present in the capture, still concatenated into one
scope, in file-name order. A domain's files keep numbers that sit after the core's (the LLVM IR parser stays `30-…`).
No name and no behaviour changes; files only move between embed directories. A cleaner extension API, such as a core
object the domain library receives, can come later, once two domains show what it must contain.

That API is the next phase (§8.2): the core's files gain `core.domain` (§4.3) and the query surface of design-doc 02,
the llvm domain's files register the domain, and today's LLVM names become the domain's `llvm.v1` fragment, still
answering exactly as before.

### 4.6 How LLVM behaviour is kept, and checked

Phase 1 is a refactor with one acceptance rule: every LLVM query answers exactly as before. Identical query output is
the right check here because the inputs, the captures, do not change and the code only moves. The checks are:

- `GOWORK=off go test ./...`, including `TestServeACaptureWithoutPlugins` and the `tracearchive` tests on the
  `capture-sum` fixture.
- `examples/capture/run-all.sh` before and after the phase. It captures `sum.c`, serves the capture and runs the seven
  example scripts; their outputs must be equal.
- With `TRACE_REPL_PICOCALC_ROOT` set to a ds-js-os checkout, the PicoCalc tests and `pkg/doc/doc_test.go` (the 25
  example scripts quoted verbatim in the help page).
- `trace-repl help trace-repl-js-api` still describes every global, and `q.help()` lists the same surface.

### 4.7 Decision records

**D1. One module, with core and domains as packages.** Context: three domains are planned and one tool exists.
Alternatives: a separate tool per compiler; a shared library module now; packages in one module. Decision: packages in
one module. Rationale: one binary, one session server, joins across domains in one session, and no second consumer of a
library yet. Consequence: extracting the core later costs a module split. Status: decided with the user.

**D2. A variant's domain is its `VariantManifest.Compiler`.** Alternatives: a format bump to `trace-repl-capture/v2`
with a `domain` field; detection from stream dialects. Decision: reuse `compiler`. Rationale: every capture already has
it, so no capture needs converting. Status: proposed.

**D3. One query scope, with domain files appended.** Alternative: a formal extension API now. Decision: concatenate.
Rationale: no behaviour change in phase 1, and the API is better designed from two real domains than from one.
Status: proposed. Follow-up: the extension API D3 deferred is `core.domain` (§4.3) with the fragments of design-doc 02,
designed with LLVM and V8 both in view; it arrives in phase 2.

**D4. `capture` dispatches by input type; `--domain` overrides.** Alternative: a separate `trace-repl capture-js`.
Rationale: one command with one set of common flags (`-o`, `--name`, `--title`, `--jobs`, `--keep`, `--force`,
`--into`). Status: proposed.

**D5. The Go domain interface is thin; the generic contract is in JavaScript.** Context: the first revision put
`Timeline` and `Events`, returning generic types, on a Go interface, but nothing in phase 1 read them, and LLVM's
snapshots are parsed in JavaScript. Alternatives: a Go interface with every generic method; moving LLVM's IR parser to
Go. Decision: Go captures, verifies, parses and bridges; `core.domain` is the contract the query verbs are written
against; the record shapes are defined once in Go for the domains that build them there (§4.2, §4.3). Rationale: the
composition (plans, joins, metrics) already lives in JavaScript, and moving LLVM's parser would change behaviour.
Status: proposed.

**D6. A variant is one run: one program under one set of flags.** Alternatives: one capture per program; a variant as
a flag set over a fixed program. Decision: each variant records its own inputs, as `VariantManifest.Inputs` already
allows, and `capture --into` adds variants to a capture (§4.4). Rationale: comparisons and joins (§6) need their runs
in one session, and the format needs no change. Status: proposed.

**D7. Stages are grouped into tracks, one per IR and per compile.** Alternative: one timeline per compile holding all
52 entries. Decision: V8's `turbofan`, `turboshaft` and `codegen` are separate tracks of each compile, and a query
reads the last compile unless it names one. Rationale: TurboFan's graph and Turboshaft name operations differently
(`Float64Mul` against `FloatBinop`), so a change computed across the switch would be noise; `codegen` holds the
text-only entries. Status: proposed.

**D8. Joins compare canonical site keys.** Alternative: a join rule per pair of domains (`FunctionKey` between V8
runs, name and digest with compiler-toolkit). Decision: a site key is built from a function id that V8 and
compiler-toolkit compute alike, or for LLVM from the input file's digest, line and column (§5.4). Rationale: one rule
for every join, and a key that cannot pair two different instructions. Status: proposed.

**D9. One query grammar for every domain** (design-doc 02). Alternative: a V8 API beside the LLVM one, as the first
revision's §5.5 proposed (`ics()`, `phases()`, `graph()`, `origin()`, `survivors()`). Decision: four nouns (stage,
node, site, event) under today's plan verbs, with joins, fragments for domain shorthands and docs on every construct.
Rationale: the surface does not grow with each domain, and what one domain records composes with another's. Status:
proposed.

---

## 5. The v8 domain

### 5.1 What a V8 capture is

A V8 capture records JavaScript programs run under node 22.23.5. A **variant** is one run: one program under one set
of V8 flags (D6). For mandel: `full` (the default tiers), `sparkplug` (`--max-opt=1`), `no-turboshaft`, or a run with
`--max-inlined-bytecode-size=0` to see `run` without `point` inlined. The probe can be another variant of the same
capture, and this guide's examples assume one capture holding `full` (mandel) and `probe`. A variant's input is the
exact program text that ran. For compiler-toolkit's benchmarks that is the file with its `const N = <n>;` prelude, so
the variant records the text and its SHA-256, not only the path.

The v8 domain refuses any other V8 version, as compiler-toolkit's capture does (`capture.ts`, `checkVersion`): the
bytecode, the log formats and the phase names are those of 12.4.254.21. It finds node as compiler-toolkit does
(`captureNode` in `capture.ts`): `$CTK_JS_NODE`, then the third-party directory, then
`~/.cache/ctk-js/node-v22.23.5-linux-<arch>/bin/node`; a `--node` flag overrides all three.

### 5.2 Capture

*As built* in phase 3 (`pkg/v8/capture.go`). This replaced the proposal of the first revision in three places, each
noted below: stdout is one stream, not two; v8.log is a plain file, not a stream; and the variant's flags come last.
`capture` does, for one variant:

```text
1. find node (--node, else ~/.cache/ctk-js/node-v22.23.5-linux-<arch>/bin/node, else node on PATH) and
   refuse it unless process.versions.v8 is 12.4.254.21
2. in a temporary directory, copy the program under its base name and write the embedded driver.cjs;
   with stdout and stderr going to files (never pipes), run
     node --no-logfile-per-isolate --logfile=v8.log \
       --log-ic --log-maps --log-deopt --log-feedback-vector --log-function-events \
       --trace-turbo --trace-turbo-path=turbo \
       --print-bytecode --print-bytecode-filter=* \
       --trace-deopt-verbose --trace-opt-verbose --allow-natives-syntax \
       --trace-turbo-filter=<--turbo-filter, default *> \
       <--v8-flags> driver.cjs
   with PROGRAM=<base name> and PROGRAM_OUT=program.out in the environment and NODE_OPTIONS empty
3. parse stdout, v8.log and every turbo/*.json; with --keep program, drop node's own records (below)
4. write the variant: stream "stdout" (generic dialect) indexed at each listing and trace line;
   files v8.log, program.out, stderr.txt (when not empty) and turbo/<name>.json, gzipped;
   module "initial" = the program
5. write the manifest: compiler "v8", target "node v22.23.5", level = the --v8-flags or "default",
   tools {node, v8}, the step's command, the stream's command (node and its flags)
6. reopen the capture, verify every digest, and run the domain's Open on it: a capture the domain
   cannot join is an error at capture time, not at serve time
```

With `--into DIR`, the same steps write into a staging directory and the core moves the variant in, merges the
manifests and verifies the capture again (§4.4). A capture can therefore hold LLVM and V8 variants side by side; the
fixture `pkg/v8/testdata/capture-v8` holds two V8 variants, and a test merges it into the LLVM fixture.

**Why a driver.** The program's `console.log` and V8's traces share stdout: mandel's checksum, `3854354`, is line 8029
of the capture's 573 KB of stdout. compiler-toolkit solved this in `apps/js/src/driver.cjs`: the driver reads the
program, redirects `process.stdout.write` to the file `CTK_OUT`, compiles the program with `vm.compileFunction`, and
marks it with `%DebugPrint`, so the program's output never mixes with V8's and the program's top-level function can be
found by its SharedFunctionInfo address. The v8 domain embeds a driver that behaves the same way, with the variables
renamed `PROGRAM` and `PROGRAM_OUT`. That has a second benefit, verified for this ticket: the program's functions then
have exactly the bytecode compiler-toolkit captured. `scripts/04-ctk-bytecode-join.sh` ran apps/js's driver and a plain
`node mandel-900.js` and compared the listings with addresses masked: `point: identical (47 instructions)`,
`run: identical (48 instructions)`, and on the probe `pt: identical (5 instructions)` (observed). Because the program is
compiled as a function body, its top-level code is a function too: the domain names it `(top)`, and it is anonymous to
`--trace-turbo-filter`.

**Flag order.** V8 reads flags in order and the last one wins, so the variant's own flags come after the tracing flags.
`--v8-flags=--no-log-ic` therefore turns a kind off, and the domain reads the effective flags back from the stream's
command (`--x` and `--no-x`, the last of them winning) to mark the kinds the run did not record as unavailable (§5.5).
The first revision put the variant's flags first, where they could not turn a tracing flag off.

**One stdout stream, not two.** The first revision split stdout by line shape into a `bytecode` stream and a `trace`
stream. That would lose the order of the two kinds of line, which the join needs: the k-th `[completed compiling` line
for a function belongs to its k-th compile. It would also leave no stored copy of stdout as V8 wrote it. The capture
stores stdout whole, as one stream in the `generic` dialect, with one index entry per listing
(`{offset, header: "[generated bytecode for function: point (0x…)]", pass: "bytecode", function: "point"}`) and one
per `[marking`, `[compiling method`, `[completed compiling` and `[bailout` line (`pass` set to `mark`, `compile`,
`completed` or `deopt`). Every listing and trace line is thus citable by a stream reference, and `Open` rebuilds the
text from the stream's verified entries.

**v8.log is a plain file.** A stream needs a dialect whose index headers the core checks, and the log's records are
one per line with no header lines to index. It is stored in the variant's `files` under its SHA-256, which `serve`
checks before it listens, and parsed whole at `Open`. An event from the log cites it as `{variant, file: "v8.log", fileSHA,
entry}`, where `entry` is the line number; an event from a trace line cites the stdout stream's entry
(`{variant, phase: "stdout", streamSHA, ordinal, start, end}`), as a pass dump is cited (observed on the fixture).

**Keeping node's own records.** v8.log is 18 MB per run and stdout about 550 KB, nearly all of both node's startup.
`--keep all` (the default) stores them whole: about 1.2 to 1.3 MB per variant after gzip. `--keep program` keeps only
the records of the program's script: code objects whose script is the program's, the records whose pc or address
falls inside them, the program's listings and trace lines, and the Turbolizer files of the program's functions. It
stores 194 KB for mandel and 309 KB for the probe (observed). The note on the stream and the file says which mode made
them, since a dropped record can no longer be cited.

**Filters.** `--trace-turbo-filter` takes one pattern (§2.2): `*`, a name, `prefix*`, `-name` (all but one), `-` (all
but anonymous functions, which leaves out the top-level code's compiles) or the empty pattern (anonymous functions
only). The default is `*`; on the probe and on mandel that compiled only the program's own functions. The probe in the
fixture was captured with `-`: its top-level compiles 2 and 4 would add about 230 KB of Turbolizer JSON, and their
deopts are kept without graphs.

### 5.3 The data model after parsing

*Proposed* Go types, in a package `pkg/v8`, one set per variant, built by `Open`:

```go
type Script struct {
    ID     int    // V8's script id in this run (78 for mandel)
    Name   string // path, or node:internal/...
    SHA256 string // of the source text from script-source
    Source string
}

// FunctionKey names a function across runs: its script's content and its extent.
type FunctionKey struct {
    ScriptSHA  string
    Start, End int    // script offsets (function events, code-source-info, turbo)
    Name       string // V8's debug name; "" for the top-level function
}

type Function struct {
    ID       string          // function id (5.4): name, bytecode digest, rank
    Key      FunctionKey
    SFI      uint64          // SharedFunctionInfo address in this run (untagged)
    Bytecode *BytecodeArray  // from the listing, joined by SFI (+1, tagged)
    Codes    []Code          // every code object, in creation order
    Events   []FunctionEvent // parse, interpreter, first-execution, baseline, ...
    Compiles []Compile       // one per TurboFan compilation
}

type BytecodeArray struct {
    Start, Size uint64       // from code-creation kind 9: the base for IC and map pcs
    Instrs      []Instr      // offset, bytes, text, source position, feedback slot
    Constants   []string
}

type Code struct {
    Kind        int          // 9 interpreted, 10 baseline, 11 maglev, 12 turbofan
    Start, Size uint64
    Time        int64
    Positions   []SourcePos  // code-source-info: code offset -> script offset
}

type Compile struct {
    OptID    int             // the N of turbo-<name>-<N>.json and of "opt id N"
    OSR      bool            // "[compiling method ... OSR" in the trace stream
    File     string          // files{} key of the Turbolizer JSON
    Code     *Code           // the TurboFan code object it produced
    Feedback *FeedbackVector // the feedback-vector record logged with that code
    Tracks   map[string][]tracecore.Stage // "turbofan", "turboshaft", "codegen" (D7):
                                          // names, node counts, opcode counts, once
}

type FeedbackVector struct {
    Time, Invocations int64
    Slots             []FeedbackSlot // parsed from the printed vector
}
type FeedbackSlot struct {
    Slot  int
    Kind  string   // BinaryOp, CompareOp, LoadProperty, DefineNamedOwn, Call, ...
    State string   // MONOMORPHIC, UNINITIALIZED, ..., or a hint such as "BinaryOp:Number"
    Maps  []uint64
    Text  string   // the slot as printed, for whatever the parser does not model
}

type IC struct {   // one IC record, joined
    Type                      string // LoadIC, KeyedLoadIC, StoreIC, ...
    Time                      int64
    Line, Col                 int
    Old, New                  byte   // X 0 1 ^ P N D G
    Map                       uint64
    Key, Modifier, SlowReason string
    Function                  *Function // nil when the pc is in no logged bytecode array
    Offset                    int       // pc - Bytecode.Start
    Slot                      int       // the slot of the instruction at Offset, or -1
}

type MapTransition struct {
    Type, Reason, Name string
    Time               int64
    From, To           uint64
    Function           *Function
    Offset             int
}

type Deopt struct {
    OptID        int
    Function     *Function
    Kind         string // deopt-eager, deopt-lazy, deopt-soft, dependency-change
    Reason       string
    Offset       int    // bytecode offset, from the trace header
    ScriptOffset int    // from code-deopt
    PC           uint64
    Code         *Code
}
```

Every field above appeared in a real record; the names are proposals.

**Parsing v8.log.** Records are comma-separated lines. Inside a field, V8 writes a comma as `\x2C` and a newline as
`\n` (observed in `script-source` and `map-details`), so splitting on commas is correct and each field is unescaped
afterwards. Two records have a variable tail: `map-details` (the printed map) and `feedback-vector` (the printed vector,
glued to the invocation count). Parse their fixed fields by position and keep the tail as text; the feedback-vector
parser then reads the ` - slot #N <Kind> <State>` lines.

### 5.4 Keys: how the records join

```text
 IC or map record           code-creation, kind 9          bytecode listing
 pc ---------------------> [start, start+size) of a  --SFI+1--> function's
                            bytecode array                      instructions
      offset = pc - start ---------------------------------->  @ offset
                                                                 | slot [n]
                                                                 v
 feedback-vector record <-- code start -- code-creation,    feedback slot n
 (logged at each compile)                 kind 12           (kind, state,
      |                                      ^               maps, hint)
      |                                      | pc in range         ^
      v                                      |                     |
 Turbolizer JSON turbo-<name>-<opt id> <-- opt id -- bailout       |
   node.origin.bytecodePosition = offset ---------------------------+
   node.origin.nodeId -> earlier node -> ... -> bytecodePosition
   sourcePosition {scriptOffset, inliningId} -> inlinings -> sources

 compiler-toolkit ign op: loc "<function id>@<offset>", attrs.slot = n  (6)
```

The keys, from the most local to the most global:

| key | valid within | carried by |
| --- | --- | --- |
| bytecode offset | one function | listing, IC and map pc (minus start), deopt trace, graph node origin, ign `loc` |
| feedback slot | one function | listing operand, feedback-vector slot, ign `attrs.slot` |
| optimization id | one run | Turbolizer file name, bailout header |
| code start address | one run | code-creation, code-source-info, feedback-vector, code-deopt |
| SFI address | one run | code-creation, listing header (tagged, +1), file name of anonymous compiles |
| script id | one run | code-source-info, function events, script-source |
| script SHA-256 + start/end | all runs | script-source text; function events; turbo `function` |
| function id: name + bytecode digest | all runs, and compiler-toolkit | the listing, on both sides |
| site key: function id + offset | all runs, and compiler-toolkit | every node and event that has a site |

Addresses and ids mean something only inside one run, so `Open` resolves them into `Function` pointers and offsets, and
the query API never offers a bare address as a key across runs (design-doc 02, §4.3: such fields are marked run-local).

**Canonical keys.** Records are joined across runs and across tools by two keys built only from what both V8 and
compiler-toolkit can compute (D8):

- The **function id**: the function's name, then `#` and the first 12 hex digits of the SHA-256 of its bytecode bytes
  as the listing prints them, then, only when the same name and digest occur more than once in a program, `.` and the
  rank in the listing's order. For example `point#3f9a…` (an illustrative digest), and `#c01d…` for a function without
  a name. compiler-toolkit's listing is V8's listing (§5.2 checked that the bytecode is identical), so both sides
  compute the same id; compiler-toolkit's own ids (`f0`, `point#2`, `program.ts:209-210`) are not used for joining.
- The **site key**: the function id, `@`, and the bytecode offset: `point#3f9a…@37`. For LLVM, the first 12 hex digits
  of the input file's SHA-256, then `:line:column` of the debug location.

A key that contains the bytecode digest cannot pair two different instructions: two functions with the same name and
different code get different ids. `FunctionKey` (script digest and extent) remains how the v8 domain matches a
function across its own runs of one script, and how it tells functions without names apart while parsing.

### 5.5 What the v8 domain supplies to the query API

The query API is the grammar of design-doc 02: four nouns (stages, nodes, sites, events) under the plan verbs that
exist today, with joins, parameters, fragments and docs. A domain supplies tracks, event kinds, the fields of its nodes
and sites, a fragment of shorthands and doc entries, and registers them with `core.domain` (§4.3). This section lists
the v8 domain's; design-doc 02 §3 shows them in use. Example values were computed from the real captures by the
prototype scripts named beside them; the methods themselves do not exist yet.

**Tracks.** Each TurboFan compile of a function has three tracks (D7). `fn.stages("turbofan")` reads the last compile;
`fn.stages("turbofan", {compile: 0})` names one by its optimization id. A stage's `ordinal` is its index in the file's
`phases`, which is also the `Entry` of its `Ref` (§4.2).

| track | stages | nodes |
| --- | --- | --- |
| `turbofan` | the 11 `graph` phases, `V8.TFBytecodeGraphBuilder` to `V8.TFEarlyOptimization` | graph nodes: `op` is the opcode, `inputs` the edge sources (edge types in `attrs`), the site from the origin chain (§2.7) |
| `turboshaft` | the 7 `turboshaft_graph` phases | operations: `op` is the `title`, `attrs.block` the block; the site through the graph node their origin names |
| `codegen` | `schedule`, the 3 `sequence`s, `instructions`, `disassembly` | none: text only; `nodes()` answers `{status: "unsupported", reason: "textStage"}` |

The 28 `turboshaft_custom_data` entries are attributes of the Turboshaft stage they describe (§8.6).

**Sites.** A V8 function's sites are its bytecode instructions; there is no bytecode track, because the bytecode has
one form.

| field | from |
| --- | --- |
| `key`, `function` | the canonical keys of §5.4 |
| `offset`, `text` | the listing: `@ 37`, `Mul r0, [7]` |
| `position`, `line`, `column` | the source position table (§2.6), and the script's text; -1 for an instruction without a position |
| `slot` (v8 only) | the feedback-slot operand, or -1 |
| `feedback` (v8 only) | that slot's state in the vector logged with the last compile (§2.3) |

**Event kinds.** Without the flag that produces a kind, its events answer `{status: "unavailable", reason:
"missingLogIC"}` (one reason per flag) rather than an empty list, as `remarks` does today for a capture without remarks
(`65-passes-remarks-capture.js:32-38`).

| kind | type | fields beyond kind, type, site, time | record | flag |
| --- | --- | --- | --- | --- |
| `tier` | `interpreter`, `baseline`, `turbofan`, `first-execution`, ... | `ms`, `compile` | function events (§2.6) | `--log-function-events` |
| `compile` | `mark`, `compile`, `completed` | `compile`, `osr` | the trace stream (§5.2) | `--trace-opt-verbose` |
| `ic` | `LoadIC`, `StoreIC`, `KeyedLoadIC`, ... | `from`, `to`, `map`, `key`, `modifier`, `slowReason` | IC records (§2.4) | `--log-ic` |
| `map` | `Transition`, ... | `from`, `to`, `reason`, `name` | map records (§2.5) | `--log-maps` |
| `feedback` | the slot kind: `BinaryOp`, `CompareOp`, `LoadProperty`, ... | `compile`, `slot`, `state`, `maps`, `invocations` | feedback-vector (§2.3) | `--log-feedback-vector` |
| `deopt` | `deopt-eager`, `deopt-lazy`, `deopt-soft`, `dependency-change` | `compile`, `reason`, `scriptOffset`, `feedbackAtCompile` | bailout and code-deopt (§2.8) | `--trace-deopt-verbose`, `--log-deopt` |

Map addresses and optimization ids are run-local fields: a join on them across variants is refused (design-doc 02,
§4.3).

**Shorthands.** The `v8.v1` fragment. Each member is one expression of the grammar, or an eager listing the domain
reads from its bridge:

```js
q.fragment("v8.v1")
  .on("v8.function", {
    ics:      (fn, spec) => fn.events("ic").where(spec || {}),
    deopts:   fn => fn.events("deopt"),
    history:  fn => fn.events("tier"),
    feedback: (fn, spec) => fn.events("feedback", spec),  // last compile by default
    compiles: fn => compilesOf(fn),       // eager: [{compile, osr, file, tracks}]
  })
  .on("v8.variant", {
    scripts:  v => scriptsOf(v),          // eager: [{id, name, sha256, bytes}]
  })
```

Events of kind `feedback` come from the vector logged with the last compile unless the spec names one (`{compile: 0}`).

**Examples**, in the grammar:

```js
const point = a.variant("full").function("point")
q.run(point.sites().where(s => s.offset >= 13 && s.offset <= 18))
// [{offset: 13, text: "Ldar r0", slot: -1, position: -1, …},
//  {offset: 15, text: "Mul r0, [2]", slot: 2, position: 278, …},
//  {offset: 18, text: "Star4", slot: -1, position: -1, …}]
q.run(point.events("feedback").where(f => f.state !== "BinaryOp:Number")
        .select("slot", "state"))
// [{slot: 0, state: "CompareOp:SignedSmall"}, {slot: 4, state: "CompareOp:Number"},
//  {slot: 12, state: "BinaryOp:SignedSmall"}, {slot: 13, state: "JumpLoop"}]
q.run(point.stages("turbofan").measure(q.count(q.nodes({op: "Float64Mul"}))).changes())
// V8.TFSimplifiedLowering +4, V8.TFEarlyOptimization -1   (scripts/02-turbo-phases.py)
q.run(point.stages("turbofan").at("V8.TFLoadElimination")
        .nodes({op: "NumberMultiply"}).select("id", "site.offset"))
// 77 @21, 79 @37, 73 @61, 74 @67; no node for 15 or 43   (scripts/05-origin-chains.py)
q.run(point.stages("turbofan").at("V8.TFEarlyOptimization").node(77).trace())
// Float64Mul #77 (TypedOptimization in V8.TFTypedLowering)
//   <- #38 SpeculativeNumberMultiply[Number] <- bytecode 21 "Mul r1, [3]",
//   slot 3, BinaryOp:Number                               (scripts/05-origin-chains.py)
const pt = a.variant("probe").function("pt")
q.run(pt.ics().select("type", "site.offset", "site.slot", "from", "to", "key"))
// LoadIC @0 slot 1 0→1 x; LoadIC @5 slot 3 0→1 y         (scripts/03-ic-join.py)
```

**Help and absence.** `point.doc()` and `q.help(point)` list the tracks, kinds and members, and for each kind the flag
it needs; `doc().unavailable` names the kinds this variant was captured without (design-doc 02, §4.7).

### 5.6 Worked queries

Each question below is one a reader of this guide could otherwise answer only by opening five files by hand. The answers
are the observed ones of §2; design-doc 02 §3 has the same queries with their full output.

1. *Does mandel's hot loop allocate?* `run.stages("turbofan").measure(q.count(q.nodes({op: "Allocate"})))` is 0 in
   every phase, and `run.stages("turbofan").last().nodes({op: "Call"})` returns five `Call` nodes, all to
   `StackGuardWithGap` or `HandleNoHeapWritesInterrupts`. With `run.compiles()` (one OSR compile) and
   `run.events("deopt")` (none), the loop runs without allocating, in TurboFan code.
2. *Which multiplies survive, and where did the others go?* Measured over `point.stages("turbofan")`: six
   `SpeculativeNumberMultiply` after the graph builder; at `V8.TFLoadElimination`, `nodes({op: "NumberMultiply"})`
   has sites 21, 37, 61 and 67, and none at 15 or 43; at the end, three `Float64Mul` and, from offset 61, one
   `Float64Add`.
3. *What did TurboFan know about the `zr * zr` at offset 37?* `point.site(37)`: `Mul r0, [7]`, slot 7,
   `BinaryOp:Number`; `point.stages("turbofan").first().nodes({site: 37})`: a `SpeculativeNumberMultiply[Number]`.
4. *Why did `add` deoptimize twice?* `add.events("deopt").select("compile", "reason", "feedbackAtCompile")`: compiled on
   SignedSmall feedback, then on Number feedback; the first code failed when `s` left the Smi range, the second when
   strings arrived.
5. *Where did `pt`'s loads become monomorphic, on which map, and is it the map the literal made?* A join:
   `pt.events("ic").join(probe.events("map").where({type: "Transition"}), {on: {left: "map", right: "to"}, as:
   "madeBy"})`. Both loads went from `0` to `1` on `0x3041e6c92c89`, and that map's `madeBy` is the transition that
   added `y` to the literal.

### 5.7 Size, time and limits

A variant costs about 20 MB raw, mostly v8.log, a few MB gzipped, and well under a second of node time for these two
programs (§2.9). Decoding a 1.5 MB Turbolizer file in Go at `Open` is far inside a cell's deadline; the phase summaries
are computed once and shared, as LLVM's `FunctionTimeline` is. A stage's nodes cross the bridge only when a query
reads them, one phase at a time. The largest risk is a long program with many TurboFan compiles of node's own code. The
filter flag and the per-script index of the log bound it.

---

## 6. Joins with compiler-toolkit: the `ctk` domain (phase 4)

### 6.1 What compiler-toolkit records today

compiler-toolkit's `apps/js` already keeps the two keys V8's data uses:

- Every ign value records where it came from: `b.loc(\`${f.id}@${t.i.offset}\`, printInstr(t.i))`
  (`translate.ts:567`), so a value's location reads `point@15`, with the instruction's text. `f.id` is the function's
  name, or `f0`, `f1`, … for anonymous functions, with `#2` appended to a repeated name (`program.ts:209-210`).
- Every ign op to which V8 gives a feedback slot has the attribute `slot` (`ir.ts:197-337`).
- `npm run js -- trace <program> <mid function> <mid op>` follows a mid value back through tjs and ign to its bytecode
  (`apps/js/README.md`).

What it lacked was an output trace-repl can read: its stages existed in memory and as printed text. *As built
(CTK-JS-TRACE-REPL, compiler-toolkit branch `ctk-js-trace-repl/stages`):* `npm run js -- stages <program> -o FILE`
writes them, and `pkg/ctk` reads them (§6.3).

### 6.2 The join

From a compiler-toolkit op to V8's data:

```text
 ctk op (ign, tjs or mid)  -- loc "point@37" -->  function "point", offset 37
   -- match: name + sha256 of the bytecode bytes, on both sides -->  v8 Function
   -- offset 37 -->  instruction "Mul r0, [7]", slot 7
   -- slot 7 -->  feedback BinaryOp:Number, compile 0
   -- offset 37 = origin.bytecodePosition -->  TurboFan node #50 -> #79 Float64Mul
```

Functions are matched by the function id of §5.4, name and bytecode digest, because compiler-toolkit's listing has no
start and end positions. The bytecode is identical on both sides when the program text is identical (§5.2, observed
for `point`, `run` and `pt`). Both sides record the program's SHA-256, and a join reports whether the two are equal,
but does not need them to be: the digest in every site key already keeps different instructions apart (D8).

### 6.3 What compiler-toolkit should emit

*As built:* the format is CTK-JS-TRACE-REPL's design-doc 01 (`ctk-stages/1`, `apps/js/src/stages.ts`). It differs
from the sketch below in four ways:

- Stages are a flat list, `{seq, track, name, fn, ops}`, not nested in functions; mid's stages are `lower`, then each of
  mid's passes that changed the function (the toolkit's `trace` instrument). tjs is the whole-program compiler's
  `speculate-whole`; there is no separate check-elimination stage on that path.
- Each function carries its key, computed in apps/js as this document's §5.4 computes it (`BytecodeFunction.key`), not a
  bare digest, plus `top`, `compiled` and its instructions (offset and text); an op's `site` is already a site key.
- An op's site is found through `origin` as well as `loc`: mid's inliner and its root stack (gcroots precise mode) now
  give their ops the call as origin, so after inlining 92% of `point`'s ops have a site (65 of 1122 before).
- Events are `refused` only (from `speculateWhole`, with the refused op's site); there are no bailouts in the
  whole-program compiler.

*Sketch* (as first written) of a stage-dump format, `ctk-stages/1`: one JSON file per program, written by apps/js. This is a
compiler-toolkit change and belongs to a compiler-toolkit ticket, with its own gates.

```json
{
  "format": "ctk-stages/1",
  "program": {"sha256": "f00289a0…", "bytes": 634},
  "v8": "12.4.254.21",
  "functions": [{
    "id": "point", "name": "point", "bytecodeSHA256": "…",
    "stages": [
      {"name": "ign", "ops": [
        {"id": "v9", "op": "mul", "args": ["v4", "v4"], "loc": "point@15", "slot": 2}]},
      {"name": "tjs.raw", "ops": [
        {"id": "v9", "op": "generic_binary", "attrs": {"operator": "mul"},
         "loc": "point@15"}]},
      {"name": "tjs", "ops": ["… after check elimination …"]},
      {"name": "mid", "ops": [
        {"id": "v31", "op": "call", "attrs": {"callee": "GenericMultiply"},
         "loc": "point@15"}]},
      {"name": "mid:after:<pass>", "ops": ["… one stage per mid pass that changed it …"]}
    ],
    "events": [{"kind": "refused", "loc": "point@…", "reason": "…"}]
  }]
}
```

The op names are real: `mul` in ign, `generic_binary` in tjs, and in mid the call of the rtq builtin `GenericMultiply`
(`lower.ts:239`, `runtime/generic.rtq:166`). The ids and the exact shape are illustrative. The `ctk` domain reads the
file as a variant with `compiler: "ctk"`: per function the tracks `ign`, `tjs` and `mid`, one per IR (D7); each op a
node whose site comes from its `loc` and the function id of §5.4 (which is why the file records `bytecodeSHA256`); and
events of kinds `refused` and `bailout`.

### 6.4 Joined queries

*As built:* `examples/ctk/02-worklist.js` is this query, with `.at("lower")` for `ours` (the call is visible there;
after inlining GenericAdd and the comparisons are copied in) and the `JumpLoop` slot left out. Its output on the
fixtures (`trace-repl help trace-repl-ctk`) confirms the prediction below row by row, and adds one: TurboFan made
`2 * zr` (offset 61) a `Float64Add`.

*Proposed* (as first written), in the grammar of design-doc 02, where a join nests: each left row receives the array of right rows that
share its key, here its site key (§5.4).

```js
const point = a.variant("full").function("point")
const ours = a.variant("ctk").function("point")
// For each instruction of point with a feedback slot: V8's feedback,
// TurboFan's float operations from it, and ours at the end of mid.
const worklist = point.sites().where(s => s.slot >= 0)
  .join(point.stages("turbofan").last().nodes({op: /^Float64/}),
        {on: "site", as: "turbofan"})
  .join(ours.stages("mid").last().nodes(), {on: "site", as: "ours"})
  .select(s => ({offset: s.offset, text: s.text, feedback: s.feedback,
                 turbofan: s.turbofan.map(n => n.op + " #" + n.id),
                 ours: s.ours.map(n => n.label)}))
q.run(worklist)
// [{offset: 15, text: "Mul r0, [2]", feedback: "BinaryOp:Number",
//   turbofan: [], ours: ["call GenericMultiply"]},
//  {offset: 21, text: "Mul r1, [3]", feedback: "BinaryOp:Number",
//   turbofan: ["Float64Mul #77"], ours: ["call GenericMultiply"]}, ...]
```

That table is the work list of apps/js's speculation steps. Every row where V8 had `Number` feedback and produced a
machine float operation, while ours calls a generic builtin, is a candidate for a speculated double operation. Every
row where TurboFan kept no operation of its own (offsets 15 and 43) is, on the reading of §2.7, a common subexpression
that ours computes twice.

---

## 7. Phase 5: d8 from source, only if phase 3 shows gaps

### 7.1 What node's build lacks

Two things are out of reach with node 22.23.5's binary:

- **Maglev**, V8's middle tier, is not compiled in (`v8_enable_maglev` is 0; CTK-JS-008 found `--max-opt=2` equal to
  `--max-opt=1`). Its graphs would show what a quicker, less speculative optimizer does with the same feedback, which is
  closer to what apps/js's first speculating tier will be.
- **Feedback at arbitrary times.** `--log-feedback-vector` prints a vector when code is created. A vector printed at
  program exit, or at each IC transition, needs a patch.

The original plan also wanted "a small patch dumping feedback vectors as JSON". This ticket found that node's build
already prints every slot, with its state, maps and hints, in the feedback-vector record (§2.3). A text parser covers
that; JSON would only make the parser simpler. The patch is now warranted only by Maglev or by feedback timing.

### 7.2 What it would take

*Proposed*, with the open questions marked:

- Build `d8`, V8's shell, at exactly 12.4.254.21, the version node 22.23.5 contains, with `v8_enable_maglev=true` and
  object printing on. Node's V8 carries node's own patches (`-node.57`). A d8 built from upstream at that tag should
  print the same bytecode for the same source; phase 5 must check that with the method of
  `scripts/04-ctk-bytecode-join.sh` before trusting any join.
- The source must be vetted, pinned, and downloaded by one script that checks sha256 sums, as the repositories' rules
  for third-party sources require. **Open:** whether node's own source tarball (its `deps/v8`, the release apps/js pins
  in `tools/node22.json`) is enough to build d8, or whether V8's tag must be fetched together with its `DEPS`.
- The build runs on uu under `~/ctk-uu/`, never on the laptop. **Open:** build time and disk use are unmeasured;
  measure them before committing to the phase.
- The v8 domain gains a runner for d8 (no node APIs: `console.log` becomes `print`, and the driver becomes a d8 script)
  and reads Maglev's graphs, with the flags that build provides.

### 7.3 When

After phase 3, and only if the questions apps/js's speculation work asks cannot be answered from TurboFan's graphs and
the logged feedback.

---

## 8. Implementation plan

Each phase ends with its own validation. Phases 1 to 3 are trace-repl work; phase 4 has a compiler-toolkit part.

### 8.1 Phase 1: split the core from the LLVM domain, with no behaviour change

Tasks:

1. Record the baseline: run `examples/capture/run-all.sh` and keep its outputs; run `GOWORK=off go test ./...`.
2. Add `pkg/tracedomain` with `Domain`, `Dialect` and `Data` (§4.3), and a registry that the CLI fills.
3. Make `tracearchive` independent of dialects: `openStream`, `parsePass` and `HeaderOf` (`archive.go:319-526`) take a
   `Dialect` from the registry; the `generic` dialect stays in the core. Make the variant checks of `openCapture` (an
   initial module, at least one stream, a known dialect; `archive.go:229-249`) the domain's to state.
4. Move `tracecapture`, `summary.go`, `renames.go` and `remarks.go` into the `llvm` domain's package (its name settled
   in review). Move the capture tail (write the manifest, reopen, verify) into a core function every domain calls.
5. Split `traceapi.Install` into the core's bridge methods and query files and the `llvm` domain's. The installer
   concatenates the core's files and then each present domain's, in one scope (§4.5).
6. Register `functions`, `passes`, `remarks` and `compare` as the `llvm` domain's commands.
7. Update the help pages only where a path or a package name appears in them.

Validation: the checks of §4.6. The outputs recorded in step 1 and at the end of the phase are equal.

### 8.2 Phase 2: the core's query surface, on LLVM

The generic contract is built and proven on the domain that exists, before V8 arrives. Design-doc 02 §7.1 has the file
plan and the tests in detail.

Tasks:

1. `pkg/tracecore`: the records of §4.2, with the file form of `Ref`. `Verify` checks `files` (§4.4). `capture --into`
   merges variants into an existing capture (§4.4, D6).
2. The core's query files: `core.domain` (§4.3); stages, nodes, sites and events; `q.nodes`, `q.count`, `q.metric`
   over snapshots; joins and row comparisons; the new parameter kinds and `plan.params()`; fragments with targets and
   fields; docs, their registry and `q.complete`; diagnostics; cursors and notes (design-doc 02 §4).
3. The llvm domain registers itself: stages are today's timelines with `PassStep`'s fields, snapshots are `irSnapshot`
   and `machineSnapshot` mapped to nodes, sites are debug locations, events are remarks. Today's names become the
   `llvm.v1` fragment (design-doc 02 §4.10).

Validation: phase 1's checks still pass unchanged (every legacy query answers exactly as before, `pkg/doc/doc_test.go`
included), and each pair of design-doc 02 §7.1's golden pairs, a query in the grammar and its legacy form, gives equal
results on `capture-sum`.

### 8.3 Phase 3: the v8 domain on node 22.23.5

Tasks:

1. `pkg/v8/capture.go`: node discovery and the version check; the embedded driver; the flag set of §2.9; variants from
   sets of V8 flags; the split of stdout into `bytecode` and `trace`; streams, files, manifest.
2. Parsers: `pkg/v8/listing.go` for the bytecode listing (compiler-toolkit's `listing.ts` is the reference for every
   line shape); `pkg/v8/log.go` for every v8.log record of §2 (fixed fields, escapes, the two text tails);
   `pkg/v8/feedback.go` for the printed vector; `pkg/v8/turbo.go` for the Turbolizer JSON and its per-track stage
   summaries (D7); `pkg/v8/trace.go` for bailout and compile lines.
3. `pkg/v8/join.go`: `Open` builds the `Function`s with their function ids (§5.4); joins ICs and map transitions by pc,
   deopts by opt id and pc, feedback by code start, and compiles by opt id; resolves each graph node's site through its
   origin chain.
4. `pkg/v8/query/*.js` and the bridge: the `core.domain` registration of §4.3 (tracks, sites, event kinds, snapshots
   read through the bridge), the `v8.v1` fragment, doc entries, run-local fields and unavailable statuses (§5.5).
5. A help page, `trace-repl help trace-repl-v8`, with the probe and mandel examples, generated from the doc registry.

Tests:

- **Fixtures** from real captures, small enough for `testdata`: the probe's listing for its own functions; its v8.log
  filtered to the program's script, its code objects, and the records whose pc falls inside them (a few hundred lines);
  `turbo-add-0.json` and `turbo-pt-1.json`, gzipped. `sources/01-capture-excerpts.txt` holds the lines the first parser
  tests need.
- **Parser tests** per record kind, on lines from the excerpts file. For example, the feedback-vector record of `pt` must
  give slot 1 as `LoadProperty MONOMORPHIC` with one map.
- **Golden queries**: the facts of §2 become assertions, written in the grammar. `pt.events("ic")` has sites at
  offsets 0 and 5 with slots 1 and 3; `add.events("deopt")` has two deopts at offset 2 with the reasons of §2.8; at
  `V8.TFLoadElimination`, `point`'s `NumberMultiply` nodes have sites 21, 37, 61 and 67; no `turbofan` stage of `run`
  has an `Allocate` node. Design-doc 02 §3.2 to §3.9 run as tests on the same fixtures.
- **End to end**: capture the probe and mandel with the real node, skipping when node 22.23.5 is absent, as the LLVM
  capture test skips without LLVM 18.

Validation: the golden queries pass on a fresh capture, `go test ./...` passes, and the checks of phases 1 and 2 still
pass.

*As built* (commits a9cc977, f79464b and 4c30702; diary Step 12). The files differ from the plan: `stdout.go` parses the listing
and the trace lines together, since they share one stream; `model.go` builds functions, sites, compiles and stage
records, and `events.go` the events, in place of `join.go`; `domain.go` is the bridge. The fixture is one capture of
both programs with `--keep program` (330 KB with mandel), not excerpts, so the golden queries run on what `capture`
writes. Tests: parser tests on record lines of §2; a test that every feedback slot the bytecode table names exists in
the logged vectors with a kind that fits the instruction; the facts of §2 as golden queries; design-doc 02 §3's
examples; two domains in one capture; an unavailable kind; an end-to-end capture of the probe that skips without node
22.23.5; and a test that each of the seven scripts in `examples/v8` answers on the fixture what the help page
`trace-repl help trace-repl-v8` shows. The LLVM examples' outputs are unchanged from the baseline of phase 1.

### 8.4 Phase 4: the ctk domain and joins

Tasks:

1. In compiler-toolkit, in its own ticket and under its own gates: apps/js writes `ctk-stages/1` (§6.3) beside a
   capture, with each function's `bytecodeSHA256`.
2. In trace-repl: `pkg/ctk` registers a domain that reads it as a variant with `compiler: "ctk"`: tracks `ign`, `tjs`
   and `mid`, sites from `loc`, events of kinds `refused` and `bailout` (§6.3). `capture --into` adds it to the V8
   capture of the same program.
3. The joined table of §6.4 as a golden query; the join reports whether the programs' digests differ (§6.2).

Validation: on mandel, every ign op with a slot in `point` and `run` has a site key equal to the key of one bytecode
instruction with the same slot, and the joined table lists the six multiplies of `point` with V8's outcome for each.

*Done* (diary Step 14): compiler-toolkit a36b576, 85b25f0, 0223a36 (gate r3003 PASS, 819 items on x86-64 and
AArch64); trace-repl ec524ef, b59e9b1. `pkg/ctk`'s TestJoinWithV8 checks both validation items (13 slotted ign ops in
`point`, 14 in `run`, each at one V8 site with its slot; the work list's six multiplies), and that every site of every
function has the same key and text in both domains. The digest report is `describe().sameProgram`. Kinds: `refused`
only (no `bailout`, §6.3).

### 8.5 Phase 5: d8, if warranted

As in §7. Validation: d8's bytecode for the probe and for mandel equals node's, function by function, before any Maglev
data is used.

### 8.6 Risks and open questions

- **V8's formats are internal.** The log, the listing and the Turbolizer JSON change between V8 versions. The domain
  pins 12.4.254.21 and refuses other versions; a version change means a new parser version, tested on new fixtures.
- **Observing changes behaviour.** Tracing disables concurrent recompilation, and the timing of lazy feedback
  allocation differed between two flag sets (§2.4). A capture answers "what did V8 do in this run", not "what does V8
  do". Timing comes from runs without tracing flags, never from a capture.
- **Bytecode identity across drivers** was verified for three functions of two programs. Once phase 4 exists, a test
  should check it for every corpus program compiler-toolkit has. The function id of §5.4 depends on it.
- **Node's own code in the log.** 18 MB per run, nearly all of it startup. Phase 3 added `--keep program`, which drops
  records outside the program's script at capture time (§5.2). The default keeps them, because a dropped record cannot
  be cited.
- **The classification of query files** (§3.5) is from their headers; phase 1 may find LLVM assumptions in files
  classed as generic.
- **Answered in phase 3:** `run`'s two `ChangeInt32ToTagged` nodes (sites `run@4`, `Ldar a0`, and `run@43`,
  `LdaSmi.Wide [256]`) do not allocate in this compile. Turboshaft's machine lowering turns them into `TaggedBitcast`
  operations at the same sites, no Turboshaft phase of `run` has an `Allocate` operation, and its five `Call`s are the
  interrupt and stack checks of §2.7 (observed on the fixture with the grammar: `run.stages("turboshaft")` measured
  and filtered by opcode). This build has pointer compression off, so its Smis are 32-bit and an int32 always fits one.
- **Answered in phase 3:** the `turboshaft_custom_data` entries become attributes of the Turboshaft stage before them:
  `attrs.properties`, `attrs.types`, `attrs.representations` and `attrs.uses` of each operation.
- **Answered in phase 3:** the `origin.bytecodePosition` of a node from an inlined function is an offset in the inlined
  function's bytecode. In `run`'s compile, which inlines `point`, the inlined loop's `Loop` node at `V8.TFInlining`
  names offset 6, and offset 6 of `point` is `LdaSmi [50]`, the `50` of `k < 50` (observed; a golden test). The site of
  such a node therefore names the inlined function, and two of `run`'s five calls are `point`'s.
- **Found in phase 3:** a Turboshaft operation's origin `{phase: P, nodeId: n}` names operation `n` of P's input graph:
  the previous Turboshaft phase's, or for the first Turboshaft phase the last graph phase of TurboFan. The origin chain
  therefore continues across the switch between the two IRs, and every `FloatBinop` of `point`'s first Turboshaft phase
  reaches an arithmetic instruction of its bytecode (observed). This was checked on `point` and `run`, not proven for
  every phase V8 may run.
- **The two meanings of `events`.** Today's `events(phase)` (dumps) and the grammar's `events(kind)` (events at sites)
  share a name, kept apart by `core.domain` (§4.3, design-doc 02 §4.10). Phase 3 kept the name: the v8 domain has no
  dumps, so on a v8 handle `events` has only the grammar's meaning, and an LLVM track name given to it is refused as an
  `unknownKind` that lists the v8 kinds.
- **Proxy cost** was measured in phase 2 (diary Step 11): about 4 µs per call while a plan is built and nothing per
  row, so plans go through the Proxy factory too.

---

## 9. Glossary and references

### 9.1 Glossary

- **Bytecode offset**: an instruction's position in a function's bytecode array, in bytes from its start.
- **Code object**: one compiled form of a function (a bytecode array, Sparkplug code, TurboFan code), logged by
  `code-creation` with its start address and size.
- **Deoptimization (deopt)**: leaving optimized code when a speculation fails, and resuming in Ignition at a bytecode
  offset.
- **Domain** (this design): the part of trace-repl that knows one compiler's capture, files and syntax.
- **Feedback slot, feedback vector**: the per-instruction entry, and the per-function array, in which Ignition and
  Sparkplug record types and maps for TurboFan.
- **Fragment** (design-doc 02): a named, versioned set of methods and fields added to handles and rows; how a domain
  ships its shorthands.
- **Function id** (this design): a function's name, bytecode digest and, for repeats, rank; the same in V8 and
  compiler-toolkit (§5.4).
- **ign, tjs, mid**: compiler-toolkit apps/js's IRs: the bytecode as SSA, typed JavaScript, and the toolkit's
  machine-level IR.
- **Inline cache (IC)**: the per-instruction cache of maps and handlers behind property accesses and calls. Its state is
  one of `X 0 1 ^ P N D G`.
- **Map**: V8's hidden class, an object's layout and prototype. **Transition**: the edge from one map to the next when
  a property is added.
- **Node** (this design): one element of a stage's snapshot: an LLVM instruction, a TurboFan node, a Turboshaft
  operation, a compiler-toolkit op (§4.2).
- **Note** (design-doc 02): a session's own record at a site; an event of kind `note` that never enters the capture.
- **Optimization id (opt id)**: TurboFan's per-process compile counter; it names the Turbolizer file and appears in
  deopt traces.
- **OSR**: on-stack replacement, entering optimized code in the middle of a running loop.
- **Phase** (TurboFan): one step of the optimizing pipeline; the Turbolizer JSON holds the graph after each.
- **Site, site key** (this design): a place in the program (a source location, a bytecode instruction), and its
  canonical key, which joins compare (§5.4).
- **Smi**: a small integer stored in a tagged value itself, not in a heap object (32-bit in this build).
- **SFI**: SharedFunctionInfo, V8's per-function (not per-closure) object; its address names a function within a run.
- **Snapshot** (this design): what one stage contains, read as nodes or as text; the seam between the core and a
  domain (§3.5).
- **Sparkplug**: V8's baseline compiler, from bytecode to machine code without speculation.
- **Stage timeline, site events** (this design): the two generic shapes of evidence (§1.2).
- **Track** (this design): one ordered list of a function's stages in one IR, per compile for V8 (D7).
- **Turboshaft**: TurboFan's newer IR (operations in basic blocks), used after scheduling in this V8.
- **Turbolizer JSON**: the file `--trace-turbo` writes per compilation.

### 9.2 V8 sources (node v22.23.5, `deps/v8/`, V8 12.4.254.21)

Base URL: `https://raw.githubusercontent.com/nodejs/node/v22.23.5/deps/v8/`.

| file | what this guide uses |
| --- | --- |
| `src/logging/log.cc` | code-creation (1326-1345, 1537-1553), code-source-info (1348-1430), feedback-vector (1507-1531), code-deopt (1650-1679), function (1745-1758), ICEvent (1917-1944), map, map-create, map-details (1946-1997), the log file's name (2174-2228) |
| `src/execution/isolate.cc` | `GetAbstractPC` (1386-1421): pc = first bytecode address + offset |
| `src/ic/ic.cc` | the IC state marks (62-82), `TraceIC` (115-147) |
| `src/objects/code-kind.h`, `code-kind.cc` | CODE_KIND_LIST; the markers `~ ^ + *` (21-34) |
| `src/codegen/compiler.cc` | `LogFunctionCompilation` (310-338): feedback-vector after code creation |
| `src/flags/flag-definitions.h` | `lazy_feedback_allocation` (905), `log_ic` (2269-2271), `log_maps` (2299-2301), `logfile` and `logfile_per_isolate` (2730-2733), the `log_code` implications (2747-2748), `log_feedback_vector` (2749) |
| `src/utils/utils.cc` | `PassesFilter` (238-268): the function filter syntax |
| `src/compiler/graph-visualizer.cc` | Turbolizer file names (309-331), graph JSON (400-510) |
| `src/compiler/pipeline.cc` | the schedule, instructions, disassembly and sequence entries (462, 1859, 3053, 4269) |
| `src/logging/log-event-listener.h` | LOG_EVENT_LIST and CODE_TYPE_LIST (33-55) |

### 9.3 trace-repl files (commit f51aa55)

| file | role |
| --- | --- |
| `pkg/traceplugin/plugin.go` | the plugin interface |
| `pkg/tracearchive/manifest.go` | the capture format's types and dialects |
| `pkg/tracearchive/archive.go` | open, verify, events, text, headers |
| `pkg/tracearchive/summary.go` | per-pass function summaries, totals, comparisons |
| `pkg/tracearchive/remarks.go` | LLVM remarks |
| `pkg/tracecapture/capture.go` | the LLVM capture runner |
| `pkg/traceapi/install.go` | the bridge and the installation of the query library |
| `pkg/traceapi/query/*.js` | the query language |
| `pkg/traceapi/query/40-snapshots-states-metrics.js` | states and snapshots: the LLVM side of the snapshot seam (§3.5) |
| `pkg/traceapi/query/70-fragments-and-sessions.js` | fragments, `q.explain`, session pins |
| `pkg/tracearchive/profiles.go` | the checked reader `Verify` will use for `files` (§4.4) |
| `pkg/tracerepl/service.go`, `http.go`, `jobs.go` | sessions, cells, jobs, HTTP |
| `cmd/trace-repl/serve.go` | the service's construction (`newService`) and its inventory |
| `pkg/picocalc/picocalc.go` | the one plugin |
| `examples/capture/run-all.sh` | the LLVM examples: phase 1's check |

### 9.4 compiler-toolkit files (origin/main b50fa0a; benchmarks on ctk-js-008/bench, 5cc5441)

| file | role |
| --- | --- |
| `apps/js/README.md` | the stages of apps/js |
| `apps/js/src/capture.ts`, `src/driver.cjs` | the node 22.23.5 capture and its driver |
| `apps/js/src/listing.ts` | the bytecode listing parser |
| `apps/js/src/program.ts` | functions, ids, constant pools |
| `apps/js/src/ir.ts`, `src/translate.ts` | ign: ops with `slot`, values with `loc` |
| `apps/js/src/tjs.ts`, `src/lower.ts` | tjs's generic ops; lowering to builtin calls |
| `apps/js/bench/mandel.js` | the worked example (branch ctk-js-008/bench) |
| `ttmp/2026/12/09/CTK-JS-008--…/` | the benchmark's design and results |
| `ttmp/2026/12/08/CTK-038--…/analysis/01-what-the-ctk-js-handoff-is.md` | apps/js's roadmap |

### 9.5 This ticket

| path | contents |
| --- | --- |
| `design-doc/02-one-query-grammar-for-every-domain-the-unified-javascript-api.md` | the query API: grammar, examples, semantics, plan |
| `scripts/01-capture-probe.sh` | a capture with the flag set of §2.9 |
| `scripts/02-turbo-phases.py` | per-phase node counts and opcode changes |
| `scripts/03-ic-join.py` | IC records joined to bytecode instructions |
| `scripts/04-ctk-bytecode-join.sh` | compiler-toolkit's driver against plain node: the same bytecode? |
| `scripts/05-origin-chains.py` | graph nodes back to bytecode offsets |
| `sources/probe.js`, `sources/mandel-900.js` | the two programs |
| `sources/01-capture-excerpts.txt` | verbatim excerpts of both captures |
| `log/01-diary.md` | how each fact was obtained |
