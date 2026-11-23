param(
    [string]$Root = (Join-Path $env:LOCALAPPDATA 'ollama'),
    [string]$Model = 'qwen2.5:3b'
)

$ErrorActionPreference = 'Stop'
$exe = Join-Path $Root 'ollama.exe'
if (-not (Test-Path $exe)) {
    Write-Error "Ollama not found at $exe. Download the portable zip and extract it there first."
    exit 1
}

$listening = Get-NetTCPConnection -LocalPort 11434 -State Listen -ErrorAction SilentlyContinue
if (-not $listening) {
    Write-Host 'Starting Ollama on 127.0.0.1:11434 ...'
    Start-Process -FilePath $exe -ArgumentList 'serve' -WorkingDirectory $Root -WindowStyle Hidden
    Start-Sleep -Seconds 3
} else {
    Write-Host 'Ollama is already listening on 11434.'
}

$list = (& $exe list 2>&1 | Out-String)
if ($list -notmatch [regex]::Escape($Model)) {
    Write-Host "Pulling model $Model ..."
    & $exe pull $Model
}

Write-Host '--- Ollama models ---'
& $exe list
Write-Host ''
Write-Host 'OpenAI-compatible endpoint: http://127.0.0.1:11434/v1'
