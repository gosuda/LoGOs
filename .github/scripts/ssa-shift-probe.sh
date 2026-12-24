#!/usr/bin/env bash
# Run from src after building autovec-overlay on either native host.
set -euo pipefail
if (( $# == 0 )); then
  bash ../.github/scripts/ssa-mutations.sh
fi
overlay=${1-"$RUNNER_TEMP/autovec-signed-shift-mutation/overlay.json"}
log="$RUNNER_TEMP/autovec-evidence/shift-mutation.txt"
mkdir -p "$(dirname "$log")"

go test -count=1 -short cmd/compile/internal/ssa -run '^TestLogosAutovecExpressions$'
status=0
go test -count=1 -short -overlay="$overlay" cmd/compile/internal/ssa \
  -run '^TestLogosAutovecExpressions$' > "$log" 2>&1 || status=$?
cat "$log"
test "$status" -eq 1
if grep -Eq 'panic:|fatal error:|build failed|\[build failed\]|test timed out' "$log"; then
  exit 1
fi

for arch in amd64 arm64; do
  for sub in "signedRight16/count1" "signedRight16/count15" "signedRight32/count1" "signedRight32/count31"; do
    grep -Fq -- "--- FAIL: TestLogosAutovecExpressions/$arch/$sub " "$log"
  done
done

test "$(grep -c -- '--- FAIL: TestLogosAutovecExpressions/' "$log")" -eq 8
test "$(grep -cF 'missing vector operation ShiftAllRightInt16x8' "$log")" -eq 4
test "$(grep -cF 'missing vector operation ShiftAllRightInt32x4' "$log")" -eq 4
