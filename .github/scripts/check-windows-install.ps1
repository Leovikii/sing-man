param([Parameter(Mandatory)][string]$Installer)

$ErrorActionPreference = 'Stop'
$installDir = Join-Path $env:RUNNER_TEMP 'sing-man-install-test'
$protocol = 'HKCU:\Software\Classes\sing-man-notification'
$commandKey = Join-Path $protocol 'shell\open\command'
$app = Join-Path $installDir 'sing-man.exe'
$downloader = Join-Path $installDir 'sing-man-core-fetch.exe'
$coreArchive = Join-Path $env:RUNNER_TEMP ('sing-man-qa-' + [Guid]::NewGuid() + '.zip')
$uninstaller = Join-Path $installDir 'uninstall.exe'
if ((Test-Path -LiteralPath $protocol) -or (Test-Path -LiteralPath $installDir)) {
    throw 'The Windows install test requires a clean runner.'
}

$process = Start-Process -FilePath (Resolve-Path -LiteralPath $Installer).Path -ArgumentList @('/S', "/D=$installDir") -PassThru -WindowStyle Hidden
if (!$process.WaitForExit(120000) -or $process.ExitCode -ne 0) {
    throw 'Silent NSIS installation failed.'
}
try {
    if (!(Test-Path -LiteralPath $app) -or !(Test-Path -LiteralPath $uninstaller) -or !(Test-Path -LiteralPath $downloader)) {
        throw 'Sing Man, its kernel downloader or its uninstaller is missing.'
    }
    $reply = @{ path = $coreArchive; preview = $false } | ConvertTo-Json -Compress | & $downloader | ForEach-Object { ConvertFrom-Json $_ }
    $asset = ($reply | Where-Object asset | Select-Object -Last 1).asset
    if ($LASTEXITCODE -ne 0 -or !$asset -or !(Test-Path -LiteralPath $coreArchive)) {
        throw 'The installed downloader failed to fetch the stable Windows core.'
    }
    if ((Get-Item -LiteralPath $coreArchive).Length -ne $asset.size -or
        (Get-FileHash -LiteralPath $coreArchive -Algorithm SHA256).Hash -ne $asset.sha256) {
        throw 'The downloaded Windows core does not match its release metadata.'
    }
    $command = (Get-Item -LiteralPath $commandKey).GetValue('')
    if ($command -ne ('"{0}" "%1"' -f $app)) { throw 'Unexpected notification protocol command.' }
    # Installation launches the app. On this fresh runner it has no profile or core.
    $deadline = [DateTime]::UtcNow.AddSeconds(20)
    do {
        $installedProcess = @(Get-Process -Name sing-man -ErrorAction SilentlyContinue | Where-Object Path -EQ $app)
        if ($installedProcess.Count) { break }
        Start-Sleep -Milliseconds 250
    } while ([DateTime]::UtcNow -lt $deadline)
    if ($installedProcess.Count -ne 1) { throw 'Expected the installed application to launch once.' }
    $installedProcess[0] | Stop-Process
    if (!$installedProcess[0].WaitForExit(10000)) { throw 'The installed application did not exit.' }
} finally {
    if (Test-Path -LiteralPath $coreArchive) { Remove-Item -LiteralPath $coreArchive }
    if (Test-Path -LiteralPath $uninstaller) {
        $process = Start-Process -FilePath $uninstaller -ArgumentList '/S' -PassThru -WindowStyle Hidden
        if (!$process.WaitForExit(120000) -or $process.ExitCode -ne 0) {
            throw 'Silent NSIS uninstall failed.'
        }
    }
}
for ($attempt = 0; $attempt -lt 30; $attempt++) {
    if (!(Test-Path -LiteralPath $app) -and !(Test-Path -LiteralPath $protocol)) { exit 0 }
    Start-Sleep -Seconds 1
}
throw "Uninstall left application=$(Test-Path -LiteralPath $app), protocol=$(Test-Path -LiteralPath $protocol)."
