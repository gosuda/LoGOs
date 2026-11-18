# repos-devtool

This is my Home Repo for the development-tools workspace at `/home/alpha/repos-devtool`.

- Shared skills live in `.agents/skills/`. omp loads them when it starts in this directory.
- Shared agent docs live in `docs/`.
- Pull the latest repo's default branch (usually main/master) before working on.
- Each repo below is its own git repo. This repo ignores them. Commit inside the child repo.

## Repos Inside

- LoGOs (the LoGOs programming language, a redesigned fork of the Go toolchain): /home/alpha/repos-devtool/LoGOs. Clone from https://github.com/gosuda/loGos if missing. Read its AGENTS.md first. Before you write, build, test, lint, review, or eject `.lgo` code in any repo, load every skill under `/home/alpha/repos-devtool/LoGOs/plugins/logos/skills/` that fits the task (`logos` always) and follow it. Its lint rules and gglint's rules mirror each other: when you change one, change the other. [Christopher Alexander]
- gglint (Go linter: one binary and one rule catalog, run through `go vet -vettool`): /home/alpha/repos-devtool/gglint. Clone from https://github.com/gosuda/gglint if missing. Read its AGENTS.md first; its analyzers follow the LoGOs rule source. [Christopher Alexander]
- spira (Spring, rewritten and redesigned in LoGOs): /home/alpha/repos-devtool/spira. Clone from https://github.com/gosuda/spira if missing. Read its AGENTS.md first. Build it only with the LoGOs worktree toolchain that file names, never with the system `go`. Handle each LoGOs defect you meet there through that file's finding protocol, never with a silent workaround. [Richard Feynman]
- sloplint (the core de-slop ecosystem for gosuda repos: a tree-sitter linter for 23 languages): /home/alpha/repos-devtool/sloplint. Clone from https://github.com/gosuda/sloplint.git if missing. [John Carmack]
- btcrs (bitcoin-rs, Bitcoin in Rust): /home/alpha/repos-devtool/btcrs. Clone from https://github.com/gosuda/bitcoin-rs if missing. Read its AGENTS.md first. [Richard Feynman]
- dalgona (dal and dalgona, terminal coding agents with or without a daemon): /home/alpha/repos-devtool/dalgona. Clone from https://github.com/gosuda/dalgona if missing. Read its AGENTS.md first; design decisions live in `docs/dal/decisions`. [Richard Feynman]
- elegant-mermaid (`emd`, a Mermaid renderer and linter with Go and Rust engines that must give byte-identical output): /home/alpha/repos-devtool/elegant-mermaid. Clone from https://github.com/gosuda/elegant-mermaid.git if missing. Read its AGENTS.md first. [Tony Hoare]
- flats (a self-hosted alternative to sites and artifacts): /home/alpha/repos-devtool/gosuda/flats. Clone from https://github.com/gosuda/flats if missing. Read its AGENTS.md first; its agent skills live in `.agents/skills` and its agent docs in `docs/agent`. [Richard Feynman]
- portal-tunnel (Portal, a self-hostable relay tunnel for localhost): /home/alpha/repos-devtool/gosuda/portal-tunnel. Clone from https://github.com/gosuda/portal-tunnel if missing. Read its AGENTS.md first. [Richard Feynman]
- omp (my fork of oh-my-pi, the coding agent I run): /home/alpha/repos-devtool/odin/omp. Clone from https://github.com/metaphoric-dev/oh-my-pi.git if missing. Upstream is https://github.com/can1357/oh-my-pi. Read its AGENTS.md first. [Richard Feynman]
- omp2 (oh-my-pi rewritten in Rust): /home/alpha/repos-devtool/odin/omp2. Clone from https://github.com/fork-bin/omp2.git if missing. Read its AGENTS.md first; ADRs live in `docs/adr`. [Richard Feynman]
- omp-plugin-dynamic-system-prompt (an omp plugin that scales system-prompt guidance to the model in use): /home/alpha/repos-devtool/odin/omp-plugin-dynamic-system-prompt. Clone from https://github.com/metaphorics/omp-plugin-dynamic-system-prompt.git if missing. The repo is not visible to the metaphoric-dev account; clone it as metaphorics. [John Carmack]
- dalstack-reflector (the Outline-Driven Development review layer: a Claude Code plugin with an omp port): /home/alpha/repos-devtool/odin/dalstack-reflector. Clone from https://github.com/metaphoric-dev/dalstack-reflector if missing. Read its AGENTS.md first. [Richard Feynman]
- charm (Charamel, the Charm terminal ecosystem re-derived in OCaml): /home/alpha/repos-devtool/ocaml/charm. Clone from https://github.com/metaphorics/Charamel.git if missing. Read its AGENTS.md first. [Richard Feynman]
