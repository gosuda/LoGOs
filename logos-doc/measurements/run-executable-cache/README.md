# Optional Caching for Large `go run` / `logos run` Executables (#441)

Reproduce on a built checkout with:

```bash
python3 logos-doc/measurements/run-executable-cache/measure.py --goroot "$PWD"
```

Raw machine-readable output is recorded in [`results.json`](results.json).

## Default Policy

When the default build cache budget is active (`LOGOSCACHEBUDGET` unset/`auto` or an explicit size, without `GOCACHEPROG`), `go run` and `logos run` store linked executables via `DiskCache.PutExecutableOptional` under an executable sub-budget of `min(B/8, 1 GiB)`:

- Small executables (`<= min(B/32, 4 MiB)`) that fit within both `B` and `min(B/8, 1 GiB)` are admitted on first sight.
- Large executables (`> 4 MiB`) record a lightweight sighting on their first launch and run directly from the temporary work binary without copying megabytes into `GOCACHE`; a second identical launch admits the executable into `GOCACHE` so subsequent launches hit without relinking.
- `LOGOSCACHEBUDGET=off` restores mandatory `PutExecutable` caching, and `LOGOS_RUN_CACHE_TRIAL_BYTES` continues to override the trial limit when explicitly set.

## Summary of Recorded Metrics (`> 5 MiB` `go run` / `logos run` Executable)

### 100 Distinct One-Use Edits

| Mode | Cached Executables | Cached Executable Bytes | Cache Write Reduction | p50 Launch Wall | p95 Launch Wall |
| --- | ---: | ---: | ---: | ---: | ---: |
| `LOGOSCACHEBUDGET=off` (mandatory) | 100 | 505,472,700 B (482.1 MiB) | 0.0% | 0.270 s | 0.294 s |
| Default `auto` (optional) | 0 | 0 B | **100.0%** (target >= 90%) | 0.293 s | 0.327 s |

### 100 Identical `logos run` Launches (Default `auto`)

| Phase | Linker Invocations | Wall Time |
| --- | ---: | ---: |
| 1st launch (cold build + link, records sighting) | 1 | 19.653 s |
| 2nd launch (warm archives + link, commits executable to cache) | 1 | 0.297 s |
| Launches 3-100 (`link-hit`, 98 launches) | 0 | p50 **0.065 s**, p95 **0.069 s** |
| **Total across 100 launches** | **2** (target <= 2) | 1 cached executable (5,120,160 B) |

### 20 Alternating A/B Revision Launches (Default `auto`)

- Launches 1-4 link once per sighting (`0.289 s`, `0.285 s`, `0.241 s`, `0.247 s`), committing both revisions on their second appearance (`4` total links, `2` cached executables totaling `10,101,262 B`).
- Launches 5-20 execute directly from `GOCACHE` with zero relinks at p50 **0.068 s** and p95 **0.071 s**.
