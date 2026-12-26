$ErrorActionPreference = "Stop"

$RepoRoot = Resolve-Path (Join-Path $PSScriptRoot "..")
Push-Location $RepoRoot

try {
    $Python = Join-Path $RepoRoot "sdk/python/.venv/Scripts/python.exe"
    if (-not (Test-Path $Python)) {
        $Python = "python"
    }

    $OutDir = Join-Path $RepoRoot "sdk/python/src/nexusgrid/_proto"
    New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

    $ProtoFiles = Get-ChildItem -Path "api/nexus/v1" -Filter "*.proto" | Sort-Object Name | ForEach-Object {
        "nexus/v1/$($_.Name)"
    }

    & $Python -m grpc_tools.protoc `
        --proto_path=api `
        --python_out="$OutDir" `
        --grpc_python_out="$OutDir" `
        --pyi_out="$OutDir" `
        @ProtoFiles

    if ($LASTEXITCODE -ne 0) {
        throw "grpc_tools.protoc failed with exit code $LASTEXITCODE"
    }

    # Ensure package __init__.py files exist and rewrite absolute 'from nexus.v1' imports
    # to relative imports within nexusgrid._proto.nexus.v1 so the package is self-contained.
    $InitFiles = @(
        (Join-Path $OutDir "__init__.py"),
        (Join-Path $OutDir "nexus/__init__.py"),
        (Join-Path $OutDir "nexus/v1/__init__.py")
    )
    foreach ($f in $InitFiles) {
        if (-not (Test-Path $f)) {
            Set-Content -Path $f -Value "" -Encoding UTF8
        }
    }

    Get-ChildItem -Path (Join-Path $OutDir "nexus/v1") -Include "*_pb2.py", "*_pb2_grpc.py", "*_pb2.pyi" -Recurse | ForEach-Object {
        $raw = Get-Content -Path $_.FullName -Raw
        $updated = ($raw -replace "from nexus\.v1 import", "from nexusgrid._proto.nexus.v1 import") -replace "`r`n", "`n"
        [System.IO.File]::WriteAllText($_.FullName, $updated, [System.Text.UTF8Encoding]::new($false))
    }

    Write-Host "Generated Python Protobuf and gRPC bindings in sdk/python/src/nexusgrid/_proto."
}
finally {
    Pop-Location
}
