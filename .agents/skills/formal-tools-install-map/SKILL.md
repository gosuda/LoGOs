---
name: formal-tools-install-map
description: "Locations, versions, and quirks of the apalache-mc / TLA+ / charon / aeneas / quint toolchain installed on this host (patched jars, launcher wrappers, dist copies quint uses)."
---

## Layout (installed 2026-11-15)

| Tool | Version | Path |
|---|---|---|
| apalache-mc | 0.63.0 | `~/.local/bin/apalache-mc` = wrapper script (NOT symlink) → `~/.local/share/formal-tools/apalache-0.63.0/bin/apalache-mc` |
| tla2tools | 1.7.4 | `~/.local/bin/{tlc,sany,pcal,tla2tex,tla2tools}` → one dispatcher script; jar at `~/.local/share/formal-tools/tlaplus-1.7.4/tla2tools.jar` |
| charon | 0.1.315 (aa29866, nightly-2026.11.15) | `~/.cargo/bin/charon`, `~/.cargo/bin/charon-driver` (wrapper) + `charon-driver.real` |
| aeneas | 1dc8ad31 (nightly-2026.11.15-1dc8ad3) | `~/.local/bin/aeneas` → `~/.local/share/formal-tools/src/aeneas/bin/aeneas` |
| quint | 0.33.1 | linuxbrew |

Source clones: `~/.local/share/formal-tools/src/{charon,aeneas}`; `aeneas/charon` is a symlink to the charon clone (skips aeneas's charon-pin commit check). charon built with `nightly-2026-09-17` (rustc-dev, llvm-tools, rust-src, miri).

## Quirks

- `charon-driver` needs `librustc_driver` from nightly-2026-09-17. `~/.cargo/bin/charon-driver` is a wrapper setting `LD_LIBRARY_PATH` then execs `charon-driver.real`; do not replace it with the bare binary.
- Quint keeps its own apalache dists at `~/.quint/apalache-dist-{0.62.4,0.63.0}/`. **Default version is 0.62.4** (`quint verify --help`); patch or fix BOTH dists, not just the newest. `quint verify` echoes the reached server's banner, so the printed version identifies which dist ran.
- Every apalache.jar (formal-tools 0.62.4/0.63.0 + both quint dists) was repatched for pre-22 protobuf gencode per skill `apalache-protobuf-gencode-repatch` (grpc-services 1.85.1 v1alpha classes). Unpatched `.orig` backups were deleted; restore by repatching a fresh download if needed.
- TMPDIR guard lives in `~/.local/bin/apalache-mc` AND inside both quint dist launchers (`~/.quint/apalache-dist-*/apalache/bin/apalache-mc`, lines 11-14). Quint spawns its own launcher, so the wrapper alone does not protect `quint verify`. On a fresh apalache download (quint auto-downloads dists), re-apply both the v1alpha jar patch and the TMPDIR guard.
- aeneas needed `opam install ppx_deriving_hash` (missing from its dep declaration) on default switch ocaml 5.4.1.
- Java is Homebrew OpenJDK 27; launcher adds `--sun-misc-unsafe-memory-access=allow` when supported.
