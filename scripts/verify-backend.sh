#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

REQUIRE_POSTGRES=0
RACE=0
for arg in "$@"; do
  case "${arg}" in
    --require-postgres) REQUIRE_POSTGRES=1 ;;
    --race) RACE=1 ;;
    *)
      echo "usage: $0 [--require-postgres] [--race]" >&2
      exit 2
      ;;
  esac
done

PACKAGES=("./api/..." "./cmd/..." "./internal/..." "./tests/...")

unformatted="$(gofmt -l api cmd internal tests)"
if [[ -n "${unformatted}" ]]; then
  echo "Unformatted Go files:" >&2
  echo "${unformatted}" >&2
  exit 1
fi

go mod verify
go vet "${PACKAGES[@]}"

if [[ "${REQUIRE_POSTGRES}" -eq 1 ]]; then
  export NEXUSGRID_REQUIRE_POSTGRES_TESTS=1
  if [[ -z "${NEXUSGRID_TEST_DATABASE_URL:-}" ]]; then
    echo "error: NEXUSGRID_TEST_DATABASE_URL must be set with --require-postgres" >&2
    exit 2
  fi
fi

TEST_FLAGS=(-p 1 -count=1)
if [[ "${RACE}" -eq 1 ]]; then
  TEST_FLAGS+=(-race)
fi

go test "${TEST_FLAGS[@]}" "${PACKAGES[@]}"
go build "${PACKAGES[@]}"

echo "Backend verification passed for packages: ${PACKAGES[*]}"
