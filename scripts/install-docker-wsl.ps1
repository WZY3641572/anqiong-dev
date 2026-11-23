param(
    [string]$Installer = (Join-Path $env:TEMP 'DockerDesktopInstaller.exe'),
    [switch]$SkipFeature
)

$ErrorActionPreference = 'Stop'

$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
    Write-Error 'Run this script as Administrator.'
    exit 1
}

if (-not $SkipFeature) {
    Write-Host 'Enabling WSL2 / VirtualMachinePlatform (no restart) ...'
    Enable-WindowsOptionalFeature -Online -FeatureName Microsoft-Windows-Subsystem-Linux -All -NoRestart | Out-Null
    Enable-WindowsOptionalFeature -Online -FeatureName VirtualMachinePlatform -All -NoRestart | Out-Null
    Write-Host 'Windows features enabled. A reboot is required before Docker Desktop can start.'
}

if (-not (Test-Path $Installer)) {
    Write-Host 'Downloading Docker Desktop installer ...'
    Invoke-WebRequest -Uri 'https://desktop.docker.com/win/main/amd64/Docker%20Desktop%20Installer.exe' -OutFile $Installer -TimeoutSec 1800
}

Write-Host 'Installing Docker Desktop silently ...'
$proc = Start-Process -FilePath $Installer -ArgumentList 'install','--quiet','--accept-license' -Wait -PassThru
if ($proc.ExitCode -ne 0) {
    Write-Error "Docker Desktop installer failed with exit code $($proc.ExitCode)."
    exit $proc.ExitCode
}

Write-Host ''
Write-Host 'Docker Desktop installed.'
Write-Host 'Reboot Windows, then start Docker Desktop and run:'
Write-Host '  docker compose up -d --build'
Write-Host ''
Write-Host 'After reboot, verify with:'
Write-Host '  docker version'
