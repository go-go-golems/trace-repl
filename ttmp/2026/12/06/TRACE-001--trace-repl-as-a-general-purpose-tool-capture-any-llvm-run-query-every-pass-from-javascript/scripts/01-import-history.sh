#!/usr/bin/env bash
# Reproduces the history import of TRACE-001 Step 2: extract every commit that touched trace-repl in ds-js-os
# (tools/trace-repl since 2026-11-22, cmd/trace-repl and pkg/trace* before) into a scratch clone, laid out as
# cmd/trace-repl (command, doc, examples, README) and pkg/trace*, then merge it into this repository.
# ds-js-os itself is only read: the clone is a fresh --no-local copy in SCRATCH.
#   scripts/01-import-history.sh DS_JS_OS_CHECKOUT SCRATCH_DIR
set -euo pipefail
src=$(cd "$1" && pwd); scratch=$2
repo=$(git -C "$(dirname "$0")" rev-parse --show-toplevel)
mkdir -p "$scratch"
rm -rf "$scratch/dsjs-history"
git clone --no-local --quiet "$src" "$scratch/dsjs-history"
cd "$scratch/dsjs-history"
git checkout -q main
git filter-repo --force \
  --path cmd/trace-repl/ --path-glob 'pkg/trace*' --path tools/trace-repl/ \
  --path-rename tools/trace-repl/pkg/:pkg/ --path-rename tools/trace-repl/:cmd/trace-repl/
# The extracted tree must equal ds-js-os's tools/trace-repl byte for byte.
diff -r pkg "$src/tools/trace-repl/pkg"
for d in doc examples; do diff -r "cmd/trace-repl/$d" "$src/tools/trace-repl/$d"; done
for f in main.go serve.go client.go main_test.go results_test.go README.md; do cmp "cmd/trace-repl/$f" "$src/tools/trace-repl/$f"; done
cd "$repo"
git remote add dsjs-history "$scratch/dsjs-history"
git fetch -q dsjs-history
# The template's empty cmd/trace-repl/main.go conflicts (add/add); the imported one wins.
git merge --allow-unrelated-histories --no-commit dsjs-history/main || true
git checkout --theirs cmd/trace-repl/main.go && git add cmd/trace-repl/main.go
git remote remove dsjs-history
echo "merge staged; commit it, then move doc/ to pkg/doc, examples/ to the root and rewrite the import paths"
