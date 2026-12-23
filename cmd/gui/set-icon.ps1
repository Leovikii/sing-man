param(
    [Parameter(Mandatory)][string]$Executable,
    [Parameter(Mandatory)][string]$Version,
    [Parameter(Mandatory)][string]$Description,
    [string]$VersionResource
)

$ErrorActionPreference = 'Stop'
if ($Version -cnotmatch '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-(?:alpha|beta|rc)\.(0|[1-9][0-9]*))?\z') { throw 'Invalid PE version' }
foreach ($part in 1..4) { if ([uint32]$Matches[$part] -gt 65535) { throw 'PE version overflow' } }
$majorMinor = ([uint32]$Matches[1] -shl 16) -bor [uint32]$Matches[2]
$buildRevision = ([uint32]$Matches[3] -shl 16) -bor [uint32]$Matches[4]

function New-VersionBlock([string]$Name, [uint16]$Type, [byte[]]$Value, [Collections.Generic.List[byte[]]]$Children) {
    $stream = [IO.MemoryStream]::new()
    $writer = [IO.BinaryWriter]::new($stream, [Text.Encoding]::Unicode)
    try {
        $writer.Write([uint16]0)
        $size = if ($Type -eq 1) { $Value.Length / 2 } else { $Value.Length }
        $writer.Write([uint16]$size)
        $writer.Write($Type)
        $writer.Write([Text.Encoding]::Unicode.GetBytes($Name + [char]0))
        while ($stream.Position % 4) { $writer.Write([byte]0) }
        if ($Value.Length) { $writer.Write($Value) }
        foreach ($child in $Children) {
            while ($stream.Position % 4) { $writer.Write([byte]0) }
            $writer.Write($child)
        }
        $stream.Position = 0
        $writer.Write([uint16]$stream.Length)
        return ,$stream.ToArray()
    } finally {
        $writer.Dispose()
    }
}

$strings = [Collections.Generic.List[byte[]]]::new()
$properties = [ordered]@{
    CompanyName = 'Sing Man contributors'
    ProductName = 'Sing Man'
    FileDescription = $Description
    FileVersion = $Version
    ProductVersion = $Version
    OriginalFilename = [IO.Path]::GetFileName($Executable)
    LegalCopyright = 'Sing Man contributors'
}
foreach ($property in $properties.GetEnumerator()) {
    $value = [Text.Encoding]::Unicode.GetBytes($property.Value + [char]0)
    $strings.Add((New-VersionBlock $property.Key 1 $value $null))
}
$table = [Collections.Generic.List[byte[]]]::new()
$table.Add((New-VersionBlock '040904b0' 1 $null $strings))
$translation = [Collections.Generic.List[byte[]]]::new()
$translation.Add((New-VersionBlock 'Translation' 0 ([byte[]](9, 4, 176, 4)) $null))
$children = [Collections.Generic.List[byte[]]]::new()
$children.Add((New-VersionBlock 'StringFileInfo' 1 $null $table))
$children.Add((New-VersionBlock 'VarFileInfo' 1 $null $translation))
$fixed = [Collections.Generic.List[byte]]::new()
$flags = if ($Matches[4]) { 2 } else { 0 }
foreach ($word in [uint32[]]@(0xfeef04bdL, 0x10000, $majorMinor, $buildRevision, $majorMinor, $buildRevision, 0x3f, $flags, 0x40004, 1, 0, 0, 0)) {
    $fixed.AddRange([BitConverter]::GetBytes($word))
}
$versionInfo = New-VersionBlock 'VS_VERSION_INFO' 0 $fixed.ToArray() $children
if ($VersionResource) {
    [IO.File]::WriteAllBytes($VersionResource, $versionInfo)
    return
}
$manifest = [Text.Encoding]::UTF8.GetBytes(@'
<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security><requestedPrivileges><requestedExecutionLevel level="asInvoker" uiAccess="false"/></requestedPrivileges></security>
  </trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application><supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/></application>
  </compatibility>
</assembly>
'@)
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
    # Wails loads the window icon from group 3.
    if (![WindowsIconResource]::UpdateResource($handle, [IntPtr]14, [IntPtr]3, 0, $group, $group.Length)) {
        throw [ComponentModel.Win32Exception]::new()
    }
    if (![WindowsIconResource]::UpdateResource($handle, [IntPtr]16, [IntPtr]1, 1033, $versionInfo, $versionInfo.Length) -or
        ![WindowsIconResource]::UpdateResource($handle, [IntPtr]24, [IntPtr]1, 0, $manifest, $manifest.Length)) {
        throw [ComponentModel.Win32Exception]::new()
    }
    $discard = $false
} finally {
    if (![WindowsIconResource]::EndUpdateResource($handle, $discard)) { throw [ComponentModel.Win32Exception]::new() }
}
