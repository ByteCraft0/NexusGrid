#!/usr/bin/env bash
set -euo pipefail

INPUT_FILE=""
TARGET_DB=""
CONFIRM=""
ALLOW_PROTECTED=0
CONTAINER_NAME="nexusgrid-postgres"
PG_USER="postgres"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --input|-i) INPUT_FILE="$2"; shift 2 ;;
    --target-db|-d) TARGET_DB="$2"; shift 2 ;;
    --confirm) CONFIRM="$2"; shift 2 ;;
    --allow-protected-target) ALLOW_PROTECTED=1; shift ;;
    --container|-c) CONTAINER_NAME="$2"; shift 2 ;;
    --user|-u) PG_USER="$2"; shift 2 ;;
    *)
      echo "usage: $0 --input <file.dump> --target-db <db> --confirm RESTORE [--allow-protected-target] [--container nexusgrid-postgres] [--user postgres]" >&2
      exit 2
      ;;
  esac
done

if [[ -z "${INPUT_FILE}" || -z "${TARGET_DB}" || "${CONFIRM}" != "RESTORE" ]]; then
  echo "error: --input, --target-db, and --confirm RESTORE are required" >&2
  exit 2
fi

if [[ ! -f "${INPUT_FILE}" ]]; then
  echo "error: backup file not found: ${INPUT_FILE}" >&2
  exit 1
fi

if [[ ! "${TARGET_DB}" =~ ^[a-zA-Z_][a-zA-Z0-9_]{0,62}$ ]]; then
  echo "error: invalid target database name: ${TARGET_DB}" >&2
  exit 2
fi

case "${TARGET_DB,,}" in
  nexusgrid|postgres|template0|template1)
    if [[ "${ALLOW_PROTECTED}" -ne 1 ]]; then
      echo "error: refusing to restore into protected database '${TARGET_DB}' without --allow-protected-target" >&2
      exit 2
    fi
    ;;
esac

if [[ -f "${INPUT_FILE}.sha256" ]]; then
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum -c "${INPUT_FILE}.sha256"
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 -c "${INPUT_FILE}.sha256"
  fi
fi

START_TS=$(date +%s)

if [[ -n "${CONTAINER_NAME}" ]]; then
  TMP_INSIDE="/tmp/nexusgrid_restore_$$.dump"
  trap 'docker exec "${CONTAINER_NAME}" rm -f "${TMP_INSIDE}" >/dev/null 2>&1 || true' EXIT
  docker cp "${INPUT_FILE}" "${CONTAINER_NAME}:${TMP_INSIDE}"
  docker exec "${CONTAINER_NAME}" pg_restore --list "${TMP_INSIDE}" >/dev/null
  docker exec "${CONTAINER_NAME}" pg_restore -U "${PG_USER}" -d "${TARGET_DB}" --clean --if-exists --no-owner --no-privileges --exit-on-error "${TMP_INSIDE}"
else
  if [[ -z "${NEXUSGRID_DATABASE_URL:-}" ]]; then
    echo "error: NEXUSGRID_DATABASE_URL must be set when --container is empty" >&2
    exit 2
  fi
  pg_restore --list "${INPUT_FILE}" >/dev/null
  pg_restore --dbname="${NEXUSGRID_DATABASE_URL}" --clean --if-exists --no-owner --no-privileges --exit-on-error "${INPUT_FILE}"
fi

END_TS=$(date +%s)
echo "Restore complete into '${TARGET_DB}' (duration=$((END_TS - START_TS))s)"
