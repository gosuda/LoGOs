#!/usr/bin/env bash
# Exercise the replay step with controlled driver exits and real tee writes.
set -euo pipefail
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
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
  # A directory at the log path makes tee fail even as root.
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
