& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
    $root = Join-Path $env:LOCALAPPDATA 'aria2-web'
    $null = New-Item -ItemType Directory -Force -Path $root
    $passwordFile = Join-Path $root 'password'
    $port = if ($env:AW_PORT) { [int]$env:AW_PORT } else { 8181 }
    $bind = if ($env:AW_BIND) { $env:AW_BIND } else { '127.0.0.1' }
    if ($port -lt 1 -or $port -gt 65535 -or $bind -notin '127.0.0.1','0.0.0.0') { throw 'Invalid AW_PORT or AW_BIND' }
    $update = $env:AW_UPDATE -eq '1'
    $docker = $false
    if (!($update -and (Test-Path "$root/config.json")) -and $env:AW_MODE -ne 'windows' -and (Get-Command docker -ErrorAction SilentlyContinue)) {
        try { $docker = (docker info --format '{{.OSType}}' 2>$null) -eq 'linux' } catch { $docker = $false }
    }
    $existing = $docker -and (docker ps -a --filter 'name=^/aria2-web$' --format '{{.Names}}') -eq 'aria2-web'
    $defaultDir = Join-Path (Get-Location).Path 'downloads'
    $image = 'ghcr.io/noobs1100/aria2-web:latest'
    if ($existing) {
        $info = (docker inspect aria2-web | ConvertFrom-Json)[0]
        if ($update) {
            docker pull $image
            if ($LASTEXITCODE) { throw 'Image pull failed' }
        } else { $image = $info.Image }
        $configMount = $info.Mounts | Where-Object Destination -eq '/config'
        if ($configMount) { $storage = if ($configMount.Type -eq 'volume') { $configMount.Name } else { $configMount.Source } }
        $mount = $info.Mounts | Where-Object Destination -eq '/downloads'
        if (!$mount) { throw 'Missing /downloads mount' }
        $defaultDir = if ($mount.Type -eq 'volume') { $mount.Name } else { $mount.Source }
        $mapping = $info.HostConfig.PortBindings.'8080/tcp'[0]
        if (!$env:AW_PORT) { $port = $mapping.HostPort }
        if (!$env:AW_BIND) { $bind = if ($mapping.HostIp) { $mapping.HostIp } else { '0.0.0.0' } }
    } elseif (!$docker -and (Test-Path "$root/config.json")) {
        $config = Get-Content "$root/config.json" -Raw | ConvertFrom-Json
        $defaultDir = $config.dir
        if (!$env:AW_BIND) { $bind = $config.listen.Split(':')[0] }
        if (!$env:AW_PORT) { $port = $config.listen.Split(':')[1] }
    }
    $password = $env:ARIA2_WEB_PASSWORD
    $dir = $env:AW_DIR
    if (!$update -and $env:AW_NONINTERACTIVE -ne '1' -and !$env:CI -and ![Console]::IsInputRedirected) {
        if (!$password) {
            $secret = Read-Host 'Admin password (blank keeps existing or generates one)' -AsSecureString
            $password = [Net.NetworkCredential]::new('', $secret).Password
        }
        if (!$dir) { $dir = Read-Host "Download folder [$defaultDir]" }
    }
    if (!$update -and $existing -and !$password -and !$dir -and !$env:AW_PORT -and !$env:AW_BIND) {
        docker update --restart unless-stopped aria2-web
        docker start aria2-web
        docker port aria2-web
        return
    }
    if (!$dir) { $dir = $defaultDir }
    if (!($existing -and $mount.Type -eq 'volume' -and $dir -eq $mount.Name)) {
        $dir = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($dir)
        $null = New-Item -ItemType Directory -Force -Path $dir
    }
    if (!$password -and $existing) {
        $password = ($info.Config.Env | Where-Object { $_ -like 'ARIA2_WEB_PASSWORD=*' }) -replace '^ARIA2_WEB_PASSWORD=', ''
    }
    if (!$password -and (Test-Path $passwordFile)) { $password = [IO.File]::ReadAllText($passwordFile) }
    if (!$password) {
        $bytes = New-Object byte[] 24
        [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
        $password = [Convert]::ToBase64String($bytes)
    }
    $backup = $null
    if ($docker) {
        $old = $env:ARIA2_WEB_PASSWORD
        if ($existing) {
            $backup = "aria2-web-previous-$PID"
            docker stop aria2-web
            if ($LASTEXITCODE) { throw 'Could not stop container' }
            docker rename aria2-web $backup
            if ($LASTEXITCODE) { docker start aria2-web; throw 'Could not back up container' }
        }
        try {
            $env:ARIA2_WEB_PASSWORD = $password
            if (!$storage) { $storage = "aria2-web-config" }
            docker run -d --name aria2-web --restart unless-stopped -e ARIA2_WEB_PASSWORD -p "${bind}:${port}:8080" -v "${dir}:/downloads" -v "${storage}:/config" $image
            if ($LASTEXITCODE) { throw 'Docker run failed' }
        } catch {
            if ($backup) { docker rm -f aria2-web; docker rename $backup aria2-web; docker start aria2-web }
            throw
        } finally { $env:ARIA2_WEB_PASSWORD = $old }
    } else {
        [IO.File]::WriteAllText($passwordFile, $password)
        function Get-VerifiedFile($url, $file, $hash) {
            Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $file
            if ((Get-FileHash $file -Algorithm SHA256).Hash -ne $hash) { throw "Checksum failed for $file" }
        }
        $zip = Join-Path $root 'aria2.zip'
        $exe = Join-Path $root 'aria2-web.exe'
        $base = 'https://github.com/noobs1100/aria2-web/releases/latest/download'
        Invoke-WebRequest -UseBasicParsing -Uri "$base/SHA256SUMS" -OutFile "$root/SHA256SUMS"
        $line = Get-Content "$root/SHA256SUMS" | Where-Object { $_.EndsWith('  aria2-web-windows-amd64.exe') }
        if (!$line) { throw 'Missing Windows release checksum' }
        Get-VerifiedFile "$base/aria2-web-windows-amd64.exe" "$exe.new" $line.Substring(0,64)
        Get-VerifiedFile 'https://github.com/aria2/aria2/releases/download/release-1.37.0/aria2-1.37.0-win-64bit-build1.zip' $zip '67d015301eef0b612191212d564c5bb0a14b5b9c4796b76454276a4d28d9b288'
        $task = 'aria2-web'
        if (Get-ScheduledTask -TaskName $task -ErrorAction SilentlyContinue) {
            Stop-ScheduledTask -TaskName $task
            Start-Sleep 3
            Get-Process -Name aria2-web,aria2c -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exe -or $_.Path -like "$root\runtime\*" } | Stop-Process -Force
            Start-Sleep 1
        }
        Expand-Archive -Path $zip -DestinationPath "$root/runtime" -Force
        $aria = Get-ChildItem "$root/runtime" -Filter aria2c.exe -Recurse | Select-Object -First 1
        if (!$aria) { throw 'aria2c.exe missing from archive' }
        Move-Item "$exe.new" $exe -Force
        @{dir=$dir; listen="${bind}:$port"; bin=$aria.DirectoryName} | ConvertTo-Json | Set-Content "$root/config.json" -Encoding UTF8
        @'
$ErrorActionPreference = 'Stop'
$config = Get-Content "$PSScriptRoot/config.json" -Raw | ConvertFrom-Json
$env:ARIA2_WEB_CONFIG = "$PSScriptRoot/state"
$env:Path = $config.bin + ';' + $env:Path
$env:ARIA2_WEB_PASSWORD = [IO.File]::ReadAllText("$PSScriptRoot/password")
$arguments = '-listen ' + $config.listen + ' -dir "' + $config.dir + '"'
$process = Start-Process -FilePath "$PSScriptRoot/aria2-web.exe" -ArgumentList $arguments -WindowStyle Hidden -RedirectStandardError "$PSScriptRoot/service.log" -RedirectStandardOutput "$PSScriptRoot/aria2.log" -Wait -PassThru
exit $process.ExitCode
'@ | Set-Content "$root/run.ps1" -Encoding UTF8
        $user = [Security.Principal.WindowsIdentity]::GetCurrent().Name
        $action = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument ('-NoProfile -NonInteractive -WindowStyle Hidden -ExecutionPolicy Bypass -File "' + $root + '\run.ps1"')
        $trigger = New-ScheduledTaskTrigger -AtLogOn -User $user
        $settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -RestartCount 10 -RestartInterval (New-TimeSpan -Minutes 1) -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
        $logon = if ([Environment]::UserInteractive) { 'Interactive' } else { 'S4U' }
        $principal = New-ScheduledTaskPrincipal -UserId $user -LogonType $logon
        Register-ScheduledTask -TaskName $task -Action $action -Trigger $trigger -Settings $settings -Principal $principal -Force | Out-Null
        Start-ScheduledTask -TaskName $task
    }
    $token = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes("admin:$password"))
    for ($i=0; $i -lt 10; $i++) {
        Start-Sleep 1
        try {
            $null = Invoke-RestMethod -Uri "http://127.0.0.1:$port/ui" -Method Post -Headers @{Authorization="Basic $token";'X-Aria-Web'='1'} -Body '{"action":"list"}' -ContentType 'application/json' -TimeoutSec 3
            if ($docker) { [IO.File]::WriteAllText($passwordFile, $password) }
            if ($backup) { docker rm $backup }
            Write-Host "Ready at http://localhost:$port - admin password saved in $passwordFile"
            return
        } catch { if ($i -eq 9) {
            if ($backup) { docker rm -f aria2-web; docker rename $backup aria2-web; docker start aria2-web }
            throw "Startup failed. Check Task Scheduler and $root/service.log or docker logs aria2-web. $_" } }
    }
}
