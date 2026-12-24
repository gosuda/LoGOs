# Early-Export Compile Overlap vs Export-ID Split (`#426`)

Reproducible wall-time, CPU-time, and peak-RSS benchmarks comparing the `#425`
export-ID split baseline (`GODEBUG=goexportoverlap=0`) against `#426`
early-export compile overlap (`GODEBUG=goexportoverlap=1`).

## Reproduction

```bash
python3 logos-doc/measurements/early-export/measure.py --goroot "$PWD"
```

## Measured Results (`-p=2`)

| Workload | `goexportoverlap=0` Wall / CPU / RSS | `goexportoverlap=1` Wall / CPU / RSS | Delta (Wall / CPU / RSS) |
| --- | ---: | ---: | ---: |
| 10-pkg dependency chain | 0.146s / 0.186s / 26,100 KiB | 0.196s / 0.189s / 26,108 KiB | +34.32% / +1.87% / +0.03% |
| 12-pkg wide DAG | 0.100s / 0.173s / 25,408 KiB | 0.109s / 0.187s / 25,408 KiB | +8.84% / +7.90% / +0.00% |

## Gating Decision

Per `#426`'s rollout gate, `GODEBUG=goexportoverlap=1` remains opt-in by default
so `#425`'s export-ID split stays the zero-overhead default when worker slots are
already saturated.
