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
command -v jq >/dev/null || die "missing jq"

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
trap 'rm -f -- "$test_output"' EXIT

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
		cat "$test_output" >&2
		die "test failed in $module"
	fi
	module_test_sources=("$module"/**/*_test.lgo)
	[[ ${#module_test_sources[@]} -gt 0 ]] || die "no _test.lgo tests in $module"
	declared_tests=$(grep -h -o -E '^func Test[A-Za-z0-9_]+\([A-Za-z_][A-Za-z0-9_]*[[:space:]]+\*testing\.T[[:space:]]*\)' -- "${module_test_sources[@]}" | sed -E 's/^func (Test[A-Za-z0-9_]+)\(.*/\1/' | LC_ALL=C sort -u) || true
	[[ -n $declared_tests ]] || die "no declared standard Test(*testing.T) in $module"
	if ! jq -n -e --arg declared_tests "$declared_tests" '
		reduce inputs as $e ({};
			if ($e.Package // "") == "" then
				.
			else
				.[$e.Package] |= (
					(. // {package_pass: false, test_pass: false, bad: false, passed_tests: []})
					| if $e.Action == "skip" or $e.Action == "fail" then
						.bad = true
					elif $e.Action == "pass" and (($e.Test // "") == "") then
						.package_pass = true
					elif $e.Action == "pass" and (($e.Test // "") != "") and ((($e.Test // "") | contains("/")) | not) then
						.test_pass = true | .passed_tests += [$e.Test]
					else
						.
					end
				)
			end
		)
		| (length > 0)
			and all(.[]; .package_pass and .test_pass and (.bad | not))
			and ((($declared_tests | split("\n") | map(select(length > 0))) - ([.[].passed_tests[]] | unique)) | length == 0)
	' "$test_output" >/dev/null; then
		cat "$test_output" >&2
		die "test output lacks a named package pass without skip or fail, or a declared top-level test is missing/not passing in $module"
	fi
	printf 'check-language: ok %s\n' "$module"
done

printf 'check-language: %d module(s) passed\n' "${#modules[@]}"
