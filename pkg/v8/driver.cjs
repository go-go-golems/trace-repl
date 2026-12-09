// driver.cjs: what `trace-repl capture --domain v8` runs under node, with PROGRAM (the program's file name, relative to
// the working directory) and PROGRAM_OUT (a file for what the program writes to stdout) in the environment.
//
// The program is compiled as the body of a function without parameters, as node compiles a CommonJS module, so its
// top-level declarations are that function's locals and every function it defines is made by a CreateClosure the
// listing shows. V8 prints its listings and traces to the process's stdout; the program's own writes go to PROGRAM_OUT,
// so the two never mix. %DebugPrint marks the program's top-level function in the listing by its SharedFunctionInfo.
// compiler-toolkit's apps/js/src/driver.cjs runs programs the same way, so both see the same bytecode (TRACE-002
// design-doc 01 §5.2).
const fs = require('node:fs');
const vm = require('node:vm');
const program = process.env.PROGRAM;
const source = fs.readFileSync(program, 'utf8');
const out = fs.openSync(process.env.PROGRAM_OUT, 'w');
process.stdout.write = chunk => (fs.writeSync(out, typeof chunk === 'string' ? chunk : Buffer.from(chunk)), true);
const main = vm.compileFunction(source, [], { filename: program });
%DebugPrint(main);
try {
  main.call(undefined);
} catch (e) {
  process.stdout.write(`uncaught ${String(e)}\n`);
}
