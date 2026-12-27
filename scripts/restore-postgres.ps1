param(
    [Parameter(Mandatory = $true)]
    [string]$InputFile,
    [Parameter(Mandatory = $true)]
    [string]$TargetDatabase,
    [Parameter(Mandatory = $true)]
    [ValidateSet("RESTORE")]
    [string]$Confirm,
    [switch]$AllowProtectedTarget,
    [string]$ContainerName = "nexusgrid-postgres",
    [string]$PgUser = "postgres"
)

$ErrorActionPreference = "Stop"

if (-not (Test-Path $InputFile)) {
    throw "Backup file not found: $InputFile"
}
if ($TargetDatabase -notmatch '^[a-zA-Z_][a-zA-Z0-9_]{0,62}$') {
    throw "Invalid target database name: $TargetDatabase"
}

$protected = @("nexusgrid", "postgres", "template0", "template1")
if (($protected -contains $TargetDatabase.ToLowerInvariant()) -and -not $AllowProtectedTarget) {
    throw "Refusing to restore into protected database '$TargetDatabase' without -AllowProtectedTarget."
}

$shaFile = "$InputFile.sha256"
if (Test-Path $shaFile) {
    $expected = ((Get-Content $shaFile -Raw).Trim() -split '\s+')[0].ToLowerInvariant()
    $actual = (Get-FileHash -Path $InputFile -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($expected -ne $actual) {
        throw "Checksum mismatch for ${InputFile}: expected $expected, got $actual"
    }
}

$sw = [System.Diagnostics.Stopwatch]::StartNew()

if (-not [string]::IsNullOrWhiteSpace($ContainerName)) {
    $tmpInside = "/tmp/nexusgrid_restore_$([System.Guid]::NewGuid().ToString('N')).dump"
    & docker cp $InputFile "${ContainerName}:${tmpInside}"
    if ($LASTEXITCODE -ne 0) {
        throw "docker cp restore file failed"
    }
    try {
        & docker exec $ContainerName pg_restore --list $tmpInside | Out-Null
        if ($LASTEXITCODE -ne 0) {
            throw "Backup validation (pg_restore --list) failed"
        }
        & docker exec $ContainerName pg_restore -U $PgUser -d $TargetDatabase --clean --if-exists --no-owner --no-privileges --exit-on-error $tmpInside
        if ($LASTEXITCODE -ne 0) {
            throw "pg_restore failed with exit code $LASTEXITCODE"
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
    & pg_restore --list $InputFile | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "Backup validation (pg_restore --list) failed"
    }
    & pg_restore --dbname="$($env:NEXUSGRID_DATABASE_URL)" --clean --if-exists --no-owner --no-privileges --exit-on-error $InputFile
    if ($LASTEXITCODE -ne 0) {
        throw "pg_restore failed with exit code $LASTEXITCODE"
    }
}

$sw.Stop()
Write-Host ("Restore complete into '{0}' (duration={1:F2}s)" -f $TargetDatabase, $sw.Elapsed.TotalSeconds)
