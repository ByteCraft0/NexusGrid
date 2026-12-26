param(
    [string]$Version = "v1.0.0",
    [string]$OutputDir = ""
)

$ErrorActionPreference = "Stop"
$RepoRoot = Resolve-Path (Join-Path $PSScriptRoot "..")
Push-Location $RepoRoot

try {
    if ([string]::IsNullOrWhiteSpace($OutputDir)) {
        $OutputDir = Join-Path $RepoRoot "dist\release-$Version"
    }
    if (Test-Path $OutputDir) {
        Remove-Item -Recurse -Force $OutputDir
    }
    New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null

    # Ensure frontend production bundle is built
    if (-not (Test-Path "web\dist\index.html")) {
        Push-Location "web"
        try {
            & npm run build
            if ($LASTEXITCODE -ne 0) { throw "frontend build failed" }
        }
        finally {
            Pop-Location
        }
    }

    $targets = @(
        @{ OS = "windows"; Arch = "amd64"; Ext = ".exe"; Archive = "zip" },
        @{ OS = "linux";   Arch = "amd64"; Ext = "";     Archive = "tar.gz" },
        @{ OS = "linux";   Arch = "arm64"; Ext = "";     Archive = "tar.gz" },
        @{ OS = "darwin";  Arch = "amd64"; Ext = "";     Archive = "tar.gz" },
        @{ OS = "darwin";  Arch = "arm64"; Ext = "";     Archive = "tar.gz" }
    )
    $bins = @("controller", "worker", "nexus", "migrate", "gateway")
    $ldflags = "-s -w -X github.com/ByteCraft0/NexusGrid/internal/buildinfo.Version=$Version"

    $archives = @()
    foreach ($t in $targets) {
        $bundleName = "nexusgrid-$Version-$($t.OS)-$($t.Arch)"
        $stageDir = Join-Path $OutputDir $bundleName
        $binDir = Join-Path $stageDir "bin"
        New-Item -ItemType Directory -Force -Path $binDir | Out-Null

        $env:CGO_ENABLED = "0"
        $env:GOOS = $t.OS
        $env:GOARCH = $t.Arch

        foreach ($b in $bins) {
            $outBin = Join-Path $binDir "$b$($t.Ext)"
            & go build -trimpath -ldflags="$ldflags" -o $outBin "./cmd/$b"
            if ($LASTEXITCODE -ne 0) {
                throw "go build failed for $b ($($t.OS)/$($t.Arch))"
            }
        }

        Copy-Item "LICENSE", "README.md", ".env.example", "compose.yaml", "compose.prod.yaml" -Destination $stageDir
        $webDest = Join-Path $stageDir "web\dist"
        New-Item -ItemType Directory -Force -Path $webDest | Out-Null
        Copy-Item "web\dist\*" -Destination $webDest -Recurse

        if ($t.Archive -eq "zip") {
            $archivePath = Join-Path $OutputDir "$bundleName.zip"
            Compress-Archive -Path $stageDir -DestinationPath $archivePath -CompressionLevel Optimal
        }
        else {
            $archivePath = Join-Path $OutputDir "$bundleName.tar.gz"
            & tar -czf $archivePath -C $OutputDir $bundleName
            if ($LASTEXITCODE -ne 0) {
                throw "tar failed for $bundleName"
            }
        }
        $archives += $archivePath
        Remove-Item -Recurse -Force $stageDir
    }

    Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue
    Remove-Item Env:GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:GOARCH -ErrorAction SilentlyContinue

    $checksumLines = foreach ($a in $archives) {
        $h = (Get-FileHash -Path $a -Algorithm SHA256).Hash.ToLowerInvariant()
        "$h  $(Split-Path -Leaf $a)"
    }
    $checksumPath = Join-Path $OutputDir "SHA256SUMS.txt"
    $checksumLines | Set-Content -Path $checksumPath -Encoding ascii

    Write-Host "Built release artifacts in ${OutputDir}:"
    Get-ChildItem $OutputDir | Select-Object Name, Length
}
finally {
    Pop-Location
}
