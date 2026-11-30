param([switch]$Unsigned)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$version = (Get-Content -Raw -LiteralPath VERSION).Trim()
$bundle = 'desktop/src-tauri/target/x86_64-pc-windows-msvc/release/bundle/nsis'
$installerPath = Join-Path $bundle "Sing Man_${version}_x64-setup.exe"
$signature = "$installerPath.sig"
if (Test-Path -LiteralPath $signature) { Remove-Item -LiteralPath $signature }
$config = @{ build = @{ beforeBuildCommand = '' } }
$signArgs = @()
if ($Unsigned) {
    $config.bundle = @{ createUpdaterArtifacts = $false }
    $signArgs += '--no-sign'
}

$configPath = Join-Path ([IO.Path]::GetTempPath()) 'sing-man-ci-tauri.json'
$config | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath $configPath -Encoding utf8NoBOM
Push-Location desktop
try {
    node frontend/node_modules/@tauri-apps/cli/tauri.js build --ci --config $configPath --target x86_64-pc-windows-msvc --bundles nsis @signArgs -- --locked
} finally {
    Pop-Location
}
$installer = Get-Item -LiteralPath $installerPath
if ($installer.VersionInfo.ProductVersion -ne $version) { throw "Expected NSIS product version $version" }
if ((Test-Path -LiteralPath $signature) -eq $Unsigned.IsPresent) { throw 'Unexpected updater signature state' }
$assets = New-Item -ItemType Directory -Force 'output/windows'
Copy-Item -LiteralPath $installer.FullName -Destination (Join-Path $assets.FullName 'sing-man-windows-x64-setup.exe')
if (!$Unsigned) {
    Copy-Item -LiteralPath $signature -Destination (Join-Path $assets.FullName 'sing-man-windows-x64-setup.exe.sig')
}
