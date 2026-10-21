#!/usr/bin/env bash
# Runs golangci-lint in every Go module. Used by `make lint` and the
# pre-commit hook. golangci-lint works per module, hence the loop.
set -euo pipefail
cd "$(dirname "$0")/.."

modules=(pkg)
for m in services/*/ contracts/gen/go/; do
  [[ -f "${m}go.mod" ]] && modules+=("${m%/}")
done

status=0
for m in "${modules[@]}"; do
  echo "==> golangci-lint ${m}"
  (cd "${m}" && golangci-lint run ./...) || status=1
done
exit "${status}"
