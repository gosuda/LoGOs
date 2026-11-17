---
name: bash-harness-quirk-guards
description: "Use when bash cd, backticks, diff.external, or background-job params silently misbehave."
---

# Bash harness quirk guards

Guards for bash invocations in this harness.

## Set the working directory through the tool

Each `bash` call starts independently. Set its explicit `cwd` field for the intended checkout. A shell variable named `cwd` does not change the working directory.

Do not use a subshell `(cd x && y)` as the workaround in this harness. The shell interceptor has rewritten `cd` to an unavailable `__zsh_like_cd` helper, causing the subshell to exit before its command ran. Use separate calls with explicit `cwd` values for commands in different directories. For Git, prefer `git -C <dir>`; for Cargo, also supply the intended absolute `--manifest-path`.

If directory setup fails before a command launches, record that as a harness launch failure, not a test failure. Correct the launch and execute only the commands that never ran. Preserve existing successful results.

## Backticks and $() in commands

Shell metacharacters in the `command` string run through a shell. Quote literals with single quotes; never interpolate assistant-generated text into backticks unescaped.

## diff.external / difft with git

`git diff` may route through `diff.external` (e.g. difft) and alter output shape. For byte-exact or parseable output use `git --no-pager diff --no-ext-diff`.

## Background jobs: never pass `name` with `async`

`bash` rejects `name` + `async`/`timeout` together: "Service mode does not accept async or timeout". For a background command, set `async: true` and the appropriate `timeout`, and omit `name`. `name` is for managed services with stdin and readiness, not ordinary background commands.

The bash tool's timeout is in seconds, not milliseconds. A killed compilation is not a test result. Preserve its partial diagnostics, then resume only the interrupted build with an appropriate deadline. Do not repeat completed tests or count resumed work as new coverage.
