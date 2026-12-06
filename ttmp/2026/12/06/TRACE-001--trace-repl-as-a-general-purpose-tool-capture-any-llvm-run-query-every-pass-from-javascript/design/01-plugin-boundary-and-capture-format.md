---
Title: Plugin boundary and capture format
Ticket: TRACE-001
Status: active
Topics:
    - llvm
    - compilers
    - tooling
DocType: design
Intent: long-term
Owners: []
RelatedFiles:
    - Path: repo://pkg/picocalc/picocalc.go
      Note: The PicoCalc plugin
    - Path: repo://pkg/tracearchive/manifest.go
      Note: The capture manifest types
    - Path: repo://pkg/tracearchive/summary.go
      Note: Per-pass summaries, digest canonicalization, loop passes
    - Path: repo://pkg/tracecapture/capture.go
      Note: The capture command's engine
    - Path: repo://pkg/traceplugin/plugin.go
      Note: The plugin interface
ExternalSources: []
Summary: Why the PicoCalc workbench is a plugin inside this repository, what the trace-repl-capture/v1 format records, and the choices behind capture (print modes, bitcode, filtering, verification).
LastUpdated: 2026-12-06T16:56:06.258728574-05:00
WhatFor: Reviewing or extending the capture format, the capture command, or the plugin interface.
WhenToUse: Before adding another compiler's dumps, another plugin, or changing what capture records.
---

# Plugin boundary and capture format

trace-repl began as a tool of one repository (ds-js-os) and one capture (the PicoCalc ray tracer's `row`, `PICOCALC-ROW-IR`). This ticket made it a general tool: any C file or LLVM module can be captured, and any capture can be queried. Two design questions followed. Where does the PicoCalc-specific code go? And what must a capture record so that every later question can be answered from it and checked? This document records both answers and the reasons for them.

## 1. The plugin boundary

### What was PicoCalc-specific

The session globals fall into two groups:

| Generic (every capture) | PicoCalc only |
| --- | --- |
| `q` and `a`: the plan engine, timelines, metrics, states, comparisons | `compiler`: the Typed compiler loaded at a git revision of ds-js-os |
| `profiles`: dynamic totals, when a capture has them | `rv32`: the native RV32 interpreter of that compiler's output |
| `repo`, `mounts`, `results`, `stats` | `hardware`: ESP32-P4 timings from the `PICOCALC-PIE-LOOPS` ticket |
| | `simd`: SIMD decisions and per-PC traces (`p4-simd-evidence-v1`) |

The second group reads files at fixed paths in ds-js-os (`compiler/typed/*.js`, `bench/host/rv32-interp.js`) or study formats that only that repository produces.

### The choice: one plugin package in this repository

`pkg/traceplugin` defines the boundary:

```go
type Plugin interface {
    Name() string
    Install(vm *goja.Runtime) error   // binds the plugin's globals in one session VM
    Info() map[string]any             // what it mounted, for GET /info and a.describe()
}
```

`pkg/picocalc` implements it with the four PicoCalc globals. `serve --picocalc` installs it; `--device-study` and `--simd-study` imply it. Without the flag the globals are not defined, `info` reports `plugins: []`, and `serve` needs no git repository (`--repo` falls back to the current directory).

The alternatives were:

1. **Move the PicoCalc code back to ds-js-os** and import trace-repl as a library there. Rejected for now. The PicoCalc tests and the 25 example scripts exercise most of the query engine: renames, MIR properties, profiles, joins and jobs. They are its regression net, and moving them out would leave this repository with a much thinner one. It would also need a second module and binary in ds-js-os, which must stay read-only for this ticket.
2. **Keep the globals always installed**, as before. Rejected, because on a plain capture they would fail at first use with confusing errors about missing ds-js-os files, and `q.help()` would advertise them.
3. **Go plugins (`plugin.Open`) or a subprocess protocol.** Rejected: neither is needed for one in-tree plugin, and Go plugins are fragile across builds.

The tests keep both paths covered. The PicoCalc tests skip unless `TRACE_REPL_PICOCALC_ROOT` names a ds-js-os checkout (`internal/picocalc`). `TestServeACaptureWithoutPlugins` serves the small fixture with no plugin and checks that `compiler` is undefined.

### What a new plugin needs

A plugin is a package with a constructor that verifies its inputs before `serve` listens, plus the three methods above. `cmd/trace-repl/serve.go` decides when to construct it, from flags. Its JavaScript should report missing inputs with the session's error statuses (`unavailable` with a reason), as `hardware` and `simd` do.

## 2. The capture format: `trace-repl-capture/v1`

### Requirements

- **Verifiable.** Every number a session reports must cite bytes whose digest the manifest records. A damaged capture must fail when it is opened, not after its numbers have been quoted.
- **Reproducible.** The capture records the exact commands, tool versions and input digests, so someone else can make the same capture.
- **Free of machine paths.** Captures are shared and fixtures are committed, so they must not contain home directories.
- **Open to other compilers.** A GCC or Cranelift dump should fit beside LLVM's without a new format.
- **Large functions.** A single `sqlite3VdbeExec` print is 1.2 MB, and opt prints it about 1,900 times.

### Layout

```text
manifest.json                      {format, name, title, created, producer, variants: {NAME: VariantManifest}}
<variant>/initial.ll.gz            the module given to opt
<variant>/final.ll.gz              opt's output, disassembled
<variant>/final.s.gz               llc's assembly
<variant>/middle.log.gz            opt's stderr
<variant>/middle.index.json.gz     [{offset, header}] per "IR Dump After" line
<variant>/backend.log.gz, backend.index.json.gz
<variant>/middle-remarks.yaml.gz, backend-remarks.yaml.gz
```

A `VariantManifest` holds compiler, target, level, printed functions and print mode. It also holds the inputs (path as given, SHA-256), the tools (path and `--version` line), and the steps (name, command relative to the work directory, seconds, peak RSS). Finally it lists the files: every stream, module and remarks file, with its path, SHA-256 of the gzip file, uncompressed byte count, and (for streams) dialect and dump count.

`tracearchive.Open` refuses a path that leaves the capture and refuses an unknown format version. It inflates every stream, checks its digest and length, and checks that every index entry points at a line that is exactly its header.

### Dialects

| Dialect | Header | Pass and scope |
| --- | --- | --- |
| `llvm-new-pm` | `; *** IR Dump After SROAPass on sum_squares ***` | `SROAPass`, function / loop / CGSCC / module scope from the "on" part |
| `llvm-legacy-pm` | `# *** IR Dump After Machine Instruction Scheduler (machine-scheduler) ***:` | the id in parentheses |
| `generic` | anything | each index entry carries `pass` and optionally `function` |

The generic dialect is the opening for other compilers. Their archiver writes the stream and an index that names each dump's pass and function. Pass summaries, timelines and comparisons then work unchanged, but IR measurement needs a measurer for that compiler's text, since `measureIR` and `measureMIR` are LLVM's.

### Choices inside `capture`

1. **The front end runs with `-Xclang -disable-llvm-passes` at the chosen `-O` level.** This gives opt the same IR that `clang -O2` gives its own pipeline: TBAA, lifetime markers and no `optnone`. `-O0 -Xclang -disable-O0-optnone` would give different IR.
2. **opt runs `-passes=default<On>`**, the pipeline clang runs. I checked this with `-print-pipeline-passes` on `sum.c` at -O2 (clang 18.1.3). The two differ in two places. clang adds `declare-to-assign`, which is debug-info assignment tracking and has nothing to do without `-g`. opt appends a final `verify`.
3. **opt writes bitcode, and llvm-dis makes the text.** opt's textual output obeys `-filter-print-funcs` and dropped every other function, which made llc fail with `use of undefined metadata '!5'`.
4. **`-print-after-all` by default, and `--print changed` as an option.** Measured on `sqlite3VdbeExec` (x86-64, -O2, uu.local), opt's output with `-debug-pass-manager` was 208.8 MB for after-all and 113.4 MB for changed (154 prints instead of 1,880). Plain `-print-changed` writes a line for every pass on every other function ("omitted because no change", "filtered out"): 225,658 header lines. It is unusable, so `changed` means `-print-changed=quiet`. After-all stays the default because a pass that ran and did nothing is evidence too, and because only after-all gives every pass an ordinal. `--print` applies to opt; llc always prints after all passes.
5. **Remarks are filtered to the printed functions** (`FilterRemarks` keeps whole YAML documents). opt writes about 300,000 remarks for the SQLite amalgamation (93 MB), of which about 18,500 concern `sqlite3VdbeExec`. `--all-remarks` keeps them all.
6. **Commands are recorded relative to the work directory, and inputs as given.** The front end runs in the caller's directory, so relative `-I` paths work and no absolute path enters the IR's `source_filename`.
7. **The capture is reopened and verified before `capture` reports success.** A `.trace-repl-capture` marker lets `--force` replace a failed attempt without ever deleting a directory that capture did not create.

### Per-pass summaries

`tracearchive.FunctionTimeline` extracts the function from each print: its `define` up to the closing brace, with the preceding `; Function Attrs:` line, or the MIR `# Machine code for function` block. It measures instructions, blocks, calls, intrinsics, vector values and per-opcode counts, and a body digest. A pass "changed" the function when the digest differs from the previous print's. The digest ignores three things that are not changes:

- MIR slot indexes (`16B\t`), which `slotindexes` renumbers;
- the printer's numbering of metadata (`!12`) and attribute groups (`#3`). These are numbered module-wide in a module print and per function in a function print, so without canonicalization every switch between module and function prints looked like a change (`RequireAnalysisPass`, `InvalidateAnalysisPass`, `InferFunctionAttrsPass` on sqlite).

It does see attribute changes, through the `; Function Attrs:` line (`PostOrderFunctionAttrsPass` adding `nofree`).

New-PM loop passes print only the loop they ran on, with no `define`. Their changes therefore appear at the function's next whole print. That step lists them in `LoopPasses`, and `TotalsByPass` counts such runs as `Mixed`. `capture --module-scope` (`-print-module-scope`) makes loop passes print whole functions and attributes their changes exactly. opt 18 then prints the whole module and ignores `-filter-print-funcs`, so it is for small reproducers only.

## 3. What is not done

- llc honours `--print after-all` only.
- Captures of GCC or another compiler: the format has the `generic` dialect, but no archiver writes it yet.
- A `CGO_ENABLED=0` build: go-go-goja's `jsparse` pulls in tree-sitter through cgo; the uu binary is a static cgo build.
- JavaScript plans that parse prints (`timeline().measure()`) are slow on million-byte functions. The Go summaries are what makes huge functions practical.
