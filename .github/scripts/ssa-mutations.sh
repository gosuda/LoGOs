#!/usr/bin/env bash
set -euo pipefail
pending=''
trap 'if [[ -n $pending ]]; then rm -f -- "$pending"; fi' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

prepare() {
  local name=$1 source=$2 old=$3 replacement=$4 dir="$RUNNER_TEMP/autovec-$1-mutation"
  mkdir "$dir"
  pending="$dir/overlay.json"
  if ! "$RUNNER_TEMP/autovec-overlay" "$source" "$old" "$replacement" "$dir" > "$pending"; then
    printf 'autovec preflight failed: %s in %s: %s\n' "$name" "$source" "$old" >&2
    exit 1
  fi
  pending=''
}

ssa=cmd/compile/internal/ssa/autovec_logos.go
prepare tail "$ssa" 'h.SetControl(h.NewValue2(pos, OpLess64,' 'h.SetControl(h.NewValue2(pos, OpLeq64,'
prepare fault runtime/autovec_logos.go 'return getg().paniconfault' 'return false'
prepare signed-shift "$ssa" 'return lane.signedRight, true' 'return lane.right, true'
prepare alias "$ssa" 'OpLeq64U, typ.Bool, count, distance' 'OpLeq64U, typ.Bool, end, distance'
