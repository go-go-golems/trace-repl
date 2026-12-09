# trace-repl

`trace-repl` captures LLVM runs and answers questions about every optimization pass, from the shell or from JavaScript sessions. `trace-repl capture` compiles a C file or takes an LLVM module, runs clang's `-O1` to `-Oz` pipeline with every pass printing, and records the pass dumps, the pass manager's log and the optimization remarks for each target. The other commands answer from that capture:

- what each pass did to a function: instructions, blocks, calls and opcodes added or removed;
- which remarks it left: inlined, vectorized, not vectorized and why;
- how two targets, two levels or two versions of a source differ, pass by pass.

It reads V8 the same way: `trace-repl capture program.js` runs a JavaScript program once under node 22.23.5 with V8's tracing flags, and the same query grammar asks what TurboFan did in each phase, which bytecode instruction each graph node came from, what the inline caches saw and why code deoptimized (`trace-repl help trace-repl-v8`). A third domain reads compiler-toolkit's `apps/js`, which compiles the same bytecode: `trace-repl capture program.js --domain ctk --ctk-js DIR --into CAPTURE` adds what each stage of its compiler made of each function, keyed by the same bytecode instructions, so one query puts V8's feedback, TurboFan's nodes and our ops side by side (`trace-repl help trace-repl-ctk`).

## Install

```sh
go install github.com/go-go-golems/trace-repl/cmd/trace-repl@latest
```

`capture` needs LLVM 18's `clang-18`, `opt-18`, `llc-18`, `llvm-link-18` and `llvm-dis-18` on `PATH` (other names with `--clang`, `--opt`, ...). Reading and serving a capture needs nothing else. The binary uses cgo (tree-sitter, through go-go-goja). For a machine with an older glibc, build a static binary:

```sh
CGO_ENABLED=1 go build -tags netgo,osusergo -ldflags '-linkmode external -extldflags "-static"' -o trace-repl ./cmd/trace-repl
```

## Quick start

Capture `examples/capture/sum.c` for x86-64 and wasm32 at `-O2`, printing only `sum_squares`:

```sh
cd examples/capture
trace-repl capture sum.c -f sum_squares -t x86_64 -t wasm32 -o /tmp/sum
```

What did each pass change in `sum_squares`?

```sh
trace-repl passes -a /tmp/sum --variant x86_64-o2 -f sum_squares --output-fields ordinal,pass,instructions,delta
```

```text
| ordinal | pass              | instructions | delta                                                               |
| 6       | SROAPass          | 13           | op:load -7, op:store -6, intrinsics -4, op:alloca -4, op:call -4, … |
| 19      | InlinerPass       | 13           | op:call -1, op:mul +1                                               |
| 89      | LoopVectorizePass | 46           | vector +10, op:add +6, op:phi +5, op:br +4, …                       |
```

(abridged). Which passes acted on one target only, and why?

```sh
trace-repl compare -a /tmp/sum --left x86_64-o2 --right wasm32-o2 -f sum_squares
trace-repl remarks -a /tmp/sum --variant wasm32-o2 --pass loop-vectorize
```

LoopVectorizePass changed the loop on x86-64 only; on wasm32 (no `-msimd128`) the remarks say `the cost-model indicates that vectorization is not beneficial`, and LoopUnrollPass unrolled it by 4 instead.

The same questions from a persistent JavaScript session, whose bindings last between cells:

```sh
trace-repl serve --archive /tmp/sum &
sid=$(trace-repl open)
trace-repl eval --session "$sid" --code 'f = a.variant("x86_64-o2").function("sum_squares")'
trace-repl eval --session "$sid" --code 'f.passes().map(r => r.pass + " " + JSON.stringify(r.delta))'
trace-repl eval --session "$sid" --code 'a.comparePasses({left: "x86_64-o2", right: "wasm32-o2", function: "sum_squares"})'
trace-repl eval --session "$sid" --code 'f.remarks({kind: "missed"})'
trace-repl close --session "$sid"
```

`examples/capture/run-all.sh` captures `sum.c`, serves it and runs the eight example scripts.

## Capturing large functions

`-f NAME` keeps the dumps to one function; without it every function prints after every pass. SQLite's `sqlite3VdbeExec` (about 10,000 lines of C) at `-O2` prints about 1,880 times in opt (209 MB) and 270 times in llc (158 MB), and its capture stores 56 MB per target after gzip. Printing is the cost: opt takes about 4 minutes with printing and 27 seconds without. `--print changed` prints only the passes that changed the function, which makes opt's stream 1.8 times smaller. `trace-repl help trace-repl-capture` has the measurements and every option.

## Documentation

The binary carries nine help pages, embedded from `pkg/doc/`. Three guides explain the tool; the other pages are references and example scripts with their outputs:

| Command | Page |
| --- | --- |
| `trace-repl help trace-repl-user-guide` | Start here. What every domain shares: captures, sessions and cells, plans, the grammar's nouns and verbs, measuring across stages, joins on site keys, parameters, fragments, evidence gaps, jobs and results. |
| `trace-repl help trace-repl-llvm-guide` | The LLVM domain: what a capture of clang, opt and llc records, print scopes and loop fragments, which pass changed what, IR metrics with witnesses, remarks, comparisons, and the PicoCalc workbench. |
| `trace-repl help trace-repl-v8-guide` | The V8 domain: bytecode, feedback, tiers, TurboFan's phases, where every graph node came from, inline caches and maps, deopts, and the join with compiler-toolkit's `apps/js`. |
| `trace-repl help trace-repl-capture` | Capturing any LLVM run, the offline queries, the capture format, and the eight examples in `examples/capture/` with their outputs. |
| `trace-repl help trace-repl-v8` | Capturing a JavaScript program under V8: TurboFan's phases, sites, inline caches, maps, feedback and deopts, and the seven examples in `examples/v8/` with their outputs. |
| `trace-repl help trace-repl-ctk` | Adding compiler-toolkit's apps/js to a V8 capture: its stages per IR, its ops at their bytecode sites, and the three examples in `examples/ctk/` (the work list of V8's feedback, TurboFan's operation and ours) with their outputs. |
| `trace-repl help trace-repl-js-api` | The JavaScript API reference: every global, method, result shape, status and error code. |
| `trace-repl help trace-repl-cli-and-http` | Commands, flags, logging, limits and the HTTP protocol. |
| `trace-repl help trace-repl-query-examples` | The 25 scripts in `examples/picocalc/` against the PicoCalc capture, each with its real output. |

`trace-repl help` lists them, and `trace-repl help --ui` browses them.

## Layout

| Path | Contents |
| --- | --- |
| `cmd/trace-repl` | The CLI: `capture`, the offline queries (`functions`, `passes`, `remarks`, `compare`), `serve` and its HTTP clients. |
| `pkg/tracecapture` | Runs clang, opt and llc and writes a capture. |
| `pkg/tracedomain`, `pkg/llvm`, `pkg/v8`, `pkg/ctk` | The domain boundary and the three domains: what each reads from a capture and the query fragments it installs. `pkg/v8` also runs node and parses V8's log, listings and Turbolizer JSON; `pkg/ctk` runs apps/js's `stages` command and reads its `ctk-stages/1` file. |
| `pkg/tracearchive` | Reads and verifies captures (and the PicoCalc ticket layout); per-pass function summaries; remarks. |
| `pkg/traceapi` | The JavaScript API installed in every session: the plan engine (`q`, `a`, `profiles`), `repo`, `results`, `stats`. |
| `pkg/tracerepl` | The session VMs, cells, jobs and the loopback HTTP service. |
| `pkg/tracerepo`, `pkg/traceresults` | Read-only repository access and saved results. |
| `pkg/traceplugin` | The plug-in interface for session globals that only some captures need. |
| `pkg/picocalc` | The PicoCalc workbench plugin, enabled with `serve --picocalc`. It installs `compiler` (`pkg/tracecompiler`), `rv32` (`pkg/tracerv32`), `hardware` (`pkg/tracehardware`) and `simd` (`pkg/tracesimd`). |
| `pkg/doc` | The help pages. |
| `examples/capture`, `examples/v8`, `examples/picocalc` | Example scripts for a capture of your own, for a V8 capture and for the PicoCalc capture. |

## Development

```sh
GOWORK=off go build ./... && GOWORK=off go test ./...
make lint logcopter-check
```

The tests use a 128 KB capture of `sum.c` in `pkg/tracearchive/testdata/capture-sum`. Tests that need the PicoCalc archive and the ds-js-os repository it came from skip unless `TRACE_REPL_PICOCALC_ROOT` names a ds-js-os checkout. `pkg/tracecapture`'s end-to-end test skips without LLVM 18. `pkg/v8`'s tests use a 280 KB capture of two programs in `pkg/v8/testdata/capture-v8` (its README says how it was made) and check the trace-repl-v8 page's outputs against it; its end-to-end capture skips without node 22.23.5. `pkg/ctk`'s tests join `pkg/ctk/testdata/capture-ctk` (the same program compiled by apps/js) with it and check the trace-repl-ctk page's outputs; its end-to-end capture skips unless `TRACE_REPL_CTK_JS` names a compiler-toolkit apps/js directory. `pkg/doc`'s `TestGuideCells` runs every cell of the three guides (a code block that starts with `// capture: NAME`) against these test captures and compares its value with the JSON shown after it; `TRACE_REPL_UPDATE_GUIDES=1 go test -run TestGuideCells ./pkg/doc` rewrites those outputs, and the prose around each must then be read again. After editing a PicoCalc example script, regenerate its page with `python3 examples/picocalc/gen-doc.py --bin BIN --addr ADDR` against a service on the ROW-IR archive; `pkg/doc/doc_test.go` fails when a script is not quoted verbatim.

## The PicoCalc workbench

trace-repl was built for the PicoCalc Typed compiler in the ds-js-os repository, and that workbench is still here as a plugin. Its captures are docmgr tickets of that repository, and `--repo` must be a ds-js-os checkout. From that checkout:

```sh
trace-repl serve --picocalc \
  --archive ttmp/2026/11/21/PICOCALC-ROW-IR--trace-the-ray-row-through-gcc-and-llvm-optimization-passes
sid=$(trace-repl open)
trace-repl eval --session "$sid" --code 'q.help()'
trace-repl eval --session "$sid" --code 'const doubled = n => n * 2'
trace-repl eval --session "$sid" --code 'doubled(21)'
trace-repl close --session "$sid"
```

Before it listens, the server inflates every pass-dump stream once and checks it against the manifest digest and each index header; a damaged capture stops startup, and every reference a session hands out cites verified bytes. To query the independent ESP32-P4 timing captures as well, pass `--device-study ttmp/2026/11/21/PICOCALC-PIE-LOOPS--infer-and-lower-packed-loop-regions-in-unchanged-typed-programs` when starting the server. `hardware.pairs(baseline, candidate, phase)` gives within-block paired device times and `hardware.loads(treatment?)` gives the on-device cold compile cost of each treatment. Without `--device-study`, `hardware.help().available` is false and every data call fails with `missingDeviceStudy`; guest instruction counts in `profiles` are not a substitute for device time. To join compiler SIMD decisions to per-PC execution counts, pass `--simd-study FILE`, one `p4-simd-evidence-v1` JSON file holding RV32 images, decisions with byte ranges, complete per-PC traces and packet sets. The server verifies image digests, ranges, PCs and exact step sums before listening and refuses a malformed file. `simd.executions(decisionID, traceID, role)` sums executions inside one role's ranges and refuses a decision and trace from different images. Without the flag, or with a file that records nothing, `simd.help().available` is false and every data call fails with `missingSIMDStudy` or `emptySIMDStudy`. Server logs support `--log-level debug`. The CLI also reads multi-line programs from stdin when `--code` is absent.

The sections below describe the session features in the PicoCalc setting where they were developed; most of them (renames, jobs, parameters, results, statistics) work on any capture. Ticket paths are relative to the ds-js-os checkout.

### Follow a function across renames

LLVM sometimes continues a function under another name. In the PICOCALC-SHADOW-LLVM capture, the source defines `@kernel` as an alias of `@checked_shadow`. SROA removes the kernel's 18 allocas at middle ordinal 6, while it is still `checked_shadow`. At ordinal 17 GlobalOpt resolves the alias: `kernel` takes the body (with its calls rewritten to `fastcc`) and `checked_shadow` disappears. `kernel`'s own timeline therefore starts at 17 and shows no promotion.

`run.renames()` lists such renames. A rename is recorded when a module print defines a new name that the previous module print declared as an alias of a function that is now gone (method `alias`), or that carries exactly the body the vanished function last had (method `body`). A rename that changes the body and leaves no alias is not detected, and the two names stay two functions. `run.function(name).aliases()` returns the earlier names, newest first. `timeline(phase, { follow: true })` uses each earlier name before its rename; its `measure()` and `changes()` rows carry `function` (the name in that print), `followedAs` and, at the rename, `rename: {from, to, method}`.

```js
const kernel = a.variant("checked").function("kernel")
kernel.aliases()[0].name                     // "checked_shadow", renamed at ordinal 17 (method "alias")
const allocas = q.ir.instructions().opcode("alloca").count()
q.run(kernel.timeline("middle", { follow: true }).measure(allocas).changes().where(c => c.status === "known" && c.delta < 0))
// → one row: ordinal 6, SROAPass, 18 → 0, function "checked_shadow"; without follow, no rows
```

### Inspect SIMD decisions by emitted image

The SIMD lab service on `127.0.0.1:3794` mounts the ray packet experiments and physics reference. Use the same address for each request. From the project checkout:

```sh
sid=$(trace-repl open --addr 127.0.0.1:3794)
trace-repl eval --addr 127.0.0.1:3794 --session "$sid" \
  --code "simd.executions('empty-row','empty-opening','scalar-lane-load')"
trace-repl close --addr 127.0.0.1:3794 --session "$sid"
```

The query counts 9,182 dynamic instructions on the captured opening-scene workload and returns the image digest, the static byte intervals and contributing instruction addresses. The prior packed producer executed 26,070 lane loads on the same fixture. Cross-image address joins fail explicitly. To start an equivalent study or replay its example cells, see the capture and launch scripts in ds-js-os `ttmp/2026/11/21/PICOCALC-SIMD-LAB--choosing-simd-packet-boundaries-in-the-typed-compiler-on-esp32-p4/scripts/evidence`.

For the six SIMD experiments, open a session that also contains the physical frame, particle, contact and collision trials. From the repository root, this loader prints an ID after it verifies the example queries.

~~~sh
ticket=$(ls -d ttmp/2026/11/21/PICOCALC-SIMD-LAB--*)
python3 "$ticket/scripts/director/09-open-lab-session.py" --keep
~~~

Reuse the printed ID with the same `eval --addr 127.0.0.1:3794 --session` command above. These are separate expressions that can be evaluated in any order.

~~~js
lab.rayVersusC("default", "clean")            // paired time ratios to scalar and hand-PIE C
lab.packetPrediction()                        // predicted vs executed scratch loads
lab.packetCosts("opening", "mixed")           // physical hand kernel cycles per packet
lab.frame("default","clean","baseline","empty") // paired physical microseconds
lab.selection("dynamic", 3, 35)              // prediction, image hash and cycles per call
lab.physicsPair("contact", 128, "grouped-scalar", "grouped-pie")
~~~

The director loader adds the `lab` binding only in its new session. The `simd` provider is available in every session of the mounted study. The study index is that ticket's `index.md`.

### Load the Typed compiler at a revision

`compiler.at(rev)` loads `compiler/typed/{typed-wasm,typed-async,typed-world,typed-rv32,typed-pie-loops}.js` and `bench/host/{rv32-interp,typed-ray-bench}.js` (at revisions before PICOCALC-REPO-LAYOUT, `firmware/compiler/` and `firmware/tools/`) at a git revision, and `compiler.at("worktree")` loads them from disk. Several revisions coexist in one session: the service evaluates each revision's files inside one function scope that shadows `globalThis`, so revisions share no module objects and nothing reaches the real global object. The compiled wrapper is shared by all sessions, and the 64 KiB cell limit does not apply to it.

```js
const base = compiler.at("eaf0872"), work = compiler.at("3213028")
const ray = work.ray                                   // raytrace.typed at 3213028
base.typedRv32.compile(ray, [], 96 * 1024).image.length // 8632
work.typedRv32.compile(ray, [], 96 * 1024, {operandLocations: {forward: true, capacity: true, homes: true, saved: true, direct: true}}).image.length // 8048
work.rayBench.frameProfile(work.typedRv32.compile(ray, [], 96 * 1024)).steps
work.world("chess").text                               // assembled from apps/typed/chess/app.json
work.world("agenda")                                   // {name, layout: "builtin", text, files}: reminder.typed + "\n" + entry.typed
work.files                                             // [{path, sha256, bytes, line}]
```

A revision object also has `typedTape` (the tape definition; `null` before it existed), `typedWasm`, `typedAsync`, `typedWorld`, `typedPieLoops`, `interp` (`typedRv32Interp`), `globals` (every name the files published, such as `compileTypedWorldRv32`), `read(path)`, `typedSources()`, `missing` (optional files absent at that revision; the two tools exist from `eaf0872` on) and `where(line)`, which maps a `compiler@REV:LINE` stack position to a file and line. `world(name)` assembles the sources `apps/typed/NAME/app.json` names, each followed by a newline, as the P4 firmware build does (Chess without its embedded painter); a revision from before the app manifests uses `source.list` or, for Files and Agenda, the built-in layouts the firmware used then (`files/files.typed` alone; `agenda/reminder.typed`, a newline and `agenda/entry.typed`), and the result's `layout` (`app.json`, `source.list` or `builtin`) says which applied. `compiler.loaded()` lists every set of compiler files the session loaded, with their digests. A commit is evaluated once per session and `compiler.at` returns the same object again. `"worktree"` re-reads the files on every call. `GET /info` lists the cached commits.

### Interpret RV32 natively

`rv32` is the RV32 reference interpreter, `bench/host/rv32-interp.js`, run in Go. `rv32.run(program, entry, args, memoryBytes, options)`, `rv32.profile(program, counts)` and `rv32.classify(word, next, after)` have the reference's signatures and results: the same `result`, `trap`, `at`, `steps`, `bytes`, `registers`, per-PC `counts` and fault messages, with `counts` a `Uint32Array`, `bytes` a `Uint8Array` view without the stack and `registers` an `Int32Array`. Faults throw `rv32.Rv32Fault`, which also carries `err.at` and `err.steps`. The ray tracer's opening frame takes about 50 ms instead of 12–45 s for the reference in goja. A run still stops at the cell or job deadline, even with `limit: Infinity`.

`compiler.at(rev).native.rayBench` is that revision's `tools/typed-ray-bench.js` with `typedRv32Interp` bound to `rv32`: the revision's memory layout, arguments and checks, on the native interpreter. `compiler.at(rev).rayBench` keeps the reference, so one cell can compare the two.

```js
const c = compiler.at("worktree"), program = c.typedRv32.compile(c.ray, [], 65536)
const frame = c.native.rayBench.openingFrame(program)      // {trap: false, result: 1, steps, counts, bytes, registers}
rv32.profile(program, frame.counts).filter(r => r.steps)   // per-function rows, as typedRv32Interp.profile
```

The equivalence is tested on 4,000 seeded random programs against the reference in the same VM, and on the opening frame of the default and `{policy: "stock"}` compiles against digests recorded from the reference under Node (`pkg/traceapi/rv32_test.go`). Entry offsets must be integers, as `typedRv32.compile` produces them.

### Read repository files and mounted inputs

A session reads its own inputs instead of receiving them through `eval`. `repo.read(path)` returns a working-tree file as `{path, revision: "worktree", sha256, bytes, gzip, text}`, and `.json()` parses its text. `repo.show(rev, path)` returns the same object for a git revision, with the full commit SHA in `revision`. `repo.list(path, rev?)` lists a directory and `repo.resolve(rev)` names a commit. Paths are relative to the repository root and may not leave it, also not through a symlink; `.git` is not readable. Files are capped at 32 MiB, and a `.gz` file is inflated while its `sha256` and `bytes` describe the compressed file. Content at a revision is cached for all sessions; working-tree reads are not.

The repository is `--repo DIR`, or by default the git work tree that contains the server's current directory. For a file elsewhere, pass `--mount NAME=PATH` (repeatable) when starting the server. The file is read and digested before the server listens, appears in `GET /info`, and is `mounts.NAME` in every session. `mounts.list()` describes all mounts without their text.

```js
const rows = repo.read("ttmp/2026/11/21/PICOCALC-RAY-PARITY--…/various/13-board/rows.json").json()
repo.show("eaf0872", "picocalc-os/compiler/typed-rv32.js").sha256
mounts.board.json()          // started with --mount board=/tmp/bench/rows.json
```

### Session lifetime

A service holds at most 32 sessions. A session that nobody has used for `--idle` (default `2h`; `0` keeps sessions until they are closed) is unloaded, and its bindings are gone. A session that is running or queueing a cell or job is never idle, and its idle time starts when that work ends. A later request to an unloaded session gets HTTP 404 with the reason, for example `session session-… expired after 2h0m0s idle`. `trace-repl sessions --addr …` lists the open sessions with their creation and last-use times, cell and job counts and any running job.

### Run long work as a job

A cell must finish within 15 seconds. A job is a cell with its own deadline, up to the service's `--max-job` (default `10m`). It runs in the same session VM, so it sees every binding of earlier cells and its own top-level declarations persist. While a job is queued or running, the session refuses cells and other jobs at once with HTTP 409 and the job's ID, instead of letting them wait out their deadline. A job's result obeys the same 512 KiB limit as a cell's. A session remembers its last 16 finished jobs.

```sh
trace-repl eval --session "$sid" --job --job-timeout 300 < sweep.js   # waits and prints the result like eval
job=$(trace-repl eval --session "$sid" --job --detach --code 'longWork()')
trace-repl job --session "$sid" --job-id "$job"           # state, and the result once finished
trace-repl job --session "$sid" --job-id "$job" --stop    # interrupt it
```

Interrupting `eval --job` with Ctrl-C stops the job on the service as well. Closing the session stops its job with the reason "job stopped because its session was closed".

### Pass parameters to a cell or job

A cell or job receives its parameters in the global `args`, a fresh object per cell. A cell sent without parameters sees `{}`, never an earlier cell's values, so a reusable script cannot pick up a parameter that another script left behind.

```sh
trace-repl eval --session "$sid" --arg rev='"worktree"' --arg arms='{"base": {"disable": ["split"]}, "split": {}}' < frame-profile.js
trace-repl eval --session "$sid" --job --args-file arms.json --arg rev='"eaf0872"' < compile-cost.js
```

`--arg NAME=JSON` is repeatable; `NAME` is a JavaScript identifier and the value is JSON, so a string needs its quotes (`--arg rev='"worktree"'`). `--args-file PATH` reads one JSON object, and `--arg` replaces its fields. The parameters may be at most 64 KiB. A job's view records the `args` it was submitted with and the SHA-256 and size of its source (`sourceSHA256`, `sourceBytes`).

`args` cannot be shadowed: a top-level `let`, `const`, `class` or `function` named `args` is a syntax or type error, and `delete` or `Object.defineProperty` cannot change it. Assigning `globalThis.args = {...}` still works for the rest of that cell, so scripts that set their own parameters keep working.

### Save results

`results.save(name, value)` writes the value as `NAME.json` in the service's `--results` directory (default: the user cache directory's `picocalc-trace-repl/results`, so saving never writes into the repository). The record names what produced the value: the session, whether a cell or a job saved it (and the job's ID), the SHA-256 and size of that cell's or job's source, its `args`, the repository root and the commit checked out at that moment, and every compiler revision the session loaded (`compiler.loaded()`, with file digests, so a `"worktree"` result identifies the exact uncommitted files). A save replaces an earlier record of the same name, atomically.

```js
results.save("frame-profile-split", out)   // → {name, path, sha256, bytes, saved}
results.load("frame-profile-split").value   // the whole record is {name, saved, session, unit, job, script, args, repo, compilers, value}
results.list()                              // [{name, path, sha256, bytes, saved}]
```

From the shell, `trace-repl results --addr …` lists the records and `--name NAME` prints one, so a client no longer redirects stdout and unwraps `{"ok", "value"}`. Names are 1–128 letters, digits, `.`, `_` or `-`, starting with a letter or digit.

### Shared statistics

Every session has a `stats` global, so studies stop re-implementing medians and paired comparisons. `stats.median`, `stats.mean`, `stats.quantile(xs, p)` (linear interpolation, R type 7) and `stats.summary(xs)` refuse empty arrays and non-finite values. `stats.paired(rows, {key, control, candidate, value, better})` pairs one control row with one candidate row per key, for example per load block, and returns the median of the per-pair percentage saved, `100 * (1 - candidate / control)`, with wins, losses and ties. It also returns `percentSavedOfMedians`, the change between the two arm medians, which is a different number. It refuses rows that match both arms, duplicate keys within an arm and keys present in only one arm, and names them. `stats.help()` lists the rest.

```js
stats.paired(rows, {key: "block", control: r => r.arm === 2, candidate: r => r.arm === 3, value: "value"})
// → {pairs: 6, controlMedian, candidateMedian, medianPercentSaved, percentSavedOfMedians, wins, losses, ties, method, spread, blocks, perPair}
```

`blocks` is the per-block detail, sorted by key: `[{key, control, candidate, savedPct, outcome}]`, with `outcome` `"win"`, `"loss"` or `"tie"` relative to `better`. `spread` is `stats.summary` of the blocks' `savedPct`, to judge how far the blocks disagree. `perPair` holds the same pairs as `{key, control, candidate, percentSaved}` for older scripts.

### Find out what a running service mounted

Several services often run side by side on different ports. `trace-repl info --addr 127.0.0.1:PORT` prints the inventory of one of them: the archive's directory, ticket name, title and stream digests, the device and SIMD studies (or `null`), open sessions against the limit, and the per-cell limits. `build.revision` is the git commit that `go build` stamped into the binary. A `go run` service has no stamp, so the field is `null`. A binary built inside a git worktree is stamped with the enclosing main checkout's commit, not the worktree's, so build there with `-buildvcs=false`. `q.help()` names the same archive.

### HTTP protocol

| Request | Response |
| --- | --- |
| `GET /` | HTTP 200, the list of routes |
| `GET /info` | HTTP 200, `{"service","build","repo":{"root","head"},"mounts","compiler":{"modules","cachedCommits"},"archive","deviceStudy","simdStudy","sessions":{"open","max","idleSeconds"},"limits":{"sourceBytes","resultBytes","argsBytes","cellSeconds","jobSeconds"},"results":{"dir"},"started"}` |
| `POST /sessions` with empty body | HTTP 201, `{"id":"session-…"}`; HTTP 429 at 32 open sessions |
| `GET /sessions` | HTTP 200, `[{"id","created","lastUsed","idleSeconds","cells","jobs","activeJob","busy"}]`, oldest first |
| `POST /sessions/{id}/eval` with `Content-Type: application/json` and `{"source":"7 * 6"}` | HTTP 200, `{"ok":true,"value":42}` |
| the same with `{"source":"args.n + 1","args":{"n":41}}` | HTTP 200, `{"ok":true,"value":42}`; `args` must be one JSON object (HTTP 400 otherwise, 413 over 64 KiB) |
| JS parse or evaluation error | HTTP 200, `{"ok":false,"error":"…"}`. A subsequent valid cell can still run. |
| Unknown session | HTTP 404 with a JSON error; for a session unloaded after `--idle`, the error says `session … expired after 2h0m0s idle` |
| `POST /sessions/{id}/jobs` with `{"source":"…","args":{…},"timeoutSeconds":600}` (`args` and `timeoutSeconds` optional) | HTTP 202, `{"job":"job-…","state":"queued","timeoutSeconds":600,…}` |
| `GET /sessions/{id}/jobs/{job}` | HTTP 200, `{"job","session","state","submitted","started","finished","timeoutSeconds","elapsedSeconds","sourceSHA256","sourceBytes","args","result"}`; `state` is `queued`, `running`, `done`, `failed` or `stopped`, and `result` is a cell result once finished |
| `GET /sessions/{id}/jobs` | HTTP 200, the session's jobs without results, oldest first |
| `DELETE /sessions/{id}/jobs/{job}` | HTTP 200, the job after it stopped (waits up to 5 s) |
| `eval` or a job sent while a job holds the session | HTTP 409, `{"ok":false,"error":"session is busy with job …","job":"job-…"}` |
| `DELETE /sessions/{id}` | HTTP 204 |
| `GET /results` | HTTP 200, `[{"name","path","sha256","bytes","saved"}]` sorted by name |
| `GET /results/{name}` | HTTP 200, the record as stored; HTTP 404 for an unknown name |

A declaration produces `"value":null,"kind":"undefined"`. A cell can emit `console.log`, `info`, `debug`, `warn` or `error`, which appear in the response's optional `console` array. End a cell with a data value to see it as JSON. Return `undefined` explicitly when you want to keep a large binding without transporting its contents. For example, `const values = [1,2,3]; undefined`, followed by `values.length` in a new cell. Redeclaring a top-level lexical binding is a JavaScript error. Use `let` for names that you want to reassign. A cell that fails after declaring a top-level `let`, `const` or `class` leaves that name unusable for the rest of the session; the error names it, and a new name or a new session recovers.

Evaluations within a session execute serially. The execution deadline is 15 seconds including the wait to enter that session. Work that takes longer, such as an equivalence sweep or a compile-cost measurement, runs as a background job (below). Separate sessions can execute concurrently over the archive. A standalone `await expression` cell can consume an immediately settled promise. Ordinary multi-statement cells follow script syntax, so `const r = await q.run(plan)` is a syntax error; write `const r = q.run(plan)`. An interrupted cell reports whether it reached the deadline or its session or the service closed. The API operates on local evidence synchronously. Promise-based external I/O has no event source.

Use this service with trusted researchers on a local machine. It binds a loopback address and provides the selected archive and standard JavaScript objects. It omits a general host module loader. The evaluator caps the size of incoming source and outgoing serialized results and captures a limited amount of console output. JavaScript can still allocate memory in the host process. For jobs that require a hard process-memory limit, choose an operating-system resource boundary for the server.
