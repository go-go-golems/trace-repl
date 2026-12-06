#!/usr/bin/env bash
# Captures the two huge functions CTK-014 needs, with the installed trace-repl, and reports sizes and times.
# Run on uu.local (never time on the laptop): `. ~/ctk-uu/env` first, so the job stays off the reserved cores.
#   scripts/03-capture-big-functions.sh OUTDIR [CTK_CHECKOUT]
#   ONLY=quickjs-call scripts/03-capture-big-functions.sh OUTDIR      (one capture: sqlite-vdbe, sqlite-vdbe-changed, quickjs-call)
# CTK_CHECKOUT (default ~/ctk-uu/realworld) provides compiler-toolkit's C library headers, as its clang
# reference build uses them (apps/c/realworld/build.ts: --target=wasm32 -mbulk-memory -nostdinc -isystem ...).
# QuickJS needs sys/time.h, which that C library gained later: QJS_CTK (default ~/ctk-uu/quickjs) is a checkout that has it.
# Sources are the pinned, checked downloads under $CTK_THIRD_PARTY; they are compiled, never run.
set -euo pipefail
out=$1; ctk=${2:-$HOME/ctk-uu/realworld}
tp=${CTK_THIRD_PARTY:-$HOME/ctk-uu/_third_party}
sqlite=$tp/sqlite-3.54.1/0/sqlite-amalgamation-3540100/sqlite3.c
qjs=$tp/quickjs-2026-06-04/quickjs-2026-06-04
headers="-nostdinc -isystem $ctk/apps/c/libc/include -isystem $ctk/apps/c/include -w"
mkdir -p "$out"
sha256sum "$sqlite" "$qjs/quickjs.c" | tee "$out/sources.sha256"
qjs_headers="-nostdinc -isystem ${QJS_CTK:-$HOME/ctk-uu/quickjs}/apps/c/libc/include -isystem ${QJS_CTK:-$HOME/ctk-uu/quickjs}/apps/c/include -w"
measure() { # name, trace-repl capture args...
  local name=$1; shift
  if [ -n "${ONLY:-}" ] && [ "$ONLY" != "$name" ]; then return 0; fi
  /usr/bin/time -v -o "$out/$name.time" trace-repl capture "$@" -o "$out/$name" --force --quiet --format json > "$out/$name.json"
  printf '%s\twall %s\tmaxRSS %s KiB\tstored %s\n' "$name" "$(awk -F': ' '/Elapsed/{print $2}' "$out/$name.time")" \
    "$(awk -F': ' '/Maximum resident/{print $2}' "$out/$name.time")" "$(du -sh "$out/$name" | cut -f1)"
}
# SQLite's interpreter loop, x86-64 and wasm32 at -O2, every pass printed.
measure sqlite-vdbe "$sqlite" -f sqlite3VdbeExec -t x86_64 -t wasm32 -O O2 -j 2 \
  --cflags "$headers -DSQLITE_OS_OTHER=1 -DSQLITE_THREADSAFE=0 -DSQLITE_OMIT_LOAD_EXTENSION=1" --target-cflags "wasm32=-mbulk-memory"
# The same with only the passes that changed it.
measure sqlite-vdbe-changed "$sqlite" -f sqlite3VdbeExec -t x86_64 -t wasm32 -O O2 -j 2 --print changed \
  --cflags "$headers -DSQLITE_OS_OTHER=1 -DSQLITE_THREADSAFE=0 -DSQLITE_OMIT_LOAD_EXTENSION=1" --target-cflags "wasm32=-mbulk-memory"
# QuickJS's interpreter: quickjs.c with CTK's wasm32 platform choice (__EMSCRIPTEN__ configuration) on both targets.
printf '#define __EMSCRIPTEN__ 1\n#define CONFIG_STACK_CHECK 1\n#include "quickjs.c"\n' > "$out/quickjs-wasm32.c"
measure quickjs-call "$out/quickjs-wasm32.c" -f JS_CallInternal -t x86_64 -t wasm32 -O O2 -j 2 \
  --cflags "$qjs_headers -I $qjs -D_GNU_SOURCE=1 -DCONFIG_VERSION=\\\"2026-06-04\\\" -fwrapv" --target-cflags "wasm32=-mbulk-memory"
