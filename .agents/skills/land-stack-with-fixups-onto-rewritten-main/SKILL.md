---
name: land-stack-with-fixups-onto-rewritten-main
description: Use when landing a long commit stack whose base was reworded on main and whose fixup! commits target commits already on main
---

# Land a stack whose fixups target commits already on main

Use this when a long stack was built on an older copy of commits that now sit on main under new hashes (for example after a message reword), and some `fixup!` commits in the stack target those main commits.

## Procedure
1. Find the stack's copy of main's tip: `git log --grep='^<main tip subject>' <stack>`. Prove that the two trees are identical with `git rev-parse <stack-copy>^{tree} <main-commit>^{tree}`. Only then can the commits above that point move onto main.
2. List the fixups in the range: `git log --oneline <stack-copy>..<tip> --grep='^fixup!'`. Split them in two:
   - those whose target is inside the range: autosquash them normally;
   - those whose target is already on main: never rewrite main. Fold them into ONE new commit with a real message (what and why). Place it as late as possible, as long as every commit before it still builds without it.
3. Replay onto main in a scratch clone (`git clone --no-checkout`, never a worktree), with `git -c rerere.enabled=false`.
4. Acceptance:
   - `git diff <old tip> <new tip>` shows only main's extra commits;
   - every commit builds: `git rebase --exec 'cargo check --locked --workspace --all-targets'`;
   - the full gates pass at the tip;
   - `git log --format=%s main..new | grep -c '^fixup!'` prints 0;
   - an awk check shows no subject or body line over 72 characters.

## Verifying fixes before they land
- **Red check:** restore ONLY the production file from the parent (`git show HEAD~1:<path> > <path>`), keep the new test, and run it. Then restore with `git checkout HEAD -- <path>`, and confirm that `git status --short` is empty before any green run. A script that forgets the restore produces false results.
- If the test still passes with the old production file, it does not guard that code. One case: a test that calls an inner function directly while the defect lived in the CLI or converter entry point. Ask for a test that drives the real entry point.
- Scripts that chain `rustfmt --check`, `cargo test` or `clippy` must check each exit code, for example by writing `rc=$?` per step. A grep pipeline hides failures.
- Clippy denies `expect_used` in tests too. In a closure, replace `expect` with `let ... else` plus a flag that the test checks afterwards, so a skipped mutation fails the test instead of passing silently.
