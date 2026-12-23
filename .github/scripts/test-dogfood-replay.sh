#!/usr/bin/env bash
set -euo pipefail
scratch=$(mktemp -d)
trap 'rm -rf -- "${scratch:?}"' EXIT INT TERM
export HOME="$scratch" RUNNER_TEMP="$scratch" INPUTS="$scratch/inputs"
export PATH="$scratch:$PATH"
cat > "$scratch/uv" <<'EOF'
#!/usr/bin/env bash
case "$4" in
  */run.py) exit "$RUNNER" ;;
  */accept_corpus.py) echo "checker ran" >&2; exit "$CHECKER" ;;
  *) exit 99 ;;
esac
EOF
chmod +x "$scratch/uv"

check_replay() {
  local status=0 blocked=${4:-}
  export RUNNER=$1 CHECKER=$2
  export EVIDENCE="$scratch/$1-$2-$blocked"
  mkdir "$EVIDENCE"
  if [[ -n $blocked ]]; then mkdir "$EVIDENCE/$blocked"; fi
  bash .github/scripts/dogfood-replay.sh > "$EVIDENCE/console" 2>&1 || status=$?
  if [[ $status != "$3" ]]; then
    cat "$EVIDENCE/console" >&2
    echo "runner=$1 checker=$2 blocked=$blocked: got $status, want $3" >&2
    exit 1
  fi
  if [[ $1 == 1 && $blocked != corpus-console.txt && $blocked != corpus-exit.txt ]]; then
    grep -Fxq "checker ran" "$EVIDENCE/console"
    grep -Fxq "checker=$2" "$EVIDENCE/corpus-exit.txt"
    if [[ $blocked == corpus-acceptance.txt ]]; then
      grep -Fxq 'acceptance_capture=1' "$EVIDENCE/corpus-exit.txt"
    else
      grep -Fxq 'acceptance_capture=0' "$EVIDENCE/corpus-exit.txt"
      grep -Fxq 'checker ran' "$EVIDENCE/corpus-acceptance.txt"
    fi
  else
    [[ ! -e $EVIDENCE/corpus-acceptance.txt ]]
  fi
}

check_replay 1 1 1
check_replay 1 2 1
check_replay 1 0 0
check_replay 0 0 1
check_replay 2 0 1
check_replay 1 0 1 corpus-console.txt
check_replay 1 0 1 corpus-exit.txt
check_replay 1 0 1 corpus-acceptance.txt

check_reference_rejection() {
  local root="$scratch/reference-rejection"
  local evidence="$root/evidence"
  mkdir -p "$root/.github/scripts" "$root/bin" "$root/home" "$root/inputs" \
    "$root/misc/logos-dogfood" "$evidence/corpus"
  cp .github/scripts/dogfood-replay.sh .github/scripts/env.sh "$root/.github/scripts/"
  cp misc/logos-dogfood/run.py misc/logos-dogfood/accept_corpus.py \
    "$root/misc/logos-dogfood/"
  cat > "$root/misc/logos-dogfood/corpus-ci.json" <<'EOF'
[
  {
    "id": "decorder",
    "source_kind": "git",
    "source": "https://example.com/decorder",
    "module": "example.com/decorder",
    "upstream": "example.com/decorder",
    "revision": "0123456789abcdef0123456789abcdef01234567",
    "cohort": "corpus",
    "backend": "default",
    "cgo": 0,
    "operation": "build",
    "tags": [],
    "patterns": ["./..."]
  }
]
EOF
  cp "$root/misc/logos-dogfood/corpus-ci.json" \
    "$root/misc/logos-dogfood/corpus.json"
  local manifest_sha runner_sha
  manifest_sha=$(sha256sum "$root/misc/logos-dogfood/corpus-ci.json" | cut -d' ' -f1)
  runner_sha=$(sha256sum "$root/misc/logos-dogfood/run.py" | cut -d' ' -f1)
  cat > "$evidence/corpus/report.json" <<EOF
{
  "manifest_sha256": "$manifest_sha",
  "runner_sha256": "$runner_sha",
  "schema_version": 1,
  "complete": true,
  "stages": ["oracle", "go", "logos", "logos-lint", "gglint"],
  "modes": ["basic", "standard", "strict"],
  "operation_override": "build",
  "case_count": 1,
  "jobs": 1,
  "tools": {
    "oracle": {"path": "/nonexistent/oracle"},
    "go": {"path": "/nonexistent/go"},
    "logos": {"path": "/nonexistent/logos"},
    "gglint": {"path": "/nonexistent/gglint"}
  },
  "reference": "unverified"
}
EOF
  cat > "$root/bin/uv" <<'EOF'
#!/usr/bin/env bash
case "$4" in
  */run.py) exit 1 ;;
  */accept_corpus.py) shift 3; exec python3 "$@" ;;
  *) exit 99 ;;
esac
EOF
  chmod +x "$root/bin/uv"
  local status=0
  (
    cd "$root"
    PATH="$root/bin:$PATH" HOME="$root/home" RUNNER_TEMP="$root/home" \
      INPUTS="$root/inputs" EVIDENCE="$evidence" \
      bash .github/scripts/dogfood-replay.sh
  ) > "$root/console" 2>&1 || status=$?
  if [[ $status == 0 ]]; then
    cat "$root/console" >&2
    echo "unverified reference: got acceptance, want rejection" >&2
    exit 1
  fi
  grep -Fxq 'runner=1' "$evidence/corpus-exit.txt"
  grep -Fxq 'checker=1' "$evidence/corpus-exit.txt"
  grep -Fxq 'acceptance_capture=0' "$evidence/corpus-exit.txt"
  grep -Fq 'unverified reference' "$evidence/corpus-acceptance.txt"
  [[ ! -e $evidence/corpus/acceptance.json ]]
}

check_reference_rejection
