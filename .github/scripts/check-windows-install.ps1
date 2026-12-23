param(
    [Parameter(Mandatory)][string]$Installer,
    [string]$UpgradeInstaller,
    [switch]$TestInteractive,
    [switch]$TestRunningHandoff,
    [switch]$TestRegisteredUpgrade,
    [switch]$TestUninstallFallback,
    [string]$CleanupTestInstaller
)

$ErrorActionPreference = 'Stop'
$principal = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
if (!$principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw 'Run the installation check as administrator on a disposable Windows installation.'
}

$temporary = [IO.Path]::GetFullPath([IO.Path]::GetTempPath()).TrimEnd('\')
$qaRoot = Join-Path $temporary ('sing-man-install-' + [Guid]::NewGuid().ToString('N'))
$installDir = Join-Path $env:ProgramFiles 'Sing Man'
$managedDir = Join-Path $env:ProgramData 'Sing Man'
$localAppData = [Environment]::GetFolderPath('LocalApplicationData')
$dataDir = Join-Path $localAppData 'Sing Man'
$uninstallKey = 'HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\Sing Man'
$serviceKey = 'HKLM:\SYSTEM\CurrentControlSet\Services\sing-man-service'
$shortcut = Join-Path ([Environment]::GetFolderPath('CommonPrograms')) 'Sing Man.lnk'
$runKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
$approvedKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run'
$tileKey = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Start\TileProperties\W~{6D809377-6AF0-444B-8957-A3773F02200E}\Sing Man\sing-man.exe'
$app = Join-Path $installDir 'sing-man.exe'
$service = Join-Path $installDir 'sing-man-service.exe'
$uninstaller = Join-Path $installDir 'Uninstall.exe'
foreach ($item in @($installDir, $managedDir, $dataDir, $uninstallKey, $serviceKey, $shortcut)) {
    if (Test-Path -LiteralPath $item) { throw "The installation check requires a clean system. Found $item" }
}

function Invoke-SetupProcess([string]$Exe, [string]$Arguments, [int]$ExpectedExit = 0) {
    $stderr = Join-Path $qaRoot 'process-error.txt'
    $stdout = Join-Path $qaRoot 'process-output.txt'
    $options = @{ FilePath = $Exe; PassThru = $true; WindowStyle = 'Hidden'; RedirectStandardError = $stderr; RedirectStandardOutput = $stdout }
    if ($Arguments) { $options.ArgumentList = $Arguments }
    $process = Start-Process @options
    $null = $process.Handle
    if (!$process.WaitForExit(300000)) { throw "Timed out: $Exe" }
    if ($process.ExitCode -ne $ExpectedExit) {
        $detail = (([IO.File]::ReadAllText($stderr) + "`n" + [IO.File]::ReadAllText($stdout)).Trim())
        throw "$Exe $Arguments exited with code $($process.ExitCode), expected $ExpectedExit. $detail"
    }
}

function Confirm-Version($binary, $version) {
    $info = [Diagnostics.FileVersionInfo]::GetVersionInfo($binary)
    $core, $stage = $version.Split('-')
    $revision = if ($stage) { $stage.Split('.')[1] } else { 0 }
    $expected = [version]"$core.$revision"
    if ($info.ProductName -cne 'Sing Man' -or $info.ProductVersion -cne $version -or $info.FileVersion -cne $version -or
        $info.ProductVersionRaw -ne $expected -or $info.FileVersionRaw -ne $expected -or $info.IsPreRelease -ne [bool]$stage) {
        throw "Expected $version metadata in $binary."
    }
}

function Confirm-Installation([switch]$ExpectBackups) {
    $installedVersion = Get-ItemPropertyValue -LiteralPath $uninstallKey -Name DisplayVersion
    if ((Get-ItemPropertyValue -LiteralPath $uninstallKey -Name InstallLocation) -ne $installDir) {
        throw 'Setup did not use the protected installation location.'
    }
    Invoke-SetupProcess $app '--verify-install'
    if (Test-Path -LiteralPath "$uninstaller.new") { throw "Setup left $uninstaller.new." }
    foreach ($binary in @($app, $service)) {
        if (Test-Path -LiteralPath "$binary.new") { throw "Setup left $binary.new." }
        if ((Test-Path -LiteralPath "$binary.old" -PathType Leaf) -ne $ExpectBackups.IsPresent) {
            throw "Unexpected backup state for $binary."
        }
        $versionInfo = [Diagnostics.FileVersionInfo]::GetVersionInfo($binary)
        if ($versionInfo.ProductVersion -ne $installedVersion -or $versionInfo.ProductName -ne 'Sing Man') {
            throw "Missing or incorrect version metadata in $binary."
        }
    }
    $registered = Get-ItemProperty -LiteralPath $serviceKey
    if ($registered.Start -ne 3 -or $registered.ObjectName -ne 'LocalSystem' -or
        $registered.ImagePath.Trim('"') -ne $service -or (Get-Service 'sing-man-service').Status -ne 'Stopped') {
        throw 'Kernel service registration is invalid or the service was started during installation.'
    }
    if (!(Test-Path -LiteralPath $managedDir)) { throw 'The protected data directory is missing.' }
    if (!(Test-Path -LiteralPath $shortcut -PathType Leaf)) { throw 'The all-users Start menu shortcut is missing.' }
    return $installedVersion
}

function Get-GUI {
    Get-Process -Name 'sing-man' -ErrorAction SilentlyContinue | Where-Object Path -eq $app | Select-Object -First 1
}

if ($TestInteractive -or $TestRunningHandoff -or $TestRegisteredUpgrade) {
    Add-Type @'
using System;
using System.ComponentModel;
using System.Runtime.InteropServices;

public static class SingManTokenCheck {
    [DllImport("kernel32.dll", SetLastError = true)]
    static extern IntPtr OpenProcess(uint access, bool inherit, int process);
    [DllImport("kernel32.dll")]
    static extern bool CloseHandle(IntPtr handle);
    [DllImport("advapi32.dll", SetLastError = true)]
    static extern bool OpenProcessToken(IntPtr process, uint access, out IntPtr token);
    [DllImport("advapi32.dll", SetLastError = true)]
    static extern bool GetTokenInformation(IntPtr token, uint type, IntPtr buffer, uint size, out uint needed);
    [DllImport("advapi32.dll")]
    static extern IntPtr GetSidSubAuthorityCount(IntPtr sid);
    [DllImport("advapi32.dll")]
    static extern IntPtr GetSidSubAuthority(IntPtr sid, uint index);

    public static int Integrity(int processId) {
        IntPtr process = OpenProcess(0x1000, false, processId);
        if (process == IntPtr.Zero) throw new Win32Exception();
        IntPtr token = IntPtr.Zero;
        IntPtr buffer = IntPtr.Zero;
        try {
            if (!OpenProcessToken(process, 8, out token)) throw new Win32Exception();
            uint needed;
            GetTokenInformation(token, 25, IntPtr.Zero, 0, out needed);
            if (needed == 0) throw new Win32Exception();
            buffer = Marshal.AllocHGlobal((int)needed);
            if (!GetTokenInformation(token, 25, buffer, needed, out needed)) throw new Win32Exception();
            IntPtr sid = Marshal.ReadIntPtr(buffer);
            int count = Marshal.ReadByte(GetSidSubAuthorityCount(sid));
            return Marshal.ReadInt32(GetSidSubAuthority(sid, (uint)(count - 1)));
        } finally {
            if (buffer != IntPtr.Zero) Marshal.FreeHGlobal(buffer);
            if (token != IntPtr.Zero) CloseHandle(token);
            CloseHandle(process);
        }
    }
}
'@
}

function Confirm-GUI {
    $deadline = [DateTime]::UtcNow.AddSeconds(10)
    do {
        $gui = Get-GUI
        if (!$gui) { Start-Sleep -Milliseconds 250 }
    } until ($gui -or [DateTime]::UtcNow -ge $deadline)
    if (!$gui) { throw 'Setup did not start the desktop application.' }
    $integrity = [SingManTokenCheck]::Integrity($gui.Id)
    $shell = Get-Process -Name explorer -ErrorAction SilentlyContinue |
        Where-Object SessionId -eq $gui.SessionId | Select-Object -First 1
    $required = if ($shell -and [SingManTokenCheck]::Integrity($shell.Id) -ge 0x3000) { 0x3000 } else { 0x2000 }
    if ($integrity -lt $required -or $integrity -ge ($required + 0x1000)) {
        throw ('The GUI integrity 0x{0:X} does not match the desktop integrity band 0x{1:X}.' -f $integrity, $required)
    }
}

New-Item -ItemType Directory -Path $qaRoot | Out-Null
$profile = Join-Path $dataDir 'profile-qa.txt'
$qaUninstaller = Join-Path $qaRoot 'uninstall-check.exe'
$testFailed = $false
try {
    $first = (Resolve-Path -LiteralPath $Installer).Path
    if ($TestInteractive) { Invoke-SetupProcess $first '' } else { Invoke-SetupProcess $first '/S' }
    $initialVersion = Confirm-Installation
    $target = (Get-Content -Raw -LiteralPath "$PSScriptRoot/../../VERSION").Trim()
    if ($UpgradeInstaller -and [semver]$initialVersion -ge [semver]$target) { throw 'Upgrade must advance the version.' }
    if (!$UpgradeInstaller -and $initialVersion -cne $target) { throw 'Incorrect initial version.' }
    if ($TestInteractive) { Confirm-GUI }
    if ($TestRunningHandoff -and !(Get-GUI)) {
        Invoke-SetupProcess $service '--desktop-launch'
        Confirm-GUI
    }
    $preceding = Get-GUI
    New-Item -ItemType Directory -Force -Path $dataDir | Out-Null
    Set-Content -LiteralPath $profile -Value 'fixture'
    $coreMarker = Join-Path $managedDir 'upgrade-qa.txt'
    Set-Content -LiteralPath $coreMarker -Value 'kernel-data-fixture'

    $next = if ($UpgradeInstaller) { (Resolve-Path -LiteralPath $UpgradeInstaller).Path } else { $first }
    Confirm-Version $next $target
    $alternate = Join-Path $qaRoot 'Alternate Folder'
    if ($TestRegisteredUpgrade) { Invoke-SetupProcess $next "/S /UPDATE /D=$alternate" 1 }
    $upgradeArgs = if ($TestRegisteredUpgrade -or $TestRunningHandoff -or $TestInteractive) { "/S /UPDATE /D=$installDir" } else { "/S /D=$alternate" }
    $hasDesktop = Get-Process -Name explorer -ErrorAction SilentlyContinue |
        Where-Object SessionId -eq (Get-Process -Id $PID).SessionId | Select-Object -First 1
    if ($CleanupTestInstaller) {
        $before = @{}
        foreach ($binary in @($app, $service)) {
            $before[$binary] = (Get-FileHash -LiteralPath $binary).Hash
        }
        Invoke-SetupProcess (Resolve-Path -LiteralPath $CleanupTestInstaller).Path $upgradeArgs
        if ($TestRegisteredUpgrade -and $hasDesktop) { Confirm-GUI }
        $committedVersion = Confirm-Installation -ExpectBackups
        foreach ($binary in @($app, $service)) {
            if ((Get-FileHash -LiteralPath "$binary.old").Hash -ne $before[$binary]) {
                throw "Setup did not retain the preceding $binary."
            }
        }
        if ($UpgradeInstaller -and $committedVersion -eq $initialVersion) {
            throw 'Locked backups prevented the new version from being registered.'
        }
    }
    $expectGUI = $TestRunningHandoff -or $TestInteractive -or ($TestRegisteredUpgrade -and $hasDesktop)
    if ($expectGUI) {
        $stale = Join-Path $dataDir 'update-12345'
        New-Item -ItemType Directory -Path $stale | Out-Null
        Set-Content -LiteralPath (Join-Path $stale 'setup.exe') -Value 'fixture'
    }
    Invoke-SetupProcess $next $upgradeArgs
    if ($preceding -and !$preceding.WaitForExit(10000)) { throw 'Upgrade left the preceding GUI running.' }
    if ($expectGUI) {
        Confirm-GUI
        $deadline = [DateTime]::UtcNow.AddSeconds(10)
        while ((Test-Path -LiteralPath $stale) -and [DateTime]::UtcNow -lt $deadline) { Start-Sleep -Milliseconds 100 }
        if (Test-Path -LiteralPath $stale) { throw 'Upgrade left a stale installer directory.' }
    }
    elseif ($TestRegisteredUpgrade) { Write-Output 'No interactive Explorer in this session. Skipped GUI launch integrity check.' }
    if (Test-Path -LiteralPath $alternate) { throw 'Setup used an alternate path.' }
    $nextVersion = Confirm-Installation
    if ($CleanupTestInstaller -and $committedVersion -ne $nextVersion) {
        throw 'Deferred cleanup changed the installed version.'
    }
    if ($nextVersion -cne $target) { throw "Expected installed version $target." }
    foreach ($binary in @($app, $service, $uninstaller)) { Confirm-Version $binary $target }
    if ((Get-Content -LiteralPath $profile -Raw).Trim() -ne 'fixture' -or
        (Get-Content -LiteralPath $coreMarker -Raw).Trim() -ne 'kernel-data-fixture') {
        throw 'Upgrade did not preserve desktop and protected kernel data.'
    }

    foreach ($key in @($runKey, $approvedKey)) {
        if (!(Test-Path -LiteralPath $key)) { New-Item -Path $key -Force | Out-Null }
    }
    Set-ItemProperty -LiteralPath $runKey -Name 'Sing Man' -Value ('"' + $app + '" --autostart')
    New-ItemProperty -LiteralPath $approvedKey -Name 'Sing Man' -PropertyType Binary -Value ([byte[]](2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)) -Force | Out-Null
    Copy-Item -LiteralPath $uninstaller -Destination $qaUninstaller -Force
    $uninstallArgs = "/S _?=$installDir"

    $lock = [IO.File]::Open($profile, [IO.FileMode]::Open, [IO.FileAccess]::Read, [IO.FileShare]::Read)
    try {
        Invoke-SetupProcess $qaUninstaller $uninstallArgs 1
        if (!(Test-Path -LiteralPath $profile) -or !(Test-Path -LiteralPath $serviceKey)) {
            throw 'Uninstall continued while desktop data was locked.'
        }
    } finally {
        $lock.Dispose()
    }
    if ($TestUninstallFallback) {
        Move-Item -LiteralPath $app -Destination "$app.old"
        Move-Item -LiteralPath $service -Destination "$service.old"
    }
    Invoke-SetupProcess $qaUninstaller $uninstallArgs
    foreach ($item in @($installDir, $managedDir, $dataDir, $uninstallKey, $serviceKey, $shortcut, $tileKey)) {
        if (Test-Path -LiteralPath $item) { throw "Uninstall left $item." }
    }
    if ($null -ne (Get-Item -LiteralPath $runKey).GetValue('Sing Man') -or
        $null -ne (Get-Item -LiteralPath $approvedKey).GetValue('Sing Man')) {
        throw 'Uninstall left desktop startup registration.'
    }
    Write-Output "Verified installation, demand-start registration, update ($initialVersion to $nextVersion), and silent uninstall."
} catch {
    $testFailed = $true
    throw
} finally {
    try {
        if (Test-Path -LiteralPath $uninstaller) {
            Copy-Item -LiteralPath $uninstaller -Destination $qaUninstaller -Force
            Invoke-SetupProcess $qaUninstaller "/S _?=$installDir"
        }
        $resolved = (Resolve-Path -LiteralPath $qaRoot).Path
        if ([IO.Path]::GetDirectoryName($resolved) -ne $temporary -or [IO.Path]::GetFileName($resolved) -notlike 'sing-man-install-*') {
            throw 'Refusing to remove an unexpected installation test directory.'
        }
        Remove-Item -LiteralPath $resolved -Recurse -Force
    } catch {
        if (!$testFailed) { throw }
        Write-Warning "Installation test cleanup failed: $_"
    }
}
