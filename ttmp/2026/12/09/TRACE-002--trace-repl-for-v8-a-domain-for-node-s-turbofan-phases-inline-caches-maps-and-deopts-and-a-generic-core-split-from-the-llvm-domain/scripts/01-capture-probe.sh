#!/usr/bin/env bash
# Capture one JS program with node 22.23.5's V8 tracing flags into OUT.
# usage: 01-capture-probe.sh PROGRAM.js OUT [TURBO_FILTER] [BYTECODE_FILTER]
set -euo pipefail
NODE=${NODE:-$HOME/.cache/ctk-js/node-v22.23.5-linux-x64/bin/node}
prog=$(realpath "$1"); out=$2; tf=${3:-*}; bf=${4:-*}
rm -rf "$out"; mkdir -p "$out/turbo"; cd "$out"
args=(--no-logfile-per-isolate --logfile=v8.log --log-deopt --log-ic --log-maps
      --log-feedback-vector --log-function-events
      --trace-turbo --trace-turbo-path=turbo "--trace-turbo-filter=$tf"
      --print-bytecode "--print-bytecode-filter=$bf"
      --trace-deopt-verbose --trace-opt-verbose)
printf '%q ' "$NODE" "${args[@]}" "$prog" > command.txt; echo >> command.txt
/usr/bin/time -f "%e s %M KiB" -o time.txt "$NODE" "${args[@]}" "$prog" > stdout.txt 2> stderr.txt
echo "exit 0; $(cat time.txt)"; ls turbo | wc -l | sed 's/^/turbo files: /'; wc -c stdout.txt v8.log
