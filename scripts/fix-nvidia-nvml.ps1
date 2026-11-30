$ErrorActionPreference = 'Stop'
$devices = Get-PnpDevice -Class Display | Where-Object { $_.InstanceId -like 'PCI\VEN_10DE*' }
if (-not $devices) {
    Write-Error 'No NVIDIA PCI display device found.'
    exit 1
}
foreach ($d in $devices) {
    Write-Host "Restarting $($d.FriendlyName) [$($d.InstanceId)]"
    & pnputil.exe /restart-device "$($d.InstanceId)" | Out-Host
}
Start-Sleep -Seconds 4
& 'C:\Windows\System32\nvidia-smi.exe' | Out-Host
