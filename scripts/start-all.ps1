param(
    [string]$Addr = '127.0.0.1:8787'
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$exe = Join-Path $root 'bin\anqiong.exe'
if (-not (Test-Path $exe)) {
    Write-Error "anqiong.exe not found: $exe. Run scripts\build-release.ps1 first."
    exit 1
}

$listening = Get-NetTCPConnection -LocalPort ([int]($Addr.Split(':')[-1])) -State Listen -ErrorAction SilentlyContinue
if (-not $listening) {
    Write-Host 'Starting ANQIONG ...'
    Start-Process -FilePath $exe -ArgumentList '-addr', $Addr, '-data', 'data' -WorkingDirectory $root -WindowStyle Hidden
    Start-Sleep -Seconds 2
}

$ollama = Get-NetTCPConnection -LocalPort 11434 -State Listen -ErrorAction SilentlyContinue
if (-not $ollama) {
    $startOllama = Join-Path $PSScriptRoot 'start-ollama.ps1'
    if (Test-Path $startOllama) {
        Start-Process -FilePath 'powershell.exe' -ArgumentList '-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $startOllama -WindowStyle Hidden
    }
}

$nodeCmd = Get-Command node -ErrorAction SilentlyContinue
if (-not $nodeCmd) {
    Write-Host 'Node.js not found; core platform is running, optional sidecars are skipped.'
} else {
    $node = $nodeCmd.Source
    $remote = Get-NetTCPConnection -LocalPort 8791 -State Listen -ErrorAction SilentlyContinue
    if (-not $remote) {
        Start-Process -FilePath $node -ArgumentList (Join-Path $root 'remote-console\server.mjs') -WorkingDirectory $root -WindowStyle Hidden
    }
    $supervisor = Get-NetTCPConnection -LocalPort 8792 -State Listen -ErrorAction SilentlyContinue
    if (-not $supervisor) {
        Start-Process -FilePath $node -ArgumentList (Join-Path $root 'supervisor\server.mjs') -WorkingDirectory $root -WindowStyle Hidden
    }
    $labstudio = Get-NetTCPConnection -LocalPort 8793 -State Listen -ErrorAction SilentlyContinue
    if (-not $labstudio) {
        $cfg = Join-Path $root 'data\supervisor.json'
        $example = Join-Path $root 'data\supervisor.example.json'
        if (-not (Test-Path $cfg) -and (Test-Path $example)) {
            New-Item -ItemType Directory -Force -Path (Split-Path $cfg) | Out-Null
            Copy-Item $example $cfg
        }
        Start-Process -FilePath $node -ArgumentList (Join-Path $root 'lab-studio\server.mjs') -WorkingDirectory $root -WindowStyle Hidden
    }
    $ui = Get-NetTCPConnection -LocalPort 8788 -State Listen -ErrorAction SilentlyContinue
    if (-not $ui) {
        Start-Process -FilePath $node -ArgumentList (Join-Path $root 'scripts\anqiong-ui-proxy.js'), '8788', '8787' -WorkingDirectory $root -WindowStyle Hidden
        Start-Sleep -Seconds 1
    }
}

Start-Process 'http://127.0.0.1:8788'
Write-Host 'ANQIONG: http://127.0.0.1:8788'
Write-Host 'First run: read data/setup-token, then create the administrator account in the browser.'
