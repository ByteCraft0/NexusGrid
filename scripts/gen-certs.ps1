param(
    [string]$OutDir = "certs",
    [string]$DnsSANs = "localhost",
    [string]$IpSANs = "127.0.0.1",
    [int]$Days = 90,
    [switch]$Force
)

$ErrorActionPreference = "Stop"

$forceFlag = @()
if ($Force) {
    $forceFlag = @("--force")
}

Write-Host "Provisioning NexusGrid development PKI in '$OutDir'..."
& go run ./cmd/nexus cert init-ca --out-dir $OutDir --days 365 @forceFlag
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$caCert = Join-Path $OutDir "ca.crt"
$caKey = Join-Path $OutDir "ca.key"

& go run ./cmd/nexus cert issue-controller --ca-cert $caCert --ca-key $caKey --out-dir $OutDir --name controller --dns $DnsSANs --ip $IpSANs --days $Days @forceFlag
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

foreach ($w in @("worker-1", "worker-2")) {
    & go run ./cmd/nexus cert issue-worker --ca-cert $caCert --ca-key $caKey --out-dir $OutDir --id $w --days $Days @forceFlag
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}

foreach ($c in @("client-1", "client-2")) {
    & go run ./cmd/nexus cert issue-client --ca-cert $caCert --ca-key $caKey --out-dir $OutDir --id $c --days $Days @forceFlag
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}

Write-Host "Done. Generated certificates in '$OutDir' (excluded from Git)."
