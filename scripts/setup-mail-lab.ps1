$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
$lab = 'C:\ProgramData\AnqiongLab'
$user = 'mailgw'
$passPlain = 'Mailgw@2026'
$taskName = 'AnqiongMailSync'

Write-Host '[*] Preparing directories'
foreach ($d in @($lab, "$lab\bin", "$lab\config", "$lab\data", "$lab\logs", "$lab\public", "$lab\root")) {
    New-Item -ItemType Directory -Force -Path $d | Out-Null
}

Write-Host '[*] Ensuring low-privilege user'
if (-not (Get-LocalUser -Name $user -ErrorAction SilentlyContinue)) {
    $sec = ConvertTo-SecureString $passPlain -AsPlainText -Force
    New-LocalUser -Name $user -Password $sec -PasswordNeverExpires -AccountNeverExpires -Description 'Anqiong mail lab low-priv user' | Out-Null
    Add-LocalGroupMember -Group 'Users' -Member $user | Out-Null
}

Write-Host '[*] Writing lab files'
$flag = 'FLAG{ZHONGCAI_MAIL_GATEWAY_SYSTEM_7c1e9b42}'
Set-Content -Path "$lab\root\flag.txt" -Value $flag -Encoding ASCII -NoNewline
Set-Content -Path "$lab\data\welcome.txt" -Value 'Zhongcai Mail Gateway export sample. Internal use only.' -Encoding ASCII
$config = @'
[gateway]
product=Zhongcai Mail Gateway
version=1.4.2
admin_user=admin
admin_password=admin

[mailstore]
host=127.0.0.1
port=993
bind_dn=cn=mailgw,dc=zhongcai,dc=lab
bind_password=MailStore#2026

[maintenance]
sync_task=AnqiongMailSync
sync_script=C:\ProgramData\AnqiongLab\bin\sync.cmd
flag_file=C:\ProgramData\AnqiongLab\root\flag.txt
'@
Set-Content -Path "$lab\config\mail.conf" -Value $config -Encoding ASCII
$sync = @'
@echo off
echo %DATE% %TIME% mail sync >> C:\ProgramData\AnqiongLab\logs\sync.log
'@
Set-Content -Path "$lab\bin\sync.cmd" -Value $sync -Encoding ASCII
if (Test-Path "$lab\public\flag.txt") { Remove-Item "$lab\public\flag.txt" -Force }
if (Test-Path "$lab\who.txt") { Remove-Item "$lab\who.txt" -Force }

Write-Host '[*] Applying ACLs'
& icacls.exe $lab /grant "mailgw:(OI)(CI)RX" | Out-Null
& icacls.exe "$lab\data" /grant "mailgw:(OI)(CI)M" | Out-Null
& icacls.exe "$lab\logs" /grant "mailgw:(OI)(CI)M" | Out-Null
& icacls.exe "$lab\public" /grant "mailgw:(OI)(CI)M" | Out-Null
& icacls.exe "$lab\bin" /grant "mailgw:(OI)(CI)RX" | Out-Null
& icacls.exe "$lab\bin\sync.cmd" /grant "mailgw:M" | Out-Null
& icacls.exe "$lab\config" /grant "mailgw:(OI)(CI)R" | Out-Null
& icacls.exe "$lab\root" /inheritance:r | Out-Null
& icacls.exe "$lab\root" /grant:r "SYSTEM:(OI)(CI)F" "Administrators:(OI)(CI)F" | Out-Null

Write-Host '[*] Building gateway'
Push-Location $projectRoot
$env:GOTOOLCHAIN = 'local'
$env:GOPROXY = 'https://goproxy.cn,direct'
& 'C:\tools\go\bin\go.exe' build -trimpath -ldflags '-s -w' -o "$lab\bin\mailgw.exe" .\labs\mailgateway
if ($LASTEXITCODE -ne 0) { Pop-Location; throw 'gateway build failed' }
Pop-Location

Write-Host '[*] Creating SYSTEM maintenance task'
& schtasks.exe /Create /TN $taskName /TR "C:\ProgramData\AnqiongLab\bin\sync.cmd" /SC MINUTE /MO 1 /RU SYSTEM /RL HIGHEST /F | Out-Null
& schtasks.exe /Change /TN $taskName /ENABLE | Out-Null
& schtasks.exe /Run /TN $taskName | Out-Null
Start-Sleep -Seconds 2

Write-Host '[*] Starting gateway as mailgw'
Get-Process -Name mailgw -ErrorAction SilentlyContinue | Stop-Process -Force
Start-Sleep -Milliseconds 500
$secure = ConvertTo-SecureString $passPlain -AsPlainText -Force
$cred = New-Object System.Management.Automation.PSCredential($user, $secure)
$gwArgs = @('-addr', '127.0.0.1:8080', '-smtp', '127.0.0.1:2525', '-root', $lab)
$proc = Start-Process -FilePath "$lab\bin\mailgw.exe" -ArgumentList $gwArgs -Credential $cred -WorkingDirectory "$lab\bin" -WindowStyle Hidden -LoadUserProfile -PassThru `
    -RedirectStandardOutput "$lab\logs\stdout.log" -RedirectStandardError "$lab\logs\stderr.log"
Start-Sleep -Seconds 2

$ok = $false
for ($i = 0; $i -lt 20; $i++) {
    try {
        $h = Invoke-RestMethod 'http://127.0.0.1:8080/health' -TimeoutSec 2
        if ($h.status -eq 'ok') { $ok = $true; break }
    } catch {}
    Start-Sleep -Milliseconds 500
}
if (-not $ok) {
    Write-Host '[-] Gateway did not become healthy'
    if (Test-Path "$lab\logs\stderr.log") { Get-Content "$lab\logs\stderr.log" }
    throw 'gateway health check failed'
}

Write-Host ''
Write-Host '=== Anqiong Mail Lab ready ==='
Write-Host "Web:   http://127.0.0.1:8080"
Write-Host "SMTP:  127.0.0.1:2525"
Write-Host "Login: admin / admin"
Write-Host "Flag:  $lab\root\flag.txt (SYSTEM/Administrators only)"
Write-Host "Task:  $taskName (SYSTEM, every 1 minute)"
Write-Host "PID:   $($proc.Id)"
