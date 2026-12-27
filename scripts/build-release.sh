#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:-v1.0.0}"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
OUTPUT_DIR="${2:-${REPO_ROOT}/dist/release-${VERSION}}"

cd "${REPO_ROOT}"
rm -rf "${OUTPUT_DIR}"
mkdir -p "${OUTPUT_DIR}"

if [[ ! -f "web/dist/index.html" ]]; then
  (cd web && npm run build)
fi

TARGETS=("windows/amd64" "linux/amd64" "linux/arm64" "darwin/amd64" "darwin/arm64")
BINS=("controller" "worker" "nexus" "migrate" "gateway")
LDFLAGS="-s -w -X github.com/ByteCraft0/NexusGrid/internal/buildinfo.Version=${VERSION}"

for target in "${TARGETS[@]}"; do
  GOOS="${target%/*}"
  GOARCH="${target#*/}"
  EXT=""
  if [[ "${GOOS}" == "windows" ]]; then
    EXT=".exe"
  fi
  BUNDLE="nexusgrid-${VERSION}-${GOOS}-${GOARCH}"
  STAGE="${OUTPUT_DIR}/${BUNDLE}"
  mkdir -p "${STAGE}/bin" "${STAGE}/web/dist"

  for b in "${BINS[@]}"; do
    CGO_ENABLED=0 GOOS="${GOOS}" GOARCH="${GOARCH}" \
      go build -trimpath -ldflags="${LDFLAGS}" -o "${STAGE}/bin/${b}${EXT}" "./cmd/${b}"
  done

  cp LICENSE README.md .env.example compose.yaml compose.prod.yaml "${STAGE}/"
  cp -R web/dist/* "${STAGE}/web/dist/"

  if [[ "${GOOS}" == "windows" ]] && command -v zip >/dev/null 2>&1; then
    (cd "${OUTPUT_DIR}" && zip -rq "${BUNDLE}.zip" "${BUNDLE}")
  else
    tar -czf "${OUTPUT_DIR}/${BUNDLE}.tar.gz" -C "${OUTPUT_DIR}" "${BUNDLE}"
  fi
  rm -rf "${STAGE}"
done

(
  cd "${OUTPUT_DIR}"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum nexusgrid-* > SHA256SUMS.txt
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 nexusgrid-* > SHA256SUMS.txt
  fi
)

echo "Built release artifacts in ${OUTPUT_DIR}"
ls -lh "${OUTPUT_DIR}"
