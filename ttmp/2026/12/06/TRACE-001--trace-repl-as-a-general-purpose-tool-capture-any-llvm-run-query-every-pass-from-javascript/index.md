---
Title: 'trace-repl as a general-purpose tool: capture any LLVM run, query every pass from JavaScript'
Ticket: TRACE-001
Status: active
Topics:
    - llvm
    - compilers
    - tooling
DocType: index
Intent: long-term
Owners: []
RelatedFiles: []
ExternalSources: []
Summary: "trace-repl, moved to its own repository, captures any C file or LLVM module with every opt and llc pass printing and its remarks, and answers per-pass questions from the shell or JavaScript sessions; PicoCalc globals are a plugin."
LastUpdated: 2026-12-06T15:53:29.449737282-05:00
WhatFor: ""
WhenToUse: ""
---

# trace-repl as a general-purpose tool: capture any LLVM run, query every pass from JavaScript

## Overview

Done, apart from the follow-ups at the end of tasks.md. `trace-repl capture` writes a verified `trace-repl-capture/v1` directory. It compiles C or takes `.ll`/`.bc`, for x86_64, wasm32 and riscv32, at O1 to Oz, and records opt and llc with every pass printing, the pass manager's log and the remarks. `functions`, `passes`, `remarks` and `compare` answer from the shell. `serve` opens a capture for JavaScript sessions (`fn.passes()`, `fn.remarks()`, `a.comparePasses()`). The PicoCalc globals are a plugin, enabled by `serve --picocalc`.

- Start here: `trace-repl help trace-repl-capture`, and the repository README.
- Design: [design/01-plugin-boundary-and-capture-format.md](./design/01-plugin-boundary-and-capture-format.md).
- Diary: [log/01-diary-trace-repl-general-tool.md](./log/01-diary-trace-repl-general-tool.md). Step 6 has the sqlite3VdbeExec and JS_CallInternal measurements.
- Scripts:
  - 01: history import;
  - 02: print-mode measurements;
  - 03: big-function captures on uu.

## Key Links

- **Related Files**: See frontmatter RelatedFiles field
- **External Sources**: See frontmatter ExternalSources field

## Status

Current status: **active**

## Topics

- llvm
- compilers
- tooling

## Tasks

See [tasks.md](./tasks.md) for the current task list.

## Changelog

See [changelog.md](./changelog.md) for recent changes and decisions.

## Structure

- design/ - Architecture and design documents
- reference/ - Prompt packs, API contracts, context summaries
- playbooks/ - Command sequences and test procedures
- scripts/ - Temporary code and tooling
- various/ - Working notes and research
- archive/ - Deprecated or reference-only artifacts

## Goal

The user, 2026-12-06: "can you make a standalone repo for it under go-go-golems and install it? then a new ticket to
inspect our gaps with upstream llvm and whch optimizations would help or could be improved", and "so, one docmgr
ticket for making a general purpose tool, new repo, implementation, push. then, a new ticket for going over all our
work and benchmarks, and figuring out what to improve".

`trace-repl` began in `~/code/wesen/2026-10-20--ds-js-os/tools/trace-repl` (module `picocalc-trace`, Nov 2026): a Go
server with go-go-goja sessions that loads one archive of LLVM pass dumps (`-print-after-all` of `opt` and `llc`) and
answers queries such as "which pass changed this count, at which ordinal, from what to what". It was built around one
capture (the PicoCalc ray row) and a few PicoCalc-specific mounts (device timings, SIMD decisions, the Typed compiler
at a revision, an RV32 interpreter). This ticket makes it a general tool: capture any C file or LLVM module, at any
optimization level and target, and query it.

## What done looks like

- The code lives here (module `github.com/go-go-golems/trace-repl`), with its history if practical, building against
  published go-go-goja (no `replace`).
- `trace-repl capture`: runs clang/opt/llc (`-print-after-all`, `-debug-pass-manager`, optimization remarks) on C
  files or `.ll`, for chosen functions or all, at -O1/-O2/-O3, for x86-64, wasm32 and riscv32, and writes a verified
  archive; large functions (SQLite's `sqlite3VdbeExec`, QuickJS's `JS_CallInternal`) must work.
- The query engine is generic; the PicoCalc mounts are optional (or stay in ds-js-os, using this as a library).
- Optimization remarks (inlined, vectorized, unrolled, missed and why) are queryable alongside the IR timelines.
- Docs (help pages), examples, tests; the binary installed locally and on uu.local; pushed.
