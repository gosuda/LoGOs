#!/usr/bin/env bash
set -euo pipefail

die() {
  printf 'bootstrap-priming: %s\n' "$*" >&2
  exit 1
}

shm=
sampler=
cleanup() {
  [[ -z $sampler ]] || kill "$sampler" 2>/dev/null || true
  [[ -z $shm ]] || rm -rf -- "$shm"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

mode=${1:-}
out=${2:-}
revision=${3:-HEAD}
if [[ $mode != verify && $mode != measure ]] || [[ -z $out ]]; then
  die "usage: GOROOT_BOOTSTRAP=<go1.24.6|go1.27+> bootstrap-priming.sh verify|measure <new-output-dir> [revision]"
fi
boot=${GOROOT_BOOTSTRAP:?set GOROOT_BOOTSTRAP to a go1.24.6 or go1.27+ toolchain}
boot=$(cd -- "$boot" && pwd -P) || die "cannot resolve GOROOT_BOOTSTRAP"
export GOROOT_BOOTSTRAP="$boot"
repo=$(git -C "$(dirname -- "${BASH_SOURCE[0]}")" rev-parse --show-toplevel)
commit=$(git -C "$repo" rev-parse --verify "$revision^{commit}")

unset GOROOT GOBIN GOOS GOARCH GOEXPERIMENT GOFLAGS GODEBUG GO_BUILDER_NAME GO_GCFLAGS GO_LDFLAGS CGO_ENABLED GOCACHEPROG
export GOTOOLCHAIN=local GOENV=off GOWORK=off
[[ $("$boot/bin/go" env GOVERSION) =~ ^go1\.(24\.6|2[7-9](\.[0-9]+|$)|[3-9][0-9](\.[0-9]+|$)) ]] || die "GOROOT_BOOTSTRAP must be go1.24.6 or go1.27+"
hostos=$("$boot/bin/go" env GOHOSTOS)
hostarch=$("$boot/bin/go" env GOHOSTARCH)

mkdir -p "$out"
out=$(cd -- "$out" && pwd -P)
[[ $(stat -f -c %T "$out") != tmpfs ]] || die "$out is on tmpfs, which write_bytes does not count"
mkdir "$out/home" "$out/tmp" "$out/cache" "$out/gopath"
export HOME=$out/home TMPDIR=$out/tmp GOCACHE=$out/cache GOPATH=$out/gopath
tree=$out/tree
git clone --quiet --no-checkout "$repo" "$tree"
git -C "$tree" checkout --quiet --detach "$commit"
version=$(head -n 1 "$tree/VERSION")

build() {
  local label=$1
  shift
  printf '== %s\n' "$label"
  (cd "$tree/src" && env "$@" bash make.bash) 2>&1 | tee "$out/$label.log"
}

drivers() {
  local want=$1 driver got
  cmp "$tree/bin/go" "$tree/bin/logos"
  for driver in go logos; do
    got=$("$tree/bin/$driver" version)
    printf '%s\n' "$got"
    [[ $got == "$driver version $want $hostos/$hostarch" ]] || die "$driver reported '$got', want $want"
  done
}

fingerprint() {
  local tools=pkg/tool/${hostos}_$hostarch
  (cd "$tree" && sha256sum bin/go bin/logos "$tools"/{asm,cgo,compile,cover,fix,link,preprofile,vet})
}

verify() {
  local target=arm64 driver dir
  [[ $hostarch != arm64 ]] || target=amd64

  build clean
  drivers "$version"
  fingerprint >"$out/clean.sha256"

  build unchanged
  drivers "$version"
  fingerprint | diff "$out/clean.sha256" -

  build experiment GOEXPERIMENT=nogreenteagc
  drivers "$version-X:nogreenteagc"

  build restored
  drivers "$version"
  fingerprint | diff "$out/clean.sha256" -

  build cross GOOS="$hostos" GOARCH="$target"
  drivers "$version"
  dir=$tree/bin/${hostos}_$target
  cmp "$dir/go" "$dir/logos"
  for driver in go logos; do
    "$tree/bin/go" version "$dir/$driver" | grep -Fx "$dir/$driver: $version"
  done
  printf 'bootstrap-priming: verified %s\n' "$commit"
}

written() {
  awk '$1 == "write_bytes:" { print $2 }' "/proc/$$/io"
}

disk() {
  { du -s -B1 "$1" 2>/dev/null || true; } | awk '{ n = $1 } END { print n + 0 }'
}

sample() {
  local peak=0 size
  while :; do
    size=$(disk "$1")
    if ((size > peak)); then
      peak=$size
      printf '%s\n' "$peak" >"$2"
    fi
    sleep 0.2
  done
}

total_seconds=0
total_compiles=0
total_written=0

stage() {
  local name=$1 dir=$2
  shift 2
  local trace=$shm/trace peak=$shm/peak before after start seconds compiles=- compiled=- status=0
  local -a tracer=()
  local traced=0
  printf '0\n' >"$peak"
  if [[ $TRACE != 0 && $name != run.bash ]]; then
    tracer=(strace -f -qq --seccomp-bpf -e trace=execve -o "$trace")
    traced=1
  fi
  sample "$tree/pkg/obj/go-build" "$peak" &
  sampler=$!
  before=$(written)
  start=$(date +%s.%N)
  (cd "$dir" && "${tracer[@]}" "$@") >"$out/$name.log" 2>&1 || status=$?
  seconds=$(awk -v a="$start" -v b="$(date +%s.%N)" 'BEGIN { printf "%.1f", b - a }')
  after=$(written)
  kill "$sampler"
  wait "$sampler" 2>/dev/null || true
  sampler=
  total_seconds=$(awk -v a="$total_seconds" -v b="$seconds" 'BEGIN { printf "%.1f", a + b }')
  total_written=$((total_written + after - before))
  if [[ $traced == 1 ]]; then
    compiles=$(awk '/execve\("[^"]*\/compile", / && !/"-V=full"/ && !/ = -1 / { n++ } END { print n + 0 }' "$trace")
    total_compiles=$((total_compiles + compiles))
    compiled=$total_compiles
  fi
  printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "$name" "$status" "$seconds" "$compiles" "$((after - before))" \
    "$(<"$peak")" "$(disk "$GOCACHE")" "$total_seconds" "$compiled" "$total_written" |
    tee -a "$out/measure.tsv"
  return "$status"
}

measure() {
  TRACE=${TRACE:-1}
  [[ $TRACE == 0 ]] || command -v strace >/dev/null || die "strace is required unless TRACE=0"
  shm=$(mktemp -d /dev/shm/bootstrap-priming.XXXXXX)
  mkdir "$out/workload"
  printf 'module workload\n\ngo 1.27\n' >"$out/workload/go.mod"
  cat >"$out/workload/main.go" <<'EOF'
package main

import (
	"fmt"
	"log"
	"net/http"
)

func hello(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "hello") }

func main() { log.Fatal(http.ListenAndServe("localhost:0", http.HandlerFunc(hello))) }
EOF
  cat >"$out/workload/main_test.go" <<'EOF'
package main

import (
	"net/http/httptest"
	"testing"
)

func TestHello(t *testing.T) {
	w := httptest.NewRecorder()
	hello(w, httptest.NewRequest("GET", "/", nil))
	if got := w.Body.String(); got != "hello" {
		t.Fatalf("body = %q", got)
	}
}
EOF
  printf 'revision\t%s\n' "$commit" >"$out/measure.tsv"
  printf 'stage\tstatus\tseconds\tcompiles\twrite_bytes\tprivate_cache_peak_bytes\tuser_cache_bytes\ttotal_seconds\ttotal_compiles\ttotal_write_bytes\n' |
    tee -a "$out/measure.tsv"
  stage make.bash "$tree/src" bash make.bash
  stage first-build "$out/workload" "$tree/bin/go" build ./...
  stage first-test "$out/workload" "$tree/bin/go" test -count=1 ./...
  stage run.bash "$tree/src" bash run.bash --no-rebuild
}

"$mode"
