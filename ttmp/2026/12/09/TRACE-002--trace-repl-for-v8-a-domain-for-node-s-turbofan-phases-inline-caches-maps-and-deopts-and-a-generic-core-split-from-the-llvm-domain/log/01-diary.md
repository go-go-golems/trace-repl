---
Title: Diary
Ticket: TRACE-002
Status: active
Topics:
    - v8
    - javascript
    - compilers
    - tooling
DocType: log
Intent: long-term
Owners: []
RelatedFiles:
    - Path: repo://pkg/ctk/ctk_test.go
      Note: 'phase 4: the joined work list and cross-domain checks'
    - Path: repo://pkg/ctk/model.go
      Note: 'phase 4: the ctk domain''s model'
    - Path: repo://ttmp/2026/12/09/TRACE-002--trace-repl-for-v8-a-domain-for-node-s-turbofan-phases-inline-caches-maps-and-deopts-and-a-generic-core-split-from-the-llvm-domain/scripts/01-capture-probe.sh
      Note: The V8 capture every observation comes from
    - Path: repo://ttmp/2026/12/09/TRACE-002--trace-repl-for-v8-a-domain-for-node-s-turbofan-phases-inline-caches-maps-and-deopts-and-a-generic-core-split-from-the-llvm-domain/scripts/03-ic-join.py
      Note: The IC to bytecode join prototype
    - Path: repo://ttmp/2026/12/09/TRACE-002--trace-repl-for-v8-a-domain-for-node-s-turbofan-phases-inline-caches-maps-and-deopts-and-a-generic-core-split-from-the-llvm-domain/sources/01-capture-excerpts.txt
      Note: Verbatim excerpts of the probe and mandel captures
ExternalSources: []
Summary: 'Investigation diary for TRACE-002: the trace-repl survey, the V8 probes on node 22.23.5, V8 12.4''s logging sources, the compiler-toolkit join, and the guide''s writing and delivery.'
LastUpdated: 2026-12-09T13:05:33-05:00
WhatFor: How the TRACE-002 guide's facts were obtained, with the exact commands and what failed
WhenToUse: Before relying on a fact in the guide, or before repeating a capture
---

# Diary

Steps are chronological. Scratch files are under `/tmp/claude-1000/s/183685462892/scratchpad/trace002/` (abbreviated
`$S` below); the ticket's `scripts/` regenerate every capture named here.

## Step 1: The request, the skills, and the shape of trace-repl

This ticket is analysis and design only: a guide for building a V8 version of trace-repl, written for a new intern, stored
in this ticket and delivered to reMarkable. No trace-repl or compiler-toolkit code changes. The first step read the
skills the coordinator named and surveyed the repository.

### Prompt Context

**User prompt (verbatim):** "ok, create a new docmgr ticket and design-doc in trace-repl itself, for building a V8 version. Create  a detailed analysis / design / implementation guide that is for a new intern, explaining all the parts of the system needed to understand what it is, with prose paragraphs and bullet point sand pseudocode and diagrams and api references and file references. It should be very clear and technical. Store in the ticket and the nupload to remarkable."

**Assistant interpretation:** A docmgr ticket TRACE-002 in the trace-repl repository with one long design document (analysis,
design, implementation plan) for a `v8` domain beside a generic core split from the LLVM code, grounded in real captures
on node 22.23.5, plus this diary; upload the guide to reMarkable as a PDF.

**Inferred user intent:** Decide and prepare the extension of trace-repl to V8 so that an intern can start phase 1, and so
that compiler-toolkit's JavaScript engine (apps/js) can be compared with what TurboFan does with the same bytecode.

**Commit (code):** none (documentation only; Step 8 has the ticket's commit).

### What I did

- Read the skills: ticket-research-docmgr-remarkable (with phase-checklists, writing-style, deliverable-checklist,
  workflow-tooling), docmgr, diary (investigation-entry), remarkable-upload (with references/remarkable.md),
  textbook-authoring.
- Read trace-repl's `AGENT.md`, `README.md`, the TRACE-001 index and design doc, and `.ttmp.yaml` (docmgr root `ttmp`).
- `find . -name "*.go" ! -name "*_test.go" | xargs wc -l` → 10,340 lines of non-test Go (17,349 with tests). The query
  language is JavaScript: `pkg/traceapi/query/*.js`, 2,738 lines in ten files, plus `compiler.js`, `repo.js`, `rv32.js`,
  `stats.js` and `tracerepl/results.js`.
- Read, in full or the parts cited in the guide: `pkg/traceplugin/plugin.go`, `pkg/traceapi/install.go`,
  `pkg/tracearchive/{manifest,label,archive,summary,remarks}.go`, `pkg/tracecapture/capture.go` (Options, Capture,
  the start of captureVariant, storeStream), `pkg/tracerepl/service.go` (Cell, Result, Installer, Service, New),
  `cmd/trace-repl/serve.go`, `pkg/picocalc/picocalc.go`, `pkg/traceapi/query/65-passes-remarks-capture.js`, and the
  header comments of the other query files.

### Why

- The guide must describe the current architecture from the code, with file and line references, before proposing the
  split.

### What worked

- The architecture is already close to the proposed split: `traceplugin.Plugin` (plugin.go:14-23) is a boundary for
  session globals, and the manifest already has a `generic` stream dialect (manifest.go:27) whose index entries name
  their own pass and function.

### What didn't work

- No failures in this step.

### What I learned

- The coordinator's "about 10,000 lines of Go" is the non-test count (10,340). The JavaScript query library is a third
  of the query side and must be counted in the split.

### What was tricky to build

- Nothing was built in this step.

### What warrants a second pair of eyes

- The classification of `query/*.js` files as generic or LLVM-specific (guide §4.5) rests on each file's header comment
  and a grep for LLVM syntax, not a line-by-line reading. Phase 1 must confirm it.

### What should be done in the future

- N/A.

### Code review instructions

- Start at `pkg/traceplugin/plugin.go`, `pkg/traceapi/install.go`, `pkg/tracearchive/manifest.go`, `cmd/trace-repl/serve.go`.

### Technical details

- trace-repl at `f51aa55` (main = origin/main when the branch was made).

## Step 2: A real trace-repl session for the guide's first section

The guide opens with what trace-repl does today, shown with real output. The installed binary
(`/home/manuel/go/bin/trace-repl`) and the repository's 128 KB test capture (`pkg/tracearchive/testdata/capture-sum`) were
enough; no LLVM run was needed.

### Prompt Context

**User prompt (verbatim):** see Step 1.
**Assistant interpretation:** Show the LLVM use with real commands and output.
**Inferred user intent:** An intern must see what the tool answers before reading how.
**Commit (code):** none.

### What I did

```sh
cd trace-repl
trace-repl passes -a pkg/tracearchive/testdata/capture-sum --variant x86_64-o2 -f sum_squares \
  --output-fields ordinal,pass,instructions,delta
A=127.0.0.1:38911
trace-repl serve --archive pkg/tracearchive/testdata/capture-sum --addr $A --results $S/results &
sid=$(trace-repl open --addr $A)
trace-repl eval --addr $A --session "$sid" --code 'f = a.variant("x86_64-o2").function("sum_squares")'
trace-repl eval --addr $A --session "$sid" --code 'f.passes().filter(r => r.delta["op:alloca"] || r.delta.vector).map(r => ({ordinal: r.ordinal, pass: r.pass, instructions: r.instructions, delta: r.delta}))'
trace-repl eval --addr $A --session "$sid" --code 'a.comparePasses({left: "x86_64-o2", right: "wasm32-o2", function: "sum_squares"}).filter(r => r.only !== "both").map(r => r.pass + " " + r.only)'
trace-repl eval --addr $A --session "$sid" --code 'a.variant("wasm32-o2").function("sum_squares").remarks({kind: "missed"}).map(r => r.pass + ": " + r.message).slice(0, 3)'
trace-repl close --addr $A --session "$sid"
```

### What worked

- `passes`: ordinal 6 SROAPass `op:load -7, op:store -6, intrinsics -4, op:alloca -4, op:call -4, op:phi +2`; ordinal 19
  InlinerPass `op:call -1, op:mul +1`.
- The session: `f.passes()` rows for SROAPass (ordinal 6, 13 instructions) and LoopVectorizePass (ordinal 89, 46
  instructions, `vector: 10`); `comparePasses` → `["TailCallElimPass left","LoopVectorizePass left","LoopLoadEliminationPass left"]`;
  the wasm32 missed remarks begin with `loop-vectorize: the cost-model indicates that vectorization is not beneficial`.
- Server log: `verified pass-dump streams against the manifest and indexes bytes=1398043 ... streams=4 variants=["wasm32-o2","x86_64-o2"]`.

### What didn't work

- No failures.

### What I learned

- `comparePasses` returns `only: "left"|"right"|"both"|"neither"`; filtering `!== "both"` left only `left` rows here.

### What was tricky to build

- Port 38911 was chosen to stay clear of other agents' services; the server was stopped with `pkill -f` on its exact
  command line.

### What warrants a second pair of eyes

- Nothing.

### What should be done in the future

- N/A.

### Code review instructions

- Re-run the commands above from the repository root.

### Technical details

- The fixture's manifest: format `trace-repl-capture/v1`, name `sum-fixture`, variant `x86_64-o2` with `compiler: llvm`,
  steps `frontend, middle, disassemble, backend`, middle stream dialect `llvm-new-pm`, 118 dumps, 189,519 raw bytes.

## Step 3: The first V8 probe, with the coordinator's flags

The coordinator's probe was reproduced exactly: a program with `add(a,b)`, `pt(o)` reading `o.x + o.y`, a 200,000-step
loop and a final string call, run with `--trace-turbo --trace-turbo-filter=add --trace-deopt-verbose --log-ic --log-maps
--logfile=v8.log`. It confirmed most of the coordinator's facts and corrected three.

### Prompt Context

**User prompt (verbatim):** see Step 1.
**Assistant interpretation:** Reproduce the probe and show real output; find out why `--logfile` was not honoured.
**Inferred user intent:** The guide must not repeat unverified claims.
**Commit (code):** none.

### What I did

```sh
N=~/.cache/ctk-js/node-v22.23.5-linux-x64/bin/node
$N --version                                              # v22.23.5
$N -p 'process.versions.v8'                               # 12.4.254.21-node.57
$N -p 'process.config.variables.v8_enable_maglev'         # 0
$N -p 'process.config.variables.v8_enable_object_print'   # 1
$N --v8-options | grep -A1 -E '^\s+--(logfile|logfile-per-isolate|log-feedback-vector|maglev|...)( |$)'
cd $S/probe1
$N --trace-turbo --trace-turbo-filter=add --trace-deopt-verbose --log-ic --log-maps --logfile=v8.log ../probe.js \
  > stdout.txt 2> stderr.txt
```

(`probe.js` is in this ticket's `sources/`.)

### What worked

- Files: `isolate-0x33965000-2113144-v8.log` (16.8 MB), `turbo-add-0.json` (300 KB), `turbo-add-3.json` (499 KB),
  `turbo-2113144-0.cfg` (164 bytes: two `begin_compilation` headers), `turbo-2113144-any.cfg` (0 bytes). The run took
  0.49 s.
- `turbo-add-0.json` has top-level keys `function, phases, nodePositions, sources, inlinings, bytecodeSources` and **52
  phase entries**, which are not 52 phases: 11 `graph` phases (V8.TFBytecodeGraphBuilder … V8.TFEarlyOptimization), one
  `schedule`, 7 `turboshaft_graph` phases each followed by 4 `turboshaft_custom_data` entries (Properties, Types,
  Representations, Use Count), 3 `sequence`, one `instructions` (`code generation`) and one `disassembly`.
- `bytecodeSources` holds the function's bytecode: `[{"offset": 0, "disassembly": "Ldar a1"}, {"offset": 2,
  "disassembly": "Add a0, [0]"}, {"offset": 5, "disassembly": "Return"}]`.
- v8.log record counts: 3984 map-details, 3966 map-create, 2397 code-creation, 478 StoreIC, 435 map, 150 LoadIC,
  93 code-source-info, 32 script-source, 8 KeyedLoadIC, 1 LoadGlobalIC, plus new/delete/heap records. No `code-deopt`
  (`--log-deopt` was not given) and no `KeyedStoreIC`.
- Four deopts in stdout (`--trace-deopt-verbose` writes to stdout): top-level `overflow` (opt id 2, bytecode offset 46),
  `add` `not a Smi` (opt id 0, offset 2), top-level `Insufficient type feedback for generic named access` (opt id 4,
  offset 66), `add` `not a Number or Oddball` (opt id 3, offset 2).
- The first twenty StoreIC records at line 6:15 have states `X,X` (no feedback vector yet), then `0,1`.

### What didn't work

- The log was not written to `v8.log` but to `isolate-0x33965000-2113144-v8.log`. Cause (Step 4): `--logfile-per-isolate`
  defaults to true and inserts `isolate-<address>-<pid>-` before the file name.
- Counting record kinds with a glob kept in a variable: `L=isolate-*-v8.log; cut -d, -f1 $L` →
  `cut: 'isolate-*-v8.log': No such file or directory` (zsh does not expand a glob stored in a parameter). Fixed with
  `L=$(ls isolate-*-v8.log)`.

### What I learned

- The coordinator's "52 phases" are 52 phase *entries*; 23 are graphs a phase produced, 28 are Turboshaft side tables,
  the rest are schedule, sequences, code and disassembly.
- The phase `type` values are `graph`, `schedule`, `turboshaft_graph`, `turboshaft_custom_data`, `sequence`,
  `instructions` and `disassembly`, not only the four the brief listed.
- The first deopt is not the string call: the sum `s` passes 2^31 and the top-level function's `Add` with SignedSmall
  feedback deopts with `overflow`; then `add` deopts because `s` is no longer a Smi. The string call causes the fourth.

### What was tricky to build

- Nothing.

### What warrants a second pair of eyes

- Why the second capture (Step 5) has no `X,X` records was not investigated; feedback allocation is lazy
  (`--lazy-feedback-allocation`, default true) and its timing evidently depends on the other flags.

### What should be done in the future

- N/A.

### Code review instructions

- Re-run with `scripts/01-capture-probe.sh sources/probe.js OUT add` for a comparable run (it adds flags; see Step 5).

### Technical details

- `nodePositions` and `inlinings` were `{}` for `add`. Graph nodes carry `sourcePosition: {scriptOffset, inliningId}`
  and `origin: {bytecodePosition, reducer, phase}`.

## Step 4: V8 12.4's logging sources

Record formats were read from V8's sources at exactly the version node 22.23.5 contains: node's own copy under
`deps/v8` at tag `v22.23.5`, fetched read-only into the scratchpad. Its `include/v8-version.h` says 12.4.254.21.

### Prompt Context

**User prompt (verbatim):** see Step 1.
**Assistant interpretation:** Document every record's fields from the sources, not from guesses.
**Inferred user intent:** A parser written from the guide must be right.
**Commit (code):** none.

### What I did

```sh
cd $S/v8src
for f in src/logging/log.cc src/ic/ic.cc src/execution/isolate.cc src/objects/code-kind.h src/objects/code-kind.cc \
         src/flags/flag-definitions.h src/logging/log-event-listener.h src/codegen/compiler.cc src/utils/utils.cc \
         src/objects/shared-function-info.cc src/compiler/graph-visualizer.cc src/compiler/pipeline.cc; do
  curl -sfL -o $(echo $f | tr / _) "https://raw.githubusercontent.com/nodejs/node/v22.23.5/deps/v8/$f"
done
```

### What worked

- `log.cc:1917-1944` ICEvent: `<Keyed?><type>,<pc>,<time>,<line>,<column>,<old>,<new>,<map>,<key>,<modifier>,<slow_reason>`.
- `isolate.cc:1386-1421` GetAbstractPC: for an unoptimized frame the pc is `GetFirstBytecodeAddress() + GetBytecodeOffset()`;
  line and column are 1-based.
- `ic.cc:62-82` the state marks: X no feedback, 0 uninitialized, 1 monomorphic, ^ recompute handler, P polymorphic, N
  megamorphic, D megadom, G generic. `ic.cc:115-147` TraceIC.
- `log.cc:1946-1975` MapEvent: `map,<type>,<time>,<from>,<to>,<pc>,<line>,<column>,<reason>,<name or sfi>`;
  `log.cc:1977-1997` map-create and map-details.
- `log.cc:1326-1345` the code-creation header `code-creation,<tag>,<kind>,<time>,<start>,<size>,`, then
  `log.cc:1537-1553` `<name> <script>:<line>:<column>,<sfi>,<marker>`; `code-kind.h` CODE_KIND_LIST (9 interpreted,
  10 baseline, 11 maglev, 12 turbofan); `code-kind.cc:21-34` the markers `~ ^ + *`.
- `log.cc:1348-1366` the code-source-info format comment; `log.cc:1368-1430` its writer.
- `log.cc:1507-1531` feedback-vector: `<time>,<vector>,<length>,<code start>,<tiering state>,<maybe maglev>,<maybe
  turbofan>,<invocation count>`, then, in an OBJECT_PRINT build, the printed vector appended with no separator.
- `compiler.cc:310-338` LogFunctionCompilation logs a feedback-vector record after every code creation that has a vector.
- `log.cc:1650-1679` code-deopt: `<time>,<code size>,<code start>,<inlining id>,<script offset>,<kind>,<location>,<reason>`.
- `log.cc:1745-1758` the function record: `function,<reason>,<script>,<start>,<end>,<time delta>,<time>,<name>`.
- `log.cc:2174-2228` the log file's name: `isolate-<isolate>-<pid>-` is inserted unless `--no-logfile-per-isolate`.
- `flag-definitions.h`: `log_ic` and `log_maps` imply `log_code` (lines 2271, 2301); `log_code` weakly implies
  `log_source_code` and `log_source_position` (2747-2748), which is why code-source-info appeared unasked.
- `utils.cc:238-268` PassesFilter: one pattern; `*` all, trailing `*` a prefix, leading `-` negation, empty = anonymous
  functions only.
- `graph-visualizer.cc:309-331` the Turbolizer file name: `<prefix>-<debug name>-<optimization id>`, or
  `<prefix>-<sfi address>-<id>` for an anonymous function; spaces and colons replaced.

### What didn't work

- `curl ... deps/v8/src/compiler/turbofan-graph-visualizer.cc` → 404 (in 12.4 the file is `graph-visualizer.cc`).
- `curl ... src/logging/code-events.h` → failed; `log-event-listener.h` holds LOG_EVENT_LIST.

### What I learned

- `--log-feedback-vector` in node's OBJECT_PRINT build prints every slot's kind, state, maps and hints. That covers most
  of what phase 4's "patch dumping feedback vectors as JSON" was for.

### What was tricky to build

- Nothing.

### What warrants a second pair of eyes

- The claim that Sparkplug frames also log bytecode-relative pcs rests on `is_unoptimized()` covering baseline frames;
  not tested with `--always-sparkplug`.

### What should be done in the future

- Phase 2 should add a parser test per record kind using lines from `sources/01-capture-excerpts.txt`.

### Code review instructions

- Fetch the files above and compare with the guide's §2 tables.

### Technical details

- The fetched copies live only in the scratchpad (`$S/v8src/`); they are third-party text and are not committed.

## Step 5: The second probe, with the proposed capture flags, and the IC join

A capture script fixes the flag set the guide proposes and makes every later observation repeatable. Two attempts failed
before it worked.

### Prompt Context

**User prompt (verbatim):** see Step 1.
**Assistant interpretation:** Verify the join from IC records to bytecode offsets on the probe.
**Inferred user intent:** The join is the core of the V8 domain; it must be shown to work.
**Commit (code):** none.

### What I did

- First attempt with `--trace-turbo-filter='add,pt' --print-bytecode-filter='add,pt'`: exit 0, `turbo/` empty.
- Second attempt with the command kept in a zsh parameter: `cmd="$N --no-logfile-per-isolate ... ../probe.js"; $cmd` →
  exit 127 (zsh does not split an unquoted parameter, so the whole string was looked up as one command name).
- Wrote `scripts/01-capture-probe.sh` (bash, flags in an array) and ran `./01-capture-probe.sh probe.js probe2`:
  `exit 0; 0.61 s 54912 KiB`, `turbo files: 5`, stdout.txt 583,961 bytes, v8.log 18,262,960 bytes.
- Wrote `scripts/03-ic-join.py`: interpreted `code-creation` records (kind 9) give each bytecode array's start and size;
  each IC record's pc minus that start is a bytecode offset; the `--print-bytecode` listing gives the instruction.

### What worked

- With `--no-logfile-per-isolate --logfile=v8.log` the log is `v8.log`.
- Turbo files with filter `*`: `turbo-add-0.json`, `turbo-pt-1.json`, `turbo-0x3041e6c924c8-2.json`, `turbo-add-3.json`,
  `turbo-0x3041e6c924c8-4.json` (the anonymous top-level function under its SFI address).
- `pt`'s bytecode array starts at `0x28a9a2b01610` (`code-creation,JS,9,457109,0x28a9a2b01610,13,pt ...:2:12,0x3041e6c92588,~`)
  and its IC records are `LoadIC,0x28a9a2b01610,...,2,27,0,1,0x3041e6c92c89,x,,` and
  `LoadIC,0x28a9a2b01615,...,2,33,0,1,...,y,,`: offsets 0 and 5, the two `GetNamedProperty` instructions (feedback slots
  1 and 3).
- `03-ic-join.py probe2 probe.js`: `{'other script': 905, 'outside bytecode': 595, 'joined': 4}`; every IC record of the
  probe's own functions joined.
- `feedback-vector` records appear right before each `function,turbofan,...` record and print each slot, e.g. pt's
  `slot #1 LoadProperty MONOMORPHIC ... field index = 3` and `slot #0 BinaryOp BinaryOp:SignedSmall`.
- `code-deopt,477189,256,0x77265c004640,-1,30,deopt-eager,<.../probe.js:1:31>,not a Smi` matches the bailout header
  `opt id 0, bytecode offset 2, ... pc 0x77265c0046f5`, and `0x77265c004640` is the start of `add`'s first optimized
  code (`code-creation,JS,12,460845,0x77265c004640,196,add ...,*`).
- Bytecode offset 46 of the top-level function is `Add r2, [3]`, which has no source position of its own; code-deopt
  reports script offset 144 (the preceding `CallUndefinedReceiver1` at 6:8).

### What didn't work

- The two attempts above. Cause of the first: `PassesFilter` takes one pattern (Step 4).

### What I learned

- A capture needs either one run per function filter or `*` with selection afterwards; with `*`, on these programs only
  the program's own functions reached TurboFan.
- The program's own stdout (`console.log`) and V8's traces share stdout: mandel's checksum `3854354` is line 8029 of
  `mandel/stdout.txt`.

### What was tricky to build

- The listing header prints the SFI as a tagged pointer (`0x3041e6c92589`), code-creation prints the untagged address
  (`0x3041e6c92588`): the join adds 1.

### What warrants a second pair of eyes

- 595 IC records fell outside any logged bytecode array: node's own functions compiled before logging started, or ICs in
  builtins. They do not concern the program, but the parser must not treat them as errors.

### What should be done in the future

- Phase 2's capture should separate the program's stdout from V8's (guide §5.2).

### Code review instructions

- `scripts/01-capture-probe.sh sources/probe.js OUT && scripts/03-ic-join.py OUT probe.js`.

### Technical details

- Flags: `--no-logfile-per-isolate --logfile=v8.log --log-deopt --log-ic --log-maps --log-feedback-vector
  --log-function-events --trace-turbo --trace-turbo-path=turbo --trace-turbo-filter=* --print-bytecode
  --print-bytecode-filter=* --trace-deopt-verbose --trace-opt-verbose`.

## Step 6: compiler-toolkit's side and mandel

The guide's worked example is mandel, the kernel where apps/js is furthest from full node. compiler-toolkit was read
without changing its checkout.

### Prompt Context

**User prompt (verbatim):** see Step 1.
**Assistant interpretation:** Read apps/js's capture, listing and IR, the CTK-038/CTK-JS-002/CTK-JS-008 documents, and
capture mandel; verify the join keys.
**Inferred user intent:** The V8 domain must join to compiler-toolkit's stages.
**Commit (code):** none.

### What I did

- `ls apps/js` in the compiler-toolkit checkout → `No such file or directory`: the local `main` (36a6904) is behind.
  `git fetch -q origin main`; `origin/main` is `b50fa0a` and has `apps/js`. Exported read-only with
  `git archive origin/main apps/js | tar -x -C $S/ctk` (and the CTK-038 and CTK-JS-002 tickets).
- `apps/js/bench/` is not on origin/main: it is on branch `ctk-js-008/bench` (5cc5441) with the CTK-JS-008 ticket.
  Exported the same way into `$S/ctk-bench/`.
- Read `apps/js/README.md`, `src/capture.ts`, `src/driver.cjs`, `src/listing.ts` (header and types), `src/program.ts`
  (header, function ids), `src/ir.ts` (header: "Each op that V8 gives a feedback slot keeps its number in `slot`. Nothing
  reads it yet"), `src/translate.ts` (header: values record `b.loc` as `<function id>@<offset>`), `src/lower.ts:239`
  (`mul: 'GenericMultiply'`), `runtime/generic.rtq:166`, the CTK-038 analysis, the CTK-JS-008 design §1-§5 and the
  results in its diary.
- Built the program as the benchmark does (`const N = 900;` then the file): `sources/mandel-900.js`, sha256
  `f00289a0…`; mandel.js itself `8f191c9c…`.
- `./01-capture-probe.sh mandel-900.js mandel` → `exit 0; 0.64 s 54484 KiB`, 2 turbo files (`turbo-point-0.json`
  859 KB, `turbo-run-1.json` 1.5 MB), stdout 572,663 bytes, v8.log 18,249,740 bytes; checksum 3854354.
- `scripts/02-turbo-phases.py` on both files; `scripts/05-origin-chains.py` on point's multiplies; a one-off Python check
  of every `Call` node's target in run's `V8.TFEarlyOptimization` graph.
- `scripts/04-ctk-bytecode-join.sh` runs apps/js's `driver.cjs` (as capture.ts does) and node directly on the same
  program and diffs one function's listing with addresses masked.

### What worked

- point: `function,turbofan,78,204,404,8.408,495091,point`; run by OSR (`... (target TURBOFAN) OSR ...`); no deopts.
- point's feedback vector at compile: slots 1-3 and 5-11 `BinaryOp:Number`, slot 4 `CompareOp:Number`, slot 0
  `CompareOp:SignedSmall`, slot 12 `BinaryOp:SignedSmall` (`k++`), slot 13 `JumpLoop`.
- run inlined point (`inlinings: {"0": {... "inliningPosition": {"scriptOffset": 562 ...}}}`; the `JSCall` is gone after
  V8.TFInlining). No graph phase of either function has an `Allocate` node; run's five `Call` nodes call
  `StackGuardWithGap` (entry) and `HandleNoHeapWritesInterrupts` (loop back edges).
- point's six `SpeculativeNumberMultiply[Number]` (bytecode offsets 15, 21, 37, 43, 61, 67) → four `NumberMultiply` after
  V8.TFLoadElimination (offsets 21, 37, 61, 67) → three `Float64Mul` in V8.TFEarlyOptimization; the node from offset 61
  (`2 * zr`, node #73) is a `Float64Add` there.
- `04-ctk-bytecode-join.sh`: `point: identical (47 instructions)`, `run: identical (48 instructions)`, and on the probe
  `pt: identical (5 instructions)`.

### What didn't work

- My first extraction of point's listing kept absolute addresses inside jump operands
  (`JumpIfFalse [78] (0x25796bf0acf1 @ 89)`), so `diff` reported three differing lines; the script masks `(0x… @ N)` too.

### What I learned

- The CTK-JS-008 diary's "TurboFan runs mandel in 17.5 ms with no allocation in the loop at all" holds in the graphs:
  the only calls left are stack and interrupt checks.
- Same V8, same program text: compiler-toolkit's `vm.compileFunction` driver and node's CommonJS loader give the same
  bytecode for the program's functions. Bytecode offsets and feedback slots are a valid join key.

### What was tricky to build

- The local compiler-toolkit `main` is stale; `git archive` of `origin/main` and of the bench branch avoided touching any
  checkout or worktree.

### What warrants a second pair of eyes

- The join was verified for three functions of two programs. Programs using features that compiler-toolkit's source
  recovery refuses are not covered.

### What should be done in the future

- Phase 3: compiler-toolkit emits its stages as JSON (guide §6.3) with `<function id>@<offset>` and `slot` per op.

### Code review instructions

- `scripts/04-ctk-bytecode-join.sh sources/mandel-900.js point <ctk>/apps/js/src/driver.cjs OUT`.

### Technical details

- mandel timings from CTK-JS-008's uu run (its diary): node 17.5 ms, node-sparkplug 220, node-jitless 327, ours 733,
  ours-wasm 2350; ours/node = 41.98.

## Step 7: Ticket setup

The ticket was created on a new branch, with the vocabulary its topics need.

### Prompt Context

**User prompt (verbatim):** see Step 1.
**Assistant interpretation:** docmgr ticket TRACE-002 with a design doc and this diary.
**Inferred user intent:** The work lives in the repository's ticket system.
**Commit (code):** none yet.

### What I did

```sh
cd trace-repl && git fetch -q origin && git switch -c trace-002/v8-design origin/main
docmgr vocab add --category topics --slug v8 ...   # also javascript, compilers, tooling, llvm
docmgr vocab add --category docTypes --slug log --description "Chronological diary of a ticket's work"
docmgr ticket create-ticket --ticket TRACE-002 --title "trace-repl for V8: ..." --topics v8,javascript,compilers,tooling
docmgr doc add --ticket TRACE-002 --doc-type design-doc --title "A V8 domain for trace-repl: analysis, design and implementation guide"
docmgr doc add --ticket TRACE-002 --doc-type log --title "Diary"
```

- Copied scripts 01-05 into `scripts/`, and `probe.js`, `mandel-900.js` and `01-capture-excerpts.txt` (18.9 KB of
  verbatim excerpts) into `sources/`. The full captures (18 MB logs) stay in the scratchpad; the scripts regenerate them.

### What worked

- All commands succeeded.

### What didn't work

- No failures.

### What I learned

- The repository's vocabulary had only the template's topics (chat, backend, websocket); TRACE-001's topics and the
  `log` doc type were not in it.

### What was tricky to build

- Nothing.

### What warrants a second pair of eyes

- Nothing.

### What should be done in the future

- N/A.

### Code review instructions

- `docmgr doctor --ticket TRACE-002 --stale-after 30`.

### Technical details

- Branch `trace-002/v8-design` from origin/main `f51aa55`.

## Step 8: Writing the guide, the second pass, the commit and the upload

The guide was written in one draft from the evidence of Steps 1-7, then reread as its reader's only explanation. The
review notes came first and the revisions after, as the writing-style reference asks. Then the ticket was committed
and the guide uploaded.

### Prompt Context

**User prompt (verbatim):** see Step 1.
**Assistant interpretation:** Write the intern guide (prose, bullets, pseudocode, diagrams, API and file references),
store it in the ticket, upload it.
**Inferred user intent:** A document someone new can start phase 1 from.
**Commit (code):** 7e7924c — "TRACE-002: design guide for a v8 domain and a generic core split from the LLVM code"

### What I did

- Before writing, checked six claims of the draft against the captures and sources: the OBJECT_PRINT lines
  (`log.cc:1522-1530`), the capture tail (`capture.go:369-388`), the graph edge types (`control`, `effect`, `value`,
  `context`, `frame-state` in point), Turboshaft origins (point's `FloatBinop` ops name graph nodes 97, 98, 77, 79, 78,
  73), the `y` transition of the second probe (`map,Transition,456992,0x3041e6c92c41,0x3041e6c92c89,...,y`, the map
  pt's LoadICs name), and the feedback behind each deopt (add opt 0: slot 0 SignedSmall; add opt 3: slot 0 Number; top
  level opt 4: slot 13 LoadProperty UNINITIALIZED).
- Review notes after the first draft: "sea-of-nodes", "Turboshaft" and "Smi" were used before being explained; §2.5
  promised two transitions and showed one; the RSS figures were wrong (54,912 KiB was written as 54.9 MB); mandel's
  stdout was given as 584 KB (it is 572,663 bytes); step 4 of the mandel story stated a merge by LoadElimination as fact
  where it is an inference from the origin chains. All fixed; line counts corrected (`tracerepl` 1,446, PicoCalc
  packages about 2,800).
- Rewrapped every code-block line to at most 90 characters (the PDF does not wrap code); diagrams are ASCII, not Mermaid,
  because pandoc does not render Mermaid.
- `docmgr doc relate` (6 files on the guide, 3 on the diary, 2 on the index), 9 tasks (4 checked), a changelog entry,
  the index overview; `docmgr doctor --ticket TRACE-002 --stale-after 30` → `All checks passed`.
- `git commit` on `trace-002/v8-design` (the pre-commit hook's lint and test commands only match `*.go`; none changed).
- Upload:

```sh
remarquee upload bundle "$PWD/ttmp/2026/12/09/TRACE-002--…/design-doc/01-a-v8-domain-for-trace-repl-analysis-design-and-implementation-guide.md" \
  --name "TRACE-002 V8 domain for trace-repl" --remote-dir "/ai/2026/12/09/TRACE-002" --toc-depth 2 --non-interactive
```

### What worked

- `OK: uploaded TRACE-002 V8 domain for trace-repl.pdf -> /ai/2026/12/09/TRACE-002`.

### What didn't work

- `remarquee upload md --dry-run` does not print pandoc's options, so whether code lines wrap in the PDF could not be
  learned from it; the guide was wrapped to 90 columns instead.

### What I learned

- The guide is 1,790 lines (13,700 words); most of the length is the V8 record reference of §2 and the API of §5.

### What was tricky to build

- Keeping proposed APIs apart from observed output: every example result for a proposed method names the script that
  computed it.

### What warrants a second pair of eyes

- Decisions D2-D4 (§4.7) are proposals, not decided with the user.
- The PDF was not inspected on the device; the evidence is the upload result.

### What should be done in the future

- Phase 1 when the user schedules it.

### Code review instructions

- Read the guide's §2.4, §2.7 and §5.4 first; they carry the joins.

### Technical details

- reMarkable path: `/ai/2026/12/09/TRACE-002/TRACE-002 V8 domain for trace-repl`.

## Step 9: Review of the guide, the unified query API, and the second revision

The guide was reread against the query library's source after a review conversation, and two things came out of it:
six places where the design was wrong or silent, and a different shape for the JavaScript API. Both went into the
documents in one step: the fixes into the guide, and the API into a new design-doc 02.

### Prompt Context

**User prompts (verbatim), in order:**
- "Checkout worktree trace-002/v8-design and read the design doc and tell me what you understand from it."
- "what is you rtake on a unified / streamlined JS API after integrating v8 functionality, here are my core tenets for
  APIs which might inform your work: simple elegant composable on top of a sound core, that's the key" (with a pasted
  brief: a fluent builder around a core grammar of composable components, lambdas run at build time or run time, an
  IR/DAG mode and a direct mode for agents, parameters such as sliders, proxies for diagnostics, fragments to extend
  components, and `doc({})` / `doc(x => …)` on every construct; "Output only examples, from simple to complex")
- "ok does the design doc need updates you think?"
- "unified API + fixes, apply"

**Assistant interpretation:** Apply the six fixes to design-doc 01 and write the unified API as its own design doc,
keeping doc 01 as the analysis and architecture.
**Inferred user intent:** A design that phase 1 can start from without the gaps found in review, and an API that stays
small as domains are added.
**Commit (code):** none; documents only, not committed yet.

### What I did

- Checked the worktree out at `../trace-repl-v8-design` (`git worktree add ../trace-repl-v8-design trace-002/v8-design`).
- Read the guide in full, then the query library: `10-plans-and-scopes.js` (plans, `q.run`, strict views),
  `20-rows-prints-timelines.js` (row verbs), `30-archive-and-ir.js` (handles, `events`), `40-snapshots-states-metrics.js`
  (states), `60-compare-params-module.js` (compare, params), `70-fragments-and-sessions.js` (fragments, explain), and
  `archive.go` / `profiles.go` for what `Verify` covers.
- Doc 01, the fixes: §3.5 names the real seam (a state is a dump parsed as LLVM IR, `40-…:108-140`); §4.2 gains
  tracks, nodes, sites, events and the file form of `Ref`; §4.3 becomes a thin Go interface (`Domain`, `Dialect`,
  `Data` with `Bridge`/`QueryFiles` per domain) plus `core.domain` in JavaScript; §4.4 adds verification of `files`
  and `capture --into`; §5.1 redefines a variant as one run of one program; §5.4 adds the function id and site key;
  §5.5 and §5.6 are rewritten as what the v8 domain supplies to the grammar; §6.2–6.4 join by site keys; §8 gains a
  phase 2 (the core surface on LLVM) and renumbers the rest to five phases; decisions D5–D9; glossary entries.
- Doc 02, new: the grammar, five rules, 14 examples from simple to complex, semantics of lambdas, specs, joins,
  comparisons, parameters, fragments, docs, diagnostics, cursors and notes, the mapping of today's names, decisions
  A1–A7, alternatives, a test plan with golden pairs, open questions.
- Tasks: a checked revision task, a new phase 2 task, phases 3–5 renamed. Changelog entry, index overview, doc 02
  related to six query files.

### What worked

- Every example value in doc 02 is either a fact the guide observed (cited by section) or marked `…`/illustrative.
- Code lines in both documents are at most 90 columns (checked with awk), and code fences are balanced (88 and 32).

### What didn't work

- The first `Write` of doc 02 failed: the file `docmgr doc add` created had not been read in this session, and the
  tool refuses to overwrite an unread file. Read it, then wrote it again.
- Splicing §5.5–5.6 with a Python script changed the file on disk, so the next `Edit` calls were refused until the
  file was read again.

### What I learned

- `Verify` inflates streams only (`archive.go:461-468`); modules and profiles are checked on first read
  (`readGzipChecked`, `profiles.go:153`). A `Ref` into `files` therefore needs `Verify` to learn about files.
- `fn.events(phase)` already exists as another name for `fn.timeline(phase)` (`30-archive-and-ir.js:62`), so the
  grammar's `events(kind)` needs a dispatch rule or a different word.
- Fragments today target only `"irFunction"` and `fn.with(f)` returns an object of members, not an extended handle;
  the grammar keeps that as legacy and adds `handle.use(f)`.

### What was tricky to build

- Keeping one source per fact across two documents: doc 01 owns the records, keys and phases; doc 02 owns the API.
  §5.5 of doc 01 lists only what the v8 domain supplies and points to doc 02 for use.
- Choosing where the generic contract lives. Putting `Stages`/`Events` on a Go interface (the first revision) gave them
  no reader in phase 1, and LLVM's snapshots are parsed in JavaScript; the contract moved to `core.domain` (D5).

### What warrants a second pair of eyes

- D5 (thin Go interface, contract in JavaScript) and the `events` dispatch rule (doc 02 §4.10, A7): both are
  judgement calls with alternatives recorded.
- The function id (§5.4) assumes compiler-toolkit's listing yields the same bytecode bytes as V8's; verified for
  three functions only (§8.6).
- The new phase 2 makes the plan longer; the argument for it is that it proves the core on LLVM before V8 arrives.

### What should be done in the future

- Commit the revision; optionally upload both documents to reMarkable beside the first revision.
- Phase 1 when scheduled.

### Code review instructions

- Doc 01: read "How to read this document" (the revision note), then §3.5, §4.2–4.4, §4.7 (D5–D9), §5.4–5.6, §8.
- Doc 02: §2 (grammar and rules), §3 (examples), §4.10 (today's names), §7 (plan).
- `docmgr doctor --ticket TRACE-002 --stale-after 30`.

### Technical details

- Worktree: `/home/manuel/code/wesen/go-go-golems/trace-repl-v8-design`, branch `trace-002/v8-design` at a696f40.
- Doc 01 is now 2,008 lines (16,700 words); doc 02 is 857 lines (6,800 words).

## Step 10: Phase 1 — a domain boundary, the llvm domain, plain files and `capture --into`

Implementation begins. Phase 1 moves the code that only LLVM uses behind a domain boundary, and adds the pieces V8 will need: plain files in the capture format, a citation into them, and `capture --into`. It was not supposed to change any behaviour. The example scripts print byte-identical output before and after, and the whole test suite passes.

The design (doc 01 §8.1) asks for more physical movement than I did. `summary.go`, `renames.go` and `remarks.go` stay in `tracearchive`, and the llvm domain calls them as methods of `*Archive`. That is the deviation worth reviewing; the reason is under Why.

### Prompt Context

**User prompt (verbatim):** "Implement, commit at appropriate intervals and keep a detailed diary as you work (using the diary format from the skill)"

**Assistant interpretation:** Build the phases of design-doc 01 §8 and doc 02 §7 in the `trace-002/v8-design` worktree, in order. Commit at each phase boundary, and write a diary step per milestone in the investigation format.

**Inferred user intent:** Turn the design into working code that can be reviewed phase by phase, with a record of what was decided along the way and why.

**Commit (code):** a71c6a6 — "Domains: a tracedomain boundary, the llvm domain, plain files and capture --into"

### What I did

- **Baseline (before any change):**
  - Built the baseline binary: `GOWORK=off go build -o $S/base/trace-repl ./cmd/trace-repl`.
  - Captured `examples/capture/sum.c` into `$S/capture-sum`.
  - Recorded `TRACE_REPL=$S/base/trace-repl SHOW=1 examples/capture/run-all.sh $S/capture-sum` to `$S/base/run-all.out`: 7 scripts ok, sha256 `fb083327e03a9178a93acbb847a0018201ce8836d710d1ddb11d83512596c1b5`.
  - `GOWORK=off go test ./... -count=1`: every package ok.
  - `S` is `/tmp/claude-1000/s/421443143201/scratchpad/trace002`.
- **`pkg/tracedomain/domain.go` (new):**
  - `Domain{Name(); Open(*tracearchive.Archive) (Data, error)}`.
  - `Data{Bridge(vm, copyJSON) map[string]any; QueryFiles() fs.FS}`.
- **`pkg/llvm/domain.go` (new):**
  - `llvm.Domain`. Its `Data.Bridge` returns the six LLVM-only bridge methods that `traceapi.Install` used to define: `timeline`, `passTotals`, `comparePasses`, `remarkPhases`, `remarks`, `renames`.
  - `QueryFiles` serves `pkg/llvm/query/`, moved there with `git mv`: `pkg/traceapi/query/65-passes-remarks-capture.js` → `pkg/llvm/query/65-passes-remarks-capture.js`.
- **`pkg/traceapi/install.go`:**
  - `library` is now a function of the domains. It gathers the core's `query/*.js` and every domain's files, refuses a duplicate file name, sorts the names, and wraps them in the same `(function (root, bridge) {…})` as before.
  - `Install(vm, archive, domains ...tracedomain.Data)` merges each domain's bridge methods into the bridge, refusing a name already defined.
  - `hasBridge`/`requireBridge` moved from query/65 into `query/00-errors-bridge-caches.js`, since every domain needs them.
- **`cmd/trace-repl/serve.go`:**
  - `var domains = []tracedomain.Domain{llvm.Domain{}}`.
  - `newService` opens each domain after `Verify` and passes the data to `Install`.
- **Plain files (`pkg/tracearchive/files.go`, new):**
  - `VariantManifest.Files map[string]FileSpec` (`json:"files,omitempty"`).
  - `Archive.Files/FileSpec/File/FileRef`; `verifyFiles` is called from `Verify`.
  - `FileRef{Variant, File, FileSHA, Entry}`.
  - `Archive.Compiler(variant)`: an empty compiler, or a ticket-layout variant, means `llvm`. Also `VariantsOf(compiler)`.
  - New stats keys `fileLoads` and `fileBytes`.
- **Merge (`pkg/tracearchive/merge.go`, new):** `Merge(target, source)` moves the source's variant directories into the target, rewrites the target's manifest, then reopens and verifies it.
- **`cmd/trace-repl/capture.go`:**
  - `--into DIR`; `--domain auto|llvm` (auto chooses by the inputs' extensions).
  - `-o` is no longer required, but exactly one of `-o`/`--into` is.
  - `staged()` captures into `os.MkdirTemp` beside the target, then calls `Merge`.
  - The LLVM body moved into `captureLLVM`.
- **Tests:**
  - `pkg/tracearchive/files_test.go`: plain files verified and cited; a damaged file fails `Verify`; `Compiler`; `Merge` adds a variant; `Merge` refuses a duplicate name before moving anything; `Merge` refuses a file outside the variant's directory.
  - `pkg/traceapi/domains_test.go`: helper `llvmData`; `install_test.go` and `workbook_test.go` pass it to `Install`.
- **Help pages:**
  - `pkg/doc/05-trace-repl-capture.md`: `--into`, `--domain`, plain files.
  - `pkg/doc/03-trace-repl-js-api.md`: the two new stats keys.

### Why

- **The summaries stay in `tracearchive`.** `FunctionTimeline`, `PrintedFunctions`, `Renames` and `Remarks` read the archive's private stream records (`a.streams`, the `sync.Map` summary cache, `remarkFile`). Moving them to `pkg/llvm` would mean exporting those internals, or adding an accessor layer whose only user is the move. AGENT.md says not to add adapters without a requirement. The boundary that matters is between the query engine and the domain: which bridge methods and query files a session gets. That boundary is now real and enforced, because a collision fails `Install`. What stays shared is Go code in one package, not behaviour any session sees.
- **Domains are installed in every session, whatever the capture holds.** `llvm.Domain.Open` is cheap, and the LLVM query surface must stay identical for the baseline to hold. Installing a domain's files only when the capture has its variants would change `q.help()` and the surface listing per capture. The design leaves that open, and I'd rather decide it with the second domain in hand.
- **Plain files get their own map instead of becoming streams.** A stream has an index of dump headers and a dialect. A V8 Turbolizer JSON or `v8.log` is read whole by its domain. Forcing it into a stream would mean a fake index.
- **Why `--into` stages its capture in a sibling directory.** `Merge` uses `os.Rename`, which needs one filesystem. A sibling of the target also gives the move a single point where it is all or nothing per variant. The previous manifest is kept as `.manifest.json.before-merge` until the merged capture verifies.

### What worked

- Example outputs after the change are byte-identical to the baseline: `fb083327e03a9178a93acbb847a0018201ce8836d710d1ddb11d83512596c1b5` on both sides (`cmp` silent).
- `GOWORK=off go test ./... -count=1`: all 12 packages ok.
- `--into` by hand, from `examples/capture`:
  - `trace-repl capture sum.c -f sum_squares -t riscv32 --into $S/into` printed one row: `riscv32-o2 | 117` middle dumps. The manifest then lists `['riscv32-o2', 'wasm32-o2', 'x86_64-o2']`, with the name `capture-sum` unchanged. No staging directory was left behind.
  - Repeating the same command was refused: `… already has a variant "riscv32-o2"; choose another variant name`.
  - Passing both `-o` and `--into` was refused: `give either --output DIR (a new capture) or --into DIR (an existing capture to add variants to)`.
  - `capture foo.js -o …` was refused: `cannot tell the compiler domain of foo.js from its extension; pass --domain`.
- Lint: `golangci-lint run --new-from-rev=1fdd6a0 ./...` reports 0 issues after the fix below, and `make glazed-lint` is clean.

### What didn't work

- **The PicoCalc-evidence tests could not be run.** I tried `TRACE_REPL_PICOCALC_ROOT=/home/manuel/code/wesen/2026-11-24--compiler-workbench/vendor/ds-js-os` (the only `ds-js-os` on this machine). Every PicoCalc test failed with `… is not a ds-js-os checkout: stat …/vendor/ds-js-os/ttmp: no such file or directory`: that vendored copy has no `ttmp/`. Without the variable those tests skip, so `install_test.go`'s `TestCompilerEvidence` and `workbook_test.go` have not run against the moved bridge methods. The capture fixture tests and the examples cover the same methods (`timeline`, `passTotals`, `comparePasses`, `remarks`) on `capture-sum`.
- **The first lint run reported 51 issues.** With `--new-from-rev=1fdd6a0`, only one was new: `cmd/trace-repl/capture.go:167:20: Error return value of os.RemoveAll is not checked (errcheck)`. I fixed it as `defer func() { _ = os.RemoveAll(stage) }()` and amended the unpushed commit. The other 50 (errcheck 28, nonamedreturns 9, predeclared 6, exhaustive 4, staticcheck 3) are already on main.
- **No pre-commit hook ran.** `.git/hooks` has only samples, and `core.hooksPath` is unset, so `lefthook` is not installed in this clone. I ran `golangci-lint` and `glazed-lint` by hand instead. The summary I resumed from said the hook runs `make lint` and `make test`; that is true only where lefthook is installed.

### What I learned

- `traceapi.Install` was already one bridge object plus one concatenated script. A domain boundary therefore costs very little: two maps merged with a collision check. The JS side needed no change at all, because query files share one scope and find each other by name.
- `Archive.Compiler` must call a variant without a compiler, and every ticket-layout variant, `llvm`. Otherwise every capture written before domains existed would belong to no domain.

### What was tricky to build

- **The file order of query files across packages.** The core's files are `00`–`80`, and query/65 depends on names from `10`–`60` and is used by `80` (`remarkPhases`, `remarksAvailable`, `hasBridge`). Because `library` sorts names across all sources, a domain file keeps its place in the sequence wherever it lives. `80-help-and-surface.js` still calls `remarkPhases`, an llvm-domain function, from the core. That holds while llvm is installed in every session. Phase 2's `core.domain` registration should replace the direct call with a lookup.
- **`Merge` checks every path before moving anything.** A variant whose manifest names a file outside `<variant>/` would be moved incompletely. So `variantPaths` collects modules, streams with their indexes, remarks and files, and `Merge` refuses before the first rename.

### What warrants a second pair of eyes

- `staged()` puts the staging directory beside the target. If the target is a symlink to another filesystem, `os.Rename` fails with `EXDEV` after the capture ran, and the new capture is lost with the staging directory. I could not test that here.
- `Merge` writes `.manifest.json.before-merge` and deletes it only on success. A failed verification leaves both the new manifest and the old one. The error names the backup, but nothing restores it automatically.
- The core's `80-help-and-surface.js` still depends on llvm's `remarkPhases` (see tricky).

### What should be done in the future

- Run `TestCompilerEvidence` and the workbook tests with a real ds-js-os checkout (one with `ttmp/2026/11/21/PICOCALC-*`).
- In phase 2, replace the core's direct calls into query/65 with the domain registry.

### Code review instructions

- Start with `pkg/tracedomain/domain.go`, then `pkg/traceapi/install.go` (`library`, `Install`), then `pkg/llvm/domain.go`.
- Then read `pkg/tracearchive/files.go`, `merge.go`, and `cmd/trace-repl/capture.go` (`captureDomain`, `staged`).
- Validate:
  - `GOWORK=off go test ./... -count=1`
  - `GOWORK=off ../trace-repl/.bin/golangci-lint run --new-from-rev=1fdd6a0 ./...`
  - `TRACE_REPL=<new binary> SHOW=1 examples/capture/run-all.sh <capture of sum.c> | sha256sum`. It should print `fb083327…` for a capture made like `$S/capture-sum`.

### Technical details

- Manifest addition: `"files": {"<key>": {"path": "<variant>/<file>.gz", "sha256": "<of the uncompressed bytes>", "rawBytes": N}}` in a variant. Captures without it are unchanged on disk.
- `FileRef` JSON: `{"variant", "file", "fileSHA", "entry"}`. `entry` is defined by the domain: a log line, or a Turbolizer phase index.
- `Stats()` gained `fileLoads` and `fileBytes`; `inflatedBytes` still counts streams only, so existing assertions hold.

## Step 11: Phase 2 — the query grammar of design-doc 02, on the LLVM domain

Phase 2 builds the whole surface of design-doc 02 §7.1 in the query library, with LLVM as the first domain to register.
- **Nouns and domains:** stages, nodes, sites and events, through `core.domain`.
- **Specs and joins:** spec-aware `where`/`select`, nesting joins, and row comparisons.
- **Metrics:** `q.nodes`, `q.count` and `q.metric`.
- **Parameters:** new parameter kinds, `q.choose` and `plan.params()`.
- **Extension and docs:** fragments with targets and fields, and a doc registry with `q.complete`.
- **Direct mode:** cursors and session notes.
- **Diagnostics:** one Proxy factory for every public object.

The legacy names keep their answers. The seven existing example scripts print byte-identical output, and every golden pair of doc 02 §7.1 matches.

Two hazards in the shared JavaScript scope were found the hard way and are now guarded by a test. The query files from the core and every domain are concatenated into one function scope, where a second declaration of a name silently replaces the first.

### Prompt Context

**User prompt (verbatim):** see Step 10.

**Assistant interpretation:** Continue with phase 2 (task zxoy). Validate it at the boundary: legacy equality, golden pairs, a test per diagnostic code, docs and examples. Then commit.

**Inferred user intent:** A sound, composable core that V8 (phase 3) can plug into, proven on the domain that already exists.

**Commit (code):** 4b8e936 — "The query grammar of design-doc 02, on the LLVM domain"

### What I did

- **Core edits to existing files:**
  - `00`: `Unavailable(status, reason, why)` marker and `isUnavailable`.
  - `10`:
    - `Plan._evaluate` turns the marker into a result through `_unavailableResult`.
    - Rows and counts answer `{status: "unavailable", reason, why, rows: [], count: 0}` / `value: null`.
  - `20`:
    - `Rows.where` accepts a spec (checked against the rows' fields when the plan is built).
    - `Rows.select` takes dotted paths, fragment fields and `select(row => …)`.
    - `limit` takes an int param.
    - `_view(r, ctx)` gives noun rows strict views with fragment fields.
  - `40`:
    - `computeMetric(metric, snap, ctx)` keys by bound params and skips the cache for lambda metrics.
    - `metricUnit` takes a node-count metric's unit from its domain.
    - `measureEvent`/`changeRow` add `track` and `stage` when the timeline was reached through `stages()`.
  - `60`: `q.param.regex/text/bool`; a default is checked like a binding.
  - `70`: `Fragment` now has several method targets, run-time `fields` and `doc`. `on("irFunction")` and `fn.with` keep working. `planChildren` follows `_inputs()` and `_right`.
  - `80`: the new `q` members, `q.help("grammar")`, `q.help(x)`, and `root.q/a/profiles = expose(…)`.
- **New core files:**
  - `45-domains-and-nouns.js`:
    - specs, noun fields and views, `core.domain`, variant→domain (bridge `domains`);
    - `StageRows`/`StagePick`/`NodeRows`, generic `StageMeasureRows`/`StageChangeRows`, `MetricAtStage`;
    - `q.nodes`/`q.count`/`q.metric`, `EventRows`, `SiteRows`, `SiteHandle`;
    - the core members of function, variant and archive handles, with `events(x)` dispatching on track or kind.
  - `62-joins-compare-choose.js`: `Rows.join` (nests; right side indexed once per run; `runLocalKey` check), `RowComparePlan`, `ChoosePlan`, `plan.params()`.
  - `72-fragments-docs-diagnostics.js`:
    - `q.use`/`handle.use` with `fragmentShadowsCore`/`fragmentCollision`, and fragment fields;
    - `doc()` everywhere with checked fields, computed docs and resolved highlights, and docs on results;
    - the registry (`CORE_DOCS`, 70+ entries, each with a runnable example), `q.complete`, `q.docs()`;
    - the Proxy factory (`expose`/`unwrap`) with `unknownMethod`, `notInDomain` and `needStage`.
  - `76-cursors-and-notes.js`: `RowCursor`/`StageCursor` (`seek`, `nodes`, `node`, `text`, `diff`), `q.session.note`/`notes`, notes as events of kind `note`.
- **The llvm domain (`pkg/llvm/query/74-llvm-domain.js`):**
  - Stages are the events of `fn.timeline(track)` joined to the host's `PassStep` by ordinal.
  - Snapshots are `irSnapshot`/`machineSnapshot`; nodes are instructions, with lazy `inputs`.
  - `measure` delegates to the legacy `MeasureRows`.
  - Sites are the initial module's `!dbg` locations.
  - Events are remarks, with a `FileRef` into the remarks file (new llvm bridge `remarkSpec`).
  - `LEGACY_DOCS` documents today's names as `llvm.v1`.
- **Go:** `traceapi.Install` gained the bridge `domains`, and `llvm.Data` gained `remarkSpec`.
- **Tests (`pkg/traceapi/grammar_test.go`):**
  - golden pairs, doc 02 examples, sites/remarks/notes, cursors, params, diagnostics, fragments/docs;
  - every registry example runs;
  - `TestQueryFilesHaveUniqueNames`.
  - `proxycost_test.go` holds the opt-in measurement.
- **Fixture and docs:**
  - `pkg/tracearchive/testdata/capture-sum-g`: sum.c, x86_64, `--debug-lines --cflags "-ffile-prefix-map=$PWD=."`, 68 KB.
  - `examples/capture/08-the-query-grammar.js`.
  - Help pages: a grammar section and error codes in `03-…js-api.md`, example 08 in `05-…capture.md`. README counts updated.

### Why

- **The query files' numbers follow class dependencies.** Doc 02 §7.1 named `12-…`, `22-…`, `72-…` and `76-…`. A file with `class X extends Rows` must come after `20`, where `Rows` is declared: classes are not hoisted, and the files share one scope. So the new files are `45`, `62`, `72` and `76`. The llvm registration is `74`, after `72`'s `LEGACY_DOCS` constant.
- **LLVM keeps its own `measure`.** Stages are the timeline's events, and `measure` hands them to the legacy `MeasureRows`/`ChangeRows`. The golden pair therefore holds by construction, and LLVM keeps its stream-ordinal gap semantics (`skippedOrdinals`). Domains without such semantics (V8) get the generic `StageMeasureRows`/`StageChangeRows`, which judge adjacency by position in the track. The status logic (first/unknown/gap/known) is therefore written twice, once per path.
- **Today's names stay methods of the LLVM classes.** They are registered as `llvm.v1` for docs, completion and `notInDomain`, rather than moved into fragment members. Moving them would change no answer and risk many. The grammar's core members are installed on any handle class with `installFunctionCore`/`installVariantCore`, which is how V8's own classes will get them.
- **Rows compare to arrays.** `q.compare` of rows gives `left`/`right` arrays, not single rows, because a pass name repeats (InstCombinePass). Arrays keep "nothing dropped, nothing multiplied", as joins do. Doc 02 §4.4's example shows single objects and needs this correction.
- **Plans also go through the Proxy factory.** Measured below: the factory costs about 4 µs per call while a plan is built, and nothing per row. Rows reach lambdas as views either way.
- **An LLVM node's `site` is `null`.** A print after a pass has `!dbg !N` references, but the metadata numbering belongs to the module printed at that moment, not to the initial module. Resolving them would be guessing. Sites come from the initial module, and remark sites share their keys. This answers doc 02 §8's question: an LLVM site is the innermost location, with `inlinedAt` holding the outer one's key.

### What worked

- **Golden pairs on `capture-sum`:**
  - `timeline().measure(q.ir…opcode("alloca").count()).changes()` and `stages().measure(q.count(q.nodes({op: "alloca"}))).changes()` give 118 = 118 rows, with every legacy field equal.
  - `fn.passes()` equals `stages().where(s => s.changed || s.first)`.
  - `fn.remarks({kind: "missed"})` equals `events("remark").where({type: "missed"})`.
  - `a.comparePasses` and `q.compare(…).matchOn("name")` give the same set: TailCallElimPass, LoopVectorizePass and LoopLoadEliminationPass, all `left`.
- **Doc 02 examples:**
  - §3.2: `sroa.before.nodes({op: "alloca"}).count()` = 4, and after SROA, 0.
  - §3.3: one known change, `{stage: "SROAPass", ordinal: 6, before: 4, after: 0, delta: -4}`.
  - §3.4: the first missed remark on wasm32 is `loop-vectorize`.
- **Debug fixture:**
  - `sum_squares` has 17 sites; the first is `4fca0bba8166:4:3`.
  - The site join finds the inliner's remark at `sum.c:6:10`.
  - Notes come back through `fn.events("note")`, `q.session.notes(spec)` and `site.events("note")`. `Verify` still passes after notes, and the archive's byte counters are unchanged.
- **Examples:** the seven existing scripts are byte-identical to the baseline (diff of everything but script 08 is empty), and 08 runs.
- **Suite and lint:** `GOWORK=off go test ./... -count=1` passes all 12 packages. `golangci-lint --new-from-rev=b828b6d`: 0 issues. `make glazed-lint`: clean.

### What didn't work

- **Example 06's unit changed after the first run.** The run-all diff showed `"unit":{"unit":"executed [metric …] (unit not described by this adapter)",…}` instead of `"static instruction sites"`. Cause: I declared `function unitOf(metric, domainName)` in `40`, and `50` already declares `function unitOf(metric)` for profile totals. In the shared scope the later declaration wins, so every measurement row used the profile version. Fix: renamed mine to `metricUnit`. The same scan found a second collision: `matchValue` (my spec matcher in `45`, and compare match keys in `60`), now `specMatch`. `TestQueryFilesHaveUniqueNames` now fails on any repeated top-level name.
- **`.nodes().first()` threw** `Not a function: [plan ….last()]`. Cause: `NodeRows` stored its stage pick as `this._pick`, shadowing the method `Rows._pick(mode)` that `first()` calls. Renamed to `_stagePick`.
- **`a.use(f).count()` threw** `TypeError: Object has no member 'count'`. The archive is one object, so its copies were neither exposed nor recognized as archives. Copies are now marked `_archiveCopy` and handled by `isArchive`.
- **The first debug fixture held this machine's home path:** `DIFile directory: "/home/…/testdata"` in the modules and assembly. Re-captured with `--cflags "-ffile-prefix-map=$PWD=."`, and the manifest's copy of that flag was replaced with `<testdata>`. The manifest is not under any digest.
- **A test expectation was wrong:** I expected the last stage's memory nodes to be `load, load, store`. They are `load, load, load`: `sum_squares` stores nothing after SROA.
- **The proxy benchmark's first run failed** with `SyntaxError: Identifier 's' has already been declared`: two loops in one VM. Fixed with a block.

### What I learned

- **Measurements of the factory** (`TRACE_PROXY_COST=1 go test -run TestProxyCost -v ./pkg/traceapi`, i7-1165G7):

  | operation | time |
  | --- | --- |
  | 10,000-row `where(lambda)` | 106–112 ms |
  | 10,000-row `where(spec)` | 84–102 ms |
  | `Array.filter` over the same plain records | 7–10 ms |
  | 100,000 plain method calls | 50 ms |
  | 100,000 calls through a factory-like trap | 476 ms |
  | 10,000 `x86.tracks()` | 258–363 ms |
  | 10,000 `stages("middle").where({changed: true})` built | 2.8–3.0 s (~295 µs each) |

  The factory's share of that last figure is about 13 µs. Most of the rest is `stages()` resolving the track, building the timeline selection, and `nounInfo`/`rowFieldFns` in `checkSpec`. Row filtering is about 10 µs a row in goja, through either path.
- **The first measure was slow because of node records.** On a cold session, `stages().measure(q.count(…))` took 1.27 s. With prints already parsed, the legacy measure took 28 ms warm and the grammar 436 ms, because building node records parsed every instruction's operands. With `inputs` as a lazy, cached property, the grammar's first measure is 88 ms.

### What was tricky to build

- **Identity across the Proxy factory.** Methods run on the raw object (`fn.apply(t, args)`) with their arguments unwrapped. Plain objects and arrays are unwrapped to depth 4, and returned unchanged when nothing inside them was a proxy. Results are never wrapped, so `q.run(result) === result` still holds, and memo, `ctx.aux` and WeakMap keys always see raw objects. Getters (`pick.before`) are read on the target, and their plans exposed.
- **`StageRows` is a source plus a filter.** `src.list(ctx)` is memoized per run in `ctx.aux`, so `before` and the cursor can find a stage's position in the whole track by its `track|compile|ordinal` key, even after a `where`.
- **`q.compare` takes two shapes.** It returns a `RowComparePlan` (itself rows) when both arguments are rows, and today's `ComparePlan` otherwise. `matchOn` therefore means field paths in one and `MATCH_KEYS` in the other.

### What warrants a second pair of eyes

- **The probe list.** `EXPOSE_TRAP` returns `undefined` for `then`, `toJSON`, `inspect`, `asymmetricMatch`, `$$typeof`, `nodeType` and `length`, and throws for any other unknown member. A tool that probes other names (a REPL inspector, a test framework) will get `unknownMethod`. The tracerepl host only calls `JSON.stringify`, which is fine.
- **The rename from `unitOf` to `metricUnit`.** This was found because the examples' output is pinned. Other silent collisions could still exist with names declared differently: with deeper indentation, as `var`, or as assignments. The uniqueness test only sees two-space-indented `function`/`class`/`const`/`let`.
- **`Plan.prototype.doc` and results' `doc`.** Results get a non-enumerable `doc` function. A caller that `Object.assign`s a result loses it, which is acceptable, but nothing tests it.
- **`checkedParam` now checks defaults.** It refuses an out-of-range default that was silently accepted before. No existing caller did that, but saved scripts might.

### What should be done in the future

- Exercise `notInDomain` and `runLocalKey` with a second domain (phase 3 tests).
- Correct doc 02 §4.4: row comparisons nest arrays.
- Record the file renumbering (45/62/72/74/76) in doc 02 §7.1.
- Consider caching `phasesOf`/`nounInfo` if plan building ever shows up in profiles.

### Code review instructions

- Read in this order:
  1. `pkg/traceapi/query/45-domains-and-nouns.js`, from `registerDomain` to `StageRows`/`StagePick`/`NodeRows`;
  2. `pkg/llvm/query/74-llvm-domain.js`;
  3. `62-joins-compare-choose.js`;
  4. `72-fragments-docs-diagnostics.js` (`EXPOSE_TRAP`, `memberError`, `resolveDoc`);
  5. `76-cursors-and-notes.js`;
  6. `pkg/traceapi/grammar_test.go`.
- Validate:
  - `GOWORK=off go test ./... -count=1`.
  - `TRACE_REPL=<bin> SHOW=1 examples/capture/run-all.sh <capture-sum>`: compare everything but script 08 with a pre-change run.
  - `TRACE_PROXY_COST=1 GOWORK=off go test -run TestProxyCost -v ./pkg/traceapi`.

### Technical details

- **Domain spec:**
  ```text
  core.domain({ name, tracks, kinds, nodeUnit, fields: {stage, node, site, event: {kind}}, runLocal, docs: {function, variant},
    fragments, variant(name), describeVariant?(v), tracksOf(variant), normalizeTrack?(variant, track),
    stages(handle, track, options), snapshot(stage, level, source), nodesOf?(snapshot), text?(stage, source, options),
    measure?(stages, metric), events(variant, fn, kind), sites(variant, fn) })
  ```
- **Snapshot contract** (for domains without their own `measure`): `{status, reason?, why?, coverage?, domain, key, nodes | (nodesOf), stage?, text?}`. `key` is the cache identity: snapshots go through `cacheSnapshot`.
- **LLVM site key:** `<sha256(input)[:12]>:<line>:<column>`, with the input matched by base name against the manifest's `inputs`.

## Step 12: Phase 3 — the v8 domain on node 22.23.5

Phase 3 makes V8 a second domain of trace-repl. `trace-repl capture program.js` runs a JavaScript program once under
node v22.23.5 with V8's tracing flags. It stores stdout as one verified stream, and v8.log, the program's output and
every Turbolizer JSON as verified files. It then reopens the capture and joins it before reporting success.
`pkg/v8` turns the records into the grammar's four nouns:
- **Sites:** the program's bytecode instructions, keyed by function id and offset.
- **Stages:** the phases of each TurboFan compile, in three tracks (`turbofan`, `turboshaft`, `codegen`).
- **Nodes:** graph nodes, each placed at a site through its origin chain, across inlining and across the switch from
  TurboFan's graph to Turboshaft.
- **Events:** six kinds (tier changes, compiles, inline caches, map transitions, feedback slots, deopts), each at a
  site. Each deopt also carries the feedback its compile read there.

The core of phases 1 and 2 needed no change to take the domain. The domain registers through `core.domain` and ships
its shorthands as the `v8.v1` fragment. Every diagnostic of design-doc 02 works on v8 handles as it does on LLVM ones.
Every fact of design-doc 01 §2 that names a function, an offset, a node or a count is now a golden query on a
committed 330 KB fixture. Three questions design-doc 01 left open were answered on that fixture:
- An inlined node's bytecode position is in the inlined function.
- Turboshaft origins name the previous phase's operation.
- `run`'s `ChangeInt32ToTagged` nodes become bitcasts and never allocate.

The LLVM example outputs are unchanged from the phase-1 baseline.

### Prompt Context

**User prompt (verbatim):** see Step 10.

**Assistant interpretation:** Continue with phase 3 (task jdlf) and validate at its boundary:
- golden queries, parser tests and design-doc 02's examples as tests;
- an end-to-end capture;
- the LLVM checks of phases 1 and 2;
- lint.

Then commit, and update the design documents where the implementation differs.

**Inferred user intent:** V8 evidence answerable through the same simple, composable grammar as LLVM, on a sound
core, so that phase 4's join with compiler-toolkit has a V8 side to join to.

**Commits (code):**
- a9cc977 — "The v8 domain: capture under node 22.23.5, parsers, joins, and its registration with the query grammar"
- f79464b — "The v8 domain's tests, fixture, examples and help page"
- 4c30702 — "v8: dead graph nodes are neither counted nor queried"

### What I did

- **`pkg/tracearchive/write.go`:** writers that every domain can use. `WriteFile`, `WriteStream` (it checks each index
  entry's offset and header against the dialect's `HeaderOf`), `WriteManifest` and `Producer`.
- **`pkg/v8/capture.go`:** `FindNode`, `Capture`, `TraceFlags`, `KeepAll`/`KeepProgram`, and the embedded `driver.cjs`.
  `driver.cjs` is compiler-toolkit's driver with `PROGRAM` and `PROGRAM_OUT` in place of `CTK_PROGRAM` and `CTK_OUT`.
  - A capture runs in a temporary directory. The program is copied there under its base name, and stdout and stderr
    go to files.
  - It parses everything and, for `--keep program`, filters node's records out. It then writes the variant and
    manifest, and reopens, verifies and joins the capture.
- **Parsers:**
  - `log.go`, `ParseLog`: every v8.log record of design-doc 01 §2 (v8-version, script-details, script-source,
    code-creation, code-source-info, function, IC records, map, code-deopt and feedback-vector), with V8's escapes
    (`\x2C`, `\n`, `\\`, `\uNNNN`).
  - `stdout.go`, `ParseStdout`: the bytecode listings, using the regular expressions of compiler-toolkit's
    `listing.ts`, together with the `[marking`, `[compiling method`, `[completed compiling` and `[bailout` lines and
    `%DebugPrint`'s `shared_info`.
  - `feedback.go`: `ParseSlots`, plus `SlotOf`, which reads the feedback-slot operand of a printed instruction.
  - `turbo.go`, `ParseTurbo`: the phases with their track, nodes, edges, blocks, Turboshaft side tables, text phases,
    measures and digest.
- **Joins:**
  - `model.go`, `Build`: functions with ids, sites, compiles, the origin chains that place nodes at sites, stage
    records, and the effective flags.
  - `events.go`: the six event kinds.
  - `domain.go`: `Domain.Open` and the bridge (`v8Describe`, `v8Functions`, `v8Compiles`, `v8Stages`, `v8Nodes`,
    `v8Text`, `v8Events`, `v8Sites`).
- **`pkg/v8/query/82-v8-domain.js`:** `core.domain({name: "v8", …})` with tracks, kinds, fields, run-local keys, docs,
  stage, snapshot, text, event and site functions; the `V8Variant` and `V8Function` handles; and the `v8.v1` fragment
  (`ics`, `deopts`, `history`, `feedback`, `compiles`, `describe`).
- **CLI:**
  - `capture` gains `--node`, `--v8-flags`, `--turbo-filter` and `--keep`, chooses v8 for `.js`, `.cjs` and `.mjs`,
    and emits one row with each event kind's count.
  - `serve` registers both domains.
  - The offline queries read LLVM variants only and say so.
- **Fixture:** `pkg/v8/testdata/capture-v8`.
  - Made with `capture mandel-900.js --variant mandel --keep program --name v8-fixture -o capture-v8`, then
    `capture probe.js --variant probe --keep program --turbo-filter=- --into capture-v8`.
  - Its manifest is scrubbed: the node path became `node`, and the inputs' directory became `<testdata>/`.
  - `testdata/README.md` records how it was made.
- **Tests:**
  - `parse_test.go`: record lines of each kind; the slot table against every logged vector; a scan of every fixture
    file for local paths.
  - `query_test.go`, in order:
    1. golden probe facts;
    2. golden mandel facts;
    3. design-doc 02 §3.1–3.11 and §3.13;
    4. a capture with two domains, made by `tracearchive.Merge` of `capture-sum` and the fixture;
    5. an unavailable kind: a copy of the fixture with the IC records removed from v8.log, `--no-log-ic` added to the
       command, and the file's digest rewritten;
    6. an end-to-end capture that skips without node 22.23.5;
    7. the help page's outputs.
- **Dead nodes:** Turbolizer prints nodes no longer reachable from the graph's end with `"live": false`.
  `GraphNode.Dead` keeps them in `Phase.Nodes` for the origin chains. `summarize` counts live nodes and edges into live
  nodes, and records `dead`; `buildNodes` leaves dead nodes out of what a query sees.
- **Docs and examples:**
  - `examples/v8/` holds seven scripts and a `run-all.sh`, and `pkg/doc/06-trace-repl-v8.md` is the page
    `trace-repl help trace-repl-v8`.
  - `doc_test.go` checks that the page quotes every script verbatim, and `TestExamplesMatchHelpPage` checks that each
    output on the page is what the fixture answers.
  - Pages 03, 04 and 05 and the README now mention the v8 domain.
- **Design documents:**
  - Doc 01: §5.2 rewritten as built; §2.7 says it counts live nodes; §8.3 as built; §8.6's open
    questions answered.
  - Doc 02: §3's outputs replaced by the fixture's, §4.4 (arrays), §7.1's file names, §7.2 as built, §8.

### Why

- **One stdout stream instead of a `bytecode` and a `trace` stream.** The join needs the order of the two kinds of
  line: the k-th `[completed compiling` line for a function belongs to its k-th compile, which is how OSR is known. A
  split would also leave no copy of stdout as V8 wrote it. One `generic` stream, with an index entry per listing and
  per trace line, keeps every line citable.
- **v8.log as a plain file.** The core checks a stream's index headers per dialect, and the log has no header lines
  worth indexing. A plain file is verified by its SHA-256 just the same, and log events cite `{file, fileSHA, entry}`.
- **The variant's flags last.** V8 lets the last flag win. With the variant's flags first, `--v8-flags=--no-log-ic`
  could not have turned a kind off, and the unavailable status of design-doc 02 §3.9 would have been unreachable from
  the CLI.
- **`--keep program`, with `all` the default.** v8.log is 18 MB and stdout about 550 KB per run, almost all of it
  node's startup. A dropped record cannot be cited, so dropping is opt-in, and the stream's and the file's notes say
  which mode made them.
- **`functions()` returns names.** Design-doc 02 showed objects. But every other call takes a name, and
  `v.function(name)` accepts exactly these names: `(top)`, a unique function name, or the function id when names
  collide. Details are in `fn.describe()`. `{compiled: true}` was added for the sweep of §3.14.
- **`attrs.chain` instead of a `trace()` verb.** The chain is data of a node, fixed when the capture is joined. As a
  field, it is read by `select`, by lambdas and in the result JSON without a new verb on the grammar.
- **`FindNode` reads no environment variables.** glazed-lint refuses `os.Getenv` in command code, and the CLI reads
  no other environment variable. `--node` is the explicit field, and the defaults are compiler-toolkit's install
  directory, then `PATH`.
- **Dead nodes are not counted or queried.** After inlining, `run`'s call of `point` (node 77, a `JSCall`) is still
  printed, dead. Counting it would say the call survives inlining. Keeping dead nodes in the parsed phases, but out of
  measures and `nodes()`, keeps the chains whole and the counts true. `measures.dead` keeps the omission visible.
- **The probe in the fixture is captured with `--turbo-filter=-`.** The top-level code's compiles 2 and 4 would add
  about 230 KB of Turbolizer JSON, and their deopts stay in the capture without graphs.

### What worked

- **Facts of design-doc 01 §2, all reproduced by golden queries on the fixture (observed):**
  - **pt's inline caches:** `LoadIC` at offsets 0 and 5, slots 1 and 3, `0 → 1`, keys `x` and `y`, both on one map.
    A join on `map` = `to` finds the transition that made it, `y@31` of the top-level code.
  - **Deopts:** four, each joined to its code-deopt record.
    - add, compile 0: "not a Smi" at `Add a0, [0]`, with feedback `BinaryOp BinaryOp:SignedSmall`.
    - add, compile 3: "not a Number or Oddball", with `BinaryOp BinaryOp:Number`.
    - Top-level code: "overflow" at offset 46, and "Insufficient type feedback for generic named access" at offset 66.
  - **point's graph sizes:** 60, 57, 57, 58, 58, 84, 60, 60, 71, 98 and 91 live nodes over the 11 graph phases, as §2.7
    counted them. EarlyOptimization also prints two dead `Word32Equal` nodes.
  - **point's multiplies:**
    - one `SpeculativeNumberMultiply` at each of offsets 15, 21, 37, 43, 61 and 67;
    - at LoadElimination, `NumberMultiply` 77, 74, 79 and 73 at sites 21, 67, 37 and 61;
    - `Float64Mul` +4 at SimplifiedLowering and −1 at EarlyOptimization;
    - node 77's chain is `77 ← 38@21`.
  - **run:** one OSR compile with `point` inlined and no `Allocate` in any phase. Its five calls are 91, 84, 151, 198
    and 20; 151 and 198 are at `point@85`.
- **Counts:** probe events: tier 22, compile 15, ic 4, map 2, feedback 5 (with turbo filter `-`), deopt 4. mandel
  events: tier 17, compile 6, ic 2, feedback 30.
- **Sizes (observed):** `--keep all` stores about 1.2–1.3 MB per variant. `--keep program` stores 194 KB for mandel
  and 309 KB for the probe with the default filter. The fixture is 332 KB on disk in 16 files.
- **Validation at the boundary:**
  - `GOWORK=off go test ./... -count=1` passed; `pkg/v8` took 7.958 s, including the end-to-end capture with the real
    node.
  - `examples/capture/run-all.sh` printed 8 ok, and scripts 01–07 give values identical to the phase-1 baseline,
    compared script by script.
  - `examples/v8/run-all.sh` printed 7 ok on a fresh capture.
  - `golangci-lint run --new-from-rev=c0340d9 ./...` reported 0 issues after the fixes below, and `make glazed-lint`
    passed.
- **Diagnostics on v8 handles:**
  - observed in the design-doc 02 test: `unknownMethod`, `needStage`, `unknownField`, `valueInLambda`,
    `notEvaluated`, `notInDomain` (`timeline` on a v8 function), `unknownCompile`, and `absent`/`notCompiled`;
  - on the two-domain capture: `notInDomain` in both directions and `runLocalKey`.

### What didn't work

- **The `v8.v1` fragment before the domain existed.** Defined at the top of `82-v8-domain.js`, before
  `core.domain(...)`, it failed with `QueryError: [unknownTarget] fragment target domain "v8" is unknown. Valid: llvm at
  QueryError (trace/query.js:19:15(22))`. Fix: build the fragment after the registration and push it onto
  `V8_DOMAIN.fragments`.
- **`select` with paths and a lambda together.** It failed with `[badArgument] select field must be a non-empty
  string; got undefined  fix: .select("ordinal", "pass")`. The grammar takes either paths or one lambda, so the test
  uses `select(r => ({...}))`.
- **A Turboshaft `FloatBinop` has no `attrs.types`.** The read failed with `… "types" is unknown. Valid: block, chain,
  inlining, origin, position, properties, representations, uses`. The `Types` side table does not cover every
  operation, so the test reads `attrs.representations`.
- **A bad compile id surfaced late.** At run time it came back as a bridge error: `[bridge] [bridge]
  __trace.v8Stages("probe", "add", "turbofan", 1) failed: unknownCompile: add has no compile 1; its compiles: 0, 3`.
  `stages(track, {compile})` now refuses the id while the plan is built, with `unknownCompile` and the valid ids.
- **Example 01 on a capture with both domains.** It failed with `Cannot read property 'target' of undefined at
  <trace-cell>:5:49(15)`, because a v8 variant's `describe()` has no `capture` field. The example now lists
  `a.variants({ domain: "llvm" })`.
- **The offline `functions` command on a capture with a v8 variant.** It failed with "unknown stream mandel/middle"
  (quoted from my working notes; the full output was not kept). `chooseVariants` now defaults to the LLVM variants
  and refuses a v8 variant with a message that points to `serve`.
- **`--output json`.** Passing it to `capture` created a capture directory named `json`, because `-o`/`--output` is
  the capture directory there. I removed the directory. A 61 MB `trace-repl` binary from a `go build` without `-o`
  also sat untracked at the repository root, and I removed it before committing.
- **Golden values that were wrong in my first draft of the tests:**
  - **point's EarlyOptimization, and a wrong explanation.** The domain counted 93 nodes where design-doc 01 §2.7 says
    91. A Python comparison of three runs (a scratch run, a `--keep all` capture and the fixture) counted 93 in all
    three. I concluded the 91 came from running node without the driver, and wrote that into the help page, doc 01 §2.7
    and a first draft of this entry. Before committing I reread `scripts/02-turbo-phases.py`: it counts
    `[n for n in nodes if n.get('live', True)]`. Counting live nodes in the same files gives 91 in all three (93 all,
    91 live). The two extra nodes are dead `Word32Equal`s. Fix: the dead-node rule above; the three texts are
    corrected, and the golden test now checks 91 plus `measures.dead` = 2.
  - **Turboshaft `FloatBinop` sites:** `[21, 24, 37, 46, 52, 52, 61, 67, 73, 73]`, not my guess with 81: 52 and 73
    appear twice, in the loop and in its peeled copy.
  - **`params()` order:** parameters come in the order the plan reaches them (`ops` before `phase`).
  - **`q.choose` with `run`:** +6 and +1, not point's +4 and −1. `run`'s six `Float64Mul` nodes are four inlined from
    `point` (37, 43, 61, 67) and two of its own (offsets 28 and 63, `2.5 * …`).
  - **`location`:** keeps V8's angle brackets, `<probe.js:1:31>`.
  - **The chain's first `node`:** prints as a string in `map`'s concatenation.
- **The unavailable test, first version.** It only appended `--no-log-ic` to the manifest's command and still saw 2
  events with no status. The domain reads the effective flags but builds events from the records present. The test now
  also removes the IC records from v8.log and rewrites the file's digest, as a real `--no-log-ic` run would leave it.
- **TestCaptureEndToEnd, first version.** It failed with `[unknownVariant] variant "mandel" is unknown. Valid: nolog,
  probe`: the shared prelude names mandel, which an end-to-end capture of the probe does not have. That test now uses
  its own prelude.
- **Lint.** `golangci-lint` reported errcheck on the deferred `Close` of node's stdout and stderr files, ineffassign on
  re-parsing the filtered log (`if log, err = ParseLog(...)`) and De Morgan (QF1001) in `validVariant`. glazed-lint
  reported `use Glazed config/env middleware or an explicit command field instead of os.Getenv in CLI code` twice, at
  `pkg/v8/capture.go:94` and `:95`. Fixes:
  - the closes are explicitly ignored, since node wrote the files and the parent only closes them;
  - the re-parse is removed, because `Domain{}.Open` parses the written capture anyway;
  - the condition is rewritten;
  - the environment lookup is dropped.

### What I learned

- **IC and map records give a pc.** In an interpreted frame, V8 logs the bytecode array's start plus the offset, and
  the start comes from the array's `code-creation` record. The listing prints the SharedFunctionInfo tagged, one more
  than code-creation's address.
- **The driver makes the program's top level a function.** Under `vm.compileFunction` the top-level code is a function
  (log tag JS, kind 9, extent 0 to the end) and is anonymous to `--trace-turbo-filter`. An `Eval` wrapper with 5 bytes
  of bytecode also appears and is excluded.
- **Positions inside inlined code.** An inlined node's `origin.bytecodePosition` is an offset in the inlined
  function: the inlined `Loop` in `run` names offset 6, and `point@6` is `LdaSmi [50]`.
- **Turboshaft origins.** A Turboshaft origin `{phase P, nodeId n}` is operation `n` of P's input graph. That is the
  previous Turboshaft phase, or for the first one, TurboFan's last graph.
- **`run`'s `ChangeInt32ToTagged` nodes do not allocate.** The nodes at `run@4` and `run@43` become `TaggedBitcast`
  at the same sites in Turboshaft's machine lowering. No Turboshaft phase of `run` has an `Allocate` operation.
- **Feedback slots must be found by hand.** A printed instruction does not say which operand is its feedback slot. A
  register list prints as one token (`r2-r4`), and its register count is not printed. The slot operand per bytecode is
  therefore a hand-written table (`slotOperand`). The test against every logged vector is what makes that table
  trustworthy.
- **The feedback-vector record glues two fields.** The invocation count runs straight into the printed vector's
  address (`35020x22b0…` is 3502 and `0x22b0…`).
- **A cursor's `seek` starts at the next stage.** So a lambda never sees the first stage's null `delta`. My working
  note that it needed `s.delta &&` was wrong; doc 02 §3.13 works as written.
- **Turbolizer prints dead nodes.** In the fixture, `pt`'s Inlining has 5, `run`'s Inlining 14 (its inlined `JSCall`,
  the old `End` and `Return`, parameters and OSR values), and both EarlyOptimizations have dead `Word32Equal`s. The
  Turboshaft graphs print no `live` field. A count over the printed nodes is not a count over the graph.

### What was tricky to build

- **Placing deopts.**
  - **The obstacle:** the bailout line names the code object (`<Code TURBOFAN>`, the "address =" of the disassembly),
    while code-deopt names the code start.
  - **The fix:** a Turbolizer file's first disassembly instruction address equals the TurboFan code-creation start,
    so `ParseTurbo` keeps both (`CodeStart`, `CodeObject`). The bailout is then joined to its code-deopt by code start
    and reason. Its site is the bytecode offset the deoptimizer resumes at.
  - **The result:** `feedbackAtCompile` is that offset's slot in the vector of the compile whose code start matches.
- **Which compile is which.**
  - **The obstacle:** optimization ids appear in trace lines and Turbolizer file names, but `function,turbofan` log
    records and feedback-vector records carry none.
  - **The fix:** the k-th TurboFan function event of a function belongs to its k-th compile, and so does its k-th
    `[completed compiling` line, which also gives OSR. A feedback vector is matched by its code start.
  - **The risk:** the k-th rule depends on V8 completing compiles in order. Tracing makes that true by disabling
    concurrent recompilation, but nothing checks it if that changes.
- **Origin chains.**
  - **TurboFan:** a node's origin names a node of an earlier phase or a bytecode position. The chain is followed
    through each phase's nodes by id (`tfSite`).
  - **Turboshaft:** the chain is followed through the input graph of the phase it names (`shaftSite`). The first
    Turboshaft phase hands over to the TurboFan graph, so one walk crosses both IRs.
  - **Inlined code:** a node whose source position has an inlining id is placed in the inlined function, by the
    inlined function's extent (`byExtent`).
- **Rebuilding stdout.** `Open` rebuilds stdout from the archive's text of every index entry, concatenated, so the
  domain reads exactly the verified bytes. The k-th rule above depends on the entries staying in order.
- **The order of the query files.**
  - **The obstacle:** domain fragments must exist after `core.domain`, and classes must be declared before use (the
    TDZ). A second top-level declaration of a name silently replaces the first.
  - **The fix:** `82-v8-domain.js` sorts after the core and llvm files, and `TestQueryFilesHaveUniqueNames` now
    includes `../v8/query`.

### What warrants a second pair of eyes

- **`slotOperand` in `pkg/v8/feedback.go`.** It is checked only against the bytecodes the two fixture programs use. A
  bytecode missing from the table yields slot −1, silently. A longer corpus (compiler-toolkit's programs, phase 4)
  should run `TestSlotTableAgreesWithFeedback`'s check.
- **`filterLog` and `programRecords` for `--keep program`.** A record is kept when its script is the program's or its
  pc or address lies inside the program's code. A map record whose pc lies in node's code but describes a program
  object is dropped. The test captures agree with `--keep all` on every golden query, but only on these two programs.
- **The k-th-compile rule of `compiles()`.** As above.
- **The scrubbed fixture manifest.** The manifest is not under a digest, which is why scrubbing is possible. The
  domain reads the flags from `streams.stdout.command[1:]`, so the scrubbed `command[0]` does not matter.
- **The Turboshaft origin rule.** It was checked on `point` and `run` only.
- **Dead nodes in chains.** `tfFirst` indexes every node at its first appearance, dead or not, so a chain can still
  reach a node that died later. If a node were dead at its first appearance and live afterwards, it would still be
  found, but I have not seen V8 revive a node.

### What should be done in the future

- **Phase 4 (task 1ghd).** It needs compiler-toolkit to write `ctk-stages/1` (design-doc 01 §6.3) first, in its own
  ticket.
- **The fixture's command.** The fixture was captured before the flag-order change. Its stream commands put
  `--trace-turbo-filter` after the tracing flags as now, and it has no variant flags, so the order makes no difference
  to what `Build` reads. Recapturing would only refresh timestamps.
- **`codegen` stages as nodes.** The instruction sequences could become nodes (design-doc 02 §8), and Maglev could be
  added if phase 5 happens.

### Code review instructions

- **Read in this order:**
  1. `pkg/v8/capture.go` (`Capture`, `runNode`, `filterLog`);
  2. `pkg/v8/model.go` (`Build`, `compiles`, `tfSite`, `shaftSite`, `Stages`);
  3. `pkg/v8/events.go`;
  4. `pkg/v8/query/82-v8-domain.js`;
  5. `pkg/v8/query_test.go`, which states each design fact in the grammar.
- **Validate:**
  - `GOWORK=off go test ./... -count=1`. The end-to-end capture needs node v22.23.5 in
    `~/.cache/ctk-js/node-v22.23.5-linux-x64/bin/node` and skips otherwise.
  - `TRACE_REPL=<bin> examples/v8/run-all.sh`.
  - `TRACE_REPL=<bin> SHOW=1 examples/capture/run-all.sh`, compared with a pre-change run.
  - `../trace-repl/.bin/golangci-lint run --new-from-rev=c0340d9 ./...`.
  - `make glazed-lint`.
- **One query against a capture:** `TRACE_JS_FILE=f.js TRACE_CAPTURE=dir GOWORK=off go test -run TestScratchJS -v
  ./pkg/v8`.

### Technical details

- **Function id:** `name#sha256(bytecode)[:12]`, plus `.2`, `.3`, … when name and bytecode repeat. The site key is
  `<function id>@<offset>`, for example `point#55160ecf8fad@37`.
- **References:**
  - log events: `{variant, file: "v8.log", fileSHA, entry: <line>}`;
  - trace-line events: `{variant, phase: "stdout", streamSHA, ordinal, start, end}`;
  - stages: `{variant, file: "turbo/turbo-point-0.json", fileSHA, entry: <phase index>}`.
- **Run-local fields:**
  - stages: `compile`;
  - events: tier `compile`; compile `compile`; ic `map`; map `from`, `to`; feedback `compile`, `maps`; deopt
    `compile`, `pc`, `code`.
- **Unavailable kinds:** a kind whose flag is off in the effective flags, and which has no events, answers
  `{status: "unavailable", reason: "missingLogIC" | …, why}`. `v.doc().unavailable` lists `{kind, flag}`.
- **The capture's flags, in order:** `TraceFlags`, then `--trace-turbo-filter=<filter>`, then `--v8-flags`. The
  environment holds `PROGRAM`, `PROGRAM_OUT` and an empty `NODE_OPTIONS`.

## Step 13: Branch pushed, documents uploaded, project report in the vault

Phases 1–3 are now on origin and on the reMarkable, and the vault has a project report on them. This step also
records what phase 4 starts from: compiler-toolkit's `main` has moved on since design-doc 01 was written.

### Prompt Context
**User prompt (verbatim):** "yes" (answering whether to push `trace-002/v8-design` and upload the updated design docs
and diary to `/ai/2026/12/09/TRACE-002`). The vault report answered: "also, write a detailed project report for the
obsidian vault as a deep dive technical analysis blog post using a textbook writing style (no analogies, see skill).
Commit and push the bsidian vault when done (go-go-parc vault)."
**Assistant interpretation:** Push the branch, upload one bundle under a new name (the first version keeps its
annotations), and write, commit and push the vault report.
**Inferred user intent:** The work reviewable from GitHub, readable on the device, and kept as durable knowledge.

### Evidence and commits
- `git push -u origin trace-002/v8-design`: `a696f40..5c853e4  trace-002/v8-design -> trace-002/v8-design`.
- `remarquee upload bundle` of design-doc 01, design-doc 02 and this diary, `--toc-depth 2`:
  `OK: uploaded TRACE-002 design docs and diary after phase 3.pdf -> /ai/2026/12/09/TRACE-002`.
- go-go-parc df2664e, pushed: `Projects/2026/12/09/PROJECT REPORT - trace-repl - V8 as a Second Domain - …md` (about
  10,700 words). Its code excerpts and quoted messages were checked against the code before committing; three written
  from memory were wrong and were corrected (`Bridge`'s `copyJSON` signature, the `unknownCompile` message, the size of
  `pkg/v8`).

### Noteworthy decisions or failures
- The local compiler-toolkit `main` is 516 commits behind `origin/main` (032d0b0). There, `apps/js/src/speculate.ts`
  (CTK-JS-003) already turns ign into checked tjs ops under a fixed int32 assumption, and says step 9 will replace that
  assumption with the recorded feedback. Design-doc 01 §6.1 cites compiler-toolkit at b50fa0a; its file and line
  references need checking against `origin/main` before phase 4 relies on them.

### Remaining requirements and next action
- 1ghd (phase 4): in compiler-toolkit, in its own ticket and worktree from `origin/main`, make apps/js write
  `ctk-stages/1` (design-doc 01 §6.3) with each function's bytecode SHA-256; then `pkg/ctk` in trace-repl.

## Step 14: Phase 4 — the ctk domain, and the work list joined across V8 and compiler-toolkit

Phase 4 joins trace-repl's V8 evidence with what compiler-toolkit's apps/js does to the same bytecode. Its two halves
live in two repositories. In compiler-toolkit (ticket CTK-JS-TRACE-REPL, branch `ctk-js-trace-repl/stages`, its own
diary and gates), apps/js writes a `ctk-stages/1` file: each function after each step of its whole-program compiler,
each op at the bytecode instruction it came from, under the key §5.4 defines. In trace-repl, `pkg/ctk` reads that file
as a third domain, `capture --domain ctk --ctk-js DIR` adds it to a V8 capture, and a three-way join gives, per
instruction, V8's feedback, TurboFan's operation and ours.

The keys agree without any change on this side: for mandel-900.js both tools give `#496eb512800b`,
`point#55160ecf8fad` and `run#59edf467919f`, and every site of every function has the same key and text in both
domains (jumps aside: V8 appends a run-local target address). The work list on the fixtures reproduces design-doc 01
§6.4's prediction row by row.

### Prompt Context
**User prompt (verbatim):** "can we stasrt phase 4?", then "call it CTK-JS-TRACE-REPL" (the compiler-toolkit ticket's
name). The standing instruction: see Step 9 ("Implement, commit at appropriate intervals and keep a detailed diary").
**Assistant interpretation:** build both halves of §8.4: the writer in compiler-toolkit under its rules, then `pkg/ctk`,
the capture path and the joined golden query here.
**Inferred user intent:** give apps/js's speculation (CTK-JS-003's `speculate.ts`, whose step 9 will read recorded
feedback) a reference table: what V8 saw and made at each instruction, next to what we make.
**Commit (code):** compiler-toolkit a36b576, 85b25f0, 0223a36; trace-repl ec524ef, b59e9b1.

### What I did
- compiler-toolkit (details in its diary, CTK-JS-TRACE-REPL log/01-diary.md Step 1):
  `apps/js/src/stages.ts` (`recordStages`, the `stages` command), `BytecodeFunction.key` in `program.ts`, refusals with
  their op's `loc` in `whole.ts`, and two origin calls in `packages/mid` (inline.ts, gcroots.ts). Then each function's
  instructions (85b25f0) and its `top` flag (0223a36), which `pkg/ctk` needs for sites and for `(top)`.
- `pkg/ctk`: `model.go` (`ParseFile` checks the file holds together; `Build` labels functions as pkg/v8 does, makes a
  site per instruction, stages per track with measures `nodes`, `sited`, `blocks`, `op:<op>` and deltas, nodes with
  `inputs` resolved from arg refs, refused events), `domain.go` (bridge methods `ctkDescribe`, `ctkFunctions`,
  `ctkStages`, `ctkNodes`, `ctkText`, `ctkEvents`, `ctkSites`; `describe().sameProgram`), `capture.go` (runs
  `node --conditions=ctk-source <apps/js>/src/cli.ts stages PROGRAM -o stages.json` in a temporary directory, checks
  the file is of the program by its SHA-256, writes the variant with the checkout's git revision in `Tools`),
  `query/84-ctk-domain.js` (handles, `core.domain` registration, the `ctk.v1` fragment).
- `cmd/trace-repl`: `--domain ctk`, `--ctk-js`, `--ctk-node`, `captureCtk`; `serve` registers `ctk.Domain{}`.
- `pkg/tracearchive/archive.go`: a variant needs a stream or a plain file (was: a stream).
- `pkg/ctk/testdata/capture-ctk` (166 KB, local paths replaced, README), `pkg/ctk/ctk_test.go` (8 tests),
  `examples/ctk/` (three scripts, run-all.sh), help page `trace-repl-ctk`, README.
- design-doc 01 §6.1, §6.3, §6.4 and §8.4 marked as built; task 1ghd checked.

### Why
- **A stages file, not a live call into compiler-toolkit at query time.** A capture is evidence verified by digests;
  the file is captured once, with the command and the checkout's revision, like V8's runs.
- **A third domain rather than fields on the v8 domain.** Our stages are a compiler's stages: the core's grammar
  (stages, nodes, sites, events) fits them as it fits TurboFan's, and the join needs nothing domain-specific.
- **`--domain ctk` explicit.** The `.js` extension already means v8; the two are captured separately and merged with
  `--into`, as design-doc 01 D2 planned.
- **Plain files alone are a valid variant.** The stream requirement predates plain files (TRACE-002 phase 3 added
  them); the ctk variant's evidence is one JSON file.

### What worked
- `capture mandel-900.js --domain ctk --ctk-js …/apps/js --variant mandel.ctk --into <copy of capture-v8>`: 3
  functions, 3 compiled, stages ign 3, tjs 3, mid 12, stagesBytes 1476033, storedBytes 166494, 5.31 s.
- The work list (examples/ctk/02-worklist.js), 13 rows; the six multiplies: 15 and 43 have no TurboFan node (common
  subexpressions of 37 and 21), 21, 37 and 67 are `Float64Mul`, 61 (`2 * zr`) is `Float64Add #73`; ours is a call of
  `GenericMultiply` at every one. Offsets 8 and 82 (SignedSmall feedback) are `Uint32LessThan #75` and `Int32Add #59`.
- Cross-domain checks (TestJoinWithV8): keys equal for all three functions; sites 17/47/48 per function with equal
  texts; 13 ign ops with a feedback slot in `point` and 14 in `run`, each at exactly one V8 site with the same slot.
- `GOWORK=off go test ./...`: all packages pass; `TRACE_REPL_CTK_JS=… go test -run TestCaptureEndToEnd ./pkg/ctk`
  passes (3.39 s). `golangci-lint run --new-from-rev=24f078a ./...`: 0 issues. `make glazed-lint`: clean.
  `examples/ctk/run-all.sh <apps/js>` with fresh captures: three `ok`.
- A wrong expectation fails (`[16, 143]` changed to `[16, 144]`: `got [16,143] want [16,144]`), so `eq` checks.

### What didn't work
- `capture … --into …`: `reopen the capture: invalid capture variant "mandel.ctk": names use a-z, 0-9, '.', '_' and
  '-', and a variant needs at least one stream`. Fixed by accepting files (above).
- `capture … -o ../../ctk/testdata/capture-ctk --quiet --output json`: glazed's `--output` is also the capture
  command's own `output` field, so the capture went to `pkg/v8/testdata/json`. Removed it, captured again without it.
  The collision is pre-existing (`-o` and `--output` name the capture directory); not changed here.
- `make lint`: 50 issues, all in files this step did not touch (errcheck, nonamedreturns, predeclared, exhaustive,
  staticcheck in tracecapture, tracearchive, tests); the same 50 with this step's changes stashed. Phases 1–3 used
  `--new-from-rev`, which reports 0 for this step.
- In compiler-toolkit, the first inlining test expected `point@21` to grow in mid's `inline`: GenericMultiply is not
  inlined (too large); GenericAdd is (`@24`: 16 → 143 ops). Recorded in CTK-JS-TRACE-REPL's diary.

### What I learned
- No change was needed to pkg/v8's key: apps/js's rank order (first source position) is the order pkg/v8 already
  uses (source start), and both give the top level `#<digest>`.
- After inlining, GenericAdd's copy in `point` keeps its slow paths as calls: `ToPrimitive` twice, `ToNumber`,
  `NumberAdd`, `ToString`, `StringAdd` and three `WriteRaw` (`examples/ctk/03-one-instruction.js`: 11 calls at `@24`).

### What was tricky to build
- **Which op is at which instruction after inlining.** Only the inliner knows which call a copied value came from;
  without its origin, 94% of `point`'s ops had no site. The fix is in compiler-toolkit's packages/mid and so widens its
  gates (its checkpoint includes the real-world programs).
- **Labels across domains.** The join is on keys, but people name functions; `pkg/ctk` applies pkg/v8's label rule
  (`(top)`, a unique debug name, else the key) so `a.variant("mandel.ctk").function("point")` reads like the v8 side.

### What warrants a second pair of eyes
- `pkg/tracearchive/archive.go`: the relaxed variant rule. Checked: `Open`'s and `Merge`'s loops over a variant's
  streams, and `Streams()` and `Phases()`, iterate the streams there are and accept none; the joined fixture runs the
  whole core (`a.variants()`, joins, docs) with the ctk variant in it. Code outside tracearchive that indexes
  `.Streams[...]` is in pkg/v8 and tracecapture, which see only their own variants.
- V8's site texts for jumps keep a run-local address (`JumpIfFalse [78] (0x250faebca069 @ 89)`): pkg/v8 could strip it.

### What should be done in the future
- compiler-toolkit's checkpoint and its pull request (its coordinator's `pr`); the trace-repl fixture names 0223a36.
- pkg/v8: drop the run-local address from jump texts.
- Phase 5 stays conditional.

### Code review instructions
- `pkg/ctk/model.go` (`ParseFile`, `Build`, `Nodes`), `pkg/ctk/query/84-ctk-domain.js`, `pkg/ctk/ctk_test.go`
  (`TestJoinWithV8`), `cmd/trace-repl/capture.go` (`captureCtk`), `pkg/tracearchive/archive.go:232`.
- `GOWORK=off go test ./pkg/ctk ./pkg/doc`; with a compiler-toolkit checkout at `ctk-js-trace-repl/stages`:
  `TRACE_REPL_CTK_JS=<it>/apps/js GOWORK=off go test -run TestCaptureEndToEnd ./pkg/ctk` and
  `examples/ctk/run-all.sh <it>/apps/js`.

### Technical details
- Site key, both domains: `<name>#<sha256(instruction bytes)[:12]>[.<rank>]@<offset>`.
- ctk stage record: `{track, compile: null, ordinal, name, changed, measures, delta, ref: {file: "stages.json", entry:
  seq}, variant, function}`; node: `{id, op, label, inputs, site, attrs, ref, block, args}`.

## Step 15: Pushed, and two pull requests opened

Both branches are on origin with a pull request each: trace-repl #1 (this branch, phases 1–4) and compiler-toolkit #55
(CTK-JS-TRACE-REPL). Checking CI's commands before opening #1 found that `make logcopter-check` had failed on this
branch since phase 1: every package it added lacked its generated `logcopter.go`.

### Prompt Context
**User prompt (verbatim):** "why wouldn't you open a PR? but yes you can push, already"
**Assistant interpretation:** push both branches now, and open the pull requests I had held back.
**Inferred user intent:** the work reviewable where reviews happen.

### Evidence and commits
- Why I had held back: CTK-JS-003's diary quotes a coordinator's brief to a sub-agent, "commit, push, no PR", which I
  took for a rule. AGENTS.md reserves only the `pr` gate event for the coordinator; it does not reserve opening PRs.
- `git push -u origin ctk-js-trace-repl/stages`: new branch. `git push`: `24f078a..dcd6083`, then 8cffbc0.
- `make logcopter-check`: `logcopter-gen: generated file is not current: …/pkg/ctk/logcopter.go`; `go generate ./...`
  wrote `logcopter.go` in pkg/ctk, pkg/llvm, pkg/tracedomain and pkg/v8; the check then passes, and build, tests and
  `golangci-lint --new-from-rev=origin/main` (0 issues) stay clean. Commit 8cffbc0.
- compiler-toolkit #55; trace-repl #1. #55 conflicts with compiler-toolkit's draft #54 (CTK-JS-013) in
  `apps/js/src/program.ts` and `whole.ts` (`git merge-tree` against `origin/ctk-js/test-playbook`); its body says so.

### Remaining requirements and next action
- compiler-toolkit's checkpoint r3060 is running; its verdict goes into #55 and CTK-JS-TRACE-REPL's diary (Step 3).

## Step 16: CI's vulnerability check: Go 1.26.12

PR #1's Go Vulnerability Check failed: govulncheck reported 11 vulnerabilities, all in the standard library of Go
1.26.6, the version `go.mod` names and CI builds with. Raising it to 1.26.12, the latest 1.26 release, fixes them.

### Prompt Context
**User prompt (verbatim):** "Address failing test:
https://github.com/go-go-golems/trace-repl/actions/runs/48411356276/job/148687540508?pr=1"

### Evidence and commits
- The job's log: GO-2026-6859 (`net/http`, fixed in go1.26.11), GO-2026-6809 (`crypto/x509`, go1.26.10), and nine
  fixed in go1.26.9 (seven in `net/http`, one each in `crypto/tls` and `net/textproto`); "Your code is affected by 11
  vulnerabilities from the Go standard library." `go.mod` was the only pin (`go 1.26.6`).
- `go mod edit -go=1.26.12`; with `GOTOOLCHAIN=auto` the go command fetched go1.26.12. `go run
  golang.org/x/vuln/cmd/govulncheck@latest ./...`: "Your code is affected by 0 vulnerabilities." `go test ./...`: all
  pass; `golangci-lint --new-from-rev=origin/main` (a binary built with go1.26.6): 0 issues; logcopter-check and
  glazed-lint: clean. Commit 0246f32, pushed.
- CI on 0246f32: Go Vulnerability Check passes, as do test, CodeQL and TruffleHog. lint, GoSec and Dependency Review
  still fail as on `main` (PR #1's description says why).

## Step 17: Three guides (common, LLVM, V8), each cell checked against the test captures

The help had one user guide, written for the PicoCalc LLVM capture, and two short V8 and ctk pages. I rewrote the user
guide as the part every domain shares, moved the LLVM and PicoCalc material into an LLVM guide, and wrote a V8 guide
that explains V8's pipeline on `point` and ends with the join against compiler-toolkit's apps/js. All three are in the
textbook style the user asked for. A new test, `TestGuideCells`, runs every cell of the guides against the
repository's test captures and compares its value with the JSON the page shows, so no output in them is copied by
hand. The guides went to `main` directly, as asked.

### Prompt Context
**User prompts (verbatim):**
- "do we have a user-guide that would exlain to a new compiler-toolkit apps/js developer what trace-repl is, how to use
  it, what it gives them, some concrete exampes, basically a full user-guide? so we aleready have that kind of
  documentation for trace-repl?"
- "ok update the documentation, write a v8 sepecific user guide, separate out llvm stuff into its own user guide as
  well, keep a common ne."
- "use a textbook authoring style, also add to compiler-toolkit"
- "push them straight to main on trace-repl, btw"

**Assistant interpretation:** three trace-repl help pages (common, LLVM, V8) in the textbook style, pushed to trace-repl's
`main` without a PR; and a guide for apps/js developers in compiler-toolkit (CTK-JS-TRACE-REPL's diary, Step 5).

### What I did
- Branch `trace-002/user-guides` from `origin/main` (d0bdb9c, #1 merged).
- `pkg/doc/guides_test.go`: a code block starting `// capture: NAME` is a cell; a page's cells run in order in one
  goja session per capture (`sum` = `pkg/tracearchive/testdata/capture-sum`, `v8` = `pkg/v8/testdata/capture-v8`,
  `v8+ctk` = the two fixtures merged with `tracearchive.Merge`, as `--into` makes it). A JSON block after a cell must
  equal the cell's value as the service serializes it (`JSON.stringify`). `TRACE_REPL_UPDATE_GUIDES=1` writes the
  values instead, laid out as the pages show values.
- `01-trace-repl-user-guide.md` rewritten (7df69bc): captures and domains, plans, the five nouns per domain, rows and
  their verbs, measure/changes and the statuses, the same verbs on V8, events, site keys and joins (and the
  `runLocalKey` refusal), comparisons, bundles, parameters, fragments, docs, notes, refusals and evidence gaps, jobs,
  results, limits.
- `08-trace-repl-llvm-guide.md` (c0ab52e): what a capture runs, stage rows, print scopes and loop fragments, per-pass
  totals, IR metrics with witnesses, states and def-use, value handles, machine properties, remarks, comparisons, and
  the PicoCalc chapters of the old guide (quoted, not checked here).
- `09-trace-repl-v8-guide.md` (dd9793f): V8's pipeline, capture, functions and ids, sites, feedback, tiers and
  compiles, TurboFan's phases, origin chains, one instruction through the phases, inline caches and maps, deopts, the
  join with apps/js, limits.
- 8208fa2: the API, CLI, capture and PicoCalc examples pages (and `gen-doc.py`), the v8 and ctk pages and the README
  point to the guides.

### Why
- A guide's outputs are what makes it trustworthy; a test that runs each cell keeps them true when the code changes.
- The LLVM material (states, timelines, loop fragments, profiles) is one domain's; the common guide now holds only
  what all three domains share.

### What worked
- `GOWORK=off go test ./...`: all pass; `golangci-lint --new-from-rev=origin/main`: 0 issues; `make logcopter-check`:
  clean. `trace-repl help` lists the three guides, and `trace-repl help trace-repl-v8-guide` renders.

### What didn't work
- First drafts stated facts the outputs did not support, found by reading each output against its paragraph:
  - "Fourteen of opt's prints show one loop": the load measurement's statuses are `{"first": 1, "known": 97,
    "unavailable": 15, "unknown": 5}`; fifteen.
  - The listing line quoted from design-doc 01 §2.2 had source position 65; the design doc shows `69 E>`.
  - "Load elimination removed the copy's redundant multiply" credited the wrong mechanism. V8 12.4.254.21's
    `src/compiler/pipeline.cc` (fetched from GitHub) shows `LoadEliminationPhase` registering `ValueNumberingReducer`;
    the guides now say the load-elimination phase merged the equal multiplies by value numbering, after typed
    lowering made them pure.
  - "the stage after each run of them is `unknown`" needed the count (five runs), and "`unjoined` … node's own code"
    was more than the evidence says; both corrected.
- `add.history()` is a plan of `tier` events only, and `compile` events have no `time`, so sorting tier, compile and
  deopt events by time does not give their order. The guide explains `add`'s deopts with `feedbackAtCompile` instead.
- Update mode rewrites every page with cells; `git diff` after each run showed only the intended page changing.

### What I learned
- TurboFan merges `zr * zr` at offsets 15 and 37 only after typed lowering turns `SpeculativeNumberMultiply` (which
  has an effect and a check) into `NumberMultiply` (pure), which value numbering may merge.
- The sum capture's vectorized loop loads `<4 x i32>` twice per iteration (width 4, interleave 2, the `Vectorized`
  remark), plus the scalar remainder's load: the "+2 loads" of LoopVectorizePass.

### Code review instructions
- Start with `pkg/doc/guides_test.go`, then read each guide's cells against their outputs.
- `GOWORK=off go test -run TestGuideCells ./pkg/doc -v`.
