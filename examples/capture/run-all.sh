#!/usr/bin/env bash
# Captures sum.c for x86-64 and wasm32 at -O2 (unless a capture is given), serves it on a free port,
# and runs every example script in one session, printing one line per script.
#   examples/capture/run-all.sh                      # capture into a temporary directory
#   examples/capture/run-all.sh CAPTURE_DIR          # use an existing capture of sum.c
#   TRACE_REPL=/tmp/trace-repl examples/capture/run-all.sh
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
bin=${TRACE_REPL:-trace-repl}
work=$(mktemp -d)
trap 'kill $server 2>/dev/null; rm -rf "$work"' EXIT
capture=${1:-$work/capture}
if [ -z "${1:-}" ]; then
  (cd "$here" && "$bin" capture sum.c -f sum_squares -t x86_64 -t wasm32 -o "$capture" --quiet --output-fields variant) || exit 1
fi
addr=127.0.0.1:$((3900 + RANDOM % 90))
"$bin" serve --addr "$addr" --archive "$capture" --repo "$here" --results "$work/results" > "$work/serve.log" 2>&1 &
server=$!
for _ in $(seq 50); do grep -q 'trace REPL ready' "$work/serve.log" && break; sleep 0.2; done
sid=$("$bin" open --addr "$addr") || { cat "$work/serve.log"; exit 1; }
failed=0
for script in "$here"/[0-9][0-9]-*.js; do
  name=$(basename "$script" .js)
  if out=$("$bin" eval --addr "$addr" --session "$sid" < "$script" 2>&1) && [[ $out == '{"ok":true'* ]]; then
    printf 'ok    %s (%d bytes)\n' "$name" "${#out}"
    [ -n "${SHOW:-}" ] && printf '%s\n' "$out"
  else
    printf 'FAIL  %s: %s\n' "$name" "${out:0:400}"
    failed=1
  fi
done
exit $failed
