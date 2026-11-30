param(
    [string]$Addr = '127.0.0.1:8787'
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$exe = Join-Path $root 'bin\anqiong.exe'
if (-not (Test-Path $exe)) {
    Write-Error "anqiong.exe not found: $exe"
    exit 1
}

$vmOk = $false
try {
    $vh = Invoke-RestMethod 'http://127.0.0.1:18787/api/health' -TimeoutSec 3
    $vmOk = ($vh.version -eq '2.3.0')
} catch {}
if (-not $vmOk) {
    $vmStart = Join-Path $root 'vm\start-runtime.ps1'
    if (Test-Path $vmStart) {
        Write-Host 'Starting VM runtime ...'
        & powershell.exe -NoProfile -ExecutionPolicy Bypass -File $vmStart
        try {
            $vh = Invoke-RestMethod 'http://127.0.0.1:18787/api/health' -TimeoutSec 5
            $vmOk = ($vh.version -eq '2.3.0')
        } catch {}
    }
}
if (-not $vmOk) {
    $listening = Get-NetTCPConnection -LocalPort ([int]($Addr.Split(':')[-1])) -State Listen -ErrorAction SilentlyContinue
    if (-not $listening) {
        Write-Host 'WARNING: VM backend 2.3.0 unavailable; trying native backend (may be blocked by Smart App Control)'
        Start-Process -FilePath $exe -ArgumentList '-addr', $Addr, '-data', 'data' -WorkingDirectory $root -WindowStyle Hidden
        Start-Sleep -Seconds 2
    }
}

$ollama = Get-NetTCPConnection -LocalPort 11434 -State Listen -ErrorAction SilentlyContinue
if (-not $ollama) {
    $startOllama = Join-Path $PSScriptRoot 'start-ollama.ps1'
    if (Test-Path $startOllama) {
        Start-Process -FilePath 'powershell.exe' -ArgumentList '-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $startOllama -WindowStyle Hidden
    }
}

$node = 'C:\tools\node\node.exe'
if (-not (Test-Path $node)) { $node = 'node' }

$remote = Get-NetTCPConnection -LocalPort 8791 -State Listen -ErrorAction SilentlyContinue
if (-not $remote) {
    Start-Process -FilePath $node -ArgumentList (Join-Path $root 'remote-console\server.mjs') -WorkingDirectory $root -WindowStyle Hidden
    Write-Host 'Remote console started: http://127.0.0.1:8788/#/remote'
}

$supervisor = Get-NetTCPConnection -LocalPort 8792 -State Listen -ErrorAction SilentlyContinue
if (-not $supervisor) {
    Start-Process -FilePath $node -ArgumentList (Join-Path $root 'supervisor\server.mjs') -WorkingDirectory $root -WindowStyle Hidden
    Write-Host 'Task supervisor started: http://127.0.0.1:8788/#/supervisor'
}

$labstudio = Get-NetTCPConnection -LocalPort 8793 -State Listen -ErrorAction SilentlyContinue
if (-not $labstudio) {
    $env:LAB_STUDIO_BASE = if ($vmOk) { 'http://127.0.0.1:18787' } else { 'http://127.0.0.1:8787' }
    $env:LAB_STUDIO_AUTH_BASE = $env:LAB_STUDIO_BASE
    if ($vmOk) {
        $env:LAB_BIND = '192.168.112.1'
        $env:LAB_DIRECT_HOST = '192.168.112.1'
        $env:LAB_PLATFORM_HOST = '192.168.112.1'
    }
    Start-Process -FilePath $node -ArgumentList (Join-Path $root 'lab-studio\server.mjs') -WorkingDirectory $root -WindowStyle Hidden
    Write-Host 'Lab Studio started: http://127.0.0.1:8788/#/labstudio'
}

$upstream = if ($vmOk) { '18787' } else { '8787' }
$ui = Get-NetTCPConnection -LocalPort 8788 -State Listen -ErrorAction SilentlyContinue
if (-not $ui) {
    Start-Process -FilePath $node -ArgumentList (Join-Path $root 'scripts\anqiong-ui-proxy.js'), '8788', $upstream -WorkingDirectory $root -WindowStyle Hidden
    Start-Sleep -Seconds 1
}

Start-Process "http://127.0.0.1:8788"
Write-Host "Anqiong: http://127.0.0.1:8788 (backend $upstream)"
