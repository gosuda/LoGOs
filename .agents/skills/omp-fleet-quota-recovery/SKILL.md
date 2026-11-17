---
name: omp-fleet-quota-recovery
description: Use when many omp task subagents fail at once with provider 402/429 quota errors and work must resume on another approved model.
---

# Recover an omp subagent fleet after a provider quota failure

Use this when most running `task` subagents fail together with `402` or `429` from the default model provider.

## Why it happens

- Every subagent starts with the full system context (rules plus any inlined plan). Measured: 230K to 360K tokens per start, about $0.5 on a cheap model and $1.2 to $2.3 on larger ones, before any work.
- A fleet of 40 to 60 such workers drains a subscription quota within one to three hours. The failure is a quota, not a burst limit: a single resume a minute later fails the same way.
- The default `task` agent rotates over several models. Only the workers that landed on the exhausted provider fail, and they fail one by one over several minutes, not all at once. Workers on other providers keep running.

## Procedure

1. **Stop spawning on the default rotation.** Read `proc://` to see which agents failed and which still run.
2. **Check the disk.** `df -h` on the repo filesystem. A full disk during the run leaves empty or truncated files. Find them:
   `git ls-files --others --exclude-standard -z | xargs -0 -r stat -c '%s %n' | awk '$1==0'`
3. **Check what the dead worker wrote.** Workers that develop in a private snapshot (rsync copy, copy back only owned files at the end) leave the shared tree clean when they die; their snapshot can be reused by the successor. Workers that edit the shared tree directly need a survey: run the build and per-package tests to see which partial slices compile.
4. **Probe one resume.** `write agent://<name>` to one nearly finished agent. "Wake turn failed: 429" means the quota is gone for all agents on that model; idle agents cannot change model.
5. **Pick the model.** A different model is a cost decision: if the user has not already approved one, ask. An operator-approved model in the same tier is the usual choice.
6. **Pin `model` on every relaunched task item.** Without a pin the default rotation can land on the exhausted provider again. Preflight rejects ids that are not available, and rejects `model` on agents with a configured override (for example `task_deep`): use the default `task` agent when you set `model`.
7. **Relaunch each failed worker as it fails**, capped (8 concurrent worked well). Each new worker starts blank, so the brief must say:
   - the previous worker's name, its snapshot path if any, and `Read history://<name>` (its first message is the original assignment);
   - a short slice summary, plan grep anchors, and the state when it stopped;
   - acceptance commands, and values a finished twin produced that it must reproduce.
8. **Put the shared contract in a file** (for example `.outline/worker-contract.md`) and make the `context` one line that tells the worker to read it. This saves resending several KB on every dispatch.
9. **Fill each freed slot at once** with the next slice in critical-path order; verify each reported slice yourself before building on it.

## Traps

- A successor may report that `history://<old>` cannot be read (the saved provider returns 403). The slice summary in the brief must be enough on its own.
- Remove the dead workers' scratch and harness files (`zz_*`) before package-wide lint; they fail the gate for unrelated slices.
- Workers leave explanatory comments even when told not to. For Go, strip them with a small `go/parser` + `go/printer` program that keeps only `//go:` and generated-file markers, then rerun tests.
- A pre-commit format hook that runs `rustfmt` on working-tree paths follows `mod` lines into other workers' unstaged files. Make the hook check an export of the index (`git checkout-index --all --prefix=<tmp>/`) instead of bypassing it.
- Twin workers ask the parent about files outside their write set over IRC. Answer with a concrete owner and a bounded edit, or fix the line yourself and tell them to re-read.
