#!/usr/bin/env bash
set -euo pipefail

OUT_DIR="${1:-certs}"
DNS_SANS="${2:-localhost}"
IP_SANS="${3:-127.0.0.1}"
DAYS="${4:-90}"
FORCE_FLAG=""
if [[ "${5:-}" == "--force" ]]; then
  FORCE_FLAG="--force"
fi

echo "Provisioning NexusGrid development PKI in '${OUT_DIR}'..."
go run ./cmd/nexus cert init-ca --out-dir "${OUT_DIR}" --days 365 ${FORCE_FLAG}

CA_CERT="${OUT_DIR}/ca.crt"
CA_KEY="${OUT_DIR}/ca.key"

go run ./cmd/nexus cert issue-controller \
  --ca-cert "${CA_CERT}" --ca-key "${CA_KEY}" \
  --out-dir "${OUT_DIR}" --name controller \
  --dns "${DNS_SANS}" --ip "${IP_SANS}" --days "${DAYS}" ${FORCE_FLAG}

for w in worker-1 worker-2; do
  go run ./cmd/nexus cert issue-worker \
    --ca-cert "${CA_CERT}" --ca-key "${CA_KEY}" \
    --out-dir "${OUT_DIR}" --id "${w}" --days "${DAYS}" ${FORCE_FLAG}
done

for c in client-1 client-2; do
  go run ./cmd/nexus cert issue-client \
    --ca-cert "${CA_CERT}" --ca-key "${CA_KEY}" \
    --out-dir "${OUT_DIR}" --id "${c}" --days "${DAYS}" ${FORCE_FLAG}
done

echo "Done. Generated certificates in '${OUT_DIR}' (excluded from Git)."
