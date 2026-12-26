# NexusGrid Go CLI (`nexus`)

The `nexus` CLI supports local execution, mTLS PKI provisioning, client job lifecycle operations, and read-only observer cluster inspection.

## Existing Commands

- `nexus run-local --workload count_primes_v1 --start 1 --end 100000 --chunk-size 25000`
- `nexus submit --controller 127.0.0.1:9090 --workload count_primes_v1 --start 1 --end 100000 --chunk-size 25000 [--wait]`
- `nexus get --controller 127.0.0.1:9090 --job-id <id> [--wait] [--json] [--show-attempts]`
- `nexus cancel --controller 127.0.0.1:9090 --job-id <id> [--reason <text>]`
- `nexus cert <init-ca|issue-controller|issue-worker|issue-client|issue-observer|inspect> ...`

## Phase 06 Management Commands

- `nexus list --controller 127.0.0.1:9090 [--state running] [--search <q>] [--page-size 20] [--offset 0] [--json]`
- `nexus status --controller 127.0.0.1:9090 [--role client|observer] [--json]`
- `nexus workers --controller 127.0.0.1:9090 [--worker-id <id>] [--activity busy|idle|expired|unavailable] [--json]` *(requires `nexusgrid://observer/<id>` in mTLS mode)*
- `nexus cluster --controller 127.0.0.1:9090 [--json]` *(requires `nexusgrid://observer/<id>` in mTLS mode)*
- `nexus events --controller 127.0.0.1:9090 [--cluster] [--severity info|warning|error] [--json]`

When `--json` is passed, structured JSON is written to `stdout` and diagnostics remain on `stderr`.
