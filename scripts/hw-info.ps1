# Captures the hardware and software context of a load run, as plain text to
# paste verbatim into a results doc. Read-only: it changes nothing, starts
# nothing, and never opens the project's settings file (no secrets involved).
#
# Usage: powershell -NoProfile -ExecutionPolicy Bypass -File scripts\hw-info.ps1 [-Out path]
# Run it from the project root (docker compose needs docker-compose.yml).
param([string]$Out = "")

$ErrorActionPreference = "Continue"
$lines = New-Object System.Collections.Generic.List[string]
function Add-Line([string]$s) { $lines.Add($s) }

Add-Line "hw-info date: $([DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ'))"

# CPU, RAM, OS (CIM; no admin rights needed).
try {
    foreach ($cpu in Get-CimInstance Win32_Processor) {
        Add-Line "cpu: $($cpu.Name.Trim()), cores=$($cpu.NumberOfCores), logical=$($cpu.NumberOfLogicalProcessors), max_clock_mhz=$($cpu.MaxClockSpeed)"
    }
    $cs = Get-CimInstance Win32_ComputerSystem
    Add-Line ("ram: {0:N1} GiB physical" -f ($cs.TotalPhysicalMemory / 1GB))
    $os = Get-CimInstance Win32_OperatingSystem
    Add-Line "os: $($os.Caption) version=$($os.Version) build=$($os.BuildNumber)"
} catch {
    Add-Line "cpu/ram/os: unavailable ($($_.Exception.Message))"
}

# Power: the active plan and whether the machine is on AC. Both change laptop
# performance a lot, so they belong next to every number.
try {
    $plan = (powercfg /getactivescheme) -join " "
    Add-Line "power plan: $plan"
} catch { Add-Line "power plan: unavailable" }
try {
    $bat = Get-CimInstance Win32_Battery
    if ($bat) {
        # BatteryStatus 2 = on AC power; 1 = discharging.
        Add-Line "battery: status=$($bat.BatteryStatus) (2 = on AC, 1 = on battery), charge=$($bat.EstimatedChargeRemaining)%"
    } else {
        Add-Line "battery: none reported (desktop or no battery)"
    }
} catch { Add-Line "battery: unavailable" }

# Go toolchain.
try { Add-Line "go: $((go version) -join ' ')" } catch { Add-Line "go: unavailable" }

# Docker Desktop resources (the VM limits, not the host's).
try {
    # Native commands do not throw: check the exit code, or the error text would
    # be pasted into a results doc as if it were a value.
    $di = docker info --format "docker: server={{.ServerVersion}} cpus={{.NCPU}} memory_bytes={{.MemTotal}} os={{.OperatingSystem}} kernel={{.KernelVersion}}" 2>&1
    if ($LASTEXITCODE -ne 0) { Add-Line "docker: unavailable (exit $LASTEXITCODE)" } else { Add-Line ($di -join " ") }
} catch { Add-Line "docker: unavailable" }

# Postgres version and the settings that matter for write-heavy load.
function Get-PgValue([string]$sql) {
    $r = docker compose exec -T db psql -U relayguard -d relayguard -At -c $sql 2>&1
    if ($LASTEXITCODE -ne 0) { return "unavailable (docker exit $LASTEXITCODE)" }
    return ($r -join " ").Trim()
}
try {
    $pgVersion = Get-PgValue 'SELECT version()'
    Add-Line "postgres: $pgVersion"
    if ($pgVersion.StartsWith("unavailable")) {
        Add-Line "postgres settings: skipped (database not reachable)"
    } else {
    foreach ($name in @("max_connections", "shared_buffers", "effective_cache_size", "work_mem", "synchronous_commit",
                        "fsync", "wal_level", "max_wal_size", "checkpoint_timeout", "random_page_cost",
                        "default_transaction_isolation", "track_io_timing")) {
        Add-Line "postgres setting: $name = $(Get-PgValue "SELECT current_setting('$name')")"
    }
    }
} catch { Add-Line "postgres: unavailable ($($_.Exception.Message))" }

if ($Out) { $lines | Set-Content -Path $Out -Encoding UTF8 }
$lines | ForEach-Object { Write-Output $_ }
