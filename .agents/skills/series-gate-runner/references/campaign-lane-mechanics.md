---
name: campaign-lane-mechanics
description: "Run multi-lane code campaigns: weave-marker conflict surgery, budget-stalled agent resume, scout tool limits, capacity-gate bisection."
---

# Campaign lane mechanics

Repeatable procedures for multi-lane campaigns in this harness, earned across the rukie-ruk-native-forge campaign.

## Weave conflict markers defeat the edit tool

When git merges in these repos produce conflict markers, the harness's weave layer rewrites them as `<<<<<<< ours — scope ... · weave: run 'weave explain'` with em-dash and `·` decorations. The edit tool cannot match these lines (the assertion on marker text fails even when copied verbatim). Do not fight it with edit.

Resolve by line surgery in one python heredoc:

```python
def resolve(p):
    lines = open(p).read().split('\n')
    out = []; i = 0
    while i < len(lines):
        if lines[i].startswith('<<<<<<<'):
            mid = next(j for j in range(i, len(lines)) if lines[j] == '=======')
            end = next(j for j in range(mid, len(lines)) if lines[j].startswith('>>>>>>>'))
            ours = [l for l in lines[i+1:mid] if not l.startswith('// refused_by')]
            theirs = lines[mid+1:end]
            out.extend(ours); out.extend(theirs)   # both-sides keep
            i = end + 1
        else:
            out.append(lines[i]); i += 1
    open(p, 'w').write('\n'.join(out))
```

Both-sides-keep is right for append-shaped conflicts (route rows, register lists, subtests). For single-statement conflicts (the `return &app{...}` handler chain), keep ours and hand-merge the other side's fields into it, then build. Watch for marker TAILS: ` — scope ...` glued onto a kept line; strip any line containing ` — scope ` at its split point. After resolving: `gofmt -w`, `go build`, scan for leftover `<<<<<<<`, then commit the merge with `git commit --no-edit`.

## Request-budget-stalled agents are resumable with full context

When a task_deep agent aborts with "Soft request budget exceeded (380 requests; budget 250)", its context is intact. Do not re-dispatch. Message it via `write agent://<id>` with a surgical finish plan: exact remaining steps, batched tool calls (one gate run, staged commits, report fill), and the precise commit split. This recovered three lanes (F11, F7, F14) without redoing hours of work. Agents that died at spawn (402/429 credits) are NOT resumable the same way; probe with one cheap `completion()` call before re-dispatching a wave.

## Scout-tier agents cannot write repo paths or run gh

Scout agents have read/grep/web_search and local:// writes only. A triage brief that says "write the ledger to <repo>/.outline/sdd/..." will fail. Route ledger-writing triage to a full-tool agent (task tier), or accept local:// output and copy it yourself with the write tool.

## Same-host capacity measurement discipline

When a sustained-load soak fails at a high sample count: (1) the failure is a threshold effect, not a leak — count-shaped signatures (dies at ~800, clean at 300) mean a growing request body or accumulating window crossing a fixed bound; (2) bisect with 300-fetch and stock-only diagnostics while capturing daemon stderr; (3) a code-hunt pool on the suspect change names the ranked mechanisms; the top fit usually predicts the exact failing sample count. Fix the owning side (client protocol handling or daemon admission accounting), never the harness timeouts.

## Merge-window gates on a loaded box

Full `go test -race ./...` on this host needs `-timeout >= 25m` (internal/api alone runs 10+ minutes; the 600s default produces false timeouts). After each lane merge, run: gofmt count, vet both tag sets, pinned golangci-lint, then the race suite. A package failing at exactly ~600s is a timeout artifact: rerun that package alone with a higher timeout before diagnosing a defect.
