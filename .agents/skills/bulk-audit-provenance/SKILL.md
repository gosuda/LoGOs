---
name: bulk-audit-provenance
description: "Use when a bulk audit or classification sweep (judge_batch, lint dashboard, dependency scan, model review) reports many findings and you must report them without overstating what was verified."
---

# Bulk audit provenance

A sweep that labels hundreds of units produces candidates, not findings. The
report's value is the separation between what a machine said and what a reader
proved. Follow these steps in order.

## 1. Freeze the rubric, then scope the corpus

Write the unit definition, the questions, the pre-filter and the escalation rule
before loading any data. State the corpus explicitly in the report: which globs,
which exclusions, how many files, how many units, how many were truncated.

Enumerate the scope by **language and purpose**, not one extension. A sweep of
`src/**/*.rs` that omits `.lua`, `.sh`, and the build file answers a narrower
question than asked, and saying "every code file" over that subset is false.

## 2. Separate vendored code from project code by content, not by path

Any subtree that mirrors an upstream dependency needs a byte comparison before
its findings are attributed anywhere:

- Compare every flagged file against the upstream copy.
- Report three counts: byte-identical (the finding describes upstream), differing
  (the finding may describe the port), absent upstream.
- A shell command that fails silently returns zero counts. Verify the comparison
  produced numbers before trusting them.

Do not call a differing file "ours" either: a vendored copy mostly tracks
upstream with drift, so count changed lines before blaming either side.

## 3. Distrust the label distribution

A high flag rate is evidence about the classifier, not the code. Check the
confidence spread. If most non-clean verdicts sit below 0.7, treat every one as a
candidate.

Look for labels the classifier structurally cannot get right:

- Test-only code (`#[cfg(test)]`, `_test.go`, `spec/`) flagged for unwraps and
  panics that never reach production.
- Constructs flagged by keyword (`unsafe`, `unwrap`, `Command::new`) with no
  violated precondition.
- "CVE" labels with no identifier. Never print the word CVE without one; write
  "vulnerability candidate" and name the class.

## 4. Read a calibration sample before reporting

Read the highest-severity units and enough of the rest to estimate the true
positive rate. Report that rate. An audit reporting `n` findings without a
measured precision is not usable.

For each unit you read, record one of three outcomes: **confirmed** (quote the
line and the mechanism), **overturned** (say why), or **unread**.

## 5. Never publish an unread count as a result

The report carries, in separate lists:

- findings confirmed by reading, with file:line and mechanism;
- candidates, unread, with the label and severity the sweep assigned;
- overturns, with the reason;
- the exact number of units still unread.

State plainly that the audit is incomplete when it is. "Incomplete candidate
triage" is an honest title; "file-by-file audit" over a sample is not.

## 6. Fix only what you confirmed

Before turning a candidate into a code change, resolve the question it raises
against the authoritative source:

- Read the upstream or specification behavior and quote it.
- Reproduce the defect on both the candidate's binary and the reference, or with
  a failing test that names the mechanism.
- If the authoritative behavior matches the current code, change **nothing** and
  report "no change: the port matches the reference", with the citation.

Never make code stricter than the reference to satisfy a label. A guard against
a state that cannot occur is fake defense, not a fix.

## 7. Prove fix reachability

For a defensive fix, demonstrate the failure is reachable through the public API
first. If no public sequence reaches it, revert and report the candidate
unconfirmed, naming the invariant that makes it unreachable. If the sequence
exists, capture it as the regression test.

## 8. Keep two mutable representations out

Reject any design that stores the same state twice and reconciles on read (a
public `Vec` beside an index table, repaired lazily). A direct write becomes
indistinguishable from stale state. Migrate every writer to a single
authoritative store, or report the migration size and stop.

## Report shape

```
Status: incomplete candidate triage | complete
Corpus: N files (n1 rust, n2 lua, n3 shell), unit = <definition>, truncations = k
Confirmed (read by me): | file | location | mechanism |
Overturned (read by me): | file | label | reality |
Candidates (unread): counts per severity, then the full path list with labels
Vendored: X byte-identical, Y differing, Z absent upstream
Unread: M units across K files
```
