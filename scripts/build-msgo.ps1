param(
  [string]$Version = '2.2.2',
  [string]$GoExe = 'C:\tools\msgolang\bin\go.exe'
)
$ErrorActionPreference = 'Stop'
$root = Resolve-Path (Join-Path $PSScriptRoot '..')
Set-Location $root

if (-not (Test-Path $GoExe)) {
  throw "Microsoft Go not found: $GoExe (download the signed Microsoft build, not the unsigned go.dev zip)"
}
$sig = Get-AuthenticodeSignature $GoExe
if ($sig.Status -ne 'Valid') {
  throw "Go toolchain is not validly signed: $($sig.Status)"
}

$env:GOTOOLCHAIN = 'local'
$env:CGO_ENABLED = '0'
$buildTime = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
$out = Join-Path $root "dist\anqiong-$Version.exe"

Write-Host "[1/3] go vet"
& $GoExe vet ./...
if ($LASTEXITCODE -ne 0) { throw "go vet failed" }

Write-Host "[2/3] build $out"
& $GoExe build -trimpath -ldflags "-s -w -X main.version=$Version -X main.buildTime=$buildTime" -o $out ./cmd/anqiong
if ($LASTEXITCODE -ne 0) { throw "go build failed" }

$hash = (Get-FileHash $out -Algorithm SHA256).Hash.ToLower()
Write-Host "[3/3] artifact"
Write-Host "  path:   $out"
Write-Host "  sha256: $hash"
Write-Host "  size:   $((Get-Item $out).Length) bytes"

try {
  & $out -version | Out-Host
  Write-Host "  run:    OK"
} catch {
  Write-Warning "  run:    blocked by Application Control (Smart App Control). Sign the exe with a trusted code-signing certificate, or run it on a machine/VM without this policy."
}
