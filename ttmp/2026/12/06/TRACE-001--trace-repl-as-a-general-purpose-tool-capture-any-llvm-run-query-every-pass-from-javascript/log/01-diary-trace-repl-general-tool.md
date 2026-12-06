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

## Step 6: The two huge functions CTK-014 needs, captured on uu.local

I captured SQLite's `sqlite3VdbeExec` and QuickJS's `JS_CallInternal` for x86-64 and wasm32 at -O2 with the installed
binary on uu, using script 03, and then queried the captures there. Both captures work end to end: capture, verify,
`passes`, `compare`, `remarks` and `functions`. The first SQLite query showed that passes such as
`RequireAnalysisPass` "changed" the function, which was wrong; Step 7 fixes the digest.

### Prompt Context
**User prompt (verbatim):** see Step 1.
**Assistant interpretation:** Measure capture size and time for a huge function; CTK-014 needs these two early.
**Inferred user intent:** Prove the tool handles the functions the gap study is about, and hand those captures over.
**Commit (code):** 5c33053 — "trace-repl capture, offline passes/remarks/compare, the JS pass and remark API, and a
PicoCalc plugin boundary" (the binary that made the first two captures); the QuickJS capture used the Step 7 binary.

### What I did
- `. ~/ctk-uu/env; bash scripts/03-capture-big-functions.sh ~/trace-repl-work/big`, started with nohup on uu.
  It ran `sqlite-vdbe` (after-all), `sqlite-vdbe-changed` (`--print changed`) and `quickjs-call`.
- QuickJS failed (below). I added `ONLY=` and `QJS_CTK=` to script 03 and reran just that capture:
  `ONLY=quickjs-call bash ./03-capture-big-functions.sh ~/trace-repl-work/big`.
- Queried the captures on uu with `passes --by-pass`, `compare`, `remarks --summary` and `functions`.

### What worked
Results from script 03's `big.log` and `big2.log`, the `--format json` rows, and each manifest's steps. uu's load
average was 22 to 26 throughout, so the times are indicative only.

| Capture | Variant | middle dumps / bytes | backend dumps / bytes | remarks kept | stored | opt s | llc s |
| --- | --- | --- | --- | --- | --- | --- | --- |
| sqlite-vdbe | x86_64-o2 | 1,880 / 208,782,397 | 269 / 157,865,752 | 20,821 | 56,480,529 | 233.9 | 214.2 |
| sqlite-vdbe | wasm32-o2 | 1,830 / 205,001,148 | 238 / 124,782,518 | 20,807 | 51,719,960 | 221.8 | 178.7 |
| sqlite-vdbe-changed | x86_64-o2 | 154 / 113,449,023 | 269 / 157,865,752 | 20,821 | 42,569,573 | 283.8 | 225.2 |
| sqlite-vdbe-changed | wasm32-o2 | 146 / 110,325,915 | 238 / 124,782,518 | 20,807 | 37,997,727 | 221.7 | 194.6 |
| quickjs-call | x86_64-o2 | 384 / 101,005,283 | 157 / 84,069,942 | 8,746 | 25,399,194 | 133.6 | 112.4 |
| quickjs-call | wasm32-o2 | 1,588 / 220,909,443 | 190 / 114,096,181 | 19,528 | 43,849,750 | 268.8 | 127.8 |

Whole runs (`/usr/bin/time -v`, both variants in parallel with `-j 2`):
- `sqlite-vdbe`: wall 7:59.52, maxRSS 1,637,096 KiB, 104M on disk.
- `sqlite-vdbe-changed`: wall 8:59.94, maxRSS 1,027,432 KiB, 77M.
- `quickjs-call`: wall 6:55.02, maxRSS 886,252 KiB, 67M.

The front end took 1.4 to 3.6 s. opt peaked at about 196 MB and llc at 372 MB (wasm32) or 163 MB (x86-64), so the
largest process is trace-repl's own final verification.

Remarks kept are the chosen function's, out of what opt wrote for the whole file: SQLite x86-64 middle 18,446 of
298,318; QuickJS wasm32 middle 17,620 of 181,622.

Queries on uu, against the 209 MB stream:
- `passes --by-pass`: 5.57 s, 976 MB.
- `passes` (per print): 6.67 s.
- `compare` x86_64-o2 vs wasm32-o2: 11.60 s, 1.06 GB.
- `functions -a sqlite-vdbe-changed`: 14.83 s.
- `functions -a quickjs-call`: 21.21 s.
- `compare -a quickjs-call`: 6.14 s.

The two SQLite captures end at the same final function: `functions` reports 12,210 instructions and 2,032 blocks on
x86-64, and 11,825 and 2,050 on wasm32, in both print modes. `compare` on SQLite shows LoopVectorizePass (+165),
LoopLoadEliminationPass and SLPVectorizerPass acting on x86-64 only. On QuickJS, `JS_CallInternal` ends at 6,478
instructions on x86-64 and 9,873 on wasm32, and is printed 103 and 189 times.

### What didn't work
- QuickJS with compiler-toolkit's headers from `~/ctk-uu/realworld`:
  `quickjs.c:31:10: fatal error: 'sys/time.h' file not found`. That checkout's C library has only `sys/stat.h` and
  `sys/types.h`; the `~/ctk-uu/quickjs` checkout also has `sys/time.h`, `ioctl.h` and `wait.h`. Script 03 now takes
  QuickJS's headers from `QJS_CTK` (default `~/ctk-uu/quickjs`).
- Script 03 as first written passed `-DCONFIG_VERSION=\"2026-06-04\"` inside `--cflags "..."`. capture's shell
  splitting would have removed those quotes, so it now escapes them once more. The QuickJS front end then compiled.
- `--print changed` did not make opt faster (283.8 s vs 233.9 s on x86-64, under load): opt prints the function
  after every pass anyway to compare. Only the stream shrinks (1.8 times).
- The first `passes --by-pass` showed `RequireAnalysisPass<...ShouldNotRunFunctionPassesAnalysis...>` 2/2 changed,
  `InvalidateAnalysisPass` 1/1, `InferFunctionAttrsPass`, `LowerExpectIntrinsicPass`, `CalledValuePropagationPass`
  and `CoroElidePass` (+6) as changing `sqlite3VdbeExec`. This is Step 7.

### What I learned
- On QuickJS the targets differ much more than on SQLite: wasm32 prints `JS_CallInternal` 1,588 times (most of them
  loop fragments) against 384 on x86-64. CTK-014 should explain this. A plausible but unchecked cause is QuickJS's
  32-bit value representation (NaN boxing on 32-bit pointers).
- `--print changed` for llc is not wired: llc always prints after all passes.

### What was tricky to build
Starting the runs on uu without waiting on them through self-matching `pgrep`. The script writes `big.log` and
`big2.log`, and I read those files.

### What warrants a second pair of eyes
`functions` reports `changedBy` 81 of 147 prints for SQLite x86-64 under after-all, and 75 of 77 under changed. The
final functions agree, but the two counts are not expected to match, because of loop folding and module prints. I
did not reconcile them pass by pass.

### What should be done in the future
- Wire `--print changed` to llc and check that `llvm-legacy-pm` headers parse under it.
- Copy the three captures where CTK-014 can read them. They are on uu at `~/trace-repl-work/big/{sqlite-vdbe,
  sqlite-vdbe-changed,quickjs-call}`, and they are not committed (third-party code, 67 to 104 MB).

### Code review instructions
`scripts/03-capture-big-functions.sh`; rerun one capture with `ONLY=quickjs-call` on uu after `. ~/ctk-uu/env`.

### Technical details
Source digests, from `sources.sha256`:
- sqlite3.c 3.54.1: `0c657666d819f261cc4007526ad57e1669de9949df7a8ea847aa284a2bf0ee52`
- quickjs.c 2026-06-04: `a00762d2eee42316cecbc9c15efc4549b715ec500461845cd91b2a6c38190d08`

## Step 7: What counts as a change: the printer's numbering, loop fragments, and `--module-scope`

The spurious changes from Step 6 came from the IR printer, not from the passes. A module print numbers metadata and
attribute groups module-wide (`!1234`, `#7`), while a function print numbers them from zero (`!5`, `#0`), so every
switch between the two looked like a change. The body digest now renames `!N` and `#N` in order of first appearance.
After that, the only spurious entry left on SQLite was `CoroElidePass` (+3, twice). It inherits the change of the
`LICMPass` runs that printed only loop fragments before it. Such steps now name those loop passes, and `--module-scope`
captures attribute them exactly.

### Prompt Context
**User prompt (verbatim):** see Step 1.
**Assistant interpretation:** "What did each pass change" must not report printer artefacts as changes.
**Inferred user intent:** Trustworthy per-pass attribution for the gap study.
**Commit (code):** see Step 8 (committed together).

### What I did
- `summary.go`:
  - `canonicalNumbers()` applies to IR lines before hashing.
  - `PassStep.LoopPasses` and `PassStep.LoopEvents` collect loop-fragment prints (`isLoopFragment`: `; Preheader:` or
    `; Loop:` and no `define`) between two whole prints.
  - `PassTotal.Mixed` counts the changed runs that include loop passes.
- CLI: `passes` has an `alsoLoopPasses` column; `--by-pass` has `mixed`.
- JavaScript: `fn.passes()` rows have `loopPasses`. The `passes` help topic explains both.
- `capture --module-scope` adds opt's `-print-module-scope`.
- Tests: `TestBodyDigestIgnoresPrinterNumbering` (renumbered metadata keeps the digest; different sharing changes
  it) and `TestLoopPassesFoldIntoTheNextPrint` (the fixture's ordinal 43, SimplifyCFGPass, lists LoopRotatePass and
  LICMPass; SimplifyCFGPass totals are mixed).

### What worked
- On uu, after reinstalling, `passes --by-pass` on sqlite-vdbe no longer lists `RequireAnalysisPass`,
  `InvalidateAnalysisPass`, `InferFunctionAttrsPass`, `LowerExpectIntrinsicPass` or `CalledValuePropagationPass`.
  `CoroElidePass` is the one row left (`| CoroElidePass | 2 | 2 | 6 |`), and the per-print rows show
  `| 803 | CoroElidePass | 12135 | 3 | 0 | LICMPass |` and the same at 1616.
- With `--module-scope` on the fixture (laptop, not timed), `LoopRotatePass` shows +3 at ordinal 40 and the next
  `SimplifyCFGPass` (43) shows -3, with no loop passes listed. Without it, ordinal 43 showed 0 net and listed
  `LoopInstSimplifyPass,LoopSimplifyCFGPass,LICMPass,LoopRotatePass,SimpleLoopUnswitchPass`.
- The fixture's pinned facts (SROA -19, LoopVectorize +29, 118/119 events) are unchanged.

### What didn't work
`opt-18 ... -print-module-scope -filter-print-funcs=sum_squares` printed 253 `define` lines for 117 dumps. That is the
whole module each time: opt 18 ignores the function filter under module scope. So `--module-scope` is for small
inputs only, and the help says so.

### What I learned
`GlobalOptPass` really does change `sum_squares`: the diff of the two prints shows `local_unnamed_addr` added and
`call fastcc i32 @square`. It is a genuine change with no count delta, so it stays.

### What was tricky to build
Distinguishing a loop fragment from a print of another function with `-filter-print-funcs`: fragments have
`; Preheader:` or `; Loop:` and never a `define` line.

### What warrants a second pair of eyes
- The canonical renaming is per function text. Two prints that differ only in which metadata node a load references,
  but where the nodes have the same first-appearance order, hash the same. The test covers sharing (`!12 !12` vs
  `!12 !13`), but not a swap of two distinct nodes' contents. The node contents are module-level and not part of the
  function text anyway.
- `isLoopFragment` relies on the new-PM printer's comments.

### What should be done in the future
A capture mode that runs `--module-scope` only for loop passes is not possible with opt flags. An alternative is to
reconstruct the function by splicing loop fragments into the last whole print.

### Code review instructions
`pkg/tracearchive/summary.go` (`canonicalNumbers`, `functionTimeline`, `isLoopFragment`), `capture_test.go` (two new
tests).

### Technical details
On uu, `passes --by-pass` on the SQLite capture took 5.57 s before and 5.79 s after the canonicalization.

## Step 8: Documentation, examples, the design doc, lint

This step turned the help pages and the README into documentation for a general tool. It added seven example scripts
for a capture of your own, moved the 25 PicoCalc scripts to `examples/picocalc/`, and wrote the design doc on the
plug-in boundary and the capture format.

### Prompt Context
**User prompt (verbatim):** see Step 1.
**Assistant interpretation:** Help pages, README and examples, with a quick start: capture a C file, serve it, ask
what each pass changed in a function.
**Inferred user intent:** Someone who has never seen the PicoCalc work can use the tool from its help.
**Commit (code):** 660b977 — "Per-pass changes ignore printer numbering and name loop-fragment passes; capture docs,
examples and design doc" (also Step 7).

### What I did
- New help page `pkg/doc/05-trace-repl-capture.md` (slug `trace-repl-capture`):
  - a quick start;
  - every capture option;
  - the huge-function measurements of Step 6;
  - the shell queries and the JavaScript members;
  - the format;
  - the seven example scripts with outputs from the committed fixture;
  - troubleshooting.
- `doc_test.go` has the new slug and `TestCapturePageQuotesEveryScript`.
- `04-trace-repl-cli-and-http.md`:
  - the capture and offline query commands with their flags;
  - `--picocalc`;
  - `--archive` for a capture;
  - the `compiler is not defined` row.
- `03-trace-repl-js-api.md`:
  - `fn.passes`, `passTotals`, `stats`, `remarks`;
  - `run.remarks()` list, summary and plans, `run.describe`, `run.module`;
  - `a.comparePasses`, `compareRemarks`, `manifest`;
  - the globals table marks the PicoCalc ones as `serve --picocalc`.
- `02-trace-repl-query-examples.md`: paths `examples/picocalc/`, and how to start the service with `--picocalc
  --repo`.
- `examples/capture/`: `sum.c`, seven scripts, and `run-all.sh` (captures `sum.c` unless given a capture, serves it on
  a random port, runs the scripts).
- `git mv examples/{NN-*.js,run-all.sh,gen-doc.py} examples/picocalc/`; fixed paths in `gen-doc.py` (repo root,
  destination `pkg/doc/`) and `run-all.sh`.
- README rewritten: install, quick start, large functions, the five pages, layout, development. The PicoCalc material
  is kept under "The PicoCalc workbench", with `go run ./tools/trace-repl` replaced by `trace-repl` and the links into
  ds-js-os replaced by paths.
- Design doc `design/01-plugin-boundary-and-capture-format.md`, created with `docmgr doc add` and related to five
  files.
- The capture command's long help: `default<On>` and `<target>-<level>` in backticks, and examples indented four
  spaces so they render as code.

### What worked
- `TRACE_REPL=$S/trace-repl examples/picocalc/run-all.sh --addr 127.0.0.1:3893` against `serve --picocalc --archive
  <ds-js-os>/ttmp/.../PICOCALC-ROW-IR--... --repo <ds-js-os>`: 25 `ok`.
- `examples/capture/run-all.sh pkg/tracearchive/testdata/capture-sum` with `SHOW=1`: 7 `ok`. The page quotes these
  outputs, abridged where marked.
- `TRACE_REPL_PICOCALC_ROOT=<ds-js-os> GOWORK=off go test -count=1 -p 4 ./...`: all packages ok (traceapi 69.6 s).
- `GOWORK=off go vet ./...`, `make logcopter-check` and `make glazed-lint` (after the suppression below) pass.

### What didn't work
- Regenerating the PicoCalc examples page with `gen-doc.py` changed values that differ on every run:
  `hostCompileMs`, the worktree digest, saved bytes, session id and `repoHead`. I reverted the regeneration and
  changed only the paths and the start instructions by hand. The scripts' outputs otherwise matched.
- `make glazed-lint`: `cmd/trace-repl/main.go:162:15: define CLI flags with cmds.WithFlags(fields.New(...)) instead
  of raw Cobra/pflag/flag APIs`. This is the imported `eval --arg` StringArray, which must keep JSON with commas
  intact. Added `//glazedclilint:ignore --arg values are JSON; a Glazed string list would split them on commas`.
- `./.bin/golangci-lint run --concurrency 4 ./...`: 50 issues (errcheck 28, nonamedreturns 9, predeclared 6,
  exhaustive 4, staticcheck 3). At 5c33053 there were already 49, many from the imported code (the template's strict
  config). I did not fix them in this ticket.
- I wrote "checked: same pass sequence" about clang and opt in the design doc before checking. I checked before
  committing: `clang-18 -O2 -mllvm -print-pipeline-passes` and `opt-18 -passes='default<O2>' -print-pipeline-passes`
  differ by clang's `declare-to-assign` and opt's final `verify`. The doc now says exactly that.

### What I learned
Glazed's help renderer drops `<...>` as HTML and reflows two-space-indented lines. Four spaces make a code block.

### What was tricky to build
Writing capture examples whose outputs are stable. They read the committed fixture, so the quoted outputs stay true.

### What warrants a second pair of eyes
The PicoCalc example page's quoted outputs are from the original ds-js-os run, not from this repository's binary.
They matched except the run-specific fields listed above.

### What should be done in the future
Clean up the golangci-lint findings, then make `make lint` part of CI.

### Code review instructions
`trace-repl help trace-repl-capture`, `README.md`, `examples/capture/run-all.sh`, the design doc.

### Technical details
N/A

## Step 9: Installed locally and on uu, pushed

The final binary is installed in `~/go/bin` on the laptop and as a static build in `~/ctk-uu/bin` on uu, and main is
pushed to both remotes.

### Evidence and commits
- `git push origin main` and `git push wesen main`: `5c33053..660b977  main -> main` on both.
- `GOWORK=off go install ./cmd/trace-repl`; `command -v trace-repl` → `/home/manuel/go/bin/trace-repl`.
  `trace-repl help trace-repl-capture` renders.
- Static build (`CGO_ENABLED=1 go build -tags netgo,osusergo -ldflags '-linkmode external -extldflags "-static"'`,
  one dlopen linker warning) copied by scp to `~/ctk-uu/bin/trace-repl`, SHA-256 prefix `7e398b3ffbef1248` on both
  machines. `ssh manuel@uu.local '. ~/ctk-uu/env; command -v trace-repl; trace-repl --help'` prints
  `/home/manuel/ctk-uu/bin/trace-repl` and the root help.
- With the installed binary, `examples/capture/run-all.sh` (fresh capture of `sum.c`) prints 7 `ok`. `capture sum.c
  -f sum_squares -t riscv32 -O Os` gives `riscv32-os`, 115 middle and 112 backend dumps, 8 remarks.
- `run-all.sh` now discards the capture's table, which had appeared before the first `ok` line.

### Noteworthy decisions or failures
The three big captures stay on uu (`~/trace-repl-work/big/`) and are not committed: third-party code, 67 to 104 MB.

### Remaining requirements and next action
The open items are in tasks.md:
- the golangci-lint findings;
- llc under `--print changed`;
- a CGO_ENABLED=0 build;
- an archiver for another compiler.

CTK-014 can read the captures on uu with `trace-repl passes|compare|remarks -a ~/trace-repl-work/big/<capture>`.
