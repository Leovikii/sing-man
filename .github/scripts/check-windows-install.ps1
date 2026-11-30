param([Parameter(Mandatory)][string]$Installer)

$ErrorActionPreference = 'Stop'
$installDir = Join-Path $env:RUNNER_TEMP 'sing-man-install-test'
$protocol = 'HKCU:\Software\Classes\sing-man-notification'
$commandKey = Join-Path $protocol 'shell\open\command'
$app = Join-Path $installDir 'sing-man.exe'
$uninstaller = Join-Path $installDir 'uninstall.exe'
if ((Test-Path -LiteralPath $protocol) -or (Test-Path -LiteralPath $installDir)) {
    throw 'The Windows install test requires a clean runner.'
}

$process = Start-Process -FilePath (Resolve-Path -LiteralPath $Installer).Path -ArgumentList @('/S', "/D=$installDir") -PassThru -WindowStyle Hidden
if (!$process.WaitForExit(120000) -or $process.ExitCode -ne 0) {
    throw 'Silent NSIS installation failed.'
}
try {
    if (!(Test-Path -LiteralPath $app) -or !(Test-Path -LiteralPath $uninstaller)) {
        throw 'Sing Man or its uninstaller is missing.'
    }
    $command = (Get-Item -LiteralPath $commandKey).GetValue('')
    if ($command -ne ('"{0}" "%1"' -f $app)) { throw 'Unexpected notification protocol command.' }
} finally {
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
throw 'Uninstall left the application or notification protocol registered.'
