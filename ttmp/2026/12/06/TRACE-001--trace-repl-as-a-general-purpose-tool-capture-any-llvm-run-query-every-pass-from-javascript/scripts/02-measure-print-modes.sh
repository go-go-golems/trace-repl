#!/usr/bin/env bash
# Measures how big and how slow LLVM 18's printing modes are for one huge function, to choose capture's defaults.
# Run on uu.local after `. ~/ctk-uu/env` (never time on the laptop):
#   scripts/02-measure-print-modes.sh SOURCE.c FUNCTION TARGET WORKDIR [extra clang flags...]
# e.g. 02-measure-print-modes.sh ~/ctk-uu/_third_party/sqlite-3.54.1/0/sqlite-amalgamation-3540100/sqlite3.c \
#        sqlite3VdbeExec x86_64-unknown-linux-gnu /tmp/m-sqlite -DSQLITE_THREADSAFE=0 -DSQLITE_OMIT_LOAD_EXTENSION=1
# Prints one TSV row per run: mode, seconds, max RSS (KiB), bytes on stderr, IR dump headers, "omitted" headers.
set -euo pipefail
src=$1 fn=$2 target=$3 work=$4; shift 4
mkdir -p "$work"; cd "$work"
row() { # name, log, timefile
  local s r b h o
  s=$(awk -F': ' '/Elapsed \(wall clock\)/{print $2}' "$3"); r=$(awk -F': ' '/Maximum resident/{print $2}' "$3")
  b=$(stat -c %s "$2"); h=$(grep -c 'IR Dump After' "$2" || true); o=$(grep -c 'omitted because no change' "$2" || true)
  printf '%s\t%s\t%s\t%s\t%s\t%s\n' "$1" "$s" "$r" "$b" "$h" "$o"
}
printf 'mode\twall\tmaxRSSKiB\tbytes\theaders\tomitted\n'
/usr/bin/time -v -o t.clang clang-18 --target="$target" -O2 -Xclang -disable-llvm-passes -fno-discard-value-names \
  -S -emit-llvm "$@" "$src" -o raw.ll 2>clang.log
printf 'clang-raw\t%s\t%s\t%s\t-\t-\n' "$(awk -F': ' '/Elapsed/{print $2}' t.clang)" "$(awk -F': ' '/Maximum resident/{print $2}' t.clang)" "$(stat -c %s raw.ll)"
/usr/bin/time -v -o t.plain opt-18 -passes='default<O2>' raw.ll -o opt.bc 2>plain.log; row opt-plain plain.log t.plain
/usr/bin/time -v -o t.paa opt-18 -passes='default<O2>' -debug-pass-manager -print-after-all -filter-print-funcs="$fn" \
  -disable-output raw.ll 2>paa.log; row opt-print-after-all paa.log t.paa
/usr/bin/time -v -o t.pc opt-18 -passes='default<O2>' -debug-pass-manager -print-changed -filter-print-funcs="$fn" \
  -disable-output raw.ll 2>pc.log; row opt-print-changed pc.log t.pc
/usr/bin/time -v -o t.pcq opt-18 -passes='default<O2>' -print-changed=quiet -filter-print-funcs="$fn" \
  -disable-output raw.ll 2>pcq.log; row opt-print-changed-quiet pcq.log t.pcq
/usr/bin/time -v -o t.rem opt-18 -passes='default<O2>' -pass-remarks-output=remarks.yaml -disable-output raw.ll 2>rem.log
printf 'opt-remarks-all\t%s\t%s\t%s\t%s\t-\n' "$(awk -F': ' '/Elapsed/{print $2}' t.rem)" "$(awk -F': ' '/Maximum resident/{print $2}' t.rem)" "$(stat -c %s remarks.yaml)" "$(grep -c '^--- !' remarks.yaml)"
/usr/bin/time -v -o t.llc llc-18 -O2 opt.bc -o /dev/null 2>llc-plain.log; row llc-plain llc-plain.log t.llc
/usr/bin/time -v -o t.lpaa llc-18 -O2 -print-after-all -filter-print-funcs="$fn" opt.bc -o /dev/null 2>lpaa.log; row llc-print-after-all lpaa.log t.lpaa
/usr/bin/time -v -o t.lpc llc-18 -O2 -print-changed -filter-print-funcs="$fn" opt.bc -o /dev/null 2>lpc.log; row llc-print-changed lpc.log t.lpc
for f in paa.log pc.log lpaa.log; do printf 'gzip -6 %s\t%s\n' "$f" "$(gzip -6 -c "$f" | wc -c)"; done
