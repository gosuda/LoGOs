#!/usr/bin/env bash
# Self-test for ssa-mutations.sh and ssa-shift-probe.sh (#616).
set -euo pipefail

scripts_dir=$(cd "$(dirname "$0")" && pwd)
repo_root=$(cd "$scripts_dir/../.." && pwd)
overlay_bin=${1:-}

scratch=$(mktemp -d)
trap 'rm -rf -- "${scratch:?}"' EXIT INT TERM

if [[ -z $overlay_bin ]]; then
  overlay_bin="$scratch/autovec-overlay"
  (cd "$repo_root/src" && go build -o "$overlay_bin" cmd/compile/internal/ssa/testdata/autovec_overlay.go)
fi
overlay_bin=$(realpath "$overlay_bin")

# 1. Preflight negative and positive controls on ssa-mutations.sh.
check_preflight() {
  local label=$1 ssa_file=$2 rt_file=$3 want_fail=$4 want_msg=$5
  local run_tmp="$scratch/preflight-$label"
  mkdir -p "$run_tmp"
  cp "$overlay_bin" "$run_tmp/autovec-overlay"
  local status=0
  (
    cd "$repo_root/src"
    RUNNER_TEMP="$run_tmp" \
      AUTOVEC_SKIP_SELFTEST=1 \
      AUTOVEC_SSA_SOURCE="$ssa_file" \
      AUTOVEC_RUNTIME_SOURCE="$rt_file" \
      bash "$scripts_dir/ssa-mutations.sh"
  ) > "$run_tmp/out.log" 2>&1 || status=$?

  if [[ $want_fail == 1 ]]; then
    if [[ $status -eq 0 ]]; then
      cat "$run_tmp/out.log" >&2
      printf 'test-ssa-shift-probe: %s unexpectedly succeeded\n' "$label" >&2
      exit 1
    fi
    grep -Fq "$want_msg" "$run_tmp/out.log"
    for mut in tail fault signed-shift alias; do
      if [[ -e "$run_tmp/autovec-$mut-mutation" ]]; then
        printf 'test-ssa-shift-probe: %s left partial mutation dir %s\n' "$label" "$mut" >&2
        exit 1
      fi
    done
  else
    if [[ $status -ne 0 ]]; then
      cat "$run_tmp/out.log" >&2
      printf 'test-ssa-shift-probe: %s failed with %d\n' "$label" "$status" >&2
      exit 1
    fi
    for mut in tail fault signed-shift alias; do
      test -s "$run_tmp/autovec-$mut-mutation/overlay.json"
    done
  fi
}

real_ssa="$repo_root/src/cmd/compile/internal/ssa/autovec_logos.go"
real_rt="$repo_root/src/runtime/autovec_logos.go"

check_preflight "valid" "$real_ssa" "$real_rt" 0 ""

zero_shift="$scratch/zero_shift.go"
sed 's/return lane\.signedRight, true/return lane.unsignedFallback, true/g' "$real_ssa" > "$zero_shift"
check_preflight "zero-signed-shift" "$zero_shift" "$real_rt" 1 "autovec preflight failed: signed-shift"

double_shift="$scratch/double_shift.go"
cp "$real_ssa" "$double_shift"
printf '\n// duplicate: return lane.signedRight, true\n' >> "$double_shift"
check_preflight "double-signed-shift" "$double_shift" "$real_rt" 1 "autovec preflight failed: signed-shift"

zero_alias="$scratch/zero_alias.go"
sed 's/OpLeq64U, typ\.Bool, count, distance/OpLeq64U, typ.Bool, missingCount, distance/g' "$real_ssa" > "$zero_alias"
check_preflight "late-zero-alias-rollback" "$zero_alias" "$real_rt" 1 "autovec preflight failed: alias"

# 2. ssa-shift-probe.sh negative and positive controls via stub `go` driver.
stub_dir="$scratch/stub-bin"
mkdir -p "$stub_dir"
cat > "$stub_dir/go" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
has_overlay=0
for arg in "$@"; do
  case "$arg" in
    -overlay=*) has_overlay=1 ;;
  esac
done

if [[ $has_overlay -eq 0 ]]; then
  if [[ ${STUB_BASELINE_FAIL:-0} -eq 1 ]]; then
    echo "FAIL baseline" >&2
    exit 1
  fi
  echo "ok  	cmd/compile/internal/ssa	0.010s"
  exit 0
fi

case "${STUB_MODE:?}" in
  pass)
    echo "ok  	cmd/compile/internal/ssa	0.010s"
    exit 0
    ;;
  build-fail)
    echo "FAIL	cmd/compile/internal/ssa [build failed]"
    exit 2
    ;;
  panic)
    cat <<'LOG'
--- FAIL: TestLogosAutovecExpressions (0.01s)
    --- FAIL: TestLogosAutovecExpressions/amd64/signedRight16/count1 (0.00s)
        autovec_expr_logos_test.go:117: missing vector operation ShiftAllRightInt16x8
panic: unexpected compiler fault
FAIL	cmd/compile/internal/ssa	0.010s
LOG
    exit 1
    ;;
  amd64-only)
    cat <<'LOG'
--- FAIL: TestLogosAutovecExpressions (0.01s)
    --- FAIL: TestLogosAutovecExpressions/amd64/signedRight16/count1 (0.00s)
        autovec_expr_logos_test.go:117: missing vector operation ShiftAllRightInt16x8
    --- FAIL: TestLogosAutovecExpressions/amd64/signedRight16/count15 (0.00s)
        autovec_expr_logos_test.go:117: missing vector operation ShiftAllRightInt16x8
    --- FAIL: TestLogosAutovecExpressions/amd64/signedRight32/count1 (0.00s)
        autovec_expr_logos_test.go:117: missing vector operation ShiftAllRightInt32x4
    --- FAIL: TestLogosAutovecExpressions/amd64/signedRight32/count31 (0.00s)
        autovec_expr_logos_test.go:117: missing vector operation ShiftAllRightInt32x4
FAIL	cmd/compile/internal/ssa	0.010s
LOG
    exit 1
    ;;
  full-matrix)
    cat <<'LOG'
--- FAIL: TestLogosAutovecExpressions (0.01s)
    --- FAIL: TestLogosAutovecExpressions/amd64/signedRight16/count1 (0.00s)
        autovec_expr_logos_test.go:117: missing vector operation ShiftAllRightInt16x8
    --- FAIL: TestLogosAutovecExpressions/amd64/signedRight16/count15 (0.00s)
        autovec_expr_logos_test.go:117: missing vector operation ShiftAllRightInt16x8
    --- FAIL: TestLogosAutovecExpressions/amd64/signedRight32/count1 (0.00s)
        autovec_expr_logos_test.go:117: missing vector operation ShiftAllRightInt32x4
    --- FAIL: TestLogosAutovecExpressions/amd64/signedRight32/count31 (0.00s)
        autovec_expr_logos_test.go:117: missing vector operation ShiftAllRightInt32x4
    --- FAIL: TestLogosAutovecExpressions/arm64/signedRight16/count1 (0.00s)
        autovec_expr_logos_test.go:117: missing vector operation ShiftAllRightInt16x8
    --- FAIL: TestLogosAutovecExpressions/arm64/signedRight16/count15 (0.00s)
        autovec_expr_logos_test.go:117: missing vector operation ShiftAllRightInt16x8
    --- FAIL: TestLogosAutovecExpressions/arm64/signedRight32/count1 (0.00s)
        autovec_expr_logos_test.go:117: missing vector operation ShiftAllRightInt32x4
    --- FAIL: TestLogosAutovecExpressions/arm64/signedRight32/count31 (0.00s)
        autovec_expr_logos_test.go:117: missing vector operation ShiftAllRightInt32x4
FAIL	cmd/compile/internal/ssa	0.010s
LOG
    exit 1
    ;;
esac
EOF
chmod +x "$stub_dir/go"

check_probe() {
  local label=$1 mode=$2 baseline_fail=$3 want_exit=$4
  local run_tmp="$scratch/probe-$label"
  mkdir -p "$run_tmp"
  printf '{"Replace":{}}\n' > "$run_tmp/overlay.json"
  local status=0
  (
    cd "$repo_root/src"
    PATH="$stub_dir:$PATH" \
      RUNNER_TEMP="$run_tmp" \
      STUB_MODE="$mode" \
      STUB_BASELINE_FAIL="$baseline_fail" \
      bash "$scripts_dir/ssa-shift-probe.sh" "$run_tmp/overlay.json"
  ) > "$run_tmp/probe.out" 2>&1 || status=$?

  if [[ $want_exit == 0 && $status -ne 0 ]]; then
    cat "$run_tmp/probe.out" >&2
    printf 'test-ssa-shift-probe: probe %s failed with %d, want 0\n' "$label" "$status" >&2
    exit 1
  fi
  if [[ $want_exit != 0 && $status -eq 0 ]]; then
    cat "$run_tmp/probe.out" >&2
    printf 'test-ssa-shift-probe: probe %s unexpectedly passed\n' "$label" >&2
    exit 1
  fi
}

check_probe "baseline-fail" "full-matrix" 1 1
check_probe "mutant-pass" "pass" 0 1
check_probe "build-fail" "build-fail" 0 1
check_probe "panic" "panic" 0 1
check_probe "amd64-only" "amd64-only" 0 1
check_probe "full-matrix" "full-matrix" 0 0
