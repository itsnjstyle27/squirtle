#!/usr/bin/env bash
# Creates the go.mod for a service: module path, local replaces for the
# shared modules, workspace entry. Usage: scripts/new-go-module.sh <service>
set -euo pipefail
cd "$(dirname "$0")/.."
svc=$1
dir="services/${svc}"
(
  cd "${dir}"
  [[ -f go.mod ]] || go mod init "github.com/itsnjstyle27/squirtle/services/${svc}"
  go mod edit \
    -require=github.com/itsnjstyle27/squirtle/pkg@v0.0.0 \
    -replace=github.com/itsnjstyle27/squirtle/pkg=../../pkg \
    -require=github.com/itsnjstyle27/squirtle/contracts/gen/go@v0.0.0 \
    -replace=github.com/itsnjstyle27/squirtle/contracts/gen/go=../../contracts/gen/go
)
go work use "./${dir}"
(cd "${dir}" && go mod tidy)
