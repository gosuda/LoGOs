# Paired cmd/gofmt builds on Linux

Measure the same program with two LoGOs toolchains. A fresh GOCACHE
captures the cost of compiling the command and its dependencies. A second
build changes the default for `gofmt -s` with a source overlay and reuses
that cache. The program must print the expected bytes before and after
the edit. A stale executable fails the second check.

## Reproduce

Use two clean Git checkouts. Both must have the same `src/cmd/gofmt`
tree. Build each compiler from its own revision with the same bootstrap
toolchain. A clean Git status alone cannot prove the provenance of a
prebuilt compiler. Run the commands below in the checkout containing
this harness. Set `GOROOT_BOOTSTRAP` to an absolute path first.

```sh
set -eu
: "${GOROOT_BOOTSTRAP:?set the bootstrap toolchain directory}"
work=$(mktemp -d "$HOME/weekly.XXXXXXXX")
old=65364adb3100e9a7e12afa3a86ac03b33b0d1ccc
new=4545b02a30a704566dee9832b7e8d6ad3133ecc2
for rev in "$old" "$new"; do
    git worktree add --detach "$work/$rev" "$rev"
    workers=7
    if [ "$rev" = "$new" ]; then workers=5; fi
    (cd "$work/$rev/src" && GOENV=off GOTOOLCHAIN=local GOMAXPROCS="$workers" \
        LOGOSCACHEBUDGET=off \
        GOCACHE="$work/cache-$rev" GOROOT_BOOTSTRAP="$GOROOT_BOOTSTRAP" ./make.bash)
    "$work/$rev/bin/go" version
done
d=logos-doc/measurements/weekly
"$GOROOT_BOOTSTRAP/bin/go" test -count=1 "$d"/*.go
"$GOROOT_BOOTSTRAP/bin/go" build -o "$work/measure" "$d/measure_linux.go"
TMPDIR="$work" taskset -c 0-3 "$work/measure" -pairs 8 "$work/$old" "$work/$new" > "$work/results.jsonl"
```

Place the temporary directory on the filesystem you want to measure.
Choose four available CPUs on your host. Keep this set fixed. Use an even
pair count so each revision runs first equally often. Discard incomplete
runs. A successful run emits two JSON records per pair. The first record
of pair 1 identifies the older revision.

## What the numbers mean

- Both trees use their own `bin/go build -p=4 -trimpath` with
  `GOMAXPROCS=4` and `CGO_ENABLED=0`. Cold means the build cache starts
  empty. The OS page cache may be warm. The edited build includes the
  overlay and relink.
- Wall time includes command startup. CPU time sums user and system time.
  Linux wait4 reports peak RSS for the largest individual process in KiB.
  Concurrent processes can use more memory in total.
- Cache bytes count regular files by allocated blocks immediately after
  each build. Hard links count once. The second value includes entries
  retained from the first build. Directory blocks and binaries outside
  GOCACHE are excluded.
- Program time includes startup and pipe I/O for a file with 2,048
  functions. Each cold build produces one warmup and five timed runs.
  The edited binary runs once to check the changed output.

## Week ending 2026-12-27 KST

[Source comparison](https://github.com/gosuda/LoGOs/compare/65364adb3100e9a7e12afa3a86ac03b33b0d1ccc...4545b02a30a704566dee9832b7e8d6ad3133ecc2) · [Raw measurements](results.jsonl)

Linux amd64, AMD EPYC 9V74, shared host, ext4, logical CPUs 0–3.
Bootstrap Go 1.27.4 built both Go 1.27.5 forks. The common gofmt tree was
`9e2b29efb378cadcd2c7850aed1082e5629fee14`. One unscored trial per tree
checked the harness before the recorded run.

On the 20 GiB build volume, the first bootstrap of 4545b02a reported
stale dependencies in four tools. A fresh checkout with the bootstrap
cache budget disabled and five workers passed. The older checkout used
seven workers and predates the automatic budget. The two builds of
4545b02a produced byte-identical go, compile and link executables.
The cause of the stale dependency report is still open. The measured
builds used each revision's default cache policy. Other compilation
work shared the host and ran on separate logical CPUs.

The two revision columns show median ± median absolute deviation across
eight builds each. For program time, take the median of each build's
five runs first. Change compares the two column medians. Paired change
is the median of the eight within-pair percentage changes. The last
column counts pairs where the later revision had a lower value.

| Metric | 65364adb | 4545b02a | Change | Paired change | Lower |
| --- | ---: | ---: | ---: | ---: | ---: |
| Cold wall (s) | 7.303 ± 0.271 | 7.082 ± 0.276 | -3.02% | -1.41% | 6/8 |
| Edit wall (ms) | 296.9 ± 10.6 | 311.1 ± 26.7 | +4.78% | +1.71% | 3/8 |
| Cold CPU (s) | 18.611 ± 0.460 | 18.670 ± 0.382 | +0.32% | -1.72% | 5/8 |
| Edit CPU (ms) | 477.0 ± 17.0 | 492.5 ± 32.4 | +3.24% | +1.97% | 4/8 |
| Program wall (ms) | 20.74 ± 2.05 | 21.77 ± 2.00 | +5.00% | +9.49% | 2/8 |
| Cold max RSS (MiB) | 277.54 ± 4.60 | 271.55 ± 4.40 | -2.16% | -2.46% | 6/8 |
| Edit max RSS (MiB) | 84.70 ± 0.93 | 81.16 ± 0.79 | -4.17% | -4.44% | 8/8 |
| Cold cache (MiB) | 47.496 ± 0.000 | 44.609 ± 0.000 | -6.08% | -6.08% | 8/8 |
| Cache after edit (MiB) | 48.063 ± 0.000 | 45.098 ± 0.000 | -6.17% | -6.17% | 8/8 |

Every pair used fewer cache blocks on the newer revision. After the edit
the saving was 3,108,864 bytes per build. The edit also used less peak
RSS in all eight pairs. Runtime changes ranged from −34.1% to +63.9%
within pairs. The higher runtime median needs a quieter replication.

This is one Go workload on a shared machine. The comparison includes
changes to dependencies, the driver and the runtime. It cannot identify
the effect of a single patch or predict cgo or native LoGOs performance.
