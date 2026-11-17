---
name: ground-github-workflow-pins
description: "Dependency upgrade, pin grounding, and migration playbook: grounding GitHub Actions commit SHA pins, downloaded tool SHA-256 hashes, Rust toolchains, and runner images, diagnosing Python package file collisions and duplicate import shadowing, executing LLM model provider and API-key migration sweeps, proving dependency upgrade blockers and retired patches directly from installed metadata, swapping JSON serialization value crates with cargo-deny bans, and live per-path verification of binary HTTP and TTS provider replacements."
---

# Ground GitHub workflow pins

Use with `ground-latest` when the change pins actions, tool binaries, a Rust toolchain, or runner images in `.github/workflows/*.yml`.

## Enumerate
- Actions: `grep -ohE "uses: [^ ]+@[0-9a-f]{40} # v[0-9.]+" .github/workflows/*.yml | sort -u`
- Tool env pins: `grep -hE "_VERSION:|_SHA256:|MACOSX_DEPLOYMENT_TARGET" .github/workflows/*.yml`
- Runners: `grep -ohE "runs-on: [a-z0-9.-]+|os: [a-z0-9.-]+"`
- `rust-toolchain.toml`, `edition` / `rust-version` in `Cargo.toml`.

## Check each against its channel
- Latest action release: `gh api repos/OWNER/REPO/releases/latest --jq '.tag_name+" "+.published_at'`.
- SHA pin matches tag: `gh api repos/OWNER/REPO/commits/TAG --jq .sha`. This resolves annotated tags to the commit.
- Tool SHA-256 pin: GitHub release assets carry a `digest` field. Use `gh api repos/O/R/releases/tags/TAG --jq '.assets[]|select(.name=="ASSET")|.digest'`. You do not need to download the asset.
- Rust stable: `https://static.rust-lang.org/dist/channel-rust-stable.toml`, section `[pkg.rust]` `version`. To read it, save the file and then grep; piping into `grep -m` gives curl error 23. Support window: `https://endoflife.date/api/v1/products/rust/`.
- Edition: run `rustc --edition=2099` on a stub. The error lists every valid edition.
- Runner images: `gh api repos/actions/runner-images/contents/README.md --jq .content | base64 -d`. Read the label column (which version `-latest` maps to) and the beta and deprecated badges. OS support dates: endoflife.date `ubuntu`, `windows-server`, `macos`.
- macOS floor: `https://doc.rust-lang.org/nightly/rustc/platform-support/apple-darwin.html`. If `MACOSX_DEPLOYMENT_TARGET` is set for the whole matrix, it raises the x86 floor above rustc's 10.12.

## Traps
- A newer Ubuntu runner raises the glibc symbol floor of `-linux-gnu` binaries. If the README promises a glibc floor, a runner bump changes that contract. Say it makes the floor untested. Do not say it breaks binaries unless you measured the symbols.
- A tool can cap a spec version below the spec's latest release. Example: cargo-cyclonedx 0.5.9 writes CycloneDX 1.5 at most. Read the tool's CLI source at the pinned tag.
- Write the dated grounded set to `.outline/audit/` (gitignored), or put it in the PR body, and link it from the existing audit ledger.


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | absorbed Trigger | Reference Link |
|---|---|---|
| `skill://ground-github-workflow-pins/references/diagnose-python-package-file-collision.md` | Use when an installed Python package raises ImportError for a symbol its source clearly defines, or two distributions... | [skill://ground-github-workflow-pins/references/diagnose-python-package-file-collision.md](references/diagnose-python-package-file-collision.md) |
| `skill://ground-github-workflow-pins/references/model-provider-migration-sweep.md` | Use when swapping an LLM model slug, provider route, or API-key scope in an agent codebase, to find every stale site ... | [skill://ground-github-workflow-pins/references/model-provider-migration-sweep.md](references/model-provider-migration-sweep.md) |
| `skill://ground-github-workflow-pins/references/prove-dependency-upgrade-blocks.md` | Use when a dependency claim needs proof from installed metadata, not docs or changelog: why an upgrade is blocked, wh... | [skill://ground-github-workflow-pins/references/prove-dependency-upgrade-blocks.md](references/prove-dependency-upgrade-blocks.md) |
| `skill://ground-github-workflow-pins/references/swap-json-value-model-and-ban-crate.md` | Use when replacing a JSON serialization crate used as a value model, such as serde_json moving to sonic-rs or simd-js... | [skill://ground-github-workflow-pins/references/swap-json-value-model-and-ban-crate.md](references/swap-json-value-model-and-ban-crate.md) |
| `skill://ground-github-workflow-pins/references/verify-tts-provider-swap-live-per-path.md` | Use when swapping a TTS or media provider, or any binary-response HTTP API, behind an existing pipeline. One live ren... | [skill://ground-github-workflow-pins/references/verify-tts-provider-swap-live-per-path.md](references/verify-tts-provider-swap-live-per-path.md) |
