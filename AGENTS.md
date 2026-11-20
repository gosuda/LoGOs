# repos-devtool

This is my Home Repo for the development-tools workspace at `/home/alpha/repos-devtool`.

- Shared skills live in `.agents/skills/`. omp loads them when it starts in this directory.
- Shared agent docs live in `docs/`.
- For all work in this workspace, load the `spine` and `spine-driven` skills first. Settle every taste and design fork by them.
- Before the first edit in a child repo, fetch and fast-forward its default branch.
- Each repo below is its own git repo. This repo ignores them. Commit inside the child repo.
- Deliver child-repo changes as pull requests; never push to a default branch.
- A pull request branch can move under you. Fetch it before each push; when the remote head moved, merge it, run the gate again, then push. Never rebase or force-push a pushed branch.
- When a pull request merges with unresolved review comments, always publish a follow-up fix pull request against the current base branch. Link it to the merged pull request and identify the comments it addresses.
- File no issue on `gosuda/LoGOs` alone. Pair each issue with a solution pull request whose body says `Fixes #<n>`.
- Never create git tags on any repository.
- Never read or modify `.env` or other secret files.

## Repos Inside

- LoGOs: /home/alpha/repos-devtool/LoGOs. Clone from https://github.com/gosuda/loGos if missing. Read its AGENTS.md first. Before you write, build, test, lint, review, or eject `.lgo` code in any repo, load every skill under `/home/alpha/repos-devtool/LoGOs/plugins/logos/skills/` that fits the task (`logos` always) and follow it. Its lint rules and gglint's rules mirror each other: when you change one, change the other.
- gglint: /home/alpha/repos-devtool/gglint. Clone from https://github.com/gosuda/gglint if missing. Read its AGENTS.md first; its analyzers follow the LoGOs rule source.
- spira: /home/alpha/repos-devtool/spira. Clone from https://github.com/gosuda/spira if missing. Read its AGENTS.md first. Build it only with the LoGOs worktree toolchain that file names, never with the system `go`. Handle each LoGOs defect you meet there through that file's finding protocol, never with a silent workaround.
- sloplint: /home/alpha/repos-devtool/sloplint. Clone from https://github.com/gosuda/sloplint.git if missing. Load the `sloplint` skill before you run, gate, or change it.
- btcrs: /home/alpha/repos-devtool/bitcoin-rs. Clone from https://github.com/gosuda/bitcoin-rs if missing. Read its AGENTS.md first.
- dalgona: /home/alpha/repos-devtool/dalgona. Clone from https://github.com/gosuda/dalgona if missing. Read its AGENTS.md first; design decisions live in `docs/dal/decisions`.
- elegant-mermaid: /home/alpha/repos-devtool/elegant-mermaid. Clone from https://github.com/gosuda/elegant-mermaid.git if missing. Read its AGENTS.md first. Its Go and Rust engines must give byte-identical output.
- flats: /home/alpha/repos-devtool/gosuda/flats. Clone from https://github.com/gosuda/flats if missing. Read its AGENTS.md first; its agent skills live in `.agents/skills` and its agent docs in `docs/agent`.
- portal-tunnel: /home/alpha/repos-devtool/gosuda/portal-tunnel. Clone from https://github.com/gosuda/portal-tunnel if missing. Read its AGENTS.md first.
- omp: /home/alpha/repos-devtool/dstack/omp. Clone from https://github.com/metaphoric-dev/oh-my-pi.git if missing. Upstream is https://github.com/can1357/oh-my-pi. Read its AGENTS.md first.
- omp2: /home/alpha/repos-devtool/dstack/omp2. Clone from https://github.com/metaphoric-dev/oh-my-pi-fork if missing. Read its AGENTS.md first; ADRs live in `docs/adr`.
- omp-plugin-dynamic-system-prompt: /home/alpha/repos-devtool/dstack/omp-plugin-dynamic-system-prompt. Clone from https://github.com/metaphorics/omp-plugin-dynamic-system-prompt.git if missing. The repo is not visible to the metaphoric-dev account; clone it as metaphorics. Read its AGENTS.md first.
- dalstack-reflector: /home/alpha/repos-devtool/dstack/dstack-reflector. Clone from https://github.com/metaphoric-dev/dalstack-reflector if missing. Read its AGENTS.md first.
- dstack: /home/alpha/repos-devtool/dstack/dstack. Clone from https://github.com/gosuda/dstack if missing.
- dstack-skills: /home/alpha/repos-devtool/dstack/dstack-skills. Clone from https://github.com/gosuda/dstack-skills if missing. Read its AGENTS.md first.
- charm: /home/alpha/repos-devtool/ocaml/charm. Clone from https://github.com/gosuda/Charamel if missing. Publish its pull requests on `gosuda/Charamel`; when the checkout's `origin` is `metaphorics/Charamel`, push to `gosuda/Charamel` by URL. Read its AGENTS.md first.
- gvx: /home/alpha/repos-devtool/gvx. Clone from https://github.com/gfire-sigs/gvx if missing. Read its AGENTS.md first.
- devmarketing-skills: /home/alpha/repos-devtool/devmarketing-skills. Clone from https://github.com/metaphoric-dev/devmarketing-skills.git if missing. Read its AGENTS.md first.
- bamTiScript: /home/alpha/compiler/bamTiScript, outside this workspace. Clone from https://github.com/gosuda/bamTiScript if missing. Read its AGENTS.md first.
