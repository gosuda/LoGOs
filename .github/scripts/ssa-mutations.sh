#!/usr/bin/env bash
set -euo pipefail

if [[ ${AUTOVEC_SKIP_SELFTEST:-0} != 1 ]]; then
  bash "$(dirname "$0")/test-ssa-shift-probe.sh" "$RUNNER_TEMP/autovec-overlay"
fi

staging=$(mktemp -d "${RUNNER_TEMP:?}/autovec-preflight.XXXXXX")
cleanup() {
  rm -rf -- "$staging"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

names=()

prepare() {
  local name=$1 source=$2 old=$3 replacement=$4 dir="$staging/autovec-$1-mutation"
  local final_dir="$RUNNER_TEMP/autovec-$1-mutation"
  local err_file="$staging/$1.err"
  mkdir -p "$dir" "$final_dir"
  if ! "$RUNNER_TEMP/autovec-overlay" "$source" "$old" "$replacement" "$final_dir" > "$dir/overlay.json" 2> "$err_file"; then
    rm -rf -- "$final_dir"
    cat "$err_file" >&2 || true
    printf 'autovec preflight failed: %s in %s: %s\n' "$name" "$source" "$old" >&2
    for prev in "${names[@]}"; do
      rm -rf -- "$RUNNER_TEMP/autovec-$prev-mutation"
    done
    exit 1
  fi
  mv "$dir/overlay.json" "$final_dir/overlay.json"
  names+=("$name")
}

ssa=${AUTOVEC_SSA_SOURCE:-cmd/compile/internal/ssa/autovec_logos.go}
rt=${AUTOVEC_RUNTIME_SOURCE:-runtime/autovec_logos.go}

prepare tail "$ssa" 'h.SetControl(h.NewValue2(pos, OpLess64,' 'h.SetControl(h.NewValue2(pos, OpLeq64,'
prepare fault "$rt" 'return getg().paniconfault' 'return false'
prepare signed-shift "$ssa" 'return lane.signedRight, true' 'return lane.right, true'
prepare alias "$ssa" 'OpLeq64U, typ.Bool, count, distance' 'OpLeq64U, typ.Bool, end, distance'
