---
name: publish-rust-cli-crates-and-npm
description: "Use when publishing a Rust library+CLI to crates.io and a native-binary npm wrapper; covers order, portable glibc build, tarball gates, npm OTP and staged-publish approval."
---

# Publish Rust crates and a native npm wrapper

Versions are immutable on both registries. Get explicit user consent for each upload act. Upload only the exact artifacts that were checked.

## Name check
- crates.io: `GET https://crates.io/api/v1/crates/<name>` (404 means free). npm: `npm view <name> version` (E404 means free, but an unpublished tombstone may still exist).
- Never contest, buy, or squat an occupied name. Reserving a name without a working package breaks the npm and crates.io policies.

## crates.io
1. Run `cargo package --locked -p <core>`. Then run `cargo publish --locked -p <core>`.
2. The CLI dry run only resolves after the core is on the index: `cargo publish --dry-run --locked -p <cli>`, then publish.
3. Verify with `/api/v1/crates/<name>/<ver>` and `/owners`. Compare `checksum` with `sha256sum` of the local `.crate`. The CLI crate may sit under `$CARGO_BUILD_BUILD_DIR/package/tmp-crate/`, not `target/package`.
4. Install it from the registry into an empty `--root`, then run `--version` and one real render.
5. If an upload ends with an unknown result, check the registry version before any retry.

## Portable Linux binary for npm
- A host build can require a new glibc symbol version (for example `acosf@GLIBC_2.43`). Build instead with `cargo zigbuild --release --locked --target x86_64-unknown-linux-gnu.2.28`.
- Use `readelf -V` to check that the highest required GLIBC version is ≤ 2.28.
- Ship the full Rust dependency and stdlib license texts with the binary (for example from cargo-about). Do not ship raw JSON that contains host paths.

## npm
1. Stage from an explicit file allowlist. Run `npm pack --ignore-scripts --json --pack-destination <dir>` and record the integrity value and sha256.
2. Run a smoke test outside the repo: `npm install --offline` both tarballs with an isolated HOME, npmrc, and cache. Exercise the API and the CLI against the native binary, including exit-code parity. Include a negative control: remove the binary, expect ENOENT, then restore it.
3. Publish the core tarball first, then the CLI, because the CLI pins the core version exactly: `npm publish ./x.tgz --access public --ignore-scripts`.
4. If npm returns `EOTP` (web 2FA), stop. Give the user the exact commands to run interactively. Never ask for tokens in chat.
5. Staged publishing: a `npm stage publish` of a new name creates a public `0.0.0-stage` placeholder version and holds the real version. `E409 Cannot publish over previously staged version` means the version is staged; `npm stage list` may still print nothing. The maintainer approves on npmjs.com or with `npm stage approve <id>` (2FA). A rejected staged version number is burned. Re-read `https://registry.npmjs.org/<name>?t=<now>` (`.versions|keys`) to see the live state; `npm view` lags.
6. Afterwards, verify `npm view <name>@<ver> dist.integrity dist.shasum maintainers dist-tags` equals the tested tarball values, then `npm install <cli>@<ver>` from the registry into an empty prefix with isolated HOME/npmrc/cache and run `--version` plus one render.
