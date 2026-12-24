#!/usr/bin/env bash
# Self-test for gc-ownership-probe.sh negative and positive controls (#620).
set -euo pipefail

scripts_dir=$(cd "$(dirname "$0")" && pwd)
repo_root=$(cd "$scripts_dir/../.." && pwd)
real_src="$repo_root/src/runtime/region_logos.go"

scratch=$(mktemp -d)
trap 'rm -rf -- "${scratch:?}"' EXIT INT TERM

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
    echo "--- FAIL: TestLogosRegionReleaseOwnership (0.01s)"
    echo "FAIL	runtime	0.010s"
    exit 1
  fi
  echo "ok  	runtime	0.010s"
  exit 0
fi

case "${STUB_MODE:?}" in
  pass)
    echo "ok  	runtime	0.010s"
    exit 0
    ;;
  build-fail)
    echo "FAIL	runtime [build failed]"
    exit 2
    ;;
  timeout)
    echo "panic: test timed out after 10m0s"
    echo "FAIL	runtime	600.00s"
    exit 1
    ;;
  unrelated-panic)
    cat <<'LOG'
--- FAIL: TestLogosRegionReleaseOwnership (0.01s)
    region_test.go:42: published region root 0xc000100000 is also in a reusable chunk pool
fatal error: unexpected signal during runtime execution
FAIL	runtime	0.010s
LOG
    exit 1
    ;;
  wrong-failure)
    cat <<'LOG'
--- FAIL: TestLogosRegionReleaseOwnership (0.01s)
    region_test.go:42: some other assertion failed
FAIL	runtime	0.010s
LOG
    exit 1
    ;;
  published-root)
    cat <<'LOG'
--- FAIL: TestLogosRegionReleaseOwnership (0.01s)
    region_test.go:42: published region root 0xc000100000 is also in a reusable chunk pool
FAIL	runtime	0.010s
LOG
    exit 1
    ;;
esac
EOF
chmod +x "$stub_dir/go"

run_case() {
  local label=$1 src=$2 exp=$3 mode=$4 base_fail=$5 want_exit=$6
  local ws="$scratch/ws-$label"
  mkdir -p "$ws"
  local status=0
  (
    cd "$repo_root/src"
    PATH="$stub_dir:$PATH" \
      GC_PROBE_SKIP_SELFTEST=1 \
      GC_PROBE_SOURCE="$src" \
      GC_PROBE_COUNT=2 \
      GOEXPERIMENT="$exp" \
      GITHUB_WORKSPACE="$ws" \
      RUNNER_ARCH="selftest" \
      STUB_MODE="$mode" \
      STUB_BASELINE_FAIL="$base_fail" \
      bash "$scripts_dir/gc-ownership-probe.sh"
  ) > "$ws/out.log" 2>&1 || status=$?

  if [[ $want_exit == 0 && $status -ne 0 ]]; then
    cat "$ws/out.log" >&2
    printf 'test-gc-ownership-probe: %s failed with %d, want 0\n' "$label" "$status" >&2
    exit 1
  fi
  if [[ $want_exit != 0 && $status -eq 0 ]]; then
    cat "$ws/out.log" >&2
    printf 'test-gc-ownership-probe: %s unexpectedly passed\n' "$label" >&2
    exit 1
  fi
}

# 1. Missing GOEXPERIMENT=logosarena rejected.
run_case "missing-experiment" "$real_src" "" "published-root" 0 1

# 2. Absent detachment anchor rejected before go test.
absent_src="$scratch/absent_anchor.go"
sed 's/\trec\.chunk = nil/\t\/\/ missing anchor/' "$real_src" > "$absent_src"
run_case "absent-anchor" "$absent_src" "logosarena" "published-root" 0 1

# 3. Absent comment anchor rejected before go test.
absent_comment="$scratch/absent_comment.go"
sed '/Detach the published root before any chunk becomes reusable/d' "$real_src" > "$absent_comment"
run_case "absent-comment" "$absent_comment" "logosarena" "published-root" 0 1

# 4. Doubled detachment anchor inside logosRegionReleaseChunks rejected.
doubled_src="$scratch/doubled_anchor.go"
awk '
  /^\trec\.chunk = nil$/ && !dup { print; print; dup = 1; next }
  { print }
' "$real_src" > "$doubled_src"
run_case "doubled-anchor" "$doubled_src" "logosarena" "published-root" 0 1

# 5. Unrelated byte edit rejected by reviewed blob digest check.
unrelated_edit="$scratch/unrelated_edit.go"
cp "$real_src" "$unrelated_edit"
printf '\n// unrelated trailing comment\n' >> "$unrelated_edit"
run_case "unrelated-byte-edit" "$unrelated_edit" "logosarena" "published-root" 0 1

# 6. Baseline failure, mutant pass, build failure, timeout, unrelated panic, wrong failure rejected.
run_case "baseline-fail" "$real_src" "logosarena" "published-root" 1 1
run_case "mutant-pass" "$real_src" "logosarena" "pass" 0 1
run_case "build-fail" "$real_src" "logosarena" "build-fail" 0 1
run_case "timeout" "$real_src" "logosarena" "timeout" 0 1
run_case "unrelated-panic" "$real_src" "logosarena" "unrelated-panic" 0 1
run_case "wrong-failure" "$real_src" "logosarena" "wrong-failure" 0 1

# 7. Valid source + published-root diagnostic passes.
run_case "valid-published-root" "$real_src" "logosarena" "published-root" 0 0
