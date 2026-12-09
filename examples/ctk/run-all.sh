#!/usr/bin/env bash
# Captures mandel-900.js twice into one capture: under node 22.23.5 (the v8 domain, variant mandel) and compiled whole
# by compiler-toolkit's apps/js (the ctk domain, variant mandel.ctk). Then serves the capture on a free port and runs
# every example script in one session, printing one line per script. The outputs are those trace-repl-ctk's help page
# shows, which pkg/ctk's tests check on pkg/v8/testdata/capture-v8 joined with pkg/ctk/testdata/capture-ctk.
#   examples/ctk/run-all.sh CTK_JS                    # CTK_JS: compiler-toolkit's apps/js directory
#   examples/ctk/run-all.sh CTK_JS CAPTURE_DIR        # use an existing capture (variants mandel and mandel.ctk)
#   TRACE_REPL=/tmp/trace-repl SHOW=1 examples/ctk/run-all.sh CTK_JS
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
bin=${TRACE_REPL:-trace-repl}
ctk_js=${1:?usage: run-all.sh CTK_JS [CAPTURE_DIR] (CTK_JS: compiler-toolkit apps/js)}
work=$(mktemp -d)
trap 'kill $server 2>/dev/null; rm -rf "$work"' EXIT
capture=${2:-$work/capture}
if [ -z "${2:-}" ]; then
  (cd "$here/../v8" && "$bin" capture mandel-900.js --variant mandel --keep program -o "$capture" --quiet > /dev/null &&
    "$bin" capture mandel-900.js --domain ctk --ctk-js "$ctk_js" --variant mandel.ctk --into "$capture" --quiet > /dev/null) || exit 1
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
