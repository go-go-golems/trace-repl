# Tasks

- [x] Import tools/trace-repl from ds-js-os with its history (git filter-repo in a scratch clone, script 01); module `github.com/go-go-golems/trace-repl`; published go-go-goja v0.10.7, no replace
- [x] Builds, tests pass in this repo (PicoCalc tests with `TRACE_REPL_PICOCALC_ROOT`); docs and examples run (25 PicoCalc scripts against the ROW-IR archive, 7 capture scripts against the fixture)
- [x] Generic core: `trace-repl-capture/v1` archives of any capture (dialects llvm-new-pm, llvm-legacy-pm, generic); PicoCalc mounts behind `serve --picocalc` (`pkg/traceplugin`, `pkg/picocalc`); design doc 01
- [x] `trace-repl capture` for C and .ll/.bc: opt/llc -print-after-all (or opt -print-changed=quiet), -debug-pass-manager, remarks; targets x86_64, wasm32, riscv32 (rv32imafc/ilp32f) or a triple; O1/O2/O3/Os/Oz; per-function filter; `--module-scope`
- [x] Large functions measured on uu: sqlite3VdbeExec and JS_CallInternal, x86-64 and wasm32 (diary Step 6)
- [x] Optimization remarks as a queryable stream (`remarks` command, `run.remarks()`, `fn.remarks()`)
- [x] Compare two variants or two captures (`compare`, `a.comparePasses`, `a.compareRemarks`)
- [x] Per-pass function summaries (`passes`, `fn.passes()`), with the printer's numbering ignored and loop-fragment passes named
- [x] Help pages, README, examples
- [x] Installed locally (~/go/bin) and on uu (~/ctk-uu/bin, static build); pushed to origin and wesen
- [ ] golangci-lint findings (50, most inherited from the import); then lint in CI
- [ ] llc under `--print changed`
- [ ] Make go-go-goja's tree-sitter optional so CGO_ENABLED=0 builds work
- [ ] An archiver for another compiler (GCC) writing the generic dialect
