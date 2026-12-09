# Changelog

## 2026-12-09

- Initial workspace created

## 2026-12-09

Design and implementation guide for a v8 domain beside a generic core split from the LLVM code, grounded in probe and mandel captures on node 22.23.5 and V8 12.4's logging sources; capture and join prototypes in scripts/ 01-05.

### Related Files

- /home/manuel/code/wesen/go-go-golems/trace-repl/ttmp/2026/12/09/TRACE-002--trace-repl-for-v8-a-domain-for-node-s-turbofan-phases-inline-caches-maps-and-deopts-and-a-generic-core-split-from-the-llvm-domain/design-doc/01-a-v8-domain-for-trace-repl-analysis-design-and-implementation-guide.md — The guide

## 2026-12-09

Uploaded the guide to reMarkable: /ai/2026/12/09/TRACE-002 (TRACE-002 V8 domain for trace-repl.pdf).

## 2026-12-09

Second revision of the guide after review: the snapshot seam (a stage's state is an LLVM print today), a file form of Ref and verification of files{}, tracks per IR and compile, a variant as one run of one program with capture --into, canonical function and site keys, a thin Go domain interface with core.domain in JavaScript (D5-D9), and a new phase 2 (the core query surface on LLVM). New design-doc 02: one query grammar for every domain (stages, nodes, sites, events; nested joins; params as controls; fragments; docs; diagnostics; cursors and notes).

### Related Files

- /home/manuel/code/wesen/go-go-golems/trace-repl-v8-design/ttmp/2026/12/09/TRACE-002--trace-repl-for-v8-a-domain-for-node-s-turbofan-phases-inline-caches-maps-and-deopts-and-a-generic-core-split-from-the-llvm-domain/design-doc/01-a-v8-domain-for-trace-repl-analysis-design-and-implementation-guide.md — The revised guide
- /home/manuel/code/wesen/go-go-golems/trace-repl-v8-design/ttmp/2026/12/09/TRACE-002--trace-repl-for-v8-a-domain-for-node-s-turbofan-phases-inline-caches-maps-and-deopts-and-a-generic-core-split-from-the-llvm-domain/design-doc/02-one-query-grammar-for-every-domain-the-unified-javascript-api.md — The unified query API

## 2026-12-09

Phase 1 (a71c6a6): tracedomain.Domain/Data; pkg/llvm owns LLVM's bridge methods and query/65; traceapi.Install composes domains; capture files{} verified in Verify and cited by FileRef; Archive.Compiler; tracearchive.Merge and capture --into/--domain. Example outputs byte-identical (fb083327…); summaries stay in tracearchive (diary Step 10).

### Related Files

- /home/manuel/code/wesen/go-go-golems/trace-repl-v8-design/pkg/llvm/domain.go — The llvm domain
- /home/manuel/code/wesen/go-go-golems/trace-repl-v8-design/pkg/tracearchive/files.go — Plain files and FileRef
- /home/manuel/code/wesen/go-go-golems/trace-repl-v8-design/pkg/tracedomain/domain.go — The domain boundary

## 2026-12-09

Phase 2 (4b8e936): the query grammar of design-doc 02 on the LLVM domain — nouns via core.domain, specs, nesting joins, row compare, q.nodes/q.count/q.metric, params and q.choose, fragments with fields, docs registry and q.complete, cursors and notes, one Proxy factory for diagnostics. Golden pairs hold; the seven existing examples are byte-identical; example 08 and the capture-sum-g fixture added (diary Step 11).

### Related Files

- /home/manuel/code/wesen/go-go-golems/trace-repl-v8-design/pkg/llvm/query/74-llvm-domain.js — The llvm domain's registration
- /home/manuel/code/wesen/go-go-golems/trace-repl-v8-design/pkg/traceapi/grammar_test.go — Golden pairs, diagnostics and registry tests
- /home/manuel/code/wesen/go-go-golems/trace-repl-v8-design/pkg/traceapi/query/45-domains-and-nouns.js — Domains and the four nouns

## 2026-12-09

Phase 3: the v8 domain on node 22.23.5. capture runs a JavaScript program under V8's tracing flags (one indexed stdout stream; v8.log, program output and Turbolizer JSON as verified files; --v8-flags last; --keep program). pkg/v8 joins it into sites (bytecode instructions), stages in three tracks, nodes placed at sites through origin chains (live nodes only), and six event kinds; the v8.v1 fragment and every diagnostic work as on LLVM. Golden queries on a 330 KB fixture, design-doc 02's examples as tests, help page trace-repl-v8 with seven examples checked against the fixture. Doc 01 §5.2/§8.3/§8.6 and doc 02 §3/§7/§8 updated as built; three open questions answered (inlined positions, Turboshaft origins, run's tagging does not allocate).

### Related Files

- /home/manuel/code/wesen/go-go-golems/trace-repl-v8-design/pkg/v8/model.go — Build: functions, sites, compiles, origin chains, stage records
- /home/manuel/code/wesen/go-go-golems/trace-repl-v8-design/pkg/v8/query/82-v8-domain.js — the v8 domain's registration with the grammar and the v8.v1 fragment
- /home/manuel/code/wesen/go-go-golems/trace-repl-v8-design/pkg/v8/query_test.go — design facts as golden queries on the fixture

## 2026-12-09

Phase 4: compiler-toolkit's apps/js writes ctk-stages/1 (CTK-JS-TRACE-REPL); pkg/ctk reads it as a third domain, capture --domain ctk adds it to a V8 capture, and the work list joins V8's feedback, TurboFan's nodes and our ops on bytecode sites (ec524ef, b59e9b1)

### Related Files

- /home/manuel/code/wesen/go-go-golems/trace-repl-v8-design/pkg/ctk/domain.go — the ctk domain

## 2026-12-09

Three guides replace the one PicoCalc-era user guide: trace-repl-user-guide (what every domain shares), trace-repl-llvm-guide (opt and llc, loop fragments, metrics, remarks, the PicoCalc workbench) and trace-repl-v8-guide (V8's pipeline on point, ending with the join against apps/js). pkg/doc's TestGuideCells runs every cell against the test captures. Pushed to main (4a0b29c, 18dfeb0); compiler-toolkit's apps/js/docs/trace-repl.md is on #55.

### Related Files

- /home/manuel/code/wesen/go-go-golems/trace-repl-v8-design/pkg/doc/09-trace-repl-v8-guide.md — the V8 guide
- /home/manuel/code/wesen/go-go-golems/trace-repl-v8-design/pkg/doc/guides_test.go — runs every guide cell against the test captures
