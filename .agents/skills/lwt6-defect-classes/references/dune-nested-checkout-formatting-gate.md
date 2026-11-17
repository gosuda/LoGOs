---
name: dune-nested-checkout-formatting-gate
description: 'Use when verifying an OCaml project in a nested checkout, dune is missing from PATH, or dune promote rejects --root: use the project opam environment and root-scoped build promotion, then distinguish promoted files from a passing gate.'
---

# Verify and format a nested Dune checkout

Use this procedure when a verification checkout lives inside another Dune project, such as `.outline/worktree/<name>`.

## Procedure

1. Set the tool's working-directory parameter to the intended checkout. Use `opam exec -- dune ...` when the project uses an opam switch; a bare `dune` may be absent from PATH. Do not substitute the system OCaml compiler for the project switch.
2. Pass `--root .` to supported Dune build and execution commands. Otherwise root discovery can select the enclosing project instead of the checkout being verified.
3. Run only one Dune command at a time per build directory. Independent checkouts may run concurrently. A live Dune lock is not a reason to delete `_build/.lock`.
4. Use the repository's actual formatting alias. For a repository whose formatter is wired into `@lint`, the verified scoped promotion command is:

   ```sh
   opam exec -- dune build --root . --auto-promote @lint
   ```

   Use `@fmt` instead only when that is the repository's formatting target. Check the installed command help if its flags are uncertain.
5. Do not use `dune promote --root .`: the observed `promote` subcommand rejects `--root`. The root-scoped `build --auto-promote` route avoids that problem.
6. Read the promotion output and exit code separately. A build can print `Promoting ...` and still exit 1 because the original formatting check failed. Promotion is an applied edit, not a green gate. Syntax errors or other failures may also remain.
7. After promotion, run the clean repository gate without `--auto-promote`, for example:

   ```sh
   opam exec -- dune build --root . @all @lint @runtest
   ```

   Claim success only for targets that actually passed.
8. When a fresh test execution is required, such as after restoring a mutation, execute the real test binary through the repository's `dune exec --root . ...` command. An empty successful `@runtest` invocation may be a cached result rather than a new execution.

## Isolated verification copies

Keep authoring and verification ownership explicit. If formatting occurs in a verification copy, confirm its output is the formatter's transformation of the captured authoring bytes before copying it back. Do not overwrite concurrent author edits or restore a mutation from an older Git version that would discard neighboring fixes.

## Evidence to retain

Record the checkout path, command, exit code, promoted paths, and final gate or test-run output. A promotion message, a cached test result, and a freshly executed test suite establish different facts.
