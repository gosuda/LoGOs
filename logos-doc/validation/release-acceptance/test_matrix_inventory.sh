#!/usr/bin/env bash
# Exercise matrix_gate with drivers whose target-specific package sets differ.
set -euo pipefail
repo=$(cd "$(dirname "$0")/../../.." && pwd)
cd "$repo/src"
evidence=$(mktemp -d)
trap 'rm -rf -- "${evidence:?}"' EXIT
source <(sed -n '/^matrix_gate() {$/,/^}$/p' "$repo/.github/scripts/release-acceptance.sh")

bootstrap() { :; }
clean_tip() { :; }
verify_script() { :; }
go() {
  [[ $* == 'list std cmd' ]]
  printf '%s\n' cmd/go os runtime/race/internal/amd64v1
}
logos() {
  [[ $* == "list -O=$tier std cmd" ]]
  printf '%s\n' cmd/go logos/binary os runtime/race/internal/amd64v3
}
run() {
  local stage=$1
  shift
  [[ $stage != skip-contract ]] || return 0
  [[ $1 == "$tool" && $2 == test && $3 == "-O=$tier" ]]
  while [[ $1 != -skip ]]; do shift; done
  shift 2
  printf '%s\n' "$@" > "$evidence/$stage"
}
for tool in go logos; do
  if [[ $tool == go ]]; then
    expected=(cmd/go runtime/race/internal/amd64v1)
  else
    expected=(cmd/go logos/binary runtime/race/internal/amd64v3)
  fi
  for tier in 1 2 3; do
    rm -f "$evidence/matrix-bulk" "$evidence/matrix-os"
    matrix_gate "$tool" "$tier"
    diff -u <(printf '%s\n' "${expected[@]}") "$evidence/matrix-bulk"
    diff -u <(printf '%s\n' os) "$evidence/matrix-os"
  done
done
