---
name: cross-target-clippy-and-workflow-lint-locally
description: "Use before adding per-target clippy to CI or editing GitHub workflows: run clippy for macOS/Windows targets locally via cargo-zigbuild, and lint workflow YAML with actionlint and pyyaml without a system install."
---

# Cross-target clippy and workflow lint, locally

CI that runs clippy only on the Linux host never compiles `cfg(windows)` or `cfg(target_os = "macos")` code with `-D warnings`. Adding a per-target clippy matrix usually fails at once on code that was never linted. Find those failures locally before you push the new gate.

## Procedure

1. Check which targets are installed: `rustup target list --installed`. Add any that are missing with `rustup target add <triple>`.
2. Run clippy per target. Use plain cargo for the host and `cargo-zigbuild` for the others; zig supplies the cross C compiler that crates with build scripts (for example tree-sitter grammars) need:
   ```bash
   for T in x86_64-unknown-linux-gnu x86_64-apple-darwin x86_64-pc-windows-gnu; do
     if [ $T = x86_64-unknown-linux-gnu ]; then c="cargo clippy"; else c="cargo-zigbuild clippy"; fi
     $c --workspace --all-targets --locked --target $T -- -D warnings > /tmp/clip-$T.log 2>&1; echo "$T exit=$?"
     grep -E "^(warning|error)" -A4 /tmp/clip-$T.log | grep -E "^(warning|error)|-->" | grep -vE "could not compile|build failed" | head
   done
   ```
   `x86_64-pc-windows-gnu` stands in for msvc: the `cfg(windows)` code is the same. MSVC and aarch64 still need the real runners.
3. Typical failure: test helpers defined for every platform but called only from `#[cfg(unix)]` or `#[cfg(target_os = "linux")]` tests fail as dead code. Gate each helper with its callers' cfg, or move it into the cfg-gated module that calls it. Never use `#[allow(dead_code)]`. Fix any imports the move leaves unused.
4. Lint workflows without a system install:
   - YAML parse: `uvx --from pyyaml python -c "import yaml,sys; [yaml.safe_load(open(f)) for f in sys.argv[1:]]" .github/workflows/*.yml`
   - actionlint: `GOBIN=/tmp/al-bin go install github.com/rhysd/actionlint/cmd/actionlint@<version>`, then run `/tmp/al-bin/actionlint` from the repo root. With no shellcheck installed, pass `-shellcheck=` and report that `run:` blocks were not shellchecked.
5. Before you rely on the multi-line `path:` semantics of a pinned `actions/upload-artifact`, read `src/shared/search.ts` at the pinned SHA from raw.githubusercontent.com. All path lines feed one globber, so `if-no-files-found` judges the union of the lines, not each line.

## Traps

- `python3` on this host has no pyyaml, and `actionlint` is not on PATH. A bare `actionlint; echo $?` printing 1 means a missing binary, not findings.
- Workflows that run only on tag pushes are never executed by a local check. Report them as not executed.
- A selftest that extracts a step from `release.yml` reads the real file. Mutation probes must restore it byte-exact; prove the restore with `git diff --quiet HEAD -- <file>`, not with your own "restored" print.

## Verify

Every target's clippy log shows `exit=0`, the YAML parse prints no error, and actionlint exits 0 with its shellcheck coverage stated.
