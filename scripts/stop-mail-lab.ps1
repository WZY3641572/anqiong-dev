$ErrorActionPreference = 'Continue'
$lab = 'C:\ProgramData\AnqiongLab'
$taskName = 'AnqiongMailSync'

Write-Host '[*] Stopping mail gateway process'
Get-Process -Name mailgw -ErrorAction SilentlyContinue | Stop-Process -Force

Write-Host '[*] Disabling SYSTEM maintenance task'
& schtasks.exe /Change /TN $taskName /DISABLE 2>&1 | Out-Null

$sync = @'
@echo off
echo %DATE% %TIME% mail sync >> C:\ProgramData\AnqiongLab\logs\sync.log
'@
if (Test-Path "$lab\bin\sync.cmd") {
    Set-Content -Path "$lab\bin\sync.cmd" -Value $sync -Encoding ASCII
}

if (Test-Path "$lab\public\flag.txt") {
    Remove-Item "$lab\public\flag.txt" -Force
}

Write-Host 'Stopped. Gateway process is down and AnqiongMailSync is disabled.'
Write-Host "Lab data remains in $lab; root flag is still protected."
