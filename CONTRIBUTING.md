# Contributing to LoGOs

For changes to the compiler, runtime, tools, or documentation, open a pull request against `release-branch.go1.27` in `gosuda/LoGOs`.

## Questions and bug reports

Ordinary questions belong in [GitHub Discussions](https://github.com/gosuda/LoGOs/discussions), not in issues.

For a public bug, open the [LoGOs issue chooser](https://github.com/gosuda/LoGOs/issues/new/choose). Review the information locally and include only what is needed to reproduce the problem:

- output of `logos version`
- release tag or commit you built from
- minimal reproducer: commands, source, expected output, and actual output
- relevant log excerpts without credentials, private paths, or private module names

For a security issue in LoGOs, do not open a public issue. See [SECURITY.md](SECURITY.md) for private reporting.

## Pull requests

Use the Go title convention for pull request titles and commit subjects: `<area>: <lowercase summary>`. The summary completes the sentence "This change modifies LoGOs to ...". Use a lowercase verb after the colon, no trailing period, and keep the title short (ideally 72 characters or fewer).

If there is a related issue, link it in the pull request body: `Fixes #1234` when the change completely fixes it, otherwise `Updates #1234`. For an issue in another repository, use `Fixes owner/repo#1234`.

## Building and testing

Follow [Build from source](README.md#build-from-source), then run the checks below from `src/` with the checkout’s `bin` first on `PATH`.

Rerun `./make.bash` after every compiler, runtime, or `cmd/go` change, because tests use the installed binaries in `bin/`.

Run the checks for the affected packages. Use `-count=1` to bypass the test cache:

- one package: `go test -count=1 -short <pkg>`
- concurrency, runtime, and `cmd/go` changes: add `-race`
- script tests: `go test -count=1 cmd/go -run 'Script/^logos_<name>$'`
- compiler tests: `go test -count=1 cmd/internal/testdir -run 'Test/logos/'`
- formatting and vet: `gofmt -l <files>` prints nothing, and `go vet <pkgs>` passes

For the full regression gate, run `./run.bash --no-rebuild` from `src/`.

Keep fork-specific code in `*_logos.go` files or new packages where practical. Leave `src/vendor` and `src/cmd/vendor` unchanged. See [AGENTS.md](AGENTS.md) for the layout exceptions and lint command for new packages.

## Language changes

Add new language behavior with a failing test under `test/logos/` or `src/internal/types/testdata/logos/`, then pass the focused suite. Keep plain `go` behavior compatible unless a documented exception applies.

A changed language rule updates its Table T row in [logos-doc/IMPLEMENTATION.md](logos-doc/IMPLEMENTATION.md) and the matching sentence in [logos-doc/SPEC.md](logos-doc/SPEC.md) in the same commit.

## Upstream Go only

For changes to Go itself, follow the [Go contribution guidelines](https://go.dev/doc/contribute). Report upstream vulnerabilities under the [Go security policy](https://go.dev/security/policy).

## License

LoGOs additions and toolchain modifications use the BSD-3-Clause license. See [LICENSE](LICENSE) for the full text.
