---
name: omp-fresh-session-skill-check
description: Use when skill edits must be tested in a fresh omp session before plugins are reinstalled or released.
---

# Test edited skills in a fresh omp session without reinstalling

Use this to run behavior checks on skill text from a working tree, without installing it as a plugin or publishing a version.

## Steps

1. Make a scratch git repo: `git init -q R && git -C R commit -q --allow-empty -m init`.
2. Write a config overlay that loads the edited skills directory:
   ```yaml
   skills:
     customDirectories:
       - /abs/path/plugins/<plugin>/skills
   ```
   A skill from a custom directory outranks a provider skill with the same name, so the edited copy keeps the bare `/skill:<name>`.
3. One-shot check: `omp -p --no-session --config overlay.yml --cwd R '/skill:<name> <args>' > out.txt 2>&1`. Read `out.txt` whole, then confirm `git -C R status --porcelain` shows no unexpected file.
4. Multi-turn check: add `--session-dir D`, and pass `-c` on each later turn.
5. Approval-dependent check (a skill that runs on a plan approved earlier in the session):
   - Turn 1 asks for the plan only and states that nothing runs until a skill is invoked.
   - Turn 2 approves with the same condition, for example `approved; do not execute it until I invoke a skill`.
   - Before turn 3, confirm `git -C R status --porcelain` is still empty. If the session already did the work, the check is void: start again in a new scratch repo.
   - Turn 3 invokes the skill under test.

## Traps

- Never pipe the output through `tail` or `head`. A first-line check, such as a `subject:` line, needs the full output, and a final report needs its last lines.
- A bare "approved" reply makes the model run the plan itself, even when turn 1 said not to execute. The skill under test then finds the work done, so the check proves nothing about it.
- A check of a control token (for example `mode:refresh`, `mode:local`, `budget:<n>`) passes only when the output treats the token as a control and never prints it as the `subject:`.
- The multi-turn run takes several minutes, and bash moves it to the background. Wait for the result; do not poll it.
- Remove the scratch repo, the overlay, the output files, and the session directory with `rip -f` when the check is done.
