#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

if [[ ! -f "go.mod" || ! -d "api/nexus/v1" ]]; then
  echo "error: must be run inside the NexusGrid repository root containing go.mod and api/nexus/v1" >&2
  exit 1
fi

GO_BIN="$(go env GOBIN)"
if [[ -z "${GO_BIN}" ]]; then
  GO_PATH="$(go env GOPATH)"
  if [[ -n "${GO_PATH}" ]]; then
    GO_BIN="${GO_PATH}/bin"
  fi
fi
if [[ -n "${GO_BIN}" && -d "${GO_BIN}" ]]; then
  case ":${PATH}:" in
    *":${GO_BIN}:"*) ;;
    *) export PATH="${GO_BIN}:${PATH}" ;;
  esac
fi

for tool in protoc protoc-gen-go protoc-gen-go-grpc; do
  if ! command -v "${tool}" >/dev/null 2>&1; then
    echo "error: required tool '${tool}' not found on PATH (checked '${GO_BIN}')" >&2
    exit 1
  fi
done

echo "Using $(protoc --version) | $(protoc-gen-go --version) | $(protoc-gen-go-grpc --version)"

mapfile -t PROTO_FILES < <(find api/nexus/v1 -maxdepth 1 -name '*.proto' | sort | sed 's|^api/||')
if [[ ${#PROTO_FILES[@]} -eq 0 ]]; then
  echo "error: no .proto files found under api/nexus/v1" >&2
  exit 1
fi

protoc \
  --proto_path=api \
  --go_out=api \
  --go_opt=paths=source_relative \
  --go-grpc_out=api \
  --go-grpc_opt=paths=source_relative \
  "${PROTO_FILES[@]}"

echo "Generated Go Protobuf and gRPC bindings in api/nexus/v1."
