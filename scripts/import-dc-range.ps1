param(
    [ValidateSet('list', 'prepare', 'start', 'stop', 'status', 'discover', 'sweep')]
    [string]$Action = 'list',
    [string]$Root = $(if ($env:DC_RANGE_ROOT) { $env:DC_RANGE_ROOT } else { Join-Path $env:USERPROFILE 'anqiong-dc-range' }),
    [string]$VM = '',
    [switch]$ImportOva,
    [int]$TimeoutMs = 120
)

$ErrorActionPreference = 'Stop'

function Find-Vmrun {
    $candidates = @(
        'C:\Program Files (x86)\VMware\VMware Workstation\vmrun.exe',
        'C:\Program Files\VMware\VMware Workstation\vmrun.exe',
        'C:\Program Files (x86)\VMware\VMware Player\vmrun.exe'
    )
    foreach ($p in $candidates) {
        if (Test-Path $p) { return $p }
    }
    throw '未找到 vmrun.exe，请先安装 VMware Workstation / Player。'
}

function Get-VmxFiles {
    if (-not (Test-Path $Root)) { throw "靶机目录不存在: $Root" }
    return @(Get-ChildItem -Path $Root -Recurse -Filter *.vmx -File -ErrorAction SilentlyContinue | Sort-Object FullName)
}

function Get-OvaFiles {
    if (-not (Test-Path $Root)) { return @() }
    return @(Get-ChildItem -Path $Root -Recurse -Filter *.ova -File -ErrorAction SilentlyContinue | Sort-Object FullName)
}

function Test-TcpPort([string]$IP, [int]$Port, [int]$Timeout) {
    $client = New-Object System.Net.Sockets.TcpClient
    try {
        $iar = $client.BeginConnect($IP, $Port, $null, $null)
        $ok = $iar.AsyncWaitHandle.WaitOne($Timeout, $false)
        if ($ok -and $client.Connected) { return $true }
        return $false
    } catch {
        return $false
    } finally {
        $client.Close()
    }
}

$vmrun = Find-Vmrun
Write-Host "vmrun: $vmrun" -ForegroundColor DarkGray
Write-Host "root : $Root" -ForegroundColor DarkGray

switch ($Action) {
    'list' {
        $vms = Get-VmxFiles
        Write-Host "`n=== VMware 虚拟机 ($($vms.Count)) ===" -ForegroundColor Cyan
        if ($vms.Count -eq 0) { Write-Host '未找到 .vmx，先执行 -Action prepare 解压 zip。' -ForegroundColor Yellow }
        foreach ($vmx in $vms) {
            $disk = Get-ChildItem -Path $vmx.DirectoryName -Filter *.vmdk -File -ErrorAction SilentlyContinue | Measure-Object -Property Length -Sum
            $size = [math]::Round(($disk.Sum / 1GB), 2)
            Write-Host ("{0,-12} {1,8} GB  {2}" -f $vmx.BaseName, $size, $vmx.FullName)
        }
        $ovas = Get-OvaFiles
        Write-Host "`n=== OVA 安装包 ($($ovas.Count)) ===" -ForegroundColor Cyan
        foreach ($ova in $ovas) {
            Write-Host ("{0,-12} {1,8} GB  {2}" -f $ova.BaseName, [math]::Round($ova.Length / 1GB, 2), $ova.FullName)
        }
        if ($ovas.Count -gt 0) {
            Write-Host "`n提示：OVA 需先导入 VMware。可用 VMware Workstation「文件 → 打开」，或安装 ovftool 后执行 -Action prepare -ImportOva。" -ForegroundColor Yellow
        }
    }

    'prepare' {
        $zips = @(Get-ChildItem -Path $Root -Filter *.zip -File -ErrorAction SilentlyContinue)
        foreach ($zip in $zips) {
            Write-Host "解压 $($zip.Name) ..." -ForegroundColor Cyan
            Expand-Archive -Path $zip.FullName -DestinationPath $Root -Force
        }
        $ovas = Get-OvaFiles
        if ($ImportOva -and $ovas.Count -gt 0) {
            $ovftool = Get-ChildItem 'C:\Program Files (x86)\VMware\VMware Workstation' -Recurse -Filter ovftool.exe -File -ErrorAction SilentlyContinue | Select-Object -First 1
            if (-not $ovftool) { throw '未找到 ovftool.exe，请手动通过 VMware Workstation 导入 OVA。' }
            foreach ($ova in $ovas) {
                $dest = Join-Path $Root ('imported\' + $ova.BaseName + '\' + $ova.BaseName + '.vmx')
                New-Item -ItemType Directory -Force -Path (Split-Path $dest) | Out-Null
                if (Test-Path $dest) { Write-Host "已存在，跳过: $dest" -ForegroundColor Yellow; continue }
                Write-Host "导入 $($ova.Name) -> $dest" -ForegroundColor Cyan
                & $ovftool.FullName --acceptEULA $ova.FullName $dest
                if ($LASTEXITCODE -ne 0) { Write-Warning "导入失败: $($ova.Name)" }
            }
        }
        Write-Host '准备完成。执行 -Action list 查看可用虚拟机。' -ForegroundColor Green
    }

    'start' {
        $vms = Get-VmxFiles
        if ($VM) { $vms = @($vms | Where-Object { $_.BaseName -like "*$VM*" -or $_.FullName -like "*$VM*" }) }
        if ($vms.Count -eq 0) { throw '没有匹配的 vmx。先执行 -Action list。' }
        foreach ($vmx in $vms) {
            Write-Host "启动 $($vmx.BaseName) ..." -ForegroundColor Cyan
            & $vmrun -T ws start $vmx.FullName nogui
            if ($LASTEXITCODE -ne 0) { Write-Warning "启动失败: $($vmx.FullName)" }
        }
        Write-Host '等待 60-120 秒后执行 -Action discover 获取 IP。' -ForegroundColor Green
    }

    'stop' {
        $vms = Get-VmxFiles
        if ($VM) { $vms = @($vms | Where-Object { $_.BaseName -like "*$VM*" -or $_.FullName -like "*$VM*" }) }
        foreach ($vmx in $vms) {
            Write-Host "停止 $($vmx.BaseName) ..." -ForegroundColor Cyan
            & $vmrun -T ws stop $vmx.FullName soft
            if ($LASTEXITCODE -ne 0) { Write-Warning "停止失败: $($vmx.FullName)" }
        }
    }

    'status' {
        Write-Host "`n=== vmrun 运行中虚拟机 ===" -ForegroundColor Cyan
        & $vmrun -T ws list
        Write-Host "`n=== 已发现的 vmx ===" -ForegroundColor Cyan
        Get-VmxFiles | ForEach-Object { Write-Host $_.FullName }
    }

    'discover' {
        $leasePaths = @(
            "$env:ProgramData\VMware\vmnetdhcp.leases",
            'C:\ProgramData\VMware\vmnetdhcp.leases'
        ) | Select-Object -Unique
        $found = @()
        foreach ($path in $leasePaths) {
            if (-not (Test-Path $path)) { continue }
            Write-Host "读取 DHCP 租约: $path" -ForegroundColor DarkGray
            $content = Get-Content $path -Raw
            $leaseBlocks = [regex]::Matches($content, 'lease\s+([0-9\.]+)\s*\{([^}]*)\}')
            foreach ($m in $leaseBlocks) {
                $ip = $m.Groups[1].Value
                $body = $m.Groups[2].Value
                $mac = ''
                $hostName = ''
                $mm = [regex]::Match($body, 'hardware ethernet\s+([0-9a-fA-F:]+)')
                if ($mm.Success) { $mac = $mm.Groups[1].Value }
                $mh = [regex]::Match($body, 'client-hostname\s+"([^"]+)"')
                if ($mh.Success) { $hostName = $mh.Groups[1].Value }
                $found += [pscustomobject]@{ IP = $ip; MAC = $mac; Host = $hostName }
            }
        }
        $found = $found | Sort-Object IP -Unique
        if ($found.Count -eq 0) {
            Write-Host '未发现 DHCP 租约。请确认虚拟机网卡为 NAT/仅主机，并等待启动完成；也可使用 VMware 控制台查看 IP。' -ForegroundColor Yellow
            return
        }
        $found | Format-Table -AutoSize | Out-String | Write-Host
        Write-Host "`n可粘贴到平台项目目标：" -ForegroundColor Green
        Write-Host (($found | ForEach-Object { $_.IP }) -join "`n")
    }

    'sweep' {
        $subnets = @()
        $addrs = Get-NetIPAddress -AddressFamily IPv4 -ErrorAction SilentlyContinue | Where-Object { $_.InterfaceAlias -like 'VMnet*' }
        foreach ($a in $addrs) {
            $parts = $a.IPAddress.Split('.')
            if ($parts.Count -eq 4) { $subnets += ($parts[0] + '.' + $parts[1] + '.' + $parts[2]) }
        }
        $subnets = $subnets | Sort-Object -Unique
        if (-not $subnets) { throw '未发现 VMnet 网卡，请确认 VMware 虚拟网络已启用。' }
        $ports = @(22, 80, 443, 445, 3389)
        foreach ($subnet in $subnets) {
            Write-Host "扫描 $subnet.0/24 ..." -ForegroundColor Cyan
            for ($i = 1; $i -le 254; $i++) {
                $ip = "$subnet.$i"
                $open = @()
                foreach ($port in $ports) {
                    if (Test-TcpPort -IP $ip -Port $port -Timeout $TimeoutMs) { $open += $port }
                }
                if ($open.Count -gt 0) {
                    Write-Host ("{0,-15} {1}" -f $ip, ($open -join ',')) -ForegroundColor Green
                }
            }
        }
    }
}
