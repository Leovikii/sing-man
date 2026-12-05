param([Parameter(Mandatory)][string]$Executable)

$ErrorActionPreference = 'Stop'
Add-Type @'
using System;
using System.Runtime.InteropServices;

public static class WindowsIconResource {
    [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    public static extern IntPtr BeginUpdateResource(string file, bool deleteExisting);

    [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    public static extern bool UpdateResource(IntPtr handle, IntPtr type, IntPtr name, ushort language, byte[] data, int length);

    [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    public static extern bool EndUpdateResource(IntPtr handle, bool discard);
}
'@

$ico = [IO.File]::ReadAllBytes((Join-Path $PSScriptRoot 'assets/sing-man.ico'))
$count = [BitConverter]::ToUInt16($ico, 4)
if ($count -eq 0 -or $ico.Length -lt (6 + 16 * $count)) { throw 'Invalid brand icon.' }
$group = [byte[]]::new(6 + 14 * $count)
[Array]::Copy($ico, $group, 6)
$path = (Resolve-Path -LiteralPath $Executable).Path
$handle = [WindowsIconResource]::BeginUpdateResource($path, $false)
if ($handle -eq [IntPtr]::Zero) { throw [ComponentModel.Win32Exception]::new() }
$discard = $true
try {
    for ($index = 0; $index -lt $count; $index++) {
        $entry = 6 + 16 * $index
        $groupEntry = 6 + 14 * $index
        $length = [BitConverter]::ToInt32($ico, $entry + 8)
        $offset = [BitConverter]::ToInt32($ico, $entry + 12)
        $image = [byte[]]::new($length)
        [Array]::Copy($ico, $offset, $image, 0, $length)
        [Array]::Copy($ico, $entry, $group, $groupEntry, 12)
        [Array]::Copy([BitConverter]::GetBytes([UInt16]($index + 1)), 0, $group, $groupEntry + 12, 2)
        if (![WindowsIconResource]::UpdateResource($handle, [IntPtr]3, [IntPtr]($index + 1), 0, $image, $image.Length)) {
            throw [ComponentModel.Win32Exception]::new()
        }
    }
    if (![WindowsIconResource]::UpdateResource($handle, [IntPtr]14, [IntPtr]1, 0, $group, $group.Length)) {
        throw [ComponentModel.Win32Exception]::new()
    }
    $discard = $false
} finally {
    if (![WindowsIconResource]::EndUpdateResource($handle, $discard)) { throw [ComponentModel.Win32Exception]::new() }
}
