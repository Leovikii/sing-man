param(
    [Parameter(Mandatory)][string]$Installer,
    [string]$UpgradeInstaller,
    [string]$ReinstallFrom,
    [ValidatePattern('^[A-Za-z0-9 ]+$')][string]$RegistrationName = 'Sing Man',
    [switch]$TestInteractive,
    [switch]$TestRunningHandoff,
    [switch]$TestRegisteredUpgrade,
    [switch]$TestUninstallFallback
)

$ErrorActionPreference = 'Stop'
$parent = if ($env:RUNNER_TEMP) { $env:RUNNER_TEMP } else { [IO.Path]::GetTempPath() }
$qaRoot = Join-Path $parent ('sing-man-install-' + [Guid]::NewGuid().ToString('N'))
$localAppData = [Environment]::GetFolderPath('LocalApplicationData')
$installDir = Join-Path $localAppData "Programs/$RegistrationName"
$dataDir = Join-Path $localAppData $RegistrationName
$alternateDir = Join-Path $qaRoot 'Alternate Folder'
$uninstallKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\$RegistrationName"
$runKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
$approvedKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run'
$app = Join-Path $installDir 'sing-man.exe'
$uninstaller = Join-Path $installDir 'Uninstall.exe'
$startup = Get-Item -LiteralPath $runKey -ErrorAction SilentlyContinue
if ((Test-Path -LiteralPath $installDir) -or (Test-Path -LiteralPath $dataDir) -or (Test-Path -LiteralPath $uninstallKey) -or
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
$profile = Join-Path $dataDir 'profile-qa.txt'
$oldProcess = $null
try {
    $env:LOCALAPPDATA = $priorData
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $profile) | Out-Null
    Set-Content -LiteralPath $profile -Value 'fixture'

    $first = (Resolve-Path -LiteralPath $Installer).Path
    if ($ReinstallFrom) {
        $old = (Resolve-Path -LiteralPath $ReinstallFrom).Path
        Invoke-CheckedProcess $old '/S'
        $oldVersion = Get-ItemPropertyValue -LiteralPath $uninstallKey -Name DisplayVersion
        Confirm-BinaryVersion $oldVersion
        Invoke-CheckedProcess $uninstaller '/S'
        $deadline = [DateTime]::UtcNow.AddSeconds(20)
        while (((Test-Path -LiteralPath $installDir) -or (Test-Path -LiteralPath $uninstallKey) -or
            (Test-Path -LiteralPath $dataDir)) -and [DateTime]::UtcNow -lt $deadline) {
            Start-Sleep -Milliseconds 250
        }
        if ((Test-Path -LiteralPath $installDir) -or (Test-Path -LiteralPath $uninstallKey) -or (Test-Path -LiteralPath $dataDir)) {
            throw 'The previous installation left program files, registration or application data.'
        }
        Write-Output "Completely uninstalled $oldVersion before installing the new version."
    }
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
    if ($ReinstallFrom) {
        if ($oldVersion -eq $initialVersion -or (Test-Path -LiteralPath $profile)) {
            throw 'Reinstall did not start clean with the new version.'
        }
        New-Item -ItemType Directory -Force -Path (Split-Path -Parent $profile) | Out-Null
        Set-Content -LiteralPath $profile -Value 'fixture'
        Write-Output "Verified clean installation of $initialVersion after uninstalling $oldVersion."
    }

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

    if ($TestRegisteredUpgrade) {
        $registered = Get-ItemPropertyValue -LiteralPath $uninstallKey -Name InstallLocation
        if ([IO.Path]::GetFullPath($registered) -ne [IO.Path]::GetFullPath($installDir) -or
            [IO.Path]::GetDirectoryName([IO.Path]::GetFullPath($alternateDir)) -ne [IO.Path]::GetFullPath($qaRoot)) {
            throw 'Unexpected test installation paths.'
        }
        Move-Item -LiteralPath $installDir -Destination $alternateDir
        $installDir = $alternateDir
        $app = Join-Path $installDir 'sing-man.exe'
        $uninstaller = Join-Path $installDir 'Uninstall.exe'
        Set-ItemProperty -LiteralPath $uninstallKey -Name InstallLocation -Value "$installDir\"
        $setup = (Resolve-Path -LiteralPath $next).Path
        $invalid = Start-Process -FilePath $setup -ArgumentList "/S /UPDATE /D=$qaRoot" -PassThru -WindowStyle Hidden
        if (!$invalid.WaitForExit(15000) -or $invalid.ExitCode -eq 0) { throw 'Update accepted an unregistered installation path.' }
        Invoke-CheckedProcess $setup "/S /UPDATE /D=$installDir"
        Confirm-BinaryVersion $nextVersion
        if ((Get-ItemPropertyValue -LiteralPath $uninstallKey -Name InstallLocation) -ne $installDir -or
            (Get-Content -LiteralPath $profile -Raw).Trim() -ne 'fixture') {
            throw 'Registered in-place update changed the installation path or profile.'
        }
    }

    if (!(Test-Path -LiteralPath $runKey)) { New-Item -Path $runKey | Out-Null }
    if (!(Test-Path -LiteralPath $approvedKey)) { New-Item -Path $approvedKey -Force | Out-Null }
    Set-ItemProperty -LiteralPath $runKey -Name $RegistrationName -Value ('"' + $app + '" --autostart')
    New-ItemProperty -LiteralPath $approvedKey -Name $RegistrationName -PropertyType Binary -Value ([byte[]](2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)) -Force | Out-Null
    # Run NSIS from a temporary copy so WaitForExit observes the actual uninstall.
    $qaUninstaller = Join-Path $qaRoot 'uninstall-check.exe'
    Copy-Item -LiteralPath $uninstaller -Destination $qaUninstaller
    $uninstallArgs = "/S _?=$installDir"
    $locked = [IO.File]::Open($profile, [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::Read)
    try {
        $attempt = Start-Process -FilePath $qaUninstaller -ArgumentList $uninstallArgs -WindowStyle Hidden -PassThru
        if (!$attempt.WaitForExit(30000)) { throw 'Timed out while attempting to uninstall with locked data.' }
        if ($attempt.ExitCode -eq 0 -or !(Test-Path -LiteralPath $app) -or !(Test-Path -LiteralPath $profile) -or !(Test-Path -LiteralPath $uninstallKey)) {
            throw 'Locked application data did not stop uninstall with a retryable failure.'
        }
    } finally {
        $locked.Dispose()
    }
    $binaryLock = $null
    if ($TestUninstallFallback) {
        Move-Item -LiteralPath $app -Destination "$app.old"
        $binaryLock = [IO.File]::Open("$app.old", [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::Read)
    }
    try {
        $locked = [IO.File]::Open($profile, [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::Read)
        try {
            $attempt = Start-Process -FilePath $qaUninstaller -ArgumentList $uninstallArgs -WindowStyle Hidden -PassThru
            Start-Sleep -Milliseconds 1200
            if ($attempt.HasExited) { throw 'Uninstall did not wait for temporarily locked data.' }
        } finally {
            $locked.Dispose()
        }
        if ($binaryLock) {
            Start-Sleep -Milliseconds 600
            if ($attempt.HasExited) { throw 'Uninstall did not wait for the locked fallback executable.' }
        }
    } finally {
        if ($binaryLock) { $binaryLock.Dispose() }
    }
    if (!$attempt.WaitForExit(30000) -or $attempt.ExitCode -ne 0) { throw 'Uninstall did not recover after the file lock was released.' }
    $deadline = [DateTime]::UtcNow.AddSeconds(20)
    while (((Test-Path -LiteralPath $installDir) -or (Test-Path -LiteralPath $uninstallKey) -or
        (Test-Path -LiteralPath $dataDir)) -and [DateTime]::UtcNow -lt $deadline) {
        Start-Sleep -Milliseconds 250
    }
    if ((Test-Path -LiteralPath $installDir) -or (Test-Path -LiteralPath $uninstallKey) -or (Test-Path -LiteralPath $dataDir)) {
        throw 'Silent uninstall left the installation directory, registration or application data.'
    }
    if ($null -ne (Get-Item -LiteralPath $runKey).GetValue($RegistrationName)) { throw 'Silent uninstall left startup registration.' }
    if ($null -ne (Get-Item -LiteralPath $approvedKey).GetValue($RegistrationName)) { throw 'Silent uninstall left startup approval.' }
    Write-Output "Verified NSIS install, replacement ($initialVersion -> $nextVersion), data retention during upgrade and full silent uninstall."
} finally {
    if (Test-Path -LiteralPath $uninstaller) { Invoke-CheckedProcess $uninstaller '/S' }
    $env:LOCALAPPDATA = $previousAppData
}
