#!/usr/bin/env bash
set -euo pipefail

# Install one pinned tool into the runner's temporary directory. Verify
# the archive before extraction and publish its bin directory for later steps.
: "${RUNNER_TEMP:?Runner temporary directory is required}"
: "${RUNNER_ARCH:?Runner architecture is required}"
: "${GITHUB_PATH:?GitHub path file is required}"

if [[ $# != 1 ]]; then
  printf 'usage: %s go|node\n' "$0" >&2
  exit 2
fi

case "$RUNNER_ARCH" in
  X64)
    go_arch=amd64
    node_arch=x64
    go_sha=174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91
    node_sha=5c063e46bab0fbc1c17cc445d7ff129cbdcd0471be6ed83b6ab864f8143bc864
    ;;
  ARM64)
    go_arch=arm64
    node_arch=arm64
    go_sha=6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb
    node_sha=89e1853138db51e8b82d3e98ba9c0d3f2956a28e5e55ea1b7e12d25aae92d5dd
    ;;
  *)
    printf 'unsupported CI runner architecture: %s\n' "$RUNNER_ARCH" >&2
    exit 2
    ;;
esac

select_go_archive() {
  case "${RUNNER_OS-Linux}" in
    Linux)
      archive="$release.linux-$go_arch.tar.gz"
      ;;
    macOS)
      archive="$release.darwin-$go_arch.tar.gz"
      case "$go_arch" in
        amd64) go_sha=830cfc7aa9cac957f03908131bee2a0e0e5d5b22f1596e2b5dcdd8740e1ee597 ;;
        arm64) go_sha=fc3e42ad253316ca380b8c79650e5949a2070035240bcba14020400eef19d2b0 ;;
      esac
      ;;
    Windows)
      archive="$release.windows-$go_arch.zip"
      case "$go_arch" in
        amd64) go_sha=d32fac0b088b92c35df5c230fd5e8a71f3b68c5196c5c53dd349cbcb989e1847 ;;
        arm64) go_sha=b7e41817ec8dac63a69df507c489b0ea4d958e7fd14fd16e2cf3656b14abf2ef ;;
      esac
      ;;
    *)
      printf 'unsupported CI runner OS: %s\n' "$RUNNER_OS" >&2
      exit 2
      ;;
  esac
}

case "$1" in
  go)
    release=go1.27.5
    select_go_archive
    url="https://go.dev/dl/$archive"
    sha256="$go_sha"
    ;;
  node)
    release=node-v26.13.1
    archive="$release-linux-$node_arch.tar.xz"
    url="https://nodejs.org/dist/v26.13.1/$archive"
    sha256="$node_sha"
    ;;
  *)
    printf 'unsupported CI tool: %s\n' "$1" >&2
    exit 2
    ;;
esac

download="$RUNNER_TEMP/$archive"
tool_root="$RUNNER_TEMP/$release-ci"
if [[ $1 == go ]]; then
  curl --fail --silent --show-error --location --connect-timeout 15 --max-time 180 --output "$download" "$url"
else
  curl --fail --silent --show-error --location --output "$download" "$url"
fi

if [[ $1 == go && ${RUNNER_OS-Linux} != Linux ]]; then
  exec python3 -I - "$download" "$sha256" "$tool_root" "$release" "$go_arch" <<'PY'
import hashlib
import os
from pathlib import Path
import subprocess
import sys
import tempfile

archive, expected, root, release, arch = sys.argv[1:]
digest = hashlib.sha256()
with open(archive, "rb") as stream:
    for block in iter(lambda: stream.read(1024 * 1024), b""):
        digest.update(block)
if digest.hexdigest() != expected:
    sys.exit(f"SHA256 mismatch: {archive}")

windows = os.environ["RUNNER_OS"] == "Windows"
system = "windows" if windows else "darwin"
tool_root = Path(root)
if windows:
    with tempfile.TemporaryDirectory(dir=tool_root.parent) as stage:
        subprocess.run(
            [sys.executable, "-I", "-m", "zipfile", "-e", archive, stage],
            check=True, timeout=180,
        )
        (Path(stage) / "go").rename(tool_root)
else:
    tool_root.mkdir()
    subprocess.run(
        ["tar", "-xf", archive, "-C", root, "--strip-components=1"],
        check=True, timeout=180,
    )

env = os.environ.copy()
env.pop("GOROOT", None)
env["GOTOOLCHAIN"] = "local"
bin_dir = tool_root / "bin"
driver = bin_dir / ("go.exe" if windows else "go")
version = subprocess.check_output(
    [driver, "version"], env=env, text=True, timeout=30,
).rstrip("\n")
if version != f"go version {release} {system}/{arch}":
    sys.exit(f"unexpected Go version: {version}")
print(version)
with open(os.environ["GITHUB_PATH"], "a", encoding="utf-8") as paths:
    print(bin_dir, file=paths)
PY
fi
printf '%s  %s\n' "$sha256" "$download" | sha256sum --check --strict -
mkdir "$tool_root"
tar -xf "$download" -C "$tool_root" --strip-components=1
case "$1" in
  go)
    version=$(env -u GOROOT GOTOOLCHAIN=local "$tool_root/bin/go" version)
    test "$version" = "go version go1.27.5 linux/$go_arch"
    ;;
  node)
    version=$("$tool_root/bin/node" --version)
    test "$version" = v26.13.1
    ;;
esac
printf '%s\n' "$version"
printf '%s\n' "$tool_root/bin" >> "$GITHUB_PATH"
