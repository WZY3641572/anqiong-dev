param(
    [string]$Version = '1.0.0'
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$go = (Get-Command go -ErrorAction SilentlyContinue)
if ($go) { $goExe = $go.Source } elseif (Test-Path 'C:\tools\go\bin\go.exe') { $goExe = 'C:\tools\go\bin\go.exe' } else { throw '未找到 go，请安装 Go 1.27+。' }

$buildTime = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
$ldflags = "-s -w -X main.version=$Version -X main.buildTime=$buildTime"
New-Item -ItemType Directory -Force -Path 'dist' | Out-Null

$env:CGO_ENABLED = '0'
$targets = @(
    @{ OS = 'windows'; Arch = 'amd64'; Ext = '.exe' },
    @{ OS = 'linux';   Arch = 'amd64'; Ext = '' },
    @{ OS = 'linux';   Arch = 'arm64'; Ext = '' }
)

foreach ($t in $targets) {
    $env:GOOS = $t.OS
    $env:GOARCH = $t.Arch
    $name = "anqiong-$($t.OS)-$($t.Arch)$($t.Ext)"
    Write-Host "构建 $name ..." -ForegroundColor Cyan
    & $goExe build -trimpath -ldflags $ldflags -o "dist\$name" ./cmd/anqiong
    if ($LASTEXITCODE -ne 0) { throw "构建失败: $name" }
}

Write-Host "构建完成，输出目录 dist/：" -ForegroundColor Green
Get-ChildItem dist | Select-Object Name, @{Name = 'MB'; Expression = { [math]::Round($_.Length / 1MB, 2) } } | Format-Table -AutoSize
