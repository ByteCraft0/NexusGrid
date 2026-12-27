param(
    [int]$Repetitions = 3,
    [string]$OutputDir = ""
)

$ErrorActionPreference = "Stop"
$RepoRoot = Resolve-Path (Join-Path $PSScriptRoot "..")
Push-Location $RepoRoot

try {
    if ([string]::IsNullOrWhiteSpace($OutputDir)) {
        $OutputDir = Join-Path $env:TEMP "nexusgrid-benchmarks"
    }
    New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null

    $binDir = Join-Path $OutputDir "bin"
    New-Item -ItemType Directory -Force -Path $binDir | Out-Null
    & go build -o (Join-Path $binDir "controller.exe") ./cmd/controller
    & go build -o (Join-Path $binDir "worker.exe") ./cmd/worker
    & go build -o (Join-Path $binDir "nexus.exe") ./cmd/nexus
    & go build -o (Join-Path $binDir "migrate.exe") ./cmd/migrate

    $nexusBin = Join-Path $binDir "nexus.exe"
    $ctrlBin = Join-Path $binDir "controller.exe"
    $wrkBin = Join-Path $binDir "worker.exe"
    $migBin = Join-Path $binDir "migrate.exe"

    $cpu = Get-CimInstance Win32_Processor | Select-Object -First 1 Name, NumberOfCores, NumberOfLogicalProcessors
    $os = Get-CimInstance Win32_OperatingSystem | Select-Object Caption, Version
    $goVer = (& go version).Trim()

    # Load .env.nexusgrid if present for PostgreSQL benchmarks
    if (Test-Path ".env.nexusgrid") {
        Get-Content ".env.nexusgrid" | ForEach-Object {
            if ($_ -match '^([^#=]+)=(.*)$') {
                [System.Environment]::SetEnvironmentVariable($matches[1].Trim(), $matches[2].Trim(), 'Process')
            }
        }
    }

    $workloads = @(
        @{ Name = "1..100000";   Start = 1; End = 100000;   Chunk = 25000;   Expected = 9592 },
        @{ Name = "1..2000000";  Start = 1; End = 2000000;  Chunk = 250000;  Expected = 148933 },
        @{ Name = "1..25000000"; Start = 1; End = 25000000; Chunk = 2500000; Expected = 1565927 }
    )

    $results = New-Object System.Collections.Generic.List[object]

    function Measure-Local([hashtable]$w) {
        $sw = [System.Diagnostics.Stopwatch]::StartNew()
        $out = & $nexusBin run-local --workload count_primes_v1 --start $w.Start --end $w.End --chunk-size $w.Chunk 2>&1
        $sw.Stop()
        if ($LASTEXITCODE -ne 0) { throw "run-local failed: $out" }
        $text = ($out -join "`n")
        if ($text -notmatch "Result:\s*$($w.Expected)\b" -and $text -notmatch "Aggregated Result:\s*$($w.Expected)\b") {
            throw "Unexpected local result for $($w.Name): $text"
        }
        return [math]::Round($sw.Elapsed.TotalMilliseconds, 2)
    }

    function Start-BenchCluster([string]$storeBackend, [string]$prefix, [int]$workers, [int]$slotsPerWorker, [int]$port) {
        $ctrlArgs = @("--listen", "127.0.0.1:$port", "--store", $storeBackend, "--security-mode", "loopback")
        $ctrl = Start-Process -FilePath $ctrlBin -ArgumentList $ctrlArgs -PassThru -NoNewWindow
        Start-Sleep -Milliseconds 1200
        $wrkProcs = @()
        for ($i = 1; $i -le $workers; $i++) {
            $wArgs = @("--controller", "127.0.0.1:$port", "--id", "bench-$prefix-w$i", "--slots", "$slotsPerWorker")
            $wrkProcs += Start-Process -FilePath $wrkBin -ArgumentList $wArgs -PassThru -NoNewWindow
        }
        Start-Sleep -Milliseconds 1000
        return @{ Controller = $ctrl; Workers = $wrkProcs; Port = $port }
    }

    function Stop-BenchCluster($cluster) {
        foreach ($w in $cluster.Workers) {
            Stop-Process -Id $w.Id -Force -ErrorAction SilentlyContinue
        }
        if ($cluster.Controller) {
            Stop-Process -Id $cluster.Controller.Id -Force -ErrorAction SilentlyContinue
        }
        Start-Sleep -Milliseconds 500
    }

    function Measure-Distributed([hashtable]$w, [int]$port) {
        $sw = [System.Diagnostics.Stopwatch]::StartNew()
        $out = & $nexusBin submit --controller "127.0.0.1:$port" --workload count_primes_v1 --start $w.Start --end $w.End --chunk-size $w.Chunk --wait --wait-timeout 2m 2>&1
        $sw.Stop()
        if ($LASTEXITCODE -ne 0) { throw "submit failed: $out" }
        $text = ($out -join "`n")
        if ($text -notmatch "Final Aggregated Result:\s*$($w.Expected)\b") {
            throw "Unexpected distributed result for $($w.Name): $text"
        }
        return [math]::Round($sw.Elapsed.TotalMilliseconds, 2)
    }

    # 1. Local sequential
    foreach ($w in $workloads) {
        $samples = @()
        for ($r = 1; $r -le $Repetitions; $r++) {
            $samples += Measure-Local $w
        }
        $avg = [math]::Round(($samples | Measure-Object -Average).Average, 2)
        $results.Add([pscustomobject]@{
            Mode = "local-sequential"; Store = "none"; Workers = 0; SlotsPerWorker = 0; TotalSlots = 0
            Range = $w.Name; ChunkSize = $w.Chunk; Expected = $w.Expected; Verified = $true
            SamplesMs = $samples; AvgMs = $avg; MinMs = ($samples | Measure-Object -Minimum).Minimum; MaxMs = ($samples | Measure-Object -Maximum).Maximum
        })
    }

    # 2. Distributed MemoryStore topologies (single host)
    $topologies = @(
        @{ Name = "dist-1w-1s"; Workers = 1; Slots = 1; Port = 19290 },
        @{ Name = "dist-2w-1s"; Workers = 2; Slots = 1; Port = 19291 },
        @{ Name = "dist-4w-1s"; Workers = 4; Slots = 1; Port = 19292 },
        @{ Name = "dist-1w-4s"; Workers = 1; Slots = 4; Port = 19293 }
    )

    foreach ($topo in $topologies) {
        $cluster = Start-BenchCluster "memory" $topo.Name $topo.Workers $topo.Slots $topo.Port
        try {
            foreach ($w in $workloads) {
                $samples = @()
                for ($r = 1; $r -le $Repetitions; $r++) {
                    $samples += Measure-Distributed $w $topo.Port
                }
                $avg = [math]::Round(($samples | Measure-Object -Average).Average, 2)
                $results.Add([pscustomobject]@{
                    Mode = $topo.Name; Store = "memory"; Workers = $topo.Workers; SlotsPerWorker = $topo.Slots; TotalSlots = ($topo.Workers * $topo.Slots)
                    Range = $w.Name; ChunkSize = $w.Chunk; Expected = $w.Expected; Verified = $true
                    SamplesMs = $samples; AvgMs = $avg; MinMs = ($samples | Measure-Object -Minimum).Minimum; MaxMs = ($samples | Measure-Object -Maximum).Maximum
                })
            }
        }
        finally {
            Stop-BenchCluster $cluster
        }
    }

    # 3. Distributed PostgreSQL (using isolated benchmark DB if NEXUSGRID_DATABASE_URL is set)
    if (-not [string]::IsNullOrWhiteSpace($env:NEXUSGRID_DATABASE_URL)) {
        $benchDbUrl = $env:NEXUSGRID_DATABASE_URL -replace '/nexusgrid(\?|$)', '/nexusgrid_bench$1'
        docker exec nexusgrid-postgres psql -U postgres -d postgres -c "DROP DATABASE IF EXISTS nexusgrid_bench;" | Out-Null
        docker exec nexusgrid-postgres psql -U postgres -d postgres -c "CREATE DATABASE nexusgrid_bench OWNER nexusgrid_app;" | Out-Null
        $origDbUrl = $env:NEXUSGRID_DATABASE_URL
        $env:NEXUSGRID_DATABASE_URL = $benchDbUrl
        try {
            & $migBin | Out-Null
            foreach ($topo in @(
                @{ Name = "pg-1w-1s"; Workers = 1; Slots = 1; Port = 19294 },
                @{ Name = "pg-4w-1s"; Workers = 4; Slots = 1; Port = 19295 }
            )) {
                $cluster = Start-BenchCluster "postgres" $topo.Name $topo.Workers $topo.Slots $topo.Port
                try {
                    foreach ($w in $workloads) {
                        $samples = @()
                        for ($r = 1; $r -le $Repetitions; $r++) {
                            $samples += Measure-Distributed $w $topo.Port
                        }
                        $avg = [math]::Round(($samples | Measure-Object -Average).Average, 2)
                        $results.Add([pscustomobject]@{
                            Mode = $topo.Name; Store = "postgres"; Workers = $topo.Workers; SlotsPerWorker = $topo.Slots; TotalSlots = ($topo.Workers * $topo.Slots)
                            Range = $w.Name; ChunkSize = $w.Chunk; Expected = $w.Expected; Verified = $true
                            SamplesMs = $samples; AvgMs = $avg; MinMs = ($samples | Measure-Object -Minimum).Minimum; MaxMs = ($samples | Measure-Object -Maximum).Maximum
                        })
                    }
                }
                finally {
                    Stop-BenchCluster $cluster
                }
            }
        }
        finally {
            $env:NEXUSGRID_DATABASE_URL = $origDbUrl
            docker exec nexusgrid-postgres psql -U postgres -d postgres -c "DROP DATABASE IF EXISTS nexusgrid_bench;" | Out-Null
        }
    }

    $report = [pscustomobject]@{
        TimestampUtc = (Get-Date).ToUniversalTime().ToString("o")
        HostTopology = "single-host (all workers local)"
        CPU          = $cpu
        OS           = $os
        GoVersion    = $goVer
        Repetitions  = $Repetitions
        Results      = $results
    }

    $jsonPath = Join-Path $OutputDir "benchmark-results.json"
    $report | ConvertTo-Json -Depth 6 | Out-File $jsonPath -Encoding utf8
    $results | Format-Table Mode, Store, TotalSlots, Range, AvgMs, MinMs, MaxMs, Verified -AutoSize | Out-String | Out-File (Join-Path $OutputDir "benchmark-summary.txt") -Encoding utf8
    Get-Content (Join-Path $OutputDir "benchmark-summary.txt")
}
finally {
    if ($binDir -and (Test-Path $binDir)) {
        Remove-Item -Recurse -Force $binDir -ErrorAction SilentlyContinue
    }
    Pop-Location
}
