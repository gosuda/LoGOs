---
name: [skill-name]
description: [What the skill does, at most 1,024 characters. Say when to use it and when not to.]
---

# [What the reader can do after this skill]

[One plain paragraph: the job, its limits, and when to stop.]

You need [required input or context] before starting. [Optional input] helps when [condition]. Only named, authorized local writes proceed directly; destructive actions, overwrites outside the target set, or touching live data still require explicit confirmation. All paths resolve from the skill root directory using forward slashes.

## [Doing the job in its own terms]

[Instructions in the order they happen, written in this skill's own language. Use semantic names for all arguments and outputs; avoid opaque IDs. Name each input, permission limit, and decision where the reader meets it.]

Read `assets/[shape-file]` to structure [the output with a fixed shape]. Read `references/[context-file]` when [the bulky decision arrives] to [pick the right value].

[If deterministic logic is needed, run `python scripts/[script-name].py --[flag] "[value]"` to settle the fragile step; on success it reports [outcome] on stdout. Scripts carry no commentary except legal, safety, or module invariant notices.]

## [When this step breaks]

If `scripts/[script-name].py` exits nonzero with [edge case], [say the exact recovery]. If [condition B] arrives, read `references/[troubleshooting-file].md` and [what it decides].

## [What you hand back]

[The finished artifact, where it lives, and how you proved it: validator output, byte or path check, or named evidence.]

