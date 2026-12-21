#!/usr/bin/env bash
# Close-ownership probe for the ci.yml gc job.
set -eo pipefail
. .github/scripts/env.sh
cd src
export GOEXPERIMENT=$EXP
bash ../.github/scripts/gc-ownership-probe.sh
