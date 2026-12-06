# Changelog

## 2026-12-06

- Initial workspace created

- Imported tools/trace-repl from ds-js-os with history (2404752); cmd/ + pkg/ layout and published go-go-goja (4fea228)
- tracearchive: generic capture format trace-repl-capture/v1, remarks, per-pass function summaries (dcdd5e8)
- `trace-repl capture`, offline `functions`/`passes`/`remarks`/`compare`, JS pass and remark API, PicoCalc plugin behind `serve --picocalc` (5c33053)
- sqlite3VdbeExec and JS_CallInternal captured on uu (x86-64, wasm32, O2): 52-56 MB and 25-44 MB stored per variant, 7-9 min per capture
- Body digests ignore the printer's !N/#N numbering; loop-fragment passes are named on the next whole print; `capture --module-scope`
- Help page trace-repl-capture, README quick start, examples/capture, PicoCalc examples moved to examples/picocalc, design doc 01
