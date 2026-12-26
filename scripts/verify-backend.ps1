param(
    [switch]$RequirePostgres,
    [switch]$Race
)

$ErrorActionPreference = "Stop"

$RepoRoot = Resolve-Path (Join-Path $PSScriptRoot "..")
Push-Location $RepoRoot

try {
    $Packages = @("./api/...", "./cmd/...", "./internal/...", "./tests/...")

    $unformatted = & gofmt -l api cmd internal tests
    if ($LASTEXITCODE -ne 0) {
        throw "gofmt failed with exit code $LASTEXITCODE"
    }
    if ($unformatted) {
        throw "Unformatted Go files detected:`n$($unformatted -join "`n")"
    }

    & go mod verify
    if ($LASTEXITCODE -ne 0) {
        throw "go mod verify failed"
    }

    & go vet @Packages
    if ($LASTEXITCODE -ne 0) {
        throw "go vet failed"
    }

    if ($RequirePostgres) {
        $env:NEXUSGRID_REQUIRE_POSTGRES_TESTS = "1"
        if ([string]::IsNullOrWhiteSpace($env:NEXUSGRID_TEST_DATABASE_URL)) {
            throw "NEXUSGRID_TEST_DATABASE_URL must be set when -RequirePostgres is specified."
        }
    }

    $testArgs = @("test", "-p", "1", "-count=1")
    if ($Race) {
        $testArgs += "-race"
    }
    $testArgs += $Packages

    & go @testArgs
    if ($LASTEXITCODE -ne 0) {
        throw "go test failed"
    }

    & go build @Packages
    if ($LASTEXITCODE -ne 0) {
        throw "go build failed"
    }

    Write-Host "Backend verification passed for packages: $($Packages -join ' ')"
}
finally {
    Pop-Location
}
