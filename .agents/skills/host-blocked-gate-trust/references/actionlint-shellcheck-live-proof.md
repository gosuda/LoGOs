---
name: actionlint-shellcheck-live-proof
description: "Use when linting GitHub workflows with actionlint and claiming the run: blocks were shellchecked; covers installing shellcheck without root, the git-project requirement, and proving the shellcheck rule ran."
---

# Prove actionlint shellchecked the workflow run blocks

An actionlint exit 0 does not prove that shellcheck examined the `run:` blocks. Three traps can make the result empty.

## Traps

- `-shellcheck=` (empty value) disables the shellcheck rule. The exit code then covers workflow syntax only.
- When shellcheck is not on `PATH`, actionlint disables the rule without failing. `-verbose` prints `Rule "shellcheck" was disabled` in that case. Check for that line.
- actionlint needs a Git project. In a plain temp directory it prints `No project was found in any parent directories` and exits 3 before it lints. A filtered pipeline hides this, and the probe then looks clean.

## Procedure

1. Get shellcheck without root:
   ```bash
   uvx --from shellcheck-py shellcheck --version
   SC=$(uvx --from shellcheck-py which shellcheck | tail -1)
   ```
2. Get a pinned actionlint into scratch: `env GOBIN=/tmp/al-bin go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.12`.
3. Lint the repo with the rule on: `env -C <repo> /tmp/al-bin/actionlint -shellcheck="$SC" -verbose`. Read the verbose lines. Only `pyflakes` may appear as disabled.
4. Prove the rule is live with a known defect in a Git-initialized temp directory:
   ```bash
   D=$(mktemp -d); git -C "$D" init -q; mkdir -p "$D/.github/workflows"
   printf 'on: push\njobs:\n  a:\n    runs-on: ubuntu-24.04\n    steps:\n      - run: |\n          f=$1\n          rm $f\n' > "$D/.github/workflows/x.yml"
   env -C "$D" /tmp/al-bin/actionlint -shellcheck="$SC"; echo "exit=$?"
   ```
   Expect `shellcheck reported issue in this script: SC2086` and exit 1. Exit 3 means the Git project is missing, not that shellcheck passed.
5. Shellcheck the repo scripts directly too: `"$SC" -x scripts/*.sh`. actionlint checks only inline `run:` blocks.
6. Remove scratch with `rip -f "$D" /tmp/al-bin`.

## Report

State the shellcheck version, the actionlint version, the probe result (SC code and exit 1), and the repo result. Do not report "actionlint exit 0" without the probe.

Also state that jobs triggered only by a tag push or a release were linted, not executed.
