#!/usr/bin/env bash
set -euo pipefail

OUTPUT_FILE=""
DATABASE="nexusgrid"
CONTAINER_NAME="nexusgrid-postgres"
PG_USER="postgres"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --output|-o) OUTPUT_FILE="$2"; shift 2 ;;
    --database|-d) DATABASE="$2"; shift 2 ;;
    --container|-c) CONTAINER_NAME="$2"; shift 2 ;;
    --user|-u) PG_USER="$2"; shift 2 ;;
    *)
      echo "usage: $0 --output <file.dump> [--database nexusgrid] [--container nexusgrid-postgres] [--user postgres]" >&2
      exit 2
      ;;
  esac
done

if [[ -z "${OUTPUT_FILE}" ]]; then
  echo "error: --output is required" >&2
  exit 2
fi

mkdir -p "$(dirname "${OUTPUT_FILE}")"
START_TS=$(date +%s)

if [[ -n "${CONTAINER_NAME}" ]]; then
  TMP_INSIDE="/tmp/nexusgrid_backup_$$.dump"
  trap 'docker exec "${CONTAINER_NAME}" rm -f "${TMP_INSIDE}" >/dev/null 2>&1 || true' EXIT
  docker exec "${CONTAINER_NAME}" pg_dump -U "${PG_USER}" -d "${DATABASE}" --format=custom --no-owner --no-privileges -f "${TMP_INSIDE}"
  docker cp "${CONTAINER_NAME}:${TMP_INSIDE}" "${OUTPUT_FILE}"
  docker exec "${CONTAINER_NAME}" pg_restore --list "${TMP_INSIDE}" >/dev/null
else
  if [[ -z "${NEXUSGRID_DATABASE_URL:-}" ]]; then
    echo "error: NEXUSGRID_DATABASE_URL must be set when --container is empty" >&2
    exit 2
  fi
  pg_dump --dbname="${NEXUSGRID_DATABASE_URL}" --format=custom --no-owner --no-privileges -f "${OUTPUT_FILE}"
  pg_restore --list "${OUTPUT_FILE}" >/dev/null
fi

END_TS=$(date +%s)
SIZE_BYTES=$(wc -c < "${OUTPUT_FILE}")
if [[ "${SIZE_BYTES}" -le 0 ]]; then
  echo "error: backup file is empty" >&2
  exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
  sha256sum "${OUTPUT_FILE}" > "${OUTPUT_FILE}.sha256"
elif command -v shasum >/dev/null 2>&1; then
  shasum -a 256 "${OUTPUT_FILE}" > "${OUTPUT_FILE}.sha256"
fi

echo "Backup complete: ${OUTPUT_FILE} (${SIZE_BYTES} bytes, duration=$((END_TS - START_TS))s)"
