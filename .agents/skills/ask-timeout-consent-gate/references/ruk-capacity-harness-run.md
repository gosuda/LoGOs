---
name: ruk-capacity-harness-run
description: "Run tasks/capacity harness in git-renewed: absolute fixture path, .ruk seeding, release binary, write-jail output location"
---

# Running the ruk capacity harness

Repo: `/home/alpha/rewrite/git-renewed`. Harness: `tasks/capacity/{README.md,run.sh,gen-fixture.sh,check-structure.sh}`; generates `RESULTS.md` (commit it with `git add -f` — `tasks/` is gitignored).

## Order
1. Build the subject binary: `cargo build --release -p ruk` → `target/release/ruk`.
2. Generate the fixture: `bash tasks/capacity/gen-fixture.sh --out tasks/capacity/.fix --small 4 --branches "1000 10000" --ruk "$PWD/target/release/ruk"`. `--full` adds the 100k/1M steps (this host, 80C/754GiB, can run them — the "needs 32-core/128GiB" note is satisfied).
3. Run: `RUKBIN="$PWD/target/release/ruk" bash tasks/capacity/run.sh --fixture tasks/capacity/.fix --reps 10 --warmup 3 --ruk "$PWD/target/release/ruk"`.
4. Structural gates: `bash tasks/capacity/check-structure.sh` (0 ABSENT expected; NEEDS-RUNTIME-PROOF rows are expected at dev scale).

## Traps
- **Write jail**: `mkdir` directly under `/home/alpha` fails; only the workspace and `/tmp` are writable. `/tmp` is tmpfs (~378G, RAM-backed) — a large fixture there eats memory; use `tasks/capacity/.fix/` inside the repo instead.
- **`file://` clone fails on relative paths** — `run.sh` canonicalizes `FIXTURE` to absolute; if hand-driving, pass an absolute path.
- **`seed_ruk` uses absolute dirs** — `ruk git -C <dir> migrate` resolves relative args after the `-C` chdir; gen-fixture canonicalizes first.
- **Re-seed `.ruk` only** (fixture git trees already exist): for each repo `d`, `ruk git -C "$PWD/$d" migrate "$PWD/$d/.git" "$PWD/$d"`; bare clones: `migrate <dir> <dir>` (dir IS the gitdir; `import_remote_config` carries `remote.*` since `36ea862`).
- A ruk workload whose verb rejects a flag records BLOCKED; extend the verb's `FlagSpec` list in `crates/ruk/src/cli/verbs_*.rs`, never adjust argv per backend.
- **Verified-generation open fast-path** (39d67c2 + followups): opens skip `verify_objects` when the generation is already verified; full verify runs when generation advances (post-publish). `RUK_VERIFY=full` forces verify every open. Reading a store after a write pays the amortized first-verify — expected in fetch/clone runs.

## Profiling note
`perf report --stdio` hangs unwinding dwarf call-graphs on `target/release/ruk`. Use `strace -c -o <file> <cmd>` for syscall shapes, or `perf record` without `--call-graph dwarf`.
