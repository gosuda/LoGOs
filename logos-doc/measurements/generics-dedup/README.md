# Imported Generic Shape Deduplication (`#418`)

Reproducible compiler object, export-data, symbol-count, and build-time
measurements comparing `-d=genericsdedup=0` against default `-d=genericsdedup=1`
alongside `-ldflags=-strictdups=1/2` parity across Go, `.lgo`, `logos lint`, and
`logos eject`.

## Reproduction

```bash
python3 logos-doc/measurements/generics-dedup/measure.py --goroot "$PWD"
```

## Measured Results (13-package generic container + 12-importer DAG)

| Metric | `genericsdedup=0` | `genericsdedup=1` (Default) | Delta |
| --- | ---: | ---: | ---: |
| Compiled text symbols (`T`/`t`) | 621 | 93 | -85.02% |
| `_go_.o` object bytes | 1,254,523 B | 429,403 B | -65.77% |
| `_pkg_.a` archive bytes | 1,300,402 B | 476,574 B | -63.35% |
| `__.PKGDEF` export bytes | 43,601 B | 44,894 B | +2.97% |
| Clean build CPU / wall | 0.207s / 0.126s | 0.140s / 0.220s | -32.43% / +74.97% |
