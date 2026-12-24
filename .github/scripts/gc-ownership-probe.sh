#!/usr/bin/env bash
# Run from src with the same experiment as the unmodified ownership test.
set -euo pipefail

if [[ ${GC_PROBE_SKIP_SELFTEST:-0} != 1 ]]; then
  bash "$(dirname "$0")/test-gc-ownership-probe.sh"
fi

case ",${GOEXPERIMENT:-}," in
  *,logosarena,*) ;;
  *)
    printf 'gc-ownership-probe: GOEXPERIMENT must include logosarena (got %q)\n' "${GOEXPERIMENT:-}" >&2
    exit 1
    ;;
esac

src_file=${GC_PROBE_SOURCE:-runtime/region_logos.go}
expected_blob=${GC_PROBE_EXPECTED_BLOB:-0429c5f5d6f795f7051e6956bd5e2e24b51b6fa8}
runs=${GC_PROBE_COUNT:-10}
arch_tag=${RUNNER_ARCH:-$(uname -m)}
workspace=${GITHUB_WORKSPACE:-$(cd .. && pwd)}

probe="$workspace/.outline/verify/gc-close-$arch_tag"
mkdir -p "$probe"

awk '
  /^func logosRegionReleaseChunks\(rec \*logosRegion\) \{$/ {
    in_release = 1
    seen++
  }
  in_release && /^\t\/\/ Detach the published root before any chunk becomes reusable\.$/ {
    comment_removed++
    next
  }
  in_release && /^\trec\.chunk = nil$/ {
    removed++
    next
  }
  in_release && /^}$/ {
    print "\trec.chunk = nil"
    in_release = 0
  }
  { print }
  END {
    if (in_release || seen != 1 || comment_removed != 1 || removed != 1) {
      exit 2
    }
  }
' "$src_file" > "$probe/region_logos.go"

# Save the change before checking the pin so drift is visible on failure.
status=0
diff -u "$src_file" "$probe/region_logos.go" > "$probe/ownership.diff" || status=$?
cat "$probe/ownership.diff"
test "$status" -eq 1

# Verify that only the single comment and detachment line moved, with zero unrelated edits.
awk '
  /^--- / || /^\+\+\+ / || /^@@ / { next }
  /^-/ { minus++; next }
  /^\+/ { plus++; next }
  END { exit !(minus == 2 && plus == 1) }
' "$probe/ownership.diff"

test "$(git hash-object "$probe/region_logos.go")" = "$expected_blob"

# Require the unmodified ownership test to pass under GOEXPERIMENT=logosarena first.
go test -count=1 -short -timeout=5m runtime -run '^TestLogosRegionReleaseOwnership$'

overlay_from=$src_file
if [[ $overlay_from != /* ]]; then
  overlay_from="$PWD/$overlay_from"
fi
jq -n --arg from "$overlay_from" --arg to "$probe/region_logos.go" \
  '{"Replace": {($from): $to}}' > "$probe/overlay.json"

set +e
go test -overlay="$probe/overlay.json" -count="$runs" -short -timeout=10m \
  runtime -run '^TestLogosRegionReleaseOwnership$' > "$probe/mutation.log" 2>&1
status=$?
set -e
cat "$probe/mutation.log"
test "$status" -eq 1
awk '
  /--- FAIL: TestLogosRegionReleaseOwnership/ { named = 1 }
  /published region root .* is also in a reusable chunk pool/ { diagnostic = 1 }
  /panic:|fatal error:|build failed|\[build failed\]|test timed out/ { unrelated = 1 }
  END { exit !(named && diagnostic && !unrelated) }
' "$probe/mutation.log"
