---
name: clone-active-github-org-repos
description: "Clone or fast-forward the active, managed, widely used repos of one or more GitHub orgs into sibling local reference directories such as .references/org/"
---

Pull the active, managed, widely used repos of GitHub orgs into `<dir>/<org>/` as full clones, one folder per org. Read-only on GitHub; no outward writes.

## Procedure

1. List each org once, with pagination, into a TSV in `/tmp` (scratch only):
   `gh api --paginate 'orgs/<org>/repos?per_page=100&type=public' --jq '.[] | [.name,.archived,.disabled,.pushed_at,.size,.default_branch,.stargazers_count,.forks_count,.open_issues_count,.fork] | @tsv' > <org>/meta.tsv`
   Cross-check the count with `gh api orgs/<org> --jq .public_repos` (and the org page for a first org). Keep forks unless the user says otherwise.
2. Collect quality signals per repo with a script run by `xargs -P 6 -L1` (about 20 s per 76 repos):
   - human commits on the default branch in the last 12 months: `repos/<org>/<name>/commits?sha=<branch>&since=<12 months ago>&per_page=100`, dropping authors that match `\[bot\]$` or `noreply@github.com$`; record the count (capped at 100), the distinct authors and the newest date;
   - latest release date: `repos/<org>/<name>/releases/latest --jq .published_at`.
3. Apply the gate. Default (state it to the user, adjust when told):
   - active: `archived=false`, `disabled=false`;
   - managed: at least 10 human commits in 12 months, and the newest human commit within 6 months;
   - widely used: 100 or more stars, or 25 or more stars with a release in the last 12 months (stars undercount libraries such as BOMs and starters; the 25-star floor drops zero-star CI helper repos that publish releases).
   `pushed_at` alone is not enough: bot pushes keep dead repos "recent" (for example `spring-amqp-samples`, `spring-guice`). Report both lists (kept, dropped with the failing signal) so borderline repos can be added. Write the gate as one script that takes the org and writes `final.txt` and `report.txt`, so every org gets the same rule.
4. Check free disk. The API `size` is KB of the packed repo; the full-history clone ends up about 1.6x the summed API size.
5. Write an idempotent per-repo script taking `<org> <name>`: if `<dir>/<org>/<name>/.git` exists, `git fetch --prune --quiet origin && git pull --ff-only --quiet`, else `git clone --quiet https://github.com/<org>/<name>.git <dir>/<org>/<name>`. Print `CLONED|PULLED|FAIL <org>/<name>`. Export `GIT_TERMINAL_PROMPT=0` so nothing waits on stdin.
6. Run with `xargs -P 6 -L1 ./org-sync.sh < all-final.txt > sync.log` (lines `<org> <name>`) as an async bash call (timeout 1800). The 55 repos at 2.8 GB took about 60 s.
7. When the gate tightens after a clone, prune the dropped clones: check `git status --porcelain` is empty and `git rev-list --count @{u}..HEAD` is 0, then `rip -f` them.
8. Verify per org: `comm -3 <(ls | sort) final.txt` is empty, every dir has `.git`, tally each repo's branch with `git symbolic-ref --short HEAD`, report failures.

## Traps

- `grep '^FAIL' sync.log` exits 1 when there are no failures, so a tool shows the job as "failed" even though every repo cloned. Read the printed counts, not the exit code.
- `gh api` prints the JSON error body of a 404 or 409 to stdout. Empty repos return 409 "Git Repository is empty" on `commits`; repos without releases return 404 on `releases/latest`. Parse the numbers with a regex and treat anything else as zero.
- In awk, `a ? b : c` inside string concatenation needs parentheses, or only the ternary branch prints. Take exclusion names from `comm`, not from awk.
- Default branches are not always `main` (seen: `master`, `ci`, `4.2.x`, `gh-pages`). Leave each clone on its default branch.
- Dot-named repos such as `.github` create a hidden directory; `ls` will not show it.
- Check that the parent repo ignores `.references/` (`git check-ignore -v`) so the nested clones do not appear as changes.
- One folder per org (`spring-projects`, `spring-cloud`, `spring-io`, ...) avoids name clashes such as `.github`, `security-advisories` and an org's repo of the same name (`reactor/reactor`). When the user pastes one org URL, that org is the whole scope; add other orgs only when asked.
- The edit tool numbers lines from the last snapshot; after a one-line `PUT`, re-read the returned snapshot before the next edit (an off-by-one overwrote the wrong line once).
- To refresh an existing tree to `main` while restoring each repo's branch, use the `dalgona-references-pull-main` skill instead.
