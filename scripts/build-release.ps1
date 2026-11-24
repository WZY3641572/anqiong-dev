param(
    [string]$Version = '2.3.0'
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$goCmd = Get-Command go -ErrorAction SilentlyContinue
if (-not $goCmd) { throw 'go not found. Install Go 1.27+ and ensure it is on PATH.' }
$goExe = $goCmd.Source
$buildTime = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
$ldflags = "-s -w -X main.version=$Version -X main.buildTime=$buildTime"
New-Item -ItemType Directory -Force -Path 'dist' | Out-Null

$env:CGO_ENABLED = '0'
$targets = @(
    @{ OS = 'windows'; Arch = 'amd64'; Ext = '.exe' },
    @{ OS = 'linux';   Arch = 'amd64'; Ext = '' },
    @{ OS = 'linux';   Arch = 'arm64'; Ext = '' }
)

& $goExe vet ./...
if ($LASTEXITCODE -ne 0) { throw 'go vet failed' }

foreach ($t in $targets) {
    $env:GOOS = $t.OS
    $env:GOARCH = $t.Arch
    $name = "anqiong-$($t.OS)-$($t.Arch)$($t.Ext)"
    Write-Host "building $name ..."
    & $goExe build -trimpath -ldflags $ldflags -o "dist\$name" ./cmd/anqiong
    if ($LASTEXITCODE -ne 0) { throw "build failed: $name" }
}

Write-Host 'build complete: dist/'
Get-ChildItem dist | Select-Object Name, @{Name = 'MB'; Expression = { [math]::Round($_.Length / 1MB, 2) } } | Format-Table -AutoSize
