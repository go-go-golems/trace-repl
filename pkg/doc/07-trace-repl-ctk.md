---
Title: "Joining compiler-toolkit with V8: Our Ops, TurboFan's Nodes and V8's Feedback at One Bytecode Instruction"
Slug: "trace-repl-ctk"
Short: "Compile a JavaScript program whole with compiler-toolkit's apps/js, add what each of its compiler's stages made to a V8 capture of the same program, and ask, instruction by instruction, what V8's feedback said, what TurboFan built and what we built."
Topics:
- trace-repl
- ctk
- v8
- compiler-evidence
- capture
Commands:
- capture
- serve
Flags:
- domain
- ctk-js
- ctk-node
IsTopLevel: true
IsTemplate: false
ShowPerDefault: true
SectionType: Tutorial
---

compiler-toolkit's `apps/js` compiles the bytecode V8 prints for a JavaScript program: it reads node's listing, translates each function into an SSA IR (`ign`), speculates (`tjs`) and lowers to `mid`, the IR its backends compile. The **ctk domain** reads what `apps/js` did to each function, stage by stage, and keys every op by the bytecode instruction it came from, exactly as the v8 domain (`trace-repl help trace-repl-v8`) keys V8's records. The same instruction has the same **site key** in both domains, `point#55160ecf8fad@21`: the function's name, the first 12 hex digits of the SHA-256 of its bytecode, and the instruction's offset. A query can therefore put, for each instruction, V8's feedback and TurboFan's nodes next to our ops.

A **ctk variant** is one program compiled whole. Its functions' instructions are **sites**; each compiled function has three IR **tracks** of **stages** and optionally a native track; each op of a stage is a **node** with its site; a function `apps/js` does not compile is a **refused** event.

## Capturing a program

A ctk capture runs a compiler-toolkit checkout's `apps/js` (`npm run js -- stages`, which writes the `ctk-stages/1` file described in compiler-toolkit's CTK-JS-TRACE-REPL ticket). Give the checkout's `apps/js` directory; the program's bytecode comes from the node `apps/js` finds itself (node 22.23.5, the V8 the v8 domain reads). Capture the program under V8 first, then add the ctk variant to the same capture:

```
trace-repl capture mandel-900.js --variant mandel --keep program -o /tmp/mandel
trace-repl capture mandel-900.js --domain ctk --ctk-js ~/code/compiler-toolkit/apps/js --variant mandel.ctk --into /tmp/mandel
trace-repl serve --archive /tmp/mandel
```

The `.js` extension chooses the v8 domain, so a ctk capture always names `--domain ctk`. `--ctk-node` names the node that runs `apps/js`'s command line (default: node on `PATH`). A ctk variant holds the program, `stages.json` (1.5 MB for `mandel-900.js`, 166 KB stored) and what the command printed on standard error. Its manifest records the command, the node that ran it and the checkout's git revision (with `+changes` when its tree differs from it).

## What a ctk variant holds

| noun | what | fields of its own |
|---|---|---|
| function | one function of the program, named as the v8 domain names it: `(top)`, a debug name that is unique, else its key; `function()` also takes the key or `apps/js`'s own id (`main`) | |
| stage | one function after one step of one track: `ign` has `translate`; `tjs` has `speculate-whole`; `mid` has `lower` (lowered from tjs, the root stack included), then each of mid's passes that changed the function (`inline`, `simplify`, `gvn`, …). Measures: `nodes` (ops), `sited` (ops with a site), `blocks`, `op:<op>` | `variant`, `function` |
| node | one op: `id` (its position in the stage), `op`, `label` (as the IR prints it), `inputs` (the ids of its arguments defined in the stage), `site`, `attrs` (`slot` is V8's feedback slot) | `ref` (`%14`), `block`, `args` |
| site | one bytecode instruction: `key`, `offset`, `text` as V8 prints it | |
| event `refused` | a function `apps/js` does not compile, at the instruction it stopped at when there is one | `reason` |

An op's site is the first instruction found from the op back through the values it was made from: a lowering copies its instruction, and a pass that rewrites a value names the value it replaces. An inlined JavaScript function keeps its own instructions; a runtime builtin inlined at a call, and the root stack's stores and reloads around a call, are charged to the instruction of the call.

The `ctk.v1` fragment adds `fn.refusals()` (`events("refused")`), `fn.final(spec)` (`stages("mid").last().nodes(spec)`), `fn.native(spec)` for direct-call measurements and `describe()` on functions and variants. Use `fn.describe().tracks` to see which tracks the capture recorded for this function. The list from `fn.tracks()` includes every supported track, even when native profiling was off.

## Examples

Each example is a script in `examples/ctk/`; `examples/ctk/run-all.sh CTK_JS` captures `mandel-900.js` both ways and runs all of them. The outputs below are those of `pkg/v8/testdata/capture-v8` joined with `pkg/ctk/testdata/capture-ctk`, which `pkg/ctk`'s tests check against this page.

### 01. What we compiled

```js
// The program's functions as apps/js compiled them: each one's key (the v8 domain's id of the same function), whether
// it compiled, and its ops after each stage of mid, the last IR before the backends.
// trace-repl eval --session "$sid" < 01-what-we-compiled.js
(() => {
  const ctk = a.variant(args.variant ?? "mandel.ctk");
  return ctk.functions().map(name => {
    const fn = ctk.function(name);
    return { name, id: fn.id, compiled: fn.describe().compiled,
      mid: q.run(fn.stages("mid").select("name", "measures.nodes", "measures.sited")).rows
        .map(s => s.name + " " + s["measures.nodes"] + " (" + s["measures.sited"] + " at an instruction)") };
  });
})()
```

```json
[
  {"name": "(top)", "id": "#496eb512800b", "compiled": true, "mid": ["lower 103 (88 at an instruction)", "inline 251 (211 at an instruction)", "simplify 195 (163 at an instruction)", "gvn 184 (154 at an instruction)"]},
  {"name": "point", "id": "point#55160ecf8fad", "compiled": true, "mid": ["lower 267 (224 at an instruction)", "inline 1122 (1036 at an instruction)", "simplify 1092 (1021 at an instruction)", "gvn 1064 (995 at an instruction)"]},
  {"name": "run", "id": "run#59edf467919f", "compiled": true, "mid": ["lower 319 (283 at an instruction)", "inline 1166 (1083 at an instruction)", "simplify 1093 (1025 at an instruction)", "gvn 1065 (999 at an instruction)"]}
]
```

The ids are the ones `a.variant("mandel").function(name).id` gives in the v8 domain. Mid's inliner quadruples `point`: the generic arithmetic builtins it calls are copied into it. Three of mid's passes change `point`; the others leave it as it was, so they have no stage.

### 02. The work list: V8's feedback, TurboFan's operation and ours, per instruction

```js
// For each instruction of point with a feedback slot: what V8's feedback said, which float operations TurboFan made of
// it, and what apps/js calls there after lowering. One join per domain, on the site key both domains give it.
// trace-repl eval --session "$sid" < 02-worklist.js
(() => {
  const point = a.variant(args.v8 ?? "mandel").function("point");
  const ours = a.variant(args.variant ?? "mandel.ctk").function("point");
  return q.run(point.sites().where(s => s.slot >= 0 && !/^JumpLoop/.test(s.text))
    .join(point.stages("turbofan").last().nodes({ op: /^Float64/ }), { on: "site", as: "turbofan" })
    .join(ours.stages("mid").at("lower").nodes({ op: "call" }), { on: "site", as: "ours" })
    .select(s => ({ offset: s.offset, text: s.text, feedback: s.feedback.replace(/^\w+ /, ""),
      turbofan: s.turbofan.map(n => n.op + " #" + n.id), ours: s.ours.map(n => n.label.replace(/^%\d+ = call (\w+).*/, "$1")) }))).rows;
})()
```

```json
[
  {"offset": 8, "text": "TestLessThan r2, [0]", "feedback": "CompareOp:SignedSmall", "turbofan": [], "ours": ["GenericLessThan"]},
  {"offset": 15, "text": "Mul r0, [2]", "feedback": "BinaryOp:Number", "turbofan": [], "ours": ["GenericMultiply"]},
  {"offset": 21, "text": "Mul r1, [3]", "feedback": "BinaryOp:Number", "turbofan": ["Float64Mul #77"], "ours": ["GenericMultiply"]},
  {"offset": 24, "text": "Add r4, [1]", "feedback": "BinaryOp:Number", "turbofan": ["Float64Add #78"], "ours": ["GenericAdd"]},
  {"offset": 30, "text": "TestLessThanOrEqual r4, [4]", "feedback": "CompareOp:Number", "turbofan": ["Float64LessThanOrEqual #41", "Float64Constant #127"], "ours": ["GenericLessThanOrEqual"]},
  {"offset": 37, "text": "Mul r0, [7]", "feedback": "BinaryOp:Number", "turbofan": ["Float64Mul #79"], "ours": ["GenericMultiply"]},
  {"offset": 43, "text": "Mul r1, [8]", "feedback": "BinaryOp:Number", "turbofan": [], "ours": ["GenericMultiply"]},
  {"offset": 46, "text": "Sub r4, [6]", "feedback": "BinaryOp:Number", "turbofan": ["Float64Sub #81"], "ours": ["GenericSubtract"]},
  {"offset": 52, "text": "Add r4, [5]", "feedback": "BinaryOp:Number", "turbofan": ["Float64Add #98", "Float64Add #53", "Float64Constant #117"], "ours": ["GenericAdd"]},
  {"offset": 61, "text": "Mul r4, [10]", "feedback": "BinaryOp:Number", "turbofan": ["Float64Add #73"], "ours": ["GenericMultiply"]},
  {"offset": 67, "text": "Mul r4, [11]", "feedback": "BinaryOp:Number", "turbofan": ["Float64Mul #74"], "ours": ["GenericMultiply"]},
  {"offset": 73, "text": "Add r4, [9]", "feedback": "BinaryOp:Number", "turbofan": ["Float64Add #97", "Float64Add #57"], "ours": ["GenericAdd"]},
  {"offset": 82, "text": "Inc [12]", "feedback": "BinaryOp:SignedSmall", "turbofan": [], "ours": ["GenericIncrement"]}
]
```

Every arithmetic instruction of `point` had `Number` feedback, and TurboFan made a machine float operation of it, while `apps/js` calls a generic builtin that checks the types of its operands at run time. Those rows are the candidates for a speculated double operation. The rows where TurboFan kept no operation are as informative: the multiplies at offsets 15 and 43 compute the same products as those at 37 and 21 (`trace-repl help trace-repl-v8`, example 03), so TurboFan computes each product once, and we compute it twice. At offset 61 TurboFan turned `2 * zr` into `zr + zr`. The comparison at offset 8 and the increment at offset 82 had `SignedSmall` feedback: TurboFan made integer operations of them (`Uint32LessThan #75`, `Int32Add #59`), which the `Float64` filter leaves out.

### 03. One instruction through our pipeline

```js
// One instruction through apps/js's pipeline: the ops at point's offset 24 (`zr * zr + zi * zi`) in each stage.
// After inlining, GenericAdd's body is in point, and every op of it is charged to the instruction that called it.
// trace-repl eval --session "$sid" < 03-one-instruction.js
(() => {
  const fn = a.variant(args.variant ?? "mandel.ctk").function("point"), at = args.offset ?? 24;
  return ["ign", "tjs", "mid"].flatMap(track => q.run(fn.stages(track).select("name", "ordinal")).rows.map(st => {
    const ops = q.run(fn.stages(track).at(st.ordinal).nodes({ site: at }).select("op")).rows.map(n => n.op);
    const kinds = {};
    ops.forEach(op => { kinds[op] = (kinds[op] || 0) + 1; });
    return { track, stage: st.name, ops: ops.length, calls: kinds.call || 0,
      most: Object.keys(kinds).sort((x, y) => kinds[y] - kinds[x] || (x < y ? -1 : 1)).slice(0, 4).map(k => k + " " + kinds[k]) };
  }));
})()
```

```json
[
  {"track": "ign", "stage": "translate", "ops": 1, "calls": 0, "most": ["add 1"]},
  {"track": "tjs", "stage": "speculate-whole", "ops": 1, "calls": 0, "most": ["generic_binary 1"]},
  {"track": "mid", "stage": "lower", "ops": 16, "calls": 1, "most": ["i64.store 6", "i64.load 5", "i64.const 2", "br 1"]},
  {"track": "mid", "stage": "inline", "ops": 143, "calls": 11, "most": ["i64.const 20", "br 16", "i32.const 16", "i64.store 14"]},
  {"track": "mid", "stage": "simplify", "ops": 143, "calls": 11, "most": ["i64.const 20", "br 16", "i32.const 16", "i64.store 14"]},
  {"track": "mid", "stage": "gvn", "ops": 141, "calls": 11, "most": ["i64.const 20", "br 16", "i32.const 14", "i64.store 14"]}
]
```

One `add` in ign and one `generic_binary` in tjs become, in mid, a call of `GenericAdd` with the root stack's stores before it and reloads after it (the stores and loads charged to this instruction). Inlining copies `GenericAdd` into `point`: 143 ops, and the call is gone, but its slow paths are calls still (`ToPrimitive`, `ToNumber` and `NumberAdd` for numbers, `ToString` and `StringAdd` for strings). TurboFan, with the feedback of example 02, made one `Float64Add` of this instruction.

## Limits

- Only `apps/js`'s whole-program compiler is recorded: not the tiered compiler's versions of a function, and not what the backends make of mid (Wasm, native code).
- A capture is of one program; the ctk variant and the v8 variant must be of the same program text for their keys to meet. When they are not, the keys differ and a join finds nothing: it never pairs different instructions. `a.variant("mandel.ctk").describe().sameProgram` lists the capture's variants of the same program text (`["mandel"]`).
- A site's text is the instruction as `apps/js` prints it. V8 also prints a jump's target as an address (`JumpIfFalse [78] (0x250faebca069 @ 89)`), which is run-local; `apps/js` does not.
- `stages.json` holds every op of every stage with its label: 1.5 MB for a program of three functions.

## See Also

- `trace-repl help trace-repl-v8`: the v8 domain, the other side of every join on this page.
- `trace-repl help trace-repl-v8-guide`: V8's pipeline explained, ending with this join (chapter 12).
- compiler-toolkit's `apps/js/docs/trace-repl.md`: the `stages` file and the recipes an `apps/js` developer uses.
- `trace-repl help trace-repl-js-api`: the query grammar (stages, nodes, sites, events, joins).
- `trace-repl help trace-repl-capture`: the capture format.


## Native direct-call costs

With compiler-toolkit CTK-JS-028 on Linux x86-64, add `--ctk-native-costs` to a `--domain ctk` capture.
This runs the compiled input under Valgrind Callgrind and checks its stdout against Node. Use trusted,
deterministic inputs. Capture requires the native C toolchain, GNU nm and Callgrind. Opening the saved
capture requires none of those tools.

For the React SSR example, query the tag comparison at bytecode offset 10 in CTK variant c.

~~~js
const f = a.variant("c").function("getChildFormatContext")
q.run(f.native({site: 10}).select("site.key", "attrs.pc", "attrs.target", "attrs.calls", "attrs.inclusiveIr")).rows
~~~

`native(spec)` expands to `stages("native").last().nodes(spec)`. Each row identifies an emitted direct
call with a bytecode origin. Join on site across variants. Within one capture, `attrs.binary` identifies
the ELF image by SHA-256, `attrs.pc` identifies the call instruction within it, and `attrs.caller` is the
machine function containing the call. A cold copy can have zero executions even when another copy ran.
The instruction count includes descendants, so adding it to nested costs double counts work. Calls
without bytecode origins and indirect calls are outside this track.
