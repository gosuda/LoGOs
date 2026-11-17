---
name: opam-stable-ocaml-enforcement
description: 'Use when the default opam switch must move to the newest stable OCaml compiler and no beta. Runs opam-ensure-stable-ocaml or opam-update-and-ensure, because plain opam install or upgrade never refreshes the stable target. Not for installing a beta on a non-default switch.'
---

# Opam stable OCaml enforcement

Plain `opam install` or `opam upgrade` does not refresh the stable compiler target, and a next-series beta can persist as the switch base. The ensure scripts are the enforcement mechanism.

## Rules

- When `opam-ensure-stable-ocaml` (or `opam-update-and-ensure`) runs, the default switch moves to the newest stable compiler in the repo with no beta. The invariant updates for that series.
- While the invariant holds, opam should not keep a next-series beta as the switch base.
- A new stable point release (for example 5.5.1) after the last script run is not covered. Run the script again, because it runs `opam update` first.
- No beta or pre-release on the default switch. The script exits 1 if the active or installed `ocaml-base-compiler` matches `~`, `+`, `beta`, `alpha`, or `rc`.
- Claim `always latest stable` only together with when the script last ran.

## Procedure

1. Enforce stable with the primary script.
   ```bash
   opam-ensure-stable-ocaml      # update repo + enforce stable + repair toolchain
   ```
2. Or use the wrapper, which is the habit after `opam update`.
   ```bash
   opam-update-and-ensure        # same (wrapper; use after you would have run opam update)
   ```
3. Optionally automate by user choice, with cron weekly or `alias opam-update='opam-update-and-ensure'`.
4. Never install beta compilers on the default switch.
5. Never set a global `TMPDIR` in `.bashrc`, because the script uses `~/.opam/tmp-build` only.

## Verify

`ocamlc -vnum` prints a stable version, `opam switch invariant` holds, and `opam list --installed ocaml-base-compiler` shows no beta, alpha, or rc compiler on the default switch.
