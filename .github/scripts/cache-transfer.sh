#!/usr/bin/env bash
set -euo pipefail
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit $?' EXIT
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd -P)
exec python3 "$root/logos-doc/validation/cache-transfer/cache_transfer_ci.py" "$@"
