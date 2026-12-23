param([string] $CertificateThumbprint, [switch] $BuildCleanupTest, [switch] $Release)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$root = (Resolve-Path (Join-Path $PSScriptRoot '../..')).Path
$version = (Get-Content -Raw -LiteralPath (Join-Path $root 'VERSION')).Trim()
$output = Join-Path $root $(if ($Release) { 'output/windows' } else { 'output/windows-review' })
$work = Join-Path $root 'output/windows-build'
New-Item -ItemType Directory -Force -Path $output, $work | Out-Null
$exe = Join-Path $work 'sing-man.exe'
$service = Join-Path $work 'sing-man-service.exe'
$suffix = if (!$Release) { '-review' }
$installer = Join-Path $output "sing-man-windows-x64-$version$suffix-setup.exe"
$resource = Join-Path $work 'installer-version.bin'
& "$PSScriptRoot/set-icon.ps1" $installer $version 'Sing Man Installer' $resource
$nsis = Get-Command makensis -ErrorAction SilentlyContinue
$nsisPath = if ($nsis) { $nsis.Source } else { Join-Path ${env:ProgramFiles(x86)} 'NSIS/makensis.exe' }

if ($CertificateThumbprint) {
    $sdk = Join-Path ${env:ProgramFiles(x86)} 'Windows Kits/10/bin'
    $signTool = Get-ChildItem -Directory -LiteralPath $sdk | Sort-Object Name -Descending |
        ForEach-Object { Join-Path $_.FullName 'x64/signtool.exe' } |
        Where-Object { Test-Path -LiteralPath $_ } | Select-Object -First 1
    if (!$signTool) { throw 'Windows SDK SignTool is required for signing' }
}

Push-Location $root
try {
    pnpm build:gui
    node ui/compress.mjs cmd/gui/frontend/dist/assets
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    go build -tags production -trimpath -ldflags "-s -w -H windowsgui -X main.version=$version" -o $exe ./cmd/gui
    go build -tags production -trimpath -ldflags "-s -w -H windowsgui" -o $service ./cmd/winservice
    & "$PSScriptRoot/set-icon.ps1" $exe $version 'Sing Man'
    & "$PSScriptRoot/set-icon.ps1" $service $version 'Sing Man Kernel Service'
    if ($CertificateThumbprint) {
        foreach ($binary in @($exe, $service)) {
            & $signTool sign /fd SHA256 /sha1 $CertificateThumbprint /tr http://timestamp.digicert.com /td SHA256 $binary
            & $signTool verify /pa $binary
        }
    }
    Push-Location $PSScriptRoot
    try {
        $defines = @("/DAPP_BINARY=$exe", "/DSERVICE_BINARY=$service", "/DPRODUCT_VERSION=$version", "/DVERSION_RESOURCE=$resource")
        & $nsisPath /INPUTCHARSET UTF8 @defines "/DINSTALLER_OUTPUT=$installer" installer.nsi
        if ($BuildCleanupTest) {
            $testInstaller = Join-Path $work 'locked-backups.exe'
            & $nsisPath /INPUTCHARSET UTF8 @defines /DTEST_LOCK_BACKUPS "/DINSTALLER_OUTPUT=$testInstaller" installer.nsi
        }
    } finally { Pop-Location }
    if ($CertificateThumbprint) {
        & $signTool sign /fd SHA256 /sha1 $CertificateThumbprint /tr http://timestamp.digicert.com /td SHA256 $installer
        & $signTool verify /pa $installer
    }
    Get-FileHash -LiteralPath $installer
} finally { Pop-Location }
