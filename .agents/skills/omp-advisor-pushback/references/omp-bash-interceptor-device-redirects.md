---
name: omp-bash-interceptor-device-redirects
description: 'Use when editing oh-my-pi bash interceptor default rules for `echo`/`printf` redirects involving `/dev/` targets: the interceptor must exclude the whole `/dev/` namespace because the `write` tool cannot author device sinks. Not for the destructive-command safety gate in `bash.ts`.'
---

# Bash interceptor device redirects

This applies when changing `packages/coding-agent/src/config/settings-schema.ts` default bash interceptor rules for `echo`/`printf`/heredoc redirection.

## Rules

- The bash interceptor is a tool-routing nudge, not a safety gate.
- For the rule that suggests the `write` tool for `echo`/`printf` redirects, exclude the entire `/dev/` namespace, quoted or bare:

```ts
(?!["']?/dev/)
```

- The reason is that `write` cannot author device or discard targets, including `/dev/null`, `/dev/tty`, `/dev/stdout`, `/dev/stderr`, `/dev/fd/N`, `/dev/zero`, `/dev/random`, and `/dev/full`.
- Do not replace the broad exclusion with a narrow allowlist like `null|tty|stdout|stderr`, because that reintroduces false positives for other unauthorable device sinks.
- Do not use this interceptor rule as the destructive-command safety gate. Dangerous raw-device commands are handled separately in `packages/coding-agent/src/tools/bash.ts` (for example writes to `/dev/sd*`, `mkfs`, and `dd ... of=/dev/...`).

## Regression tests

- Cover both sides in `packages/coding-agent/test/tools/bash-interceptor.test.ts`:

- Allowed: redirects to multiple `/dev/*` sinks, including quoted `/dev/null`, `/dev/fd/3`, `/dev/zero`, `/dev/random`, `/dev/full`.
- Blocked: real files and lookalikes such as `./dev/null`, `/devices/x`, `~/.bashrc`.

```sh
cd packages/coding-agent && bun test test/tools/bash-interceptor.test.ts
cd ../.. && bun check
```

## Verify

`bun test test/tools/bash-interceptor.test.ts` passes with the allowed and blocked cases above, and the interceptor still suggests `write` for ordinary file redirects.
