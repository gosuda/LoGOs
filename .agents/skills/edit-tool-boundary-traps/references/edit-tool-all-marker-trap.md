---
name: edit-tool-all-marker-trap
description: "Use when an edit-tool multi-site Insert/Replace needs every match, or a literal \"*** All\" line or wrong indentation was just inserted; covers correct all-marker placement and recovery."
---

# Edit-tool all-marker trap

Trigger: one Find/Insert/Replace must apply at several identical sites, or an
edit just inserted a literal `*** All` line or wrong indentation.

## Correct usage

- Put the all marker on the opener line only:
  `*** Edit File: <path> all`
- Never write `*** All` as a trailing block line. The tool inserts it as
  literal file content at every matched site.
- If the opener lacks the marker and several tuples match, the edit aborts
  with an ambiguity error and the candidates; re-send with `all` on the
  opener.

## Failure signature

A payload whose later operations depend on an earlier all-match can fail
because operations validate against the pre-edit content. Send dependent
steps as separate edit calls, in order.

## Recovery (verified procedure)

1. Replace-all the two-line accident
   `<intended inserted line>` + `<literal marker line>`
   with just `<intended inserted line>`.
2. Re-check indentation: the cleanup replace can leave the inserted line one
   or two levels too deep. Replace-all the too-deep line with the correctly
   indented copy.
3. Re-read the region and confirm every site matches the intended text
   exactly before running any gate.

## Guard

After any multi-site edit, grep the file for `*** ` to catch stray marker
lines before verification; a marker line left in source compiles nowhere and
fails the next test with a confusing error.
