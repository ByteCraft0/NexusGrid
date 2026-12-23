$ErrorActionPreference = "Stop"

$RepoRoot = Resolve-Path (Join-Path $PSScriptRoot "..")
Push-Location $RepoRoot

try {
    if (-not (Test-Path "go.mod") -or -not (Test-Path "api/nexus/v1")) {
        throw "Must be run inside the NexusGrid repository root containing go.mod and api/nexus/v1."
    }

    # Ensure Go bin directory is on PATH for protoc-gen-go and protoc-gen-go-grpc.
    $GoBin = (& go env GOBIN).Trim()
    if ([string]::IsNullOrWhiteSpace($GoBin)) {
        $GoPath = (& go env GOPATH).Trim()
        if (-not [string]::IsNullOrWhiteSpace($GoPath)) {
            $GoBin = Join-Path $GoPath "bin"
        }
    }
    if (-not [string]::IsNullOrWhiteSpace($GoBin) -and (Test-Path $GoBin)) {
        if (-not ($env:PATH -split [IO.Path]::PathSeparator | Where-Object { $_ -eq $GoBin })) {
            $env:PATH = "$GoBin$([IO.Path]::PathSeparator)$env:PATH"
        }
    }

    foreach ($tool in @("protoc", "protoc-gen-go", "protoc-gen-go-grpc")) {
        if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) {
            throw "Required tool '$tool' was not found on PATH (checked '$GoBin')."
        }
    }

    $protocVer = (& protoc --version).Trim()
    $genGoVer = (& protoc-gen-go --version).Trim()
    $genGrpcVer = (& protoc-gen-go-grpc --version).Trim()
    Write-Host "Using $protocVer | $genGoVer | $genGrpcVer"

    $ProtoFiles = Get-ChildItem -Path "api/nexus/v1" -Filter "*.proto" | Sort-Object Name | ForEach-Object {
        "nexus/v1/$($_.Name)"
    }
    if ($ProtoFiles.Count -eq 0) {
        throw "No .proto files found under api/nexus/v1."
    }

    & protoc `
        --proto_path=api `
        --go_out=api `
        --go_opt=paths=source_relative `
        --go-grpc_out=api `
        --go-grpc_opt=paths=source_relative `
        @ProtoFiles

    if ($LASTEXITCODE -ne 0) {
        throw "protoc failed with exit code $LASTEXITCODE."
    }

    Write-Host "Generated Go Protobuf and gRPC bindings in api/nexus/v1."
}
finally {
    Pop-Location
}
