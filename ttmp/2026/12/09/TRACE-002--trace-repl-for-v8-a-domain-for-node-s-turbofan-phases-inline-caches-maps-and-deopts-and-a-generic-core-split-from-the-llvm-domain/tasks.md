# Tasks

## TODO
- [x] Survey trace-repl's architecture (packages, capture format, query side, plugins) <!-- t:4xj6 -->
- [x] Reproduce the V8 probe on node 22.23.5 and document every record from V8 12.4 sources <!-- t:zu8u -->
- [x] Capture mandel and verify the IC, deopt, TurboFan-origin and compiler-toolkit bytecode joins <!-- t:9vzd -->
- [x] Write the analysis, design and implementation guide <!-- t:l6lf -->
- [x] Upload the guide to reMarkable <!-- t:vd6m -->
- [x] Revise the guide (snapshot seam, file refs, tracks, variants as runs, canonical keys) and write design-doc 02, the unified query API <!-- t:bmi7 -->
- [x] Phase 1: split the generic core from the LLVM domain with no behaviour change (a71c6a6; summaries stay in tracearchive, see diary Step 10) <!-- t:fosf -->
- [x] Phase 2: the core query surface of design-doc 02, on LLVM, with golden pairs against the legacy names (4b8e936; diary Step 11) <!-- t:zxoy -->
- [x] Phase 3: the v8 domain on node 22.23.5 (a9cc977, f79464b, 4c30702; diary Step 12) <!-- t:jdlf -->
- [x] Phase 4: the ctk domain and joins with compiler-toolkit (ec524ef, b59e9b1; compiler-toolkit CTK-JS-TRACE-REPL a36b576..0223a36; diary Step 14) <!-- t:1ghd -->
- [ ] Phase 5: d8 from source, only if phase 3 shows gaps (not started) <!-- t:ha7c -->
