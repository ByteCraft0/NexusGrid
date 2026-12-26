#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

PYTHON_BIN="${PYTHON_BIN:-python3}"
OUT_DIR="$REPO_ROOT/sdk/python/src/nexusgrid/_proto"
mkdir -p "$OUT_DIR"

mapfile -t PROTO_FILES < <(find api/nexus/v1 -maxdepth 1 -name '*.proto' -printf 'nexus/v1/%f\n' | sort)

"$PYTHON_BIN" -m grpc_tools.protoc \
  --proto_path=api \
  --python_out="$OUT_DIR" \
  --grpc_python_out="$OUT_DIR" \
  --pyi_out="$OUT_DIR" \
  "${PROTO_FILES[@]}"

touch "$OUT_DIR/__init__.py" "$OUT_DIR/nexus/__init__.py" "$OUT_DIR/nexus/v1/__init__.py"

find "$OUT_DIR/nexus/v1" -type f \( -name '*_pb2.py' -o -name '*_pb2_grpc.py' -o -name '*_pb2.pyi' \) -print0 | \
  xargs -0 sed -i 's/\r$//; s/from nexus\.v1 import/from nexusgrid._proto.nexus.v1 import/g'

echo "Generated Python Protobuf and gRPC bindings in sdk/python/src/nexusgrid/_proto."
