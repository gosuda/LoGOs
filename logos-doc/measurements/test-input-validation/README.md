# Parallel Compacted Test-Input Validation (`#454`)

Reproducible crossover calibration and end-to-end cached `go test` / `logos test`
measurements for bounded parallel test-input validation in
`cmd/go/internal/test`.

## Reproduction

```bash
python3 logos-doc/measurements/test-input-validation/measure.py --goroot "$PWD"
```

## Calibration & Optimizations

- **Crossover threshold (`testInputWindow = 64`)**: Below 64 file operations,
  `computeTestInputsID` stays on the zero-goroutine serial path (`+0.24%` at 8
  files, `+0.74%` at 32 files, avoiding the `+10.14%` goroutine setup cost at 32
  files). At `>= 64` file operations, `auto` switches to bounded parallel
  validation (`-9.66%` at 64 files up to `-32.64%` at 1,024 files).
- **8-item pipelined chunks & adaptive `64..256` batches**: Replaced per-item
  channel sends and 32-item barriers with 8-item chunk slices over up to
  256-entry batches, cutting synchronization barriers 8x while preserving
  parser/worker pipeline overlap, deterministic log hash ordering, and
  first-error reporting.
- **Physical CPU slot cap & zero-boxing hash writes**: Bounded `testInputSlots`
  by `min(GOMAXPROCS, NumCPU, 32)` and eliminated per-entry `in.op` interface
  boxing in `writeTestInputs` (`13,330` vs `13,322` allocs at 1,024 files).

## Measured Results (`results.json`)

| Input Files | Serial (`ns/op`) | Parallel (`ns/op`) | Auto (`ns/op`) | Auto vs Serial |
| ---: | ---: | ---: | ---: | ---: |
| 8 | 24,719 | 32,756 | 24,778 | +0.24% |
| 16 | 47,553 | 54,664 | 49,383 | +3.85% |
| 32 | 94,294 | 103,854 | 94,994 | +0.74% |
| 64 | 189,061 | 168,024 | 170,801 | -9.66% |
| 128 | 381,685 | 308,484 | 319,195 | -16.37% |
| 256 | 774,574 | 569,939 | 562,044 | -27.44% |
| 512 | 1,579,174 | 1,127,209 | 1,139,400 | -27.85% |
| 1,024 | 3,230,119 | 2,270,386 | 2,175,796 | -32.64% |

- **Cached CLI (`128` fixture files/pkg, 12 runs)**:
  - `1` package: `go test` p50 `0.069s`, `logos test` p50 `0.071s`
  - `4` packages: `go test` p50 `0.071s`, `logos test` p50 `0.076s`
  - `8` packages (`1,024` files): `go test` p50 `0.079s`, `logos test` p50 `0.080s`
