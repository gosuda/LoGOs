---
name: ocaml-warning-campaign
description: 'Use when running an OCaml warning-class enable-and-fix campaign in a dune workspace: the demote-to-harvest loop, qualified-label fix forms, alias handling, and the traps (stale positions, dune lock convoy, fmt gate) that corrupt trees or false-green.'
---

# OCaml warning-class enablement campaign

Enable a set of OCaml warning classes (e.g. 4/40-44) across a dune workspace, fix
every finding, land one green commit. Use when a repo carries a suppressed
warning list in `-w` flags and the task is to un-suppress and fix.

## Verified recipe

1. **Flip flags last, fix first.** Commits must stay green; per-library commits
   are impossible while any finding remains (workspace-wide release gate).
   Land fixes under the old flags, then the flag flip + final fixes as one commit.
   To harvest the full surface with classes enabled, temporarily demote severity:
   root `dune` `(env (release (flags (:standard -warn-error +a))))` → `-a`.
   Restore `+a` before any commit and for the final proof.

2. **Build under the right switch.** `eval $(opam env --switch=<sw> --set-switch)`:
   without `--set-switch`, `opam exec` inside hooks resolves the wrong switch
   ("Command not found 'dune'"). Bare PATH may pick a different system OCaml and
   fail with CMI version errors; the demoted root dune silently false-greens
   worker/self checks: the proof is a re-harvest under `+a`, not exit codes.

3. **Harvest authoritatively.** `dune clean && dune build --profile release 2> log`:
   incremental builds undercount (failed units hide dependents' warnings).
   Count classes with `grep -oE 'Warning [0-9]+' log | sort | uniq -c`. Never trust
   a partial harvest to size the work.

## Fixes that work (verified on OCaml 5.5)

- Warning 40/42 at one site, message gives a dotted type path: insert the
  **module** qualifier (type path minus final segment) before the label:
  `r.left` → `r.Border.left`, `{ left = ..` → `{ Border.left = ..`,
  `~arg:Text` → `~arg:Charm_log.Text`. Uniform insertion at the identifier
  start; no receiver extraction. Wrong qualifier = compile error, never silent.
- Aliased record types (`type diagnostic = Lsp.diagnostic` with no `{`):
  labels resolve only via the DEFINING module, not the alias: the printed
  type path misleads. Follow aliases or keep a small (file, ident, type-path)
  override map.
- Receiver annotations `(r : T).lbl` clear 42 but NOT 40; they break syntax on
  chained receivers (`a.(b : T).c` parses as indexing). Avoid.
- Multi-field warning-40 ("this record of type T contains fields ..."): the
  compiler char range covers a token prefix only, so automated wrapping corrupts
  tokens. Hand-wrap in `Mod.( ... )`; queue these manually.

## Traps that cost hours

- Per-site fixes before per-file: one `let open M in` per file clears every
  access site; prefer it where no 44 collision results.
- Dedupe by (file, line, col, ident): findings emit twice (byte + native).
- Apply sites descending (line, col) per file; insertion shifts later columns.
- `dune fmt` before committing (hook runs `@fmt` first); it rewraps lines, so
  re-harvest after formatting; old positions go stale.
- Multi-agent on one checkout convoys on `_build/.lock`; static fix-from-log
  plus one parent build, or private worktrees.
- Guard rails for any fixer: verify the source echo before editing; skip
  already-qualified labels (`r.Mod.lbl`); never widen `Mod.t.lbl`.
