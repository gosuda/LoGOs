#!/usr/bin/env bash
set -euo pipefail

(( $# == 1 )) || { echo "usage: $0 output-directory" >&2; exit 2; }
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../.." && pwd -P)
[[ -x "$root/bin/go" ]] || { echo "build the toolchain first: $root/bin/go" >&2; exit 2; }
mkdir -p -- "$1"
out=$(cd -- "$1" && pwd -P)
cache=$(mktemp -d)
trap 'rm -rf -- "${cache:?}"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

git -C "$root" rev-parse HEAD > "$out/revision.txt"
cd -- "$root/src"
if ! env GOROOT="$root" GOCACHE="$cache" GOCACHEPROG= GOENV=off GOWORK=off GOFLAGS= GOTOOLCHAIN=local GOCOMPILEDEBUG= \
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v3 GOEXPERIMENT=simd \
	"$root/bin/go" build -gcflags=all=-d=ssa/autovec/debug=1 std cmd > "$out/diagnostics.txt" 2>&1; then
	tail -n 20 "$out/diagnostics.txt" >&2
	exit 1
fi

awk -v src="$root/src/" '
match($0, /: autovec(torized| rejected loop) /) {
	pos = substr($0, 1, RSTART - 1)
	sub(/^\.\//, "", pos)
	sub(/^\$GOROOT\/src\//, "", pos)
	if (index(pos, src) == 1) pos = substr(pos, length(src) + 1)
	reason = "accepted"
	if ($0 ~ /: autovec rejected loop /) {
		reason = $0
		sub(/.* at block [0-9]+: /, "", reason)
	}
	print reason "\t" pos
}' "$out/diagnostics.txt" | LC_ALL=C sort -u > "$out/loops.tsv"

awk -F '\t' '
{ count[$1]++; if (!($1 in example)) example[$1] = $2 }
END { for (reason in count) print count[reason] "\t" reason "\t" example[reason] }
' "$out/loops.tsv" | LC_ALL=C sort -t $'\t' -k1,1nr -k2,2 | tee "$out/summary.tsv"
