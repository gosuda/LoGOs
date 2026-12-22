#!/usr/bin/env bash
set -euo pipefail

nul_paths_file=${1:-}
if [[ -z $nul_paths_file ]]; then
  printf '%s\n' deferred-callees generic-type-arguments simd-host json-profiles
  exit 0
fi

any() {
  LC_ALL=C grep -zE "$1" -- "$nul_paths_file" >/dev/null || {
    local status=$?
    if [ "$status" -ne 1 ]; then exit "$status"; fi
    return 1
  }
}

# Shared infrastructure that every gate depends on. Both workflow twins
# count: a change to either feature-gates.yml must run every gate.
if any '^\.github/scripts/(install-ci-tool|install-upstream-oracles|gate-changes|feature-gate|gate-setup|gates/)\.?' \
   || any '^(\.github/workflows/|\.depot/workflows/)feature-gates\.yml$'; then
  shared=1
else
  shared=0
fi

if [[ $shared == 1 ]] \
  || any '^src/cmd/compile/internal/logos/' \
  || any '^src/cmd/go/testdata/script/logos_eject_defer_(indexed_callee|generic_receiver)\.txt$' \
  || any '^test/logos/run/defer_(indexed_callee|generic_receiver)\.'; then
  echo deferred-callees
fi
if [[ $shared == 1 ]] \
  || any '^src/cmd/compile/internal/(syntax|types2|logos)/' \
  || any '^src/cmd/go/testdata/script/logos_eject_generic_type_arguments\.txt$' \
  || any '^test/logos/run/generic_type_arg'; then
  echo generic-type-arguments
fi
if [[ $shared == 1 ]] \
  || any '^src/cmd/go/scriptconds(_simd_logos)?_test\.go$' \
  || any '^src/cmd/go/internal/logos/config/targetcpu' \
  || any '^src/cmd/compile/internal/ssa/' \
  || any '^src/cmd/go/testdata/script/logos_(simd_|eject_simd_slice)'; then
  echo simd-host
fi
if [[ $shared == 1 ]] \
  || any '^src/cmd/compile/internal/logos/' \
  || any '^src/logos/rt/json/' \
  || any '^src/cmd/go/testdata/script/logos_.*json.*\.txt$' \
  || any '^test/logos/run/(json|comptime_json).*\.lgo$'; then
  echo json-profiles
fi
