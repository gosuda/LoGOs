# Cache Sweep (#431) and Optional Write Admission (#449) Measurements

Reproduce on a built checkout with:

```bash
python3 logos-doc/measurements/cache-budget/measure.py --goroot "$PWD"
```

Raw machine-readable output is recorded in [`results.json`](results.json).

## Default Rollout Policy

When `LOGOSCACHEBUDGET` is unset or `"auto"`, `cmd/go` and `logos` compute an automatic local cache budget of `min(5% of cache volume capacity, 16 GiB)`:

- Background reuse-aware sweeping (`#431`) triggers at `90%` of budget and reclaims unreferenced or stale groups down to `75%` while honoring active process leases (`logos-active`) and the 24-hour safety window.
- Optional write admission (`#449`) admits small artifacts (`<= min(budget/32, 4 MiB)`) and immutable `GOROOT` standard-library archives (`PutOptionalStandard`, still bounded by the hard budget and free-space floor) on first sight, while requiring second-sight history (`optional-history`) before committing large (`> 4 MiB`) non-standard optional artifacts.
- Low-disk-space protection (`#442`) continues to take precedence ahead of budget admission, and `LOGOSCACHEBUDGET=off` disables both automatic sweeping and budget admission.

## Summary of Recorded Metrics

### 40-Round Working-Set Switch Trace (1,600 Requests, Scaled 6 GiB Budget with Large-Asset Churn)

| Policy | Total Hits | Post-Switch Hits (Rounds 21-40) | Peak Logical Bytes | Peak Allocated Bytes | Peak Block Delta vs Baseline |
| --- | ---: | ---: | ---: | ---: | ---: |
| `baseline` (unbounded) | 1,216 | 608 | 1,122,776 | 3,964,928 | 0.0% |
| `sweep` (`#431` only) | 1,216 | 608 | 181,340 | 868,352 | -78.1% |
| `admission` (`#449` only, no eviction) | 608 | 0 | 115,104 | 786,432 | -80.2% |
| `sweep+admission` (`#431` + `#449`) | 1,216 | 608 | 115,104 | 786,432 | -80.2% |

### Live `go` / `logos` Steady-State & Large-Archive Churn

| Metric | `LOGOSCACHEBUDGET=off` | Default (`auto`) | Delta / Outcome |
| --- | ---: | ---: | --- |
| Cold build wall time | 14.985 s | 15.815 s | +5.54% |
| Cold build CPU time | 25.858 s | 27.311 s | +5.62% (within 10% cap) |
| Warm build p50 wall time (15 runs) | 0.126 s | 0.132 s | +4.74% |
| Warm build p95 wall time (15 runs) | 0.170 s | 0.149 s | -12.46% (within 5% cap) |
| Warm build mean CPU time | 0.126 s | 0.131 s | +4.75% |
| `go list -export` missing paths | 0 / 4 | 0 / 4 | Zero lost exports |
| 12-revision `> 4 MiB` archive churn peak blocks | 126,185,472 B | 65,536 B (`24MiB` budget) | -99.95% peak blocks (exceeds 40% target) |
