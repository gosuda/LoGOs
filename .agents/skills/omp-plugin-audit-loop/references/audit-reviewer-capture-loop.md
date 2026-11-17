---
name: audit-reviewer-capture-loop
description: "Capture full untruncated reviewer JSON from task agents, verify findings before queueing, and append durably during multi-pass audits"
---

## When
Running multi-agent review passes (audit-project, grill, parallel reviewers) whose results arrive as single-line JSON from task agents.

## Procedure
1. Task-result previews truncate long single-line JSON (~4096 chars). Never bank a preview as the finding set.
2. Recover the full output in bash: `cat agent://<id> > /tmp/<pass>.json`, then `python3 -c "import json; json.load(open(...))"` to validate before use.
3. Verify each high/critical finding against the file with `read` before it enters the fix queue (line number, claimed symbol, claimed callers). Record `verified` notes alongside the raw result; mark the rest "fix-time verification pending".
4. Append each pass to the durable queue (`.outline/audit/queue.json` `rawResults`) atomically (write tmp, rename) as it arrives; keep partial state durable so an interrupted audit resumes with `--resume`.
5. In `eval` python, JSON literals like `false` are NameErrors — use Python `False`/`True` when transcribing findings.

## Why
Truncated previews silently drop findings; unverified reviewer claims fix nothing and can introduce defects. The queue file is the durable artifact the skill resumes from.
