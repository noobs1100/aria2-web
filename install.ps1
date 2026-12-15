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
    $docker = $false
    if ($env:AW_MODE -ne 'windows' -and (Get-Command docker -ErrorAction SilentlyContinue)) {
        $docker = (docker info --format '{{.OSType}}' 2>$null) -eq 'linux'
    }
    if ($docker -and (docker ps -a --filter 'name=^/aria2-web$' --format '{{.Names}}') -eq 'aria2-web') {
        docker update --restart unless-stopped aria2-web
        docker start aria2-web
        if ($LASTEXITCODE) { throw 'Unable to start existing container' }
        docker port aria2-web
        return
    }
    $password = $env:ARIA2_WEB_PASSWORD
    if (!$password -and (Test-Path $passwordFile)) { $password = [IO.File]::ReadAllText($passwordFile) }
    if (!$password) {
        $bytes = New-Object byte[] 24
        [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
        $password = [Convert]::ToBase64String($bytes)
    }
    [IO.File]::WriteAllText($passwordFile, $password)
    if ($docker) {
        $mount = if ($env:AW_DIR) { $env:AW_DIR } else { 'aria2-data' }
        $old = $env:ARIA2_WEB_PASSWORD
        try {
            $env:ARIA2_WEB_PASSWORD = $password
            docker run -d --name aria2-web --restart unless-stopped -e ARIA2_WEB_PASSWORD -p "${bind}:${port}:8080" -v "${mount}:/downloads" ghcr.io/noobs1100/aria2-web:v1.0.2
            if ($LASTEXITCODE) { throw 'Docker run failed' }
        } finally { $env:ARIA2_WEB_PASSWORD = $old }
    } else {
        function Get-VerifiedFile($url, $file, $hash) {
            Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $file
            if ((Get-FileHash $file -Algorithm SHA256).Hash -ne $hash) { throw "Checksum failed for $file" }
        }
        $zip = Join-Path $root 'aria2.zip'
        $exe = Join-Path $root 'aria2-web.exe'
        Get-VerifiedFile 'https://github.com/noobs1100/aria2-web/releases/download/v1.0.2/aria2-web-windows-amd64.exe' "$exe.new" 'ee1e2b09943f8f2a75c9c072edf392a2e79a1ee872039586d52c24b2814ae352'
        Get-VerifiedFile 'https://github.com/aria2/aria2/releases/download/release-1.37.0/aria2-1.37.0-win-64bit-build1.zip' $zip '67d015301eef0b612191212d564c5bb0a14b5b9c4796b76454276a4d28d9b288'
        Expand-Archive -Path $zip -DestinationPath "$root/runtime" -Force
        $aria = Get-ChildItem "$root/runtime" -Filter aria2c.exe -Recurse | Select-Object -First 1
        if (!$aria) { throw 'aria2c.exe missing from archive' }
        $task = 'aria2-web'
        if (Get-ScheduledTask -TaskName $task -ErrorAction SilentlyContinue) {
            Stop-ScheduledTask -TaskName $task
            Start-Sleep 3
        }
        Move-Item "$exe.new" $exe -Force
        $dir = if ($env:AW_DIR) { $env:AW_DIR } else { Join-Path $HOME 'Downloads\aria2-web' }
        @{dir=$dir; listen="${bind}:$port"; bin=$aria.DirectoryName} | ConvertTo-Json | Set-Content "$root/config.json" -Encoding UTF8
        @'
$ErrorActionPreference = 'Stop'
$config = Get-Content "$PSScriptRoot/config.json" -Raw | ConvertFrom-Json
$env:Path = $config.bin + ';' + $env:Path
$env:ARIA2_WEB_PASSWORD = [IO.File]::ReadAllText("$PSScriptRoot/password")
& "$PSScriptRoot/aria2-web.exe" -listen $config.listen -dir $config.dir *> "$PSScriptRoot/service.log"
exit $LASTEXITCODE
'@ | Set-Content "$root/run.ps1" -Encoding UTF8
        $user = [Security.Principal.WindowsIdentity]::GetCurrent().Name
        $action = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument ('-NoProfile -NonInteractive -WindowStyle Hidden -ExecutionPolicy Bypass -File "' + $root + '\run.ps1"')
        $trigger = New-ScheduledTaskTrigger -AtLogOn -User $user
        $settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -RestartCount 10 -RestartInterval (New-TimeSpan -Minutes 1) -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
        Register-ScheduledTask -TaskName $task -Action $action -Trigger $trigger -Settings $settings -User $user -Force | Out-Null
        Start-ScheduledTask -TaskName $task
    }
    $token = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes("admin:$password"))
    for ($i=0; $i -lt 30; $i++) {
        Start-Sleep 1
        try {
            $null = Invoke-RestMethod -Uri "http://127.0.0.1:$port/ui" -Method Post -Headers @{Authorization="Basic $token";'X-Aria-Web'='1'} -Body '{"action":"list"}' -ContentType 'application/json' -TimeoutSec 3
            Write-Host "Ready at http://localhost:$port - admin password saved in $passwordFile"
            return
        } catch { if ($i -eq 29) { throw "Startup failed. Check Task Scheduler and $root/service.log or docker logs aria2-web. $_" } }
    }
}
