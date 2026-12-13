# Is this skill ready to ship

Work through these checks against the actual files before calling the skill done. Every box must hold on evidence, not on headings present.

## Discovery

*   [ ] Name runs 1-64 characters, lowercase letters and numbers with single hyphens only, starting and ending alphanumeric.
*   [ ] The directory carrying `SKILL.md` bears exactly the `name` value.
*   [ ] Description fits in 1,024 characters and states when to load the skill and when not to.
*   [ ] Description uses neutral capability phrasing. The validator exits 1 on STYLE WARNING for first/second-person pronouns; all flagged words must be removed before passing.

## Files and paths

*   [ ] The root carries only the folders the skill earns and uses from `scripts/`, `references/`, and `assets/`: no empty placeholders, no nested subfolders inside those.
*   [ ] No `README.md`, `CHANGELOG.md`, or installation guide sits in the skill directory.
*   [ ] Every path named in `SKILL.md` exists, stays relative to the skill root directory (not the caller repository), and uses forward slashes.

## Durable documentation and naming

*   [ ] Durable documentation observes default non-creation: records only material generalized invariants, explicit scope, and mechanical enforcement.
*   [ ] Contains no incident diaries, ephemeral debugging narratives, or conversational logs.
*   [ ] Uses semantic names for all files, functions, variables, and parameters: contains no opaque IDs or cryptic hashes.

## Instructions that survive contact

*   [ ] `SKILL.md` fits in 500 lines because bulky context lives in `references/` or `assets/` and is named at its point of need.
*   [ ] A stranger can follow the skill without inventing facts: each input has a source, each branch names its decider, each referenced file resolves.
*   [ ] Terms stay domain-native and consistent throughout.
*   [ ] Avoids forced router structures or artificial subskill hierarchies: when multi-skill composition is genuinely needed, procedures delegate cleanly without unnecessary indirection.
*   [ ] Authority boundaries are explicit: only named authorized local file writes proceed directly, while destructive changes and live data boundaries require confirmation.

## Scripts that settle instead of guess

*   [ ] Each script in `scripts/` does one fragile thing, takes arguments, and stays too small to become a library: heavier logic belongs to the repository's standard CLI or an external tool.
*   [ ] Script readability relies on structure and semantic names. Scripts carry no commentary or ordinary comments except the minimal floor for legal notices, safety hazards, or non-obvious module invariants.
*   [ ] Success lands on stdout and failure on stderr in words the agent can act on without asking.

## Verification and test oracles

*   [ ] When tests or verification scripts exist, they employ independent invariant or adversarial test oracles with genuine fault detection and refactor resilience.
*   [ ] Avoids weak tests, fixture-mirroring expected outputs, and tautological mock echoes.

## Failure and proof

*   [ ] Each fragile step says nearby what its failure looks like and what to do next.
*   [ ] `python3 scripts/validate-metadata.py --name "[name]" --description "[description]"` runs from the skill root and exits 0 with SUCCESS. STYLE WARNING exits 1 and must be resolved before passing.

## Check the validator and catalog

Run this check from the skills-best-practices directory with Python 3 and PyYAML. Check routing meaning separately. The CLI checks syntax and wording only.

```bash
python3 - <<'PY'
import subprocess
import sys
from pathlib import Path
import yaml

def check(code, *args):
    result = subprocess.run([sys.executable, "scripts/validate-metadata.py", *args], capture_output=True)
    if (result.returncode, bool(result.stdout), bool(result.stderr)) != (code, code == 0, code != 0):
        raise SystemExit(f"Unexpected validator result: {result}")

check(2, "--name=a")
for text in ("", " \t", "x" * 1025, "Use YOUR files."):
    check(1, "--name=a", "--description", text)
for name in ("", "a" * 65, "a\n", "a--b", "-a", "a-", "A"):
    check(1, "--name=" + name, "--description", "Checks files.")
check(0, "--name=" + "a" * 64, "--description", "x" * 1024)
check(0, "--name=a-1", "--description", "Checks files.")

for path in Path("..").rglob("SKILL.md"):
    opening, separator, rest = path.read_text(encoding="utf-8").partition("\n")
    header, closing, body = rest.partition("\n---\n")
    if opening != "---" or not closing:
        raise SystemExit(f"{path}: missing metadata delimiter")
    fields = yaml.safe_load(header)
    if fields["name"] != path.parent.name or not fields["description"].strip():
        raise SystemExit(f"{path}: mismatched name or blank description")
    check(0, "--name=" + fields["name"], "--description", fields["description"])
PY
```
