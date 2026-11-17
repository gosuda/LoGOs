---
name: ocaml-strict-gate-convergence-pool
description: 'Use when a red OCaml/dune workspace under strict flags must reach green through gate capture, per-file error parsing, and file-disjoint no-build worker pools with enumeration rules. Covers the solo class-scoped rebuild mode, failure-class catalogs, repo invariant checklists, and post-wave verification with an exit criterion.'
---

# OCaml strict-gate convergence pool

Use when an OCaml/dune workspace under strict flags (`-principal`, warnings-as-errors) must be driven from red to green with a fleet of no-build subagent workers, and each compile reveals only the next layer of faults.

## Contract
- Trigger: a multi-file OCaml workspace where `dune build --profile release @all @runtest` exits non-zero across many files, and workers are contractually forbidden from building/testing.
- Authority: orchestrator owns all gates, manifests, commits; workers edit only named files.
- Done: the full gate exits 0 and every suite is green.

## Why waves

OCaml stops at the **first error per module**, so one gate run under-reports: a file with N sequential faults needs N waves unless each wave sweeps the whole class. Convergence is bounded by the longest error chain per file, not file count: expect 6-10 waves on a far-red tree, shrinking geometrically when the enumeration rule is enforced. Workers under a no-build contract cannot self-verify, so the orchestrator's captured gate output is the only truth.

## Procedure

1. **Capture the gate losslessly.** Never trust chat/bash artifacts for gate output: they elide middles (`[…826ln elided…]`). Run the build from `eval` as a subprocess with `stderr=STDOUT`, write the full bytes to a `local://<repo>-roundN-gate.txt` artifact, return exit code and line count. Verify the byte count looks complete before trusting it.
   ```python
   import asyncio
   p = await asyncio.create_subprocess_exec(
       'opam','exec','--switch=rd','--','dune','build','--profile','release',
       '--display','quiet','@all','@runtest',
       cwd='<repo>',
       stdout=asyncio.subprocess.PIPE, stderr=asyncio.subprocess.STDOUT)
   out,_ = await p.communicate()
   write('local://<repo>-roundN-gate.txt', out.decode())
   ```
2. **Parse error blocks per file.** Strip `(cd _build/default && …)` wrapper lines, then split on `(?=^File ")` keeping blocks containing `\nError`; extract per-file headers. Suite verdicts: lines matching `Testing \``/`failures!`/`Test Successful`. Persist as `local://<repo>-roundN-errors.json`: this is the dispatch surface worker briefs cite instead of pasting errors.
3. **Dispatch a named workpool** (`workpool("task_budget", name="roundN")`) with file-disjoint items grouped by subsystem. One writer per file, ever; overlaps get an explicit owner and a steering message to the other. Every item must carry:
   - exact target paths (no globs), the verbatim gate diagnostics,
   - the **enumeration rule**: OCaml stops at the first error per module, so grep for and fix *every* site of each reported error class, not just the named line. Broadcast it to every worker; a steering note sent to half the pool is a known failure mode;
   - the **stdlib-borne trap list** for this toolchain (below);
   - "boundary type annotations over casts; no warning suppression; no builds/tests/probes/formatters including parse-only ocamlc; freeze after yield."
   Shared context: resume contract path, gate artifact path.
4. **Empirically ground behavioral failures yourself.** Workers cannot run tests. Run the built binary (`dune exec bin/x/main.exe -- args; echo exit=$?`) and the failing suite directly (`dune runtest test/x 2>&1 | grep -B2 -A14 '^FAIL'`), then paste the observed output into the item brief. Zero-edit "verified sound" worker claims against a live red test are refuted by one direct run: always run before believing.
5. **Fix Main's own small bugs inline** (one file, ≤3 lines, unowned by any pool item); route everything else through items. If an inline edit drops a binding terminator (`in`), the edit tool warns "no longer parses": re-read and repair immediately.
6. **On pool drain, rerun the gate** the same way; compute `files_clean = previous_files - current_files` and close exactly those per-file todos. Files that remain get the next wave with their NEW errors (later faults in the same files are expected, not worker failure). Never close on worker claims.
7. **Steer with adjudicated dispositions, not open questions.** When a test-vs-source fork appears (wrong expectation vs real defect), decide it yourself against the spec/upstream and send "apply exactly these"; workers guessing wrong is the expensive failure.
8. **Record a per-round ledger** (`local://<repo>-roundN-gate.txt` + ledger JSON with verdicts per suite) so the next round's briefs cite artifacts, not memory. Red→green needs the red OBSERVED against pre-fix source (accounting: red at round-4 gate, green at round-7 gate).
9. Repeat until exit 0.

## Failure-class catalog (fix by class, not by reported line)

- **Record-field disambiguation / warning 18**: an unannotated receiver whose field name exists on two or more records in scope resolves to the last-declared record owning that label. Annotate the RECEIVER at its binding site (`let f (x : module.type) =`, `(fun (v : t) -> ...)`, or a pattern annotation `| (call : call) :: rest`), never a cast, and enumerate every site of that receiver in the file.
- **Shadowed Result constructors**: a locally declared constructor (`type event = ... | Error of error`) shadows `Result.Error` in free result positions; one such arm re-types the whole match. Fix in preference order: rename the shadowing constructor across type + constructors + patterns; qualify `Result.Error`/`Result.Ok` at every free arm; or annotate the enclosing function's return type.
- **Flex row `[> error]` closing during generalization**: a helper annotated `[> error]` unifies its row with a closed error at generalization. Restructure fault injection to the caller (`let with_loaded t ~on_fault f` with per-caller `~on_fault:(fun e -> Error e)`); where a closed error meets a wider row, coerce `e :> wider_type`. Never leave flex-row annotations on shared helpers.
- **mli alias-vs-record mismatch** ("first is abstract, second is a record"): the .ml gives `type nonrec t = t` where the .mli declares a concrete record inside a module signature. Hoist the concrete record to the mli's top level and use `type nonrec t = t` inside the module.
- **Missing type declarations**: `.ml` files whose types live only in the `.mli` → copy the declarations in.
- **Bare `/` on `env#fs`/`env#cwd`**: resolves to `Stdlib.( / )` int division (`Eio.Fs.dir_ty Eio.Path.t` is a pair). Wrap `Eio.Path.(...)`; sweep the whole tree once with `grep -E '#(fs|cwd) / '` minus an enclosing scope and hand the residue to one owner.
- **`as`-pattern precedence**: `Some (_, Error _ as e)` parses as `Some ((_, Error _) as e)`: parenthesize `(_, (Error _ as e))`.
- **Extensible-variant partial match (warning 8)** over `Eio.Exn`: map known cases, re-raise the rest with `| exn -> Printexc.raise_with_backtrace exn (Printexc.get_raw_backtrace ())`.
- **Closed→open polymorphic-variant widening**: needs tag reconstruction (`Error (`Auth m) -> Error (`Auth m)`), not value forwarding.
- **`env#cwd` vs `env#fs`**: `env#cwd` is sandboxed (absolute paths → `Permission_denied` before disk); `env#fs` is unconfined (kernel ENOENT → `Fs.Not_found`). User-supplied paths use `env#fs`; `fst env#fs` for the bare resource.
- **Eio constructor arity/ownership drift**: `Eio.Cancel.Cancelled` takes an argument; `Eio_unix.Unix_error` is an `Exn.Backend` constructor, not `Eio.Exn.err`: catch `Unix.Unix_error` directly; check installed `.mli`, never recalled APIs.
- **Warning 16 unerasable optionals**: make the optional a mandatory `label:type option -> ...` and update call sites `?x:` → `~x:`.
- **Dead storage (warning 69/32)**: remove unread fields only after grep proves no reader AND exit semantics survive elsewhere.
- **Useless-record-with (warning 23)** after adding fields: a `with` listing every field → make it a complete literal.
- **Cmdliner group dispatch trap**: a `Cmd.group` runs the subcommand trie on ANY leading non-option token; `~default` is consulted only when argv is empty or starts with an option/`--`. A single-command CLI with a positional must use `Cmd.v`; when children exist, route a positional-first token naming no child to the default term.
- **Jsont 0.4 API shape**: `Jsont.object'` is `(name * json) list` with `name = string * Meta.t`; `Jsont.Json.null` needs application; decode entry points per installed jsont.mli, not `Jsont.decode`.
- **Nonexistent Stdlib names** people reach for: `List.hd_opt` (use `List.nth_opt l 0` or match), `Option.first_some`, `Option.some_if`, `Eio.Flow.flush` (sinks are unbuffered; drop the call), `Uchar.to_string` (encode via `Buffer.add_utf_8_uchar` or `Fmt.str "%04X" (Uchar.to_int …)`), `Printexc.pp`. `Alcotest.skip`/`float` take unit/epsilon.
- **Continuation-line edit clobbers**: a single-line range edit (`PUT n.=n`) on a line that is a continuation of a multi-line application silently deletes sibling arguments. Edit by unique-string replacement with an occurrence assert (`assert text.count(old) == n`), write, and re-verify the changed bytes in the same step; reserve range edits for whole-binding rewrites quoting header and terminator together. Prove multi-site text patches by grep count, not per-file prints.

## Mode: class-scoped rebuild (solo)

For a repo whose strict gate drips failures wave after wave and no worker pool is warranted: capture the full gate, classify each diagnostic into the catalog above, fix by class per file, then rebuild scoped targets (`dune build --profile release <dirs>`) at ~1-2s per cycle to iterate; run the full `@all @runtest` gate only between classes. Every class fix ends with same-cell byte verification of the edit, a scoped rebuild of the owning directory, and, for behavior-affecting classes, the suite that pins the touched contract.

## Mode: post-wave verification + exit criterion

- Owner-verify every handoff claim against an artifact: reverts against the pre-wave baseline (`source.tar` or equivalent; compare function bodies, not line windows; offsets drift), zero-edit verdicts against the live gate, no-change claims against the next build.
- Freeze discipline: after a pool drains, a steered worker may still land edits after settlement — no further edits on advisory pressure alone; post-yield edits get reverted and disclosed. Require freeze confirmation before gating (or verify their files are absent from the just-run gate's diagnostics), run the gate on post-freeze state, and re-verify any "already fixed" claim against the fresh capture before misattributing regressions.
- Todo closures for cross-cutting work need every half observed (producer green ≠ consumer green if the consumer's suite never ran).
- Done when: `dune build --profile release @all @runtest` exits 0 with every suite green; only then close per-file todos, run `dune build @fmt`, and start the commit sequence.

## Input: repo invariants checklist

- Mirror/checksum copies (e.g. `test/goals/sc_0N.ml` vs `.agent-tasks/.../tests/sc-0N.ml`) are checked-in byte-identical: edit the source, `cp` from the pristine mirror to restore, verify with `cmp`, never trust a read.
- Never-stage list: scratch keys (`k*`, `kx*`), `foo.ml`, `t5..t9.ml`, and any user-owned file deletions.
- Commits follow a written commit-plan artifact (`local://<repo>-commit-plan.json`).
- Group pool items by subsystem (bubbles, huh, gum, crush-lib, crush-tools, apps, tests…).
- Workers revived by steering continue editing after their pool item closes: before dispatching the next wave, `hub list` and deconflict any file now claimed twice (send the sync note to the live owner).

## Anti-patterns

- Polling `hub wait` on a pool that auto-delivers stalls the turn; do pre-staging work (commit maps, verification reads) instead.
- Chasing LSP diagnostics while workers edit: stale/live mixes are indistinguishable; only the captured gate decides. LSP diagnostics on files whose upstream deps still fail to compile are unreliable.
- Letting a worker "fix the decoder to match wrong expectations": adjudicate test-vs-source yourself first (worked example: SGR mouse code 20 = `20 land 3` = left + shift + ctrl, so `button=right` was a bad expectation; while ECMA-48 ST termination was a real parser defect).
- Trusting a glob for build outputs: `*.install` is gitignored, so a gitignore-respecting glob reports absence while `ls` shows the files; `_build` facts need `gitignore:false` or `find`.
- Facade-level workarounds (post-tokenize reclassification) offered where the owning module (scanner) needed the root fix: reject and re-dispatch with root-cause scope.
- Eval kernel state can reset between cells: re-import `re`/helpers per cell rather than trusting earlier names.
- Advisories race settled fixes: check the ledger/transcript before acting; most late "concerns" were already resolved.
- `Eio.Path` bare `/` resolving to int division: sweep the whole tree once with `grep -E '#(fs|cwd) / '` and hand the residue to one owner.
