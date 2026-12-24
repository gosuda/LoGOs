# Go 1.27+ Bootstrap Verification & `tree.tgz` Cache-Transfer Metrics (`#460`, `#443`)

Updates `.github/scripts/bootstrap-priming.sh` so `GOROOT_BOOTSTRAP` accepts Go
`1.27+` toolchains alongside `go1.24.6` (`#460`), and records reproducible
`tree.tgz` + primed `GOCACHE` directory-relocation cache-transfer measurements
(`#443`).

## Reproduction

```bash
python3 logos-doc/measurements/bootstrap-priming/measure.py --goroot "$PWD"
```

## Measured Results (`results.json`)

- **Verified `GOROOT_BOOTSTRAP` version**: `go1.27.5`
- **`tree.tgz` archive size (10-package module)**: `888 B`
- **Primed `GOCACHE` logical size**: `15,982,731 B`
- **Producer cold build (`-trimpath`)**: `0.419s` (`10` module compiles)
- **Relocated consumer `go build -trimpath`**: `0.045s` (`0` module compiles, `-89.2%` wall time)
- **Relocated consumer `logos build -trimpath`**: `0.045s` (`0` module compiles)
