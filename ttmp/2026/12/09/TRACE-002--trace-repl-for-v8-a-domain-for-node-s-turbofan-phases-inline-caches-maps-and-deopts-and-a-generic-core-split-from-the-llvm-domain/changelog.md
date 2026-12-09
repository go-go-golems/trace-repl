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
