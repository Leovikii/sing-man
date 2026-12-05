param(
    [Parameter(Mandatory)][string]$Installer,
    [string]$UpgradeInstaller,
    [ValidatePattern('^[A-Za-z0-9 ]+$')][string]$RegistrationName = 'Sing Man',
    [switch]$TestInteractive,
    [switch]$TestRunningHandoff
)

$ErrorActionPreference = 'Stop'
$parent = if ($env:RUNNER_TEMP) { $env:RUNNER_TEMP } else { [IO.Path]::GetTempPath() }
$qaRoot = Join-Path $parent ('sing-man-install-' + [Guid]::NewGuid().ToString('N'))
$installDir = Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) "Programs/$RegistrationName"
$alternateDir = Join-Path $qaRoot 'Alternate'
$uninstallKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\$RegistrationName"
$runKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
$app = Join-Path $installDir 'sing-man.exe'
$uninstaller = Join-Path $installDir 'Uninstall.exe'
$startup = Get-Item -LiteralPath $runKey -ErrorAction SilentlyContinue
if ((Test-Path -LiteralPath $installDir) -or (Test-Path -LiteralPath $uninstallKey) -or
    ($startup -and $null -ne $startup.GetValue($RegistrationName))) {
    throw 'The Windows installation check requires a user account without an existing Sing Man installation.'
}

function Invoke-CheckedProcess([string]$Exe, [string]$Arguments) {
    $options = @{ FilePath = $Exe; PassThru = $true; WindowStyle = 'Hidden' }
    if ($Arguments) { $options.ArgumentList = $Arguments }
    $process = Start-Process @options
    if (!$process.WaitForExit(160000)) { throw "Timed out: $Exe" }
    if ($process.ExitCode -ne 0) { throw "$Exe exited with code $($process.ExitCode)." }
}

function Confirm-BinaryVersion([string]$Expected) {
    $versionOutput = Join-Path $qaRoot 'version.txt'
    $process = Start-Process -FilePath $app -ArgumentList 'version' -RedirectStandardOutput $versionOutput -PassThru -WindowStyle Hidden
    if (!$process.WaitForExit(10000) -or $process.ExitCode -ne 0 -or
        (Get-Content -LiteralPath $versionOutput -Raw).Trim() -ne "Sing Man $Expected") {
        throw 'The installed binary version did not match the installer.'
    }
}

$previousAppData = $env:LOCALAPPDATA
$priorData = Join-Path $qaRoot 'Browser Data'
$profile = Join-Path $priorData 'Sing Man/profile-qa.txt'
$oldProcess = $null
try {
    $env:LOCALAPPDATA = $priorData
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $profile) | Out-Null
    Set-Content -LiteralPath $profile -Value 'fixture'

    $first = (Resolve-Path -LiteralPath $Installer).Path
    if ($TestInteractive) {
        Invoke-CheckedProcess $first ''
        $deadline = [DateTime]::UtcNow.AddSeconds(10)
        do {
            $oldProcess = Get-Process -Name 'sing-man' -ErrorAction SilentlyContinue |
                Where-Object Path -eq $app | Select-Object -First 1
            if (!$oldProcess) { Start-Sleep -Milliseconds 250 }
        } until ($oldProcess -or [DateTime]::UtcNow -ge $deadline)
        if (!$oldProcess) { throw 'The interactive installer did not launch Sing Man.' }
    } else {
        Invoke-CheckedProcess $first '/S'
    }
    if (!(Test-Path -LiteralPath $app) -or !(Test-Path -LiteralPath $uninstaller)) {
        throw 'Sing Man or its uninstaller is missing.'
    }
    Invoke-CheckedProcess $app '--verify-install'
    $initialVersion = Get-ItemPropertyValue -LiteralPath $uninstallKey -Name DisplayVersion
    Confirm-BinaryVersion $initialVersion

    if ($TestRunningHandoff -and !$oldProcess) {
        $oldProcess = Start-Process -FilePath $app -PassThru -WindowStyle Hidden
        Start-Sleep -Seconds 2
        if ($oldProcess.HasExited) { throw 'The installed GUI did not stay running.' }
    }
    $next = if ($UpgradeInstaller) { $UpgradeInstaller } else { $Installer }
    Invoke-CheckedProcess (Resolve-Path -LiteralPath $next).Path "/S /D=$alternateDir"
    if (Test-Path -LiteralPath $alternateDir) { throw 'Setup accepted an alternate install directory.' }
    if ($oldProcess -and !$oldProcess.WaitForExit(10000)) { throw 'Upgrade left the preceding application running.' }
    Invoke-CheckedProcess $app '--verify-install'
    $nextVersion = Get-ItemPropertyValue -LiteralPath $uninstallKey -Name DisplayVersion
    Confirm-BinaryVersion $nextVersion
    if ($UpgradeInstaller -and $nextVersion -eq $initialVersion) { throw 'Upgrade did not change the version.' }
    if ((Get-Content -LiteralPath $profile -Raw).Trim() -ne 'fixture') { throw 'Upgrade changed the profile data.' }

    Invoke-CheckedProcess $uninstaller '/S'
    $deadline = [DateTime]::UtcNow.AddSeconds(20)
    while (((Test-Path -LiteralPath $app) -or (Test-Path -LiteralPath $uninstallKey)) -and [DateTime]::UtcNow -lt $deadline) {
        Start-Sleep -Milliseconds 250
    }
    if ((Test-Path -LiteralPath $app) -or (Test-Path -LiteralPath $uninstallKey) -or !(Test-Path -LiteralPath $profile)) {
        throw 'Silent uninstall left installer registration or removed user data.'
    }
    Write-Output "Verified NSIS install, replacement ($initialVersion -> $nextVersion), data retention and silent uninstall."
} finally {
    if (Test-Path -LiteralPath $uninstaller) { Invoke-CheckedProcess $uninstaller '/S' }
    $env:LOCALAPPDATA = $previousAppData
}
