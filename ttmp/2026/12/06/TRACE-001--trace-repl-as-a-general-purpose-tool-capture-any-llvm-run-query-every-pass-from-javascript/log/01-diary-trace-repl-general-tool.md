---
Title: 'Diary: trace-repl general tool'
Ticket: TRACE-001
Status: active
Topics:
    - llvm
    - compilers
    - tooling
DocType: log
Intent: long-term
Owners: []
RelatedFiles: []
ExternalSources: []
Summary: ""
LastUpdated: 2026-12-06T15:57:33.641949579-05:00
WhatFor: ""
WhenToUse: ""
---

# Diary: trace-repl general tool

Steps are numbered in the order they happened (oldest first).

## Step 1: Orientation: the request, the original tool, its capture and LLVM 18

I was asked to turn trace-repl, the persistent JavaScript workbench over LLVM pass dumps that lives in ds-js-os, into
a general tool in this repository: import it, make the core generic, add a `capture` command, compare captures,
document, install and push. Before changing anything I read the ticket, the original tool and the scripts that made
the one capture it can load, and checked what LLVM 18's `opt` and `llc` support.

The tool is about 13k lines of Go and 2.5k lines of embedded JavaScript (the query language in
`pkg/traceapi/query/*.js`). Its archive reader is tied to one ticket layout (`various/llvm-pipeline/manifest.json`,
phases `middle`/`backend` only, profiles from `various/passes/*.json`), and four mounts are PicoCalc-specific
(hardware, simd, compiler, rv32). The query engine itself mostly is not.

### Prompt Context
**User prompt (verbatim):** "can you make a standalone repo for it under go-go-golems and install it? then a new
ticket to inspect our gaps with upstream llvm and whch optimizations would help or could be improved"; then "so, one
docmgr ticket for making a general purpose tool, new repo, implementation, push. then, a new ticket for going over all
our work and benchmarks, and figuring out what to improve"; and, describing the tool: "it was a helper setup which
allowed dumping and then querying all the intermediate information from LLVM runs to understand what optimizations
were applied and for what"
**Assistant interpretation:** Implement TRACE-001 in go-go-golems/trace-repl: import with history, generic core,
`trace-repl capture` (C or .ll/.bc, chosen functions, -O levels, x86-64/wasm32/riscv32, opt and llc
`-print-after-all`, remarks), comparison of captures, docs, local and uu.local installs, push to origin and wesen.
The parallel CTK-014 agent is the first user and needs clang -O2 traces of `sqlite3VdbeExec` and `JS_CallInternal`.
**Inferred user intent:** A reusable, installable tool to see which LLVM passes did what to any hot function, so the
compiler-toolkit work can be compared against upstream LLVM.
**Commit (code):** N/A

### What I did
- Read `ttmp/.../TRACE-001--*/index.md` and `tasks.md`; the template files (Makefile, goreleaser, logcopter, CI).
- Read ds-js-os `tools/trace-repl`: `main.go`, `serve.go`, `pkg/tracearchive/{archive,label,profiles,renames}.go`,
  `pkg/traceapi/install.go`, `README.md`, `doc/03-trace-repl-js-api.md`.
- Read the capture scripts `PICOCALC-ROW-IR--*/scripts/02-passes.py` and `09-archive-llvm.py`.
- `opt-18 --help-hidden`, `llc-18 --help-hidden`: both have `-print-changed[=...]`, `-filter-print-funcs`,
  `-filter-passes`, `-print-module-scope`, `-print-pass-numbers`, `-ir-dump-directory`, `-pass-remarks-output`,
  `-pass-remarks-filter`, `-pass-remarks-format`. `llc-18 --version` lists riscv32, wasm32 and x86-64.

### Why
The archive format and the capture flags decide what the generic core and `capture` must produce.

### What worked
N/A (reading only).

### What didn't work
N/A

### What I learned
- The capture: clang `-O2 -Xclang -disable-llvm-passes -fno-discard-value-names -S -emit-llvm` makes `raw.ll`
  (O2 front-end attributes, no passes, so no `optnone`); then `opt-18 -passes=default<O2> -debug-pass-manager
  -print-after-all -disable-output raw.ll` (middle) and `llc-18 -O2 -print-after-all opt.ll -o /dev/null` (backend),
  both on stderr. The archiver gzips each log with `mtime=0`, indexes every `*** IR Dump After ... ***` header by
  byte offset (regex `^[;# ]*\*\*\* (IR Dump After [^\n]*?)(?: \*\*\*)?\r?$`), and writes `manifest.json`
  `{variant: {phase: {command, sha256, rawBytes, dumps}}}`. `-filter-print-funcs` was used only in the separate
  human-readable `llvm-passes.txt` run, not in the archived streams.
- The middle-end text between two headers ends with `-debug-pass-manager` lines for the next pass; the query
  library already knows that.

### What was tricky to build
N/A

### What warrants a second pair of eyes
N/A

### What should be done in the future
N/A

### Code review instructions
N/A

### Technical details
Original tool: `~/code/wesen/2026-10-20--ds-js-os/tools/trace-repl` (ds-js-os main at `b19062b2`). Capture:
`ttmp/2026/11/21/PICOCALC-ROW-IR--*/various/llvm-pipeline/` (variants firmware, checked, unchecked).

## Step 2: Import the tool with its history and make it build against published go-go-goja

I extracted the 52 commits that touched trace-repl in ds-js-os with `git filter-repo` in a fresh scratch clone and
merged them into this repository, then moved the code into this repository's layout and module. It builds against
published go-go-goja v0.10.7 with no `replace`, all tests pass with and without the PicoCalc evidence, and the 25
examples run against the ROW-IR archive read from its ds-js-os path.

### Prompt Context
**User prompt (verbatim):** see Step 1.
**Assistant interpretation:** Task 1, "Import".
**Inferred user intent:** Keep the tool's history and make it stand alone.
**Commit (code):** 2404752 — "Merge the trace-repl history from ds-js-os ..." (the merge); the layout commit follows.

### What I did
- `scripts/01-import-history.sh` records the extraction: `git clone --no-local` of ds-js-os into the scratch
  directory, `git filter-repo --path cmd/trace-repl/ --path-glob 'pkg/trace*' --path tools/trace-repl/
  --path-rename tools/trace-repl/pkg/:pkg/ --path-rename tools/trace-repl/:cmd/trace-repl/`, a byte comparison with
  ds-js-os's `tools/trace-repl`, and `git merge --allow-unrelated-histories`. The tool lived in `cmd/trace-repl` and
  `pkg/trace*` until ds-js-os `11d1c97` moved it to `tools/trace-repl`, so both paths are kept.
- Layout: `cmd/trace-repl/doc` -> `pkg/doc` (embedded help pages), `cmd/trace-repl/examples` -> `examples/`,
  the old README replaces the template's root README (to be rewritten for the general tool).
- Import paths `github.com/go-go-golems/picocalc-trace/tools/trace-repl/...` -> `github.com/go-go-golems/trace-repl/...`.
- `go get github.com/dop251/goja@v0.0.0-20261103151521-97b96e1e55f5 github.com/go-go-golems/glazed@v1.4.4
  github.com/go-go-golems/go-go-goja@v0.10.7 golang.org/x/sync@v0.24.0`, `go mod tidy`: the same versions ds-js-os
  pins, no `replace`.
- New `internal/picocalc`: `Root(t)`, `Ticket(t, pattern)`, `Path(t, rel)` read `TRACE_REPL_PICOCALC_ROOT` (a
  ds-js-os checkout) and skip the test when it is unset. Every test that read `../../../../ttmp/...`,
  `../../../../bench/...` or `tracerepo.Discover(".")` (the Typed compiler's history) now asks it; the cmd tests pass
  `Repo: picocalc.Root(t)`.
- `go generate ./...` added the logcopter files of the new packages; `make logcopter-check` passes.

### Why
History keeps the reasoning of 52 commits reachable with `git log`/`blame`. The 30 MB of PicoCalc evidence stays
out of git; the env var keeps its tests runnable.

### What worked
- The extracted tree equals ds-js-os `tools/trace-repl` byte for byte (`diff -r`, `cmp`); the history has one
  author and no blob over 200 KB (pack 474 KiB).
- `GOWORK=off go build ./... && go vet ./...`: clean.
- `GOWORK=off go test -p 4 ./...` without the env var: all packages ok (PicoCalc tests skip).
- `TRACE_REPL_PICOCALC_ROOT=~/code/wesen/2026-10-20--ds-js-os GOWORK=off go test -p 4 -count=1 ./...`: all ok
  (traceapi 34.7 s).
- `trace-repl serve --addr 127.0.0.1:3891 --archive .../PICOCALC-ROW-IR--... --repo ~/code/wesen/2026-10-20--ds-js-os
  --results $SCRATCH/results` and `TRACE_REPL=... examples/run-all.sh --addr 127.0.0.1:3891`: `ok` for 01..25.

### What didn't work
- The merge: `CONFLICT (add/add): Merge conflict in cmd/trace-repl/main.go` (the template's empty `main`); resolved
  with `git checkout --theirs`.
- First test run, before the helper: e.g. `archive_test.go:30: find archive: [] <nil>`, `rv32_test.go:74: open
  .../trace-repl/bench/host/rv32-interp.js: no such file or directory`, `conformance_test.go:159: open
  ../../../../bench/reference/rv32/vectors.jsonl: no such file or directory`, `doc_test.go:62: no example scripts
  found`.
- With the env var but before `Repo:` in cmd tests: `main_test.go:89: ... [compiler] unknown revision "eaf0872" in
  /home/manuel/code/wesen/go-go-golems/trace-repl` (the default repository is the work tree of the test's cwd).
- `make logcopter-check` before generating: `logcopter-gen: generated file is not current: .../pkg/doc/logcopter.go`.

### What I learned
The tests encode real numbers from the PicoCalc capture (e.g. ordinal 17 GlobalOpt rename); they are the regression
net for the query engine. They need small committed fixtures of their own for CI (Step 3 onwards).

### What was tricky to build
Nothing beyond the add/add conflict.

### What warrants a second pair of eyes
`internal/picocalc` is the only place that knows the ds-js-os layout; CI runs without it, so the PicoCalc tests are
skipped there.

### What should be done in the future
Fixture-based tests for the archive and the query engine (done with the capture command, later steps).

### Code review instructions
`git show --stat HEAD` for the layout commit; `internal/picocalc/picocalc.go`; run the two `go test` commands above.

### Technical details
Example run time: 4.2 s for 25 scripts in one session.

## Step 3: Measure LLVM 18's printing modes on sqlite3VdbeExec (uu.local)

Before choosing `capture`'s defaults I measured what each printing mode costs on the largest function CTK-014 needs:
SQLite 3.54.1's `sqlite3VdbeExec`, x86-64, `-O2`, with the amalgamation's pinned, checked copy on uu. The script is
`scripts/02-measure-print-modes.sh`; it ran on uu after `. ~/ctk-uu/env` (pinned off the reserved timing cores).
uu's load average was 18-27 from other agents' jobs during the run, so the wall times are operational figures, not
benchmarks.

### Prompt Context
**User prompt (verbatim):** see Step 1.
**Assistant interpretation:** Task 3, "It must handle huge functions. Measure the dump size and time".
**Inferred user intent:** Know whether `-print-after-all` is tractable on a 10,000-line interpreter loop, or whether
`-print-changed` is needed.
**Commit (code):** N/A (measurement; script committed with Step 5).

### What I did
`ssh manuel@uu.local '. ~/ctk-uu/env; cd ~/trace-repl-work; nohup scripts/02-measure-print-modes.sh $S sqlite3VdbeExec
x86_64-unknown-linux-gnu ~/trace-repl-work/m-sqlite-x86 -DSQLITE_THREADSAFE=0 -DSQLITE_OMIT_LOAD_EXTENSION=1 ...'`

### Why
The print modes differ by an order of magnitude in time; the archive and the query engine hold the streams in memory.

### What worked
Output (`m-sqlite-x86.tsv`; wall time, max RSS, bytes written to stderr, "IR Dump After" headers, "omitted" headers):

| run | wall | max RSS | bytes | headers |
| --- | --- | --- | --- | --- |
| clang -O2 -disable-llvm-passes -emit-llvm | 0:02.75 | 197 MiB | 18,851,011 (raw.ll) | - |
| opt default<O2>, no printing | 0:27.12 | 192 MiB | - | - |
| opt -print-after-all -debug-pass-manager -filter-print-funcs | 4:41.24 | 175 MiB | 208,772,986 | 1,879 |
| opt -print-changed -debug-pass-manager -filter-print-funcs | 3:46.42 | 179 MiB | 155,204,212 | 225,658 (62,955 omitted) |
| opt -print-changed=quiet -filter-print-funcs | 3:04.60 | 180 MiB | 81,249,130 | 154 |
| opt -pass-remarks-output (whole module) | 0:33.38 | 175 MiB | 92,875,759 YAML | 301,022 remarks |
| llc -O2, no printing | 0:20.70 | 160 MiB | - | - |
| llc -print-after-all -filter-print-funcs | 3:12.24 | 160 MiB | 157,868,043 | 269 |
| llc -print-changed -filter-print-funcs | 0:51.98 | 165 MiB | 54,594,012 | 142 (104 omitted) |

gzip -6: print-after-all opt log 28,731,396 bytes; print-changed 18,344,785; llc print-after-all 21,052,848.
Breakdown of the print-after-all log: 113 function prints of sqlite3VdbeExec, 22 module prints, 10 CGSCC prints (each
about 1.2 MB, since -filter-print-funcs reduces module prints to the one function), 1,734 loop-fragment prints, and
504,990 -debug-pass-manager lines (33,178,426 bytes, 16 %) for the other ~2,000 functions.

### What didn't work
- Non-quiet `-print-changed` with `-filter-print-funcs` is unusable on a whole program: opt 18 writes
  `*** IR Dump After <Pass> on <f> filtered out ***` for every pass on every other function (162,549 lines) and
  `... omitted because no change` for loops of every function (62,955). Only `-print-changed=quiet` stays small.
- My first progress check `pgrep -f 02-measure-print-modes` ran inside the ssh command line and matched itself
  ("running" although the script had finished), the trap the memory note warns about; I read the TSV instead.

### What I learned
- Printing, not optimizing, dominates: 27 s of opt become 4:41 with every pass printing a 1.2 MB function.
- `-print-changed=quiet` saves 2.6x bytes but only 1.5x time (opt still prints to compare); a huge function is changed
  by most passes. `-print-after-all` stays the default (every pass, uniform semantics); `--print changed` is an option.
- `PrintModulePass` (opt -S -o) also obeys `-filter-print-funcs` (found in Step 5).

### What was tricky to build
N/A

### What warrants a second pair of eyes
The loaded machine: these times can move by tens of percent with uu's load.

### What should be done in the future
N/A

### Code review instructions
`scripts/02-measure-print-modes.sh`.

### Technical details
Source digests: sqlite3.c `0c657666…ee52` (same on laptop and uu); quickjs.c `a00762d2…0d08`.

## Step 4: A generic archive format, remarks and pass summaries in tracearchive

The archive reader knew one layout. I added the capture format `trace-repl-capture/v1` beside it: a `manifest.json`
naming variants (one compiler run per target and level), each with streams of any phase name, a dialect per stream
(`llvm-new-pm` for opt, `llvm-legacy-pm` for llc, `generic` for another compiler whose index entries carry their own
`pass` and `function`), modules (`initial`, `final`, `assembly`) and remark files, every file with its SHA-256 and
length. `Open` takes a capture directory, its manifest.json, or a PicoCalc ticket; all 52-commit-era tests on the
ticket still pass.

### Prompt Context
**User prompt (verbatim):** see Step 1.
**Assistant interpretation:** Task 2 ("Archives of any capture must work ... Keep the archive format open to other
compilers' pass dumps") and the data side of the remarks and comparison tasks.
**Inferred user intent:** One reader for any capture, so CTK-014 can later put ctk-c's own pass dumps beside LLVM's.
**Commit (code):** see the commit after this entry.

### What I did
- `pkg/tracearchive/manifest.go`: `Manifest`, `VariantManifest`, `FileSpec`, `StreamManifest`, `Step`, dialect names.
- `archive.go`: `Open` dispatches to `openCapture` or `openTicket`; paths in a manifest must stay inside the capture;
  arbitrary phases (middle and backend first); `Event.Omitted` for `-print-changed` "omitted because no change"
  headers; `HeaderOf(dialect, line)`; `Phases`, `Variants`, `Format`, `Manifest`, `Variant`.
- `profiles.go`: the initial module is checked against the manifest digest; `Module(variant, kind)`.
- `remarks.go`: `ParseRemarks` (gopkg.in/yaml.v3 per `--- !Kind` document; message = concatenated argument values,
  as opt-viewer does), `FilterRemarks` (keep the documents of chosen functions without parsing the rest),
  `Archive.Remarks(variant, phase, filter)`, `CountRemarks`.
- `summary.go`: `FunctionTimeline(variant, phase, fn)`: for every print that contains the function (IR `define` with its
  `; Function Attrs:` comment line, or `# Machine code for function`), its lines, blocks, instructions, calls,
  intrinsics, vector instructions, MIR stack loads/stores and per-opcode counts, a body digest, `changed` against the
  previous print and the delta; `TotalsByPass`, `ComparePasses`, `PrintedFunctions`. Computed once per
  (variant, phase, function) and shared.
- Tests on a 128 KB fixture, `testdata/capture-sum` (written by `trace-repl capture` in Step 5 from the 17-line
  `testdata/sum.c`): format, verification, tamper/escape/future-format refusals, timelines, comparison, remarks, and
  a YAML remark parser test with quoted scalars and nested DebugLocs.

### Why
The JavaScript engine parses each print in goja; for a 1.2 MB print that is seconds, and a 145-print timeline does not
fit a 15 s cell. Summaries in Go make "what did each pass change in f" a sub-second question on any function.

### What worked
`GOWORK=off go test ./pkg/tracearchive/` ok (fixture) and with `TRACE_REPL_PICOCALC_ROOT` (ticket layout, unchanged
numbers, e.g. 4,133 events, 30,912,391 inflated bytes).

### What didn't work
- `go build`: `pkg/tracearchive/profiles.go:114:9: no new variables on left side of :=` (`digest` is a named
  result); renamed the local.
- `go vet`: `archive_test.go:180:61: too few values in struct literal of type indexEntry` after adding fields; the
  test now uses keyed fields.
- First backend summaries showed `slotindexes` removing 211 instructions and `stack-coloring` adding 68: after
  SlotIndexes the MIR printer prefixes lines with `16B\t`. Lines are now normalized before counting and hashing.
- `-print-changed` printed `PostOrderFunctionAttrsPass on (sum_squares)` while my digest said unchanged: the change
  was only in the attributes, which the printer shows in the `; Function Attrs:` comment above `define`. That line is
  now part of the function's text.

### What I learned
LLVM remark YAML is regular enough to split on `--- ` lines, which makes filtering 300,000 remarks cheap.

### What was tricky to build
Deciding what "changed" means: body text including the attribute comment, MIR without slot indexes.

### What warrants a second pair of eyes
`extractFunction` finds `@name(` on a `define` line by text search; a function whose name is a prefix of another
(`@f(` vs `@f2(`) is safe because of the `(`, but quoted names with escapes are only matched literally.

### What should be done in the future
A generic-dialect fixture once ctk-c emits dumps.

### Code review instructions
Start at `pkg/tracearchive/manifest.go`, then `openCapture` in `archive.go`, `summary.go`, `remarks.go`;
`go test ./pkg/tracearchive/`.

### Technical details
Fixture facts pinned by tests: x86_64-o2 middle has 118 events; LoopVectorizePass at ordinal 89 adds 29 instructions
(10 vector); SROAPass runs 4 times, changes the function twice, -19 instructions; wasm32-o2 has missed remarks
`VectorizationNotBeneficial` and `InterleavingNotBeneficial` where x86_64-o2 has `Vectorized`.

## Step 5: `trace-repl capture`, offline query commands, the JavaScript API for passes and remarks, the plug-in boundary

`trace-repl capture` now runs clang, opt and llc for every (target, level) and writes a verified capture; `functions`,
`passes`, `remarks` and `compare` answer questions from a capture without a server; sessions gain `fn.passes()`,
`fn.passTotals()`, `fn.stats()`, `fn.remarks()`, a working `run.remarks()`, `run.describe()`, `run.module()`,
`a.comparePasses()` and `a.compareRemarks()`. The PicoCalc globals moved behind a plug-in boundary and are absent
unless asked for. I installed an early static binary on uu as `~/ctk-uu/bin/trace-repl` so CTK-014 can use it, and
started the big-function captures there (Step 6).

### Prompt Context
**User prompt (verbatim):** see Step 1.
**Assistant interpretation:** Tasks 2-4: generic core with optional PicoCalc mounts, the capture command, remarks as
a queryable stream, comparisons of two captures.
**Inferred user intent:** Any C file or module, any target and level, queried the same way.
**Commit (code):** see the commit after this entry.

### What I did
- `pkg/tracecapture`: `Capture(ctx, Options)`. Per variant: clang `--target=T [-march=rv32imafc -mabi=ilp32f] -On
  -Xclang -disable-llvm-passes -fno-discard-value-names [-gline-tables-only] CFLAGS TARGET-CFLAGS -S -emit-llvm` (the
  flags of the original `02-passes.py`: the module carries what clang -On gives its pipeline, without `optnone`;
  `-O0 -Xclang -disable-O0-optnone` would drop TBAA and lifetime markers), `.ll`/`.bc` inputs through `opt -S
  -passes=verify`, several inputs through `llvm-link`; `opt -passes=default<On> [-debug-pass-manager]
  -print-after-all|-print-changed=quiet [-filter-print-funcs=F,...] -pass-remarks-output=... raw.ll -o final.bc`;
  `llvm-dis final.bc`; `llc -On -print-after-all [-filter-print-funcs] -pass-remarks-output=... final.bc -o final.s`
  (Os/Oz use llc -O2). Logs are streamed into gzip with a SHA-256 and a header index; remarks are filtered to the
  chosen functions; the manifest records the exact commands (work files relative, inputs as given), tool versions,
  times and peak RSS; the result is reopened and verified. Variants run in parallel with `--jobs`.
- `cmd/trace-repl/capture.go` (GlazeCommand; rows per variant) and `query.go` (`functions`, `passes`, `remarks`,
  `compare`, all GlazeCommands, so `--format json|csv|...` works).
- `pkg/traceapi/install.go` bridge methods and `query/65-passes-remarks-capture.js`; help topics `passes` and
  `remarks`; the help index now uses the mounted capture's own variant and function names.
- `pkg/traceplugin` (the `Plugin` interface: Name, Install, Info) and `pkg/picocalc` (compiler, rv32, hardware, simd).
  `serve --picocalc` installs it; `--device-study`/`--simd-study` imply it. Without it, `typeof compiler ===
  "undefined"`. `serve` also works outside a git work tree (the repository root falls back to the current directory).
- Tests: `pkg/tracecapture` (riscv32 at O1 and Os with `--print changed`, skipped without LLVM 18), `cmd/trace-repl`
  (serve the fixture without plugins; `splitShell`), `pkg/traceapi` (14 JS queries over the fixture).
- Early install on uu (see "What didn't work" for the build).

### Why
The plug-in boundary keeps the PicoCalc code runnable (its 25 examples, its tests) while a generic session has only
generic globals. Bitcode output from opt and per-target flags came from running the tool (below).

### What worked
- `trace-repl capture sum.c -f sum_squares -t x86_64 -t wasm32 -t riscv32 -O O2 -O O3 -j 3`: six variants, 117-121
  middle and 92-119 backend dumps each, 22-32 KB stored per variant, 0.15-0.25 s each.
- `passes`, `--by-pass`, `remarks`, `compare` on it, e.g. compare x86_64-o2 vs wasm32-o2: LoopVectorizePass,
  LoopLoadEliminationPass and TailCallElimPass change sum_squares on x86-64 only (wasm32 without simd128 does not
  vectorize; its remarks say VectorizationNotBeneficial).
- The old plan API works unchanged on a capture: `q.run(fn.timeline("middle").measure(loads).changes()...)` gives
  SROAPass -7 loads at ordinal 6 and LoopVectorizePass +2 at ordinal 89.
- `GOWORK=off go test ./...` ok; with `TRACE_REPL_PICOCALC_ROOT` ok (cmd 7.6 s, traceapi 99.5 s).

### What didn't work
- First capture: `llc-18: error: ... final.ll:22:56: error: use of undefined metadata '!5'`. opt's `-S -o final.ll`
  (PrintModulePass) obeys `-filter-print-funcs`, so the module llc got held one function and no metadata. opt now
  writes bitcode; llvm-dis makes the stored text.
- `-o capture-sum` (relative) failed: `error: unable to open output file 'capture-sum/work/x86_64-o2/input-0.ll'` (the
  tools run in the work directory); the output is made absolute.
- The fixture's IR named `/home/.../testdata/sum.c` (ModuleID, source_filename) and the work path of `final.bc`.
  The front end now runs in the caller's directory with the input as given (relative `--cflags` paths work too),
  and llvm-dis gets relative names.
- `--force` refused to replace a capture that failed before its manifest: `... exists and is not a capture (no
  manifest.json)`; a `.trace-repl-capture` marker now marks directories capture created.
- `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build`: `github.com/tree-sitter/tree-sitter-javascript/bindings/go: build
  constraints exclude all Go files` (go-go-goja's replsession imports jsparse, which uses tree-sitter through cgo). uu
  has glibc 2.35, the laptop 2.39, so a dynamic cgo binary is risky. Built statically instead:
  `CGO_ENABLED=1 go build -tags netgo,osusergo -ldflags '-linkmode external -extldflags "-static"'` (one linker
  warning about sqlite3's dlopen, which trace-repl never calls). `ssh manuel@uu.local '. ~/ctk-uu/env; trace-repl
  --help'` works.
- clang rejects `-mbulk-memory` for x86-64 (`unsupported option '-mbulk-memory' for target 'x86_64-unknown-linux-gnu'`),
  so one capture of both targets needed per-target flags: `--target-cflags 'wasm32=-mbulk-memory'`.

### What I learned
compiler-toolkit's clang reference build compiles with its own C library headers (`-nostdinc -isystem
apps/c/libc/include -isystem apps/c/include`); they also work for x86-64, so both targets of a capture see the same
headers.

### What was tricky to build
Keeping recorded commands reproducible but free of machine paths.

### What warrants a second pair of eyes
- `REMARK_PASSES` in the JS maps remark pass names to pipeline passes by hand; `forEvent` matches every run of a pass.
- The static build: `go-sqlite3` is linked (through glazed's help system) and warns about dlopen.

### What should be done in the future
Make go-go-goja's tree-sitter dependency optional so CGO_ENABLED=0 builds work.

### Code review instructions
`pkg/tracecapture/capture.go` (`captureVariant`), `cmd/trace-repl/query.go`, `query/65-passes-remarks-capture.js`,
`pkg/picocalc/picocalc.go`, `serve.go` (`newService`). Run `go test ./pkg/tracecapture/ ./cmd/... ./pkg/traceapi/`.

### Technical details
Plug-in decision (recorded in the design doc `design/01-plugin-boundary-and-capture-format.md`, Step 7): the PicoCalc
code stays in this repository as one plugin package rather than moving back to ds-js-os, because its tests and the 25
examples are the regression net of the query engine and would otherwise need a second module.
