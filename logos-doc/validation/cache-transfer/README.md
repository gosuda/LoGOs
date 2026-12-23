# CI transfers only `tree.tgz` (#443)

`setup.sh` packs, transfers and extracts only `tree.tgz`. `make.bash` moves to a private build cache after building `cmd/dist`, so the default `GOCACHE` snapshot held no output of the new toolchain. No suite has a measured exception, and developer cache defaults are unchanged.

Use this offline collector before adding a `cache.tgz` transfer back for a suite. Keep `tree.tgz` in both arms. A local probe alone cannot justify adding an artifact.

## Collect the baseline

Run from the checkout on a disposable Linux runner after `setup.sh build`, with Git, GNU tar, Python 3.10+ and the pinned tools on PATH. Use a new directory outside the checkout for every job. Set `RUNNER_CLASS` to the actual runner hardware/image class, not the job name.

```sh
bash .github/scripts/cache-transfer.sh producer \
  --runner-class "$RUNNER_CLASS" --out "$RUNNER_TEMP/producer"
```

This repeats setup's `git ls-files -z -o -i --exclude-standard` tree pack and packs the home-relative `go env GOCACHE` as the candidate snapshot into `producer/tc/`. Retain `producer.json` and use **those exact archives** for the matched measurement. Don't mix a second pack's timing with an earlier `~/tc` upload. The supported snapshot is a home-relative `go-build` directory. An absent cache yields no warm evidence.

For each consumer, transfer the producer's `tc/` directory to a location outside the checkout and run the collector after `setup.sh restore` has overlaid the same tree onto the same source checkout. Pass `--tc` for that directory; the default is `~/tc`. Never extract `tree.tgz` into an empty workspace: it holds ignored build outputs, not the tracked source.

```sh
bash .github/scripts/cache-transfer.sh consumer \
  --runner-class "$RUNNER_CLASS" --suite stdlib \
  --tc "$RUNNER_TEMP/saved-tc" --out "$RUNNER_TEMP/consumer"
```

Repeat with `--cold-first` on an independent pair. Sample all four fixed probes:

| Suite | First `go test -count=1` workload |
| --- | --- |
| `stdlib` | `strings` |
| `compiler` | `cmd/compile/internal/ssa` |
| `logos` | `cmd/go` replay of `TestScript/logos_constmap_switch` |
| `nopath` | Stock Go `strings`, outside the checkout with the workspace tool paths removed and no forced `GOROOT` |

Each arm uses its own temporary home and `GOCACHE`. Only the warm arm extracts the snapshot. The collector measures GNU tar time separately from archive inspection and reports compressed archive bytes and regular-file payload bytes. It retains test events, stderr and the Go action graph under `warm/` and `cold/`. A probe restored hit requires a command-free build action with a matching pre-probe disk-cache action ID and build ID, excluding installed targets. `other_reuse` is not credited to the snapshot. The graph covers the outer Go command, not nested invocations inside a test. The samples do not replace full CI coverage or the dogfood corpus.

For a local diagnostic, `snapshot --suite stdlib --runner-class "$RUNNER_CLASS" --out "$RUNNER_TEMP/sample"` combines both steps on an already built checkout. It reports `insufficient_evidence` without matched CI data.

## Compare actual runs

CI maintainers must supply one JSON metrics object per independent pair for each affected consumer. Keep the original logs. Compare a run that adds the cache transfer (from a scratch measurement workflow) with the current tree-only run on the same revision and runner class, with identical tools, tests and evidence. Measure the incremental artifact-service costs attributable to the cache, not the whole toolchain transfer. Never estimate seconds from archive size.

| Field | Measurement |
| --- | --- |
| `suite`, `cache_sha256` | Probe name and producer `cache_tgz.sha256` |
| `fanout` | Number of jobs actually restoring this cache in the baseline, not static call sites |
| `upload_s`, `download_s` | Positive cache upload and per-job download seconds |
| `uncertainty_s` | Explicit nonnegative error bound for paired deltas in seconds, derived from repeated measurements |
| `warm`, `cold` | Baseline and tree-only objects with the fields below |

Each arm needs a distinct string `id`, full Git `revision`, `runner_class`, `tool_version` (exact `go version` for the selected tool), successful integer `exit_code`, `evidence_sha256` of the normalized test and evidence manifest, and `tree_sha256`, the SHA-256 of the restored toolchain tree archive, equal to the producer and consumer `tree_tgz.sha256` values. Both run arms must match the consumer `runner_class`. The producer `runner_class` need not match that consumer execution class. Include positive `runner_minutes` (sum of runner time, including producer) and `critical_path_s` (elapsed critical path, not the sum of concurrent jobs). Record integer `cache_bytes` for this download and `restored_hits` from the complete suite's attributed cache measurements. Do not count entries created in the job, inventory overlaps or stock Go hits as fork hits. Both values must be zero in the tree-only arm. If attribution is unavailable, leave the measurements absent; zero is not a substitute.

```sh
bash .github/scripts/cache-transfer.sh report \
  --producer a/producer.json --consumer a/consumer.json --metrics a/metrics.json \
  --producer b/producer.json --consumer b/consumer.json --metrics b/metrics.json \
  --json comparison.json
```

For each pair, `net_s` is cold minus warm probe time, less extraction, download and `(pack + upload) / fanout`. Positive values favor keeping the transfer. This allocation counts producer work once across consumers; recalculate when fan-out changes. The overall verdict requires distinct run IDs, both probe orders, matched archive identities within each pair, consistent revision, runner class, versions, suite, test evidence and fan-out across repeats, and agreement on direction. A drop requires negative net beyond uncertainty, an improvement beyond uncertainty in runner time or critical path, and no regression in the other. A keep requires the reverse and measured restored hits. Ties, missing durations, conflicts and unmatched evidence are inconclusive.

Add a transfer back only for a suite with a `keep_cache_transfer` verdict, covering packaging, upload, download and extraction together, and record the exception here. Check every restore path, including `nopath`. Repeat after #460 changes bootstrap. The collector applies no policy change.

## Regression tests

From `logos-doc/validation/cache-transfer`, run `python3 -m unittest -v test_cache_transfer_ci`. The tests use disposable archives, stubbed job tools for `setup.sh` and a real local Go compiler with no downloaded dependencies.
