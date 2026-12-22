#!/usr/bin/env bash
set -euo pipefail
shopt -s nullglob globstar

die() {
	printf 'check-language: %s\n' "$*" >&2
	exit 1
}

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
logos="$script_dir/../../bin/logos"
fixtures="$script_dir/fixtures"

[[ -x $logos ]] || die "missing executable $logos"
command -v python3 >/dev/null || die "missing python3"

run() {
	env -u GOROOT -u GOFLAGS GOTOOLCHAIN=local GOWORK=off GOENV=off GOPROXY=off CGO_ENABLED=0 "$logos" "$@"
}

run version >/dev/null

modules=()
for module in "$fixtures"/*/; do
	[[ -d $module ]] || continue
	lgo_sources=("$module"/**/*.lgo)
	[[ ${#lgo_sources[@]} -gt 0 ]] || continue
	go_sources=("$module"/**/*.go)
	[[ ${#go_sources[@]} -eq 0 ]] || die "mixed Go and LoGOs sources in $module"
	[[ -f $module/go.mod ]] || die "missing go.mod in $module"
	test_sources=("$module"/**/*_test.lgo)
	[[ ${#test_sources[@]} -gt 0 ]] || die "no _test.lgo tests in $module"
	modules+=("${module%/}")
done

[[ ${#modules[@]} -gt 0 ]] || die "no LoGOs module discovered under $fixtures"

test_output=$(mktemp "${TMPDIR:-/tmp}/check-language.XXXXXX")
[[ $test_output == /* ]] || test_output="$PWD/$test_output"
trap 'rm -f -- "$test_output"' EXIT

die_test() {
	cat "$test_output" >&2
	if [[ -s $test_output ]] && (( $(tail -c 1 "$test_output" | wc -l) == 0 )); then
		printf '\n' >&2
	fi
	die "$1"
}

for required in inventory language parcel readings records tariffs; do
	present=0
	for module in "${modules[@]}"; do
		if [[ $(basename -- "$module") == "$required" ]]; then
			present=1
			break
		fi
	done
	[[ $present -eq 1 ]] || die "missing required fixture cohort $required under $fixtures"
done

for module in "${modules[@]}"; do
	(cd -- "$module" && run lint ./...)
	(cd -- "$module" && run build -o /dev/null ./...)
	if ! (cd -- "$module" && run test -json -count=1 ./...) > "$test_output"; then
		die_test "test failed in $module"
	fi
	module_test_sources=("$module"/**/*_test.lgo)
	[[ ${#module_test_sources[@]} -gt 0 ]] || die "no _test.lgo tests in $module"
	if ! (cd -- "$script_dir" && python3 - "$module" "$test_output" "${module_test_sources[@]}" <<'PY'
import sys
from pathlib import Path
from replay_backends import check_language

try:
    check_language(Path(sys.argv[1]), Path(sys.argv[2]), list(map(Path, sys.argv[3:])))
except (OSError, ValueError) as exc:
    sys.exit(str(exc))
PY
	); then
		die_test "invalid package or test sequence in $module"
	fi
	printf 'check-language: ok %s\n' "$module"
done

printf 'check-language: %d module(s) passed\n' "${#modules[@]}"
