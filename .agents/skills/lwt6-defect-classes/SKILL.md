---
name: lwt6-defect-classes
description: "Use when the task is one of the OCaml language and build tooling procedures: Procedure applies OCaml language, dune, opam, jsont, or effect practice outside charm and reed. Read the matching references/<slug>.md for the situation detail."
---

Verified empirically against Lwt 6.1.2 / lwt_direct 6.0 / OCaml 5.4 during an Eio-to-Lwt cutover. Each class bit real code; fixes are the patterns that survived tests.

## Defect classes

1. Process-fatal async promises. `Lwt.async` whose promise rejects — or receives `Lwt.Canceled` via `Lwt.cancel` from a switch hook — reaches `!Lwt.async_exception_hook` and exits 2 ("Fatal error: exception Lwt.Resolution_loop.Canceled"). Fix: wrap the async body in `Lwt.catch` with `function Lwt.Canceled -> Lwt.return_unit`; never cancel an async promise from a switch without that guard. Audit every `Lwt.async` site.

2. lwt_direct queues do not drain without a reactor. `Lwt_direct.spawn` only queues the task; the queue drains exclusively from `Lwt_main` Enter/Leave_iter_hooks. Under a synchronous driver (virtual-clock test pump), spawned thunks never execute. A direct-style thunk with an internal `Lwt_direct.await` runs inline on the calling stack until its first suspension, so it cannot be deadline-raced at all. Fix: for testable code, keep the callback synchronous and inline (as the Eio original ran it) or use plain promise chains (`Lwt.Infix`) awaited once at the boundary.

3. Timing out a shared promise poisons it. `Lwt_unix.with_timeout` cancels its inner promise on expiry; if that is the one shared `Process.await` promise, every later await sees `Fail Lwt.Canceled` forever. Fix: race a timer against fresh promises with `Lwt.protected` + `Lwt.choose` (choose never cancels losers), then kill-then-settle at the deadline (SIGTERM, grace window, SIGKILL, reap). Never `with_timeout` a promise someone else awaits.

4. `Lwt_switch.add_hook` raises `Lwt_switch.Off` on an already-off switch. Guard with `Lwt_switch.is_on` or use `add_hook_or_exec` (returns `unit Lwt.t`, must be awaited). A switch flipped mid-critical-section otherwise escapes the handler and strands state.

5. `Lwt_condition` is wake-up only. `signal`/`broadcast` are not sticky; a waiter that has not parked misses the wakeup. Keep the guarded state in a record and wait in a predicate loop under `Lwt_mutex`. Note `Lwt_condition.t` is `'a Lwt_condition.t`; a bare annotation is a type error.

6. fd registration guesses wrong. `Lwt_unix.of_unix_file_descr` without `~blocking:false ~set_flags:false` fstats the fd and only marks sockets/pipes non-blocking; other fds run syscalls on preemptive worker threads. A FIFO feeding a PTY child then competes with PTY readers for the pool and deadlocks deterministically. Fix: open fds `O_NONBLOCK` yourself and pass both flags.

7. ctypes bindings block the runtime. C bindings without `~stub:true` hold the OCaml runtime lock for the whole call; a blocking read freezes the entire scheduler. Mark I/O bindings `~stub:true`.

8. Smaller traps. `Failure _` does not catch `Invalid_argument` (catch both); `Lwt.pick` cancels losers while `Lwt.choose` does not; a zero-duration sleep must be `Lwt.pause ()` (yield once) or scripted events flood ahead of consumers; cancelled sleepers on mock clocks must drop their deadline via `on_cancel`.

## Mid-cutover verification

When the tree is half-migrated, validate one module against its `.mli` and every dependency interface with a bytecode-target build:
`dune build --profile release <lib>/.<lib>.objs/byte/<lib>__Mod.cmi <lib>/.<lib>.objs/byte/<lib>__Mod.cmo`
It succeeds while sibling modules are still broken, and each error it reports belongs to that file. Peel errors one layer at a time; half-edit artifacts hide behind earlier errors (missing `rec`, mis-chained `and`, unparenthesized applications).

## Testing discipline for the fixes

Prove each fix with a case that fails on the old code: a deadline that kills a SIGTERM-immune child within the grace window, a second await on a raced process answering the exit code rather than `Canceled`, two script-driven cases run in both orders in one process (order-independence), and a switch-off during an in-flight operation that ends clean rather than fatal.

## Absorbed situations

- skill://lwt6-defect-classes/references/cli-gate-verification.md (references/cli-gate-verification.md): Use when proving a build, test, lint, or format gate green before a done claim: capture exit codes without pipes, read full output, and recognize ocamlformat wa
- skill://lwt6-defect-classes/references/dune-nested-checkout-formatting-gate.md (references/dune-nested-checkout-formatting-gate.md): Use when verifying an OCaml project in a nested checkout, dune is missing from PATH, or dune promote rejects --root: use the project opam environment and root-s
- skill://lwt6-defect-classes/references/ocaml-format-doc-corruption-recovery.md (references/ocaml-format-doc-corruption-recovery.md): Use when ocamlformat or dune fmt or dune build @fmt corrupts or duplicates doc comments in .mli files, with misplaced documentation comments (warning 50) pre-co
- skill://lwt6-defect-classes/references/ocaml-jsont-alcotest-api-shapes.md (references/ocaml-jsont-alcotest-api-shapes.md): Use when writing OCaml that touches jsont JSON nodes, alcotest custom testables, or fmt formatting in a strict-warnings dune workspace, or when Jsont/Alcotest A
- skill://lwt6-defect-classes/references/ocaml-sql-string-continuation.md (references/ocaml-sql-string-continuation.md): Use when Caqti/PostgreSQL SQL embedded in OCaml string literals fails with syntax errors at unexpected tokens (near IN, WHERE, AND) or parameter reference parse
- skill://lwt6-defect-classes/references/ocaml-strict-gate-convergence-pool.md (references/ocaml-strict-gate-convergence-pool.md): Use when a red OCaml/dune workspace under strict flags must reach green through gate capture, per-file error parsing, and file-disjoint no-build worker pools wi
- skill://lwt6-defect-classes/references/ocaml-warning-campaign.md (references/ocaml-warning-campaign.md): Use when running an OCaml warning-class enable-and-fix campaign in a dune workspace: the demote-to-harvest loop, qualified-label fix forms, alias handling, and 
- skill://lwt6-defect-classes/references/opam-stable-ocaml-enforcement.md (references/opam-stable-ocaml-enforcement.md): Use when the default opam switch must move to the newest stable OCaml compiler and no beta. Runs opam-ensure-stable-ocaml or opam-update-and-ensure, because pla
- skill://lwt6-defect-classes/references/verify-private-ocaml-api-docs.md (references/verify-private-ocaml-api-docs.md): Use when Dune @doc passes without rendering a private OCaml library, variant docs attach to constructors, or Stdlib exception references remain unresolved despi
