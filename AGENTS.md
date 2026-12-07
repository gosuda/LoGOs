# repos-devtool

## Workspace rules

- Keep shared skills in `.agents/skills/` and shared agent docs in `docs/`.
- For all work in this workspace, load the `spine` and `spine-driven` skills first. Settle every taste and design fork by them.
- Work and commit in the repository that owns the change. Read its `AGENTS.md` first if it has one.
- Before any Git write in a child checkout or nested worktree, run `git rev-parse --show-toplevel` there. Stop unless it reports the intended checkout root.
- Before the first edit in a child repository, fetch and fast-forward its local default branch.
- Use scratch space outside all Git worktrees for tests that require no enclosing repository. Do not use `tasks/t/` for these tests.
- Never read or modify `.env` or other secret files.

## Publication

- Deliver child-repository changes through pull requests. Never push to a default branch.
- Before pushing to the head branch of an existing pull request, fetch the branch. If the remote head moved, merge it and rerun the repository's gate. Confirm that the pull request is still open immediately before pushing. Never rebase or force-push a published branch.
- When a pull request merges with unresolved review comments, check the findings against the current base branch. If any findings still apply, fix and test them. Publish the fixes in a follow-up pull request against that base. Link to the merged pull request and the comments the fixes address. The merge ends any grant limited to the old pull request. Use authorization that covers the follow-up and any further writes on the old pull request.
- File each issue on `gosuda/LoGOs` with a solution pull request whose body contains `Fixes #<n>`.
- Create Git tags only to publish a release.

## Repository rules

- Before you write, build, test, lint, review, or eject `.lgo` code, load `logos` and every relevant skill from the [LoGOs skill directory](LoGOs/plugins/logos/skills/).
- When you change a lint rule in LoGOs or gglint, make the matching change in the other repository.
- Build Spira only with the LoGOs worktree named in its [toolchain instructions](spira/AGENTS.md#toolchain-environment), never with system `go`. For each LoGOs defect you find while working on Spira, follow Spira's [finding protocol](spira/AGENTS.md#finding-protocol). Do not work around the defect silently.
- Load the `sloplint` skill before you run, gate, or change Sloplint.
- Keep the Go and Rust engines in Elegant Mermaid byte-identical in output.
- For Dalgona design decisions, read its [decision records](dalgona/docs/dal/decisions/). For omp2 design decisions, read its [architecture decisions](dstack/omp2/docs/adr/).
- When working on Flats, use its [skills](gosuda/flats/.agents/skills/) and [agent docs](gosuda/flats/docs/agent/).
- Use `https://github.com/can1357/oh-my-pi` as upstream for `dstack/omp`.
- Clone `dstack/omp-plugin-dynamic-system-prompt` with the `metaphorics` GitHub account.
- Publish Charamel pull requests on `gosuda/Charamel`. If `origin` points to `metaphorics/Charamel`, push the pull request branch to `https://github.com/gosuda/Charamel` by URL.

## Checkout locations

Clone a missing checkout only when the task needs it. Use the listed source and resolve relative paths from the workspace root.

| Repository | Checkout path | Clone source |
| --- | --- | --- |
| LoGOs | `LoGOs` | `https://github.com/gosuda/loGos` |
| gglint | `gglint` | `https://github.com/gosuda/gglint` |
| spira | `spira` | `https://github.com/gosuda/spira` |
| sloplint | `sloplint` | `https://github.com/gosuda/sloplint.git` |
| btcrs | `bitcoin-rs` | `https://github.com/gosuda/bitcoin-rs` |
| dalgona | `dalgona` | `https://github.com/gosuda/dalgona` |
| elegant-mermaid | `elegant-mermaid` | `https://github.com/gosuda/elegant-mermaid.git` |
| flats | `gosuda/flats` | `https://github.com/gosuda/flats` |
| portal-tunnel | `gosuda/portal-tunnel` | `https://github.com/gosuda/portal-tunnel` |
| omp | `dstack/omp` | `https://github.com/metaphoric-dev/oh-my-pi.git` |
| omp2 | `dstack/omp2` | `https://github.com/metaphoric-dev/oh-my-pi-fork` |
| omp-plugin-dynamic-system-prompt | `dstack/omp-plugin-dynamic-system-prompt` | `https://github.com/metaphorics/omp-plugin-dynamic-system-prompt.git` |
| dalstack-reflector | `dstack/dstack-reflector` | `https://github.com/metaphoric-dev/dalstack-reflector` |
| dstack | `dstack/dstack` | `https://github.com/gosuda/dstack` |
| dstack-skills | `dstack/dstack-skills` | `https://github.com/gosuda/dstack-skills` |
| charm | `ocaml/charm` | `https://github.com/gosuda/Charamel` |
| gvx | `gvx` | `https://github.com/gfire-sigs/gvx` |
| devmarketing-skills | `devmarketing-skills` | `https://github.com/metaphoric-dev/devmarketing-skills.git` |
| bamTiScript | `/home/alpha/compiler/bamTiScript` | `https://github.com/gosuda/bamTiScript` |
