#!/usr/bin/env bash
# Run from src after building autovec-overlay on either native host.
set -euo pipefail
mutation="$RUNNER_TEMP/autovec-shift-mutation"
log="$RUNNER_TEMP/autovec-evidence/shift-mutation.txt"
mkdir "$mutation"
"$RUNNER_TEMP/autovec-overlay" cmd/compile/internal/ssa/autovec_logos.go \
  'return lane.signedRight, true' 'return lane.right, true' "$mutation" > "$mutation/overlay.json"

go test -count=1 -short cmd/compile/internal/ssa -run '^TestLogosAutovecExpressions$'
status=0
go test -count=1 -short -overlay="$mutation/overlay.json" cmd/compile/internal/ssa \
  -run '^TestLogosAutovecExpressions$' > "$log" 2>&1 || status=$?
cat "$log"
test "$status" -eq 1
grep -E 'missing vector operation ShiftAllRightInt(16x8|32x4)' "$log"
if grep -Eq 'panic:|fatal error:|build failed|test timed out' "$log"; then
  exit 1
fi
