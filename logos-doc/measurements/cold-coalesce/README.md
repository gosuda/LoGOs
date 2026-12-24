# Cold Archive Coalescing & Windows LockFileEx Support (`#448`)

Reproducible multi-process cold-cache contention, warm-hit overhead, and
declined-cache-write benchmarks for cross-process archive coalescing in
`cmd/go/internal/work`.

## Reproduction

```bash
python3 logos-doc/measurements/cold-coalesce/measure.py --goroot "$PWD"
```

## Design Summary

- **Platform lock split**: Factored OS claim locking out of
  `src/cmd/go/internal/work/coalesce_logos.go` into `coalesce_unix_logos.go`
  (`syscall.Flock` with `LOCK_EX|LOCK_NB`) and `coalesce_windows_logos.go`
  (`windows.LockFileEx` with `LOCKFILE_EXCLUSIVE_LOCK|LOCKFILE_FAIL_IMMEDIATELY`
  plus `os.OpenRoot`-backed `FILE_SHARE_DELETE` / POSIX unlink semantics).
- **Portable multi-process verification**: Added
  `src/cmd/go/testdata/script/build_coalesce_portable.txt` to exercise 4-way
  cold coalescing, warm hits, and `LOGOSCACHEBUDGET=1B` declined-cache-write
  fallback across Windows, macOS, BSDs, and Linux.

## Measured Results (`results.json`, 24-package module graph)

| Concurrency | Uncoalesced Compiles (p50) | Coalesced Compiles (p50) | Uncoalesced Wall / CPU (p50) | Coalesced `go` Wall / CPU (p50) | Wall / CPU Delta |
| --- | ---: | ---: | ---: | ---: | ---: |
| 1 process | 24 | 24 | 1.151s / 1.243s | 1.157s / 1.245s | +0.51% / +0.13% |
| 2 processes | 48 | 24 | 1.253s / 2.441s | 1.158s / 1.303s | -7.59% / -46.61% |
| 4 processes | 90 | 24 | 2.755s / 4.839s | 1.256s / 1.456s | -54.43% / -69.92% |
| 8 processes | 188 | 24 | 5.433s / 10.704s | 1.347s / 1.691s | -75.20% / -84.20% |

- **Warm single-process hit (`15` interleaved runs)**: `uncoalesced` p50/p95
  `0.0131s / 0.0146s` vs `coalesced_go` p50/p95 `0.0137s / 0.0144s` (`0`
  `build-*-a` claim files created or leaked).
- **Declined cache writes (`LOGOSCACHEBUDGET=1B`, 4 processes)**: all 4 builds
  succeed cleanly (`96` compiles, `0` leftover `build-*-a` claims).
