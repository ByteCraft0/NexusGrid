param(
    [Parameter(Mandatory = $true)]
    [string]$OutputFile,
    [string]$Database = "nexusgrid",
    [string]$ContainerName = "nexusgrid-postgres",
    [string]$PgUser = "postgres"
)

$ErrorActionPreference = "Stop"

$outDir = Split-Path -Parent $OutputFile
if ($outDir -and -not (Test-Path $outDir)) {
    New-Item -ItemType Directory -Force -Path $outDir | Out-Null
}

$sw = [System.Diagnostics.Stopwatch]::StartNew()

if (-not [string]::IsNullOrWhiteSpace($ContainerName)) {
    $tmpInside = "/tmp/nexusgrid_backup_$([System.Guid]::NewGuid().ToString('N')).dump"
    & docker exec $ContainerName pg_dump -U $PgUser -d $Database --format=custom --no-owner --no-privileges -f $tmpInside
    if ($LASTEXITCODE -ne 0) {
        throw "pg_dump inside container failed with exit code $LASTEXITCODE"
    }
    try {
        & docker cp "${ContainerName}:${tmpInside}" $OutputFile
        if ($LASTEXITCODE -ne 0) {
            throw "docker cp backup failed with exit code $LASTEXITCODE"
        }
        # Validate custom-format archive TOC inside container before removing temp file.
        & docker exec $ContainerName pg_restore --list $tmpInside | Out-Null
        if ($LASTEXITCODE -ne 0) {
            throw "backup validation (pg_restore --list) failed"
        }
    }
    finally {
        & docker exec $ContainerName rm -f $tmpInside | Out-Null
    }
}
else {
    if ([string]::IsNullOrWhiteSpace($env:NEXUSGRID_DATABASE_URL)) {
        throw "NEXUSGRID_DATABASE_URL must be set when -ContainerName is empty."
    }
    & pg_dump --dbname="$($env:NEXUSGRID_DATABASE_URL)" --format=custom --no-owner --no-privileges -f $OutputFile
    if ($LASTEXITCODE -ne 0) {
        throw "pg_dump failed with exit code $LASTEXITCODE"
    }
    & pg_restore --list $OutputFile | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "backup validation (pg_restore --list) failed"
    }
}

$sw.Stop()
$info = Get-Item $OutputFile
if ($info.Length -le 0) {
    throw "Backup file $OutputFile is empty"
}
$hash = (Get-FileHash -Path $OutputFile -Algorithm SHA256).Hash.ToLowerInvariant()
Set-Content -Path "$OutputFile.sha256" -Value "$hash  $(Split-Path -Leaf $OutputFile)" -Encoding ascii

Write-Host ("Backup complete: {0} ({1} bytes, sha256={2}, duration={3:F2}s)" -f $OutputFile, $info.Length, $hash, $sw.Elapsed.TotalSeconds)
