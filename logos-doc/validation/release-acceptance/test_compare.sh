#!/usr/bin/env bash
set -euo pipefail

export GITHUB_WORKSPACE=${1:?expected clean LoGOs checkout}
export GITHUB_JOB=repro-compare
TESTED_REVISION=$(git -C "$GITHUB_WORKSPACE" rev-parse HEAD)
RUNNER_TEMP=$(mktemp -d)
export TESTED_REVISION RUNNER_TEMP
trap 'rm -rf -- "${RUNNER_TEMP:?}"' EXIT
executor=$(realpath "$(dirname "$0")/../../../.github/scripts/release-acceptance.sh")
receipt=$(jq -cn --arg head "$TESTED_REVISION" \
  --arg tree "$(git -C "$GITHUB_WORKSPACE" rev-parse 'HEAD^{tree}')" \
  --arg src "$(git -C "$GITHUB_WORKSPACE" rev-parse HEAD:src)" '
  {head:$head,tree:$tree,src_tree:$src,host_fingerprint:("a"*64),
   recipe:{goamd64:"v3",goarm64:"v8.2",cgo:"0",experiment:"",flags:["-trimpath","-buildvcs=false"]},
   digests:{"repro/linux/amd64":("1"*64),"repro/linux/arm64":("2"*64),"repro/js/wasm":("3"*64),
            "order/linux/amd64":("4"*64),"order/linux/arm64":("5"*64),"order/js/wasm":("6"*64)}}')
second=$(jq -c '.host_fingerprint = ("b"*64)' <<< "$receipt")
failures=0
check() {
  local label=$1 expected=$2 actual=reject logged=false
  local verdict="$RUNNER_TEMP/logos-release-$GITHUB_JOB/evidence/compare.log"
  if [[ -f $verdict ]]; then : > "$verdict"; fi
  if REPRO_A=$3 REPRO_B=$4 bash "$executor" compare > "$RUNNER_TEMP/log" 2>&1; then
    actual=accept logged=true
  fi
  if [[ ! -s $verdict || $(< "$verdict") != "$logged" ]]; then
    cat "$RUNNER_TEMP/log" >&2
    exit 1
  fi
  if [[ $expected != "$actual" ]]; then
    printf '%s: expected %s, got %s\n' "$label" "$expected" "$actual" >&2
    failures=$((failures + 1))
  fi
}

check independent accept "$receipt" "$second"
check same-host reject "$receipt" "$receipt"
check missing-host reject "$receipt" "$(jq -c 'del(.host_fingerprint)' <<< "$second")"
check mismatch reject "$receipt" "$(jq -c '.digests["order/js/wasm"] = ("f"*64)' <<< "$second")"
check extra-document reject "$receipt" "$second $second"
for change in '.head = ("0"*40)' '.tree = ("0"*40)' 'del(.src_tree)' '.recipe.goarm64 = "v8.0"' \
  '.digests |= (.other = .["repro/js/wasm"] | del(.["repro/js/wasm"]))' \
  '.digests = null' '.digests["repro/linux/amd64"] = ("prefix\n" + "a"*64)' \
  '.digests["order/linux/amd64"] = null' '.digests["order/linux/arm64"] = ("x"*64)'; do
  check "$change" reject "$(jq -c "$change" <<< "$receipt")" "$(jq -c "$change" <<< "$second")"
done
printf 'Comparison contract failures: %d\n' "$failures"
exit "$failures"
