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
