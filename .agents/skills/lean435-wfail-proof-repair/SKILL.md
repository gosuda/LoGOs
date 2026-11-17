---
name: lean435-wfail-proof-repair
description: "Use when repairing Lean 4.35 proofs that fail under lake build --wfail, especially worker-written proofs never compiled (do-notation guards, deprecated ite lemmas, by_contra, omega with fdiv/max, bv_decide axioms)."
---

# Lean 4.35 --wfail proof repair patterns

Parent-compiled workflow: workers write proofs without compiling; the parent runs
`lake --dir proofs build <Module> --wfail`, then fixes or re-dispatches. Most failures
fall into the classes below. Fix the first error per module; later errors are often cascades.

## Orchestrating proof workers
- Back up target files (tar) before each wave; revert any file that still fails after quick fixes, rather than spending long on worker-written breakage.
- Tell workers: append new lemmas only at file end; never rewrite compiled proofs; never edit shared files (common helper module, root import file, theorem registry). Rewrites of working proofs were the main cause of discarded waves.
- For more parallelism, give extra workers one NEW file each (own module, imports only what it needs), so a bad file is dropped without touching others.
- Admission-guard changes found by workers need explicit user approval; a form timeout default is not approval. Have workers prove `<kind>_valid_of_<hypothesis>` meanwhile.
- If the worker model hits a usage limit, do not substitute; ask the user. Per-call model selection can be disabled by harness settings (`task.perCallModel: off`); then ask before spawning with the default model.

## Fatal warnings under --wfail
- `if_pos`/`if_neg` deprecated: use `ite_eq_left h` / `ite_eq_right h`. `ite_cond_eq_true` -> `ite_eq_left_of_eq_true`.
- Unused simp argument: delete exactly the named argument.
- `dsimp made no progress` hides later errors: after deleting it, rebuild; the rest of that proof was never elaborated.

## Do-notation guards
`if c then throw e` followed by more code elaborates as `if c then (throw e >>= fun _ => rest) else rest`.
`split at h` often picks an inner `if` or a `match` instead. Use two generic lemmas:
```lean
theorem guarded_ok {ε α : Type} {c : Prop} [Decidable c] {e : ε} {x : Except ε α} {y : α}
    (h : (if c then (throw e : Except ε PUnit) >>= (fun _ => x) else x) = .ok y) : x = .ok y := by
  by_cases hc : c
  · rw [ite_eq_left hc] at h; cases h
  · rwa [ite_eq_right hc] at h
theorem guarded_error ... (hc : c) (h : ...) : False := by rw [ite_eq_left hc] at h; cases h
```
If a bind lemma exposes the final `if` as `Bool.rec` (dependent elimination fails), factor the
final check of the runtime definition into a named helper (`finish ...`) with an `_ok` lemma.
Rejection theorem: `unfold layout; rw [hadmitted_false]; rfl` (never `decide` on `Except`).

## Core Lean gaps
- No `by_contra`: `apply Classical.byContradiction; intro h`.
- Bool and-iff: `Bool.and_eq_true_iff.mp` (`Bool.and_eq_true` is an Eq, no `.mp`).
- `cases h` on membership in `[]` may fail: use `simp at h`.
- `show t from by` is not a tactic; use `show t` then tactics.
- `max_eq_left` unqualified may not resolve: use `Int.max_eq_left`.

## Elaboration
- Existential binders need types when not fixed by an earlier conjunct: `∃ (g : Family) (i : Nat), ...`.
- Anonymous structure literal inside a list needs an ascription: `({ id := "" .. } : Lane)`.
- Multi-line structure literals: one field per line WITHOUT trailing commas.
- `section` is a keyword; never use it as a binder name.
- `split` on `match (a, b) with | (p, r) => if ..` splits the match first; then `split` again for the `if`.
- `apply lemma` on a fold may unify with the wrong start state: `exact lemma rest stepped ... hstep`.
- Numeral mismatch `relax (5+1)` vs `relax 6`: `simp only [Nat.reduceAdd] at h`.
- `_` witnesses in `∃` with `simp_all` can leave `?m` goals: give explicit witnesses.

## omega limits
- No `Int.fdiv`: `rw [Int.fdiv_eq_ediv_of_nonneg _ (by decide)]` first.
- `max`/`min` atoms: use `Int.le_max_right` + `Int.le_trans`.
- `3 * edge` after rewriting `edge = 1` stays `3 * 1`: add `Int.mul_one`.
- omega does solve `n = n * 8192 % 4294967296, 0 < n < 2^32` (after `simp only [Nat.reducePow]`).

## Axiom audit
`bv_decide` adds `..._native.bv_decide.ax_*` (forbidden). Example replacement for xorshift
nonzero: per sub-step use `UInt32.xor_eq_zero_iff`, `UInt32.toNat_shiftLeft`/`toNat_shiftRight`,
`Nat.shiftLeft_eq`, `Nat.shiftRight_eq_div_pow`, `UInt32.toNat_lt`, then omega.

## Probing
Write a scratch file and run `cd proofs && lake env lean /tmp/X.lean` (with `#check @name` and
`#print axioms`). Insert `trace_state` temporarily to see the real goal before guessing.
