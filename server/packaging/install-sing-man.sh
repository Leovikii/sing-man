#!/bin/sh
set -eu
umask 077
INSTALLER_VERSION='1.1.0'
RELEASE_KEY='untrusted comment: public key cd6db70ab0781a65
RWTNbbcKsHgaZZyS9P/JqdIAW/76EaIqHnig3XQ9nxLE+k6V6pnRwlft'
DEFAULT_MIRROR='https://gh-proxy.org'

if [ "$#" -eq 1 ] && [ "$1" = --version ]; then
    printf '%s\n' "$INSTALLER_VERSION"
    exit 0
fi

die() { printf '%s\n' "$*" >&2; exit 1; }
download() {
    curl -fsSL --proto '=https' --proto-redir '=https' --connect-timeout 8 --max-time 180 -o "$2" "$1"
}

validate_mirror() {
    printf '%s\n' "$mirror" | grep -Eq '^https://[A-Za-z0-9.-]+(:[0-9]+)?(/[A-Za-z0-9._~/-]*)?$'
}

choose_download() {
    printf 'Download from GitHub: [1] Direct, [2] HTTPS acceleration [%s]: ' "$1" >&2
    IFS= read -r choice || return 1
    case "${choice:-$1}" in
        1) mirror='' ;;
        2)
            printf 'Acceleration URL [%s]: ' "$DEFAULT_MIRROR" >&2
            IFS= read -r mirror || return 1
            mirror=${mirror:-$DEFAULT_MIRROR}
            validate_mirror || { printf '%s\n' 'Invalid HTTPS acceleration URL.' >&2; return 1; }
            ;;
        *) printf '%s\n' 'Select 1 or 2.' >&2; return 1 ;;
    esac
}

github_download() {
    if download "${mirror:+${mirror%/}/}$1" "$2"; then return 0; fi
    printf 'Could not download %s.\n' "${1##*/}" >&2
    [ -t 0 ] && [ -z "$password_stdin" ] || return 1
    next=2
    [ -z "$mirror" ] || next=1
    choose_download "$next" || return 1
    download "${mirror:+${mirror%/}/}$1" "$2"
}

[ "$(id -u)" = 0 ] || die "Run this installer as root."
case "$(sed -n 's/^ID=//p' /etc/os-release | tr -d '"')" in
    openwrt)
        platform=openwrt extension=apk state=/usr/lib/sing-man/state
        arch=$(apk --print-arch)
        ;;
    debian)
        platform=debian extension=deb state=/var/lib/sing-man
        arch=$(dpkg --print-architecture)
        [ -d /run/systemd/system ] || die "Debian requires a running systemd."
        ;;
    *) die "Sing Man supports OpenWrt and Debian." ;;
esac
case "$platform:$arch" in
    openwrt:x86_64|debian:amd64) ;;
    *) die "No Sing Man package for $platform ($arch)." ;;
esac

action="${1:-install}"
if [ "$#" -gt 0 ]; then shift; fi
file='' manifest='' signature='' key='' version='' purge='' bind='' names='' port=8443 password_stdin='' mirror=''
while [ "$#" -gt 0 ]; do
    case "$1" in
        --file|--manifest|--signature|--key|--version|--bind|--port|--names|--mirror)
            [ "$#" -ge 2 ] || die "Missing value for $1."
            case "$1" in
                --file) file="$2" ;;
                --manifest) manifest="$2" ;;
                --signature) signature="$2" ;;
                --key) key="$2" ;;
                --version) version="$2" ;;
                --bind) bind="$2" ;;
                --port) port="$2" ;;
                --names) names="$2" ;;
                --mirror) mirror="$2" ;;
            esac
            shift 2 ;;
        --purge) purge=1; shift ;;
        --password-stdin) password_stdin=1; shift ;;
        *) die "Unknown option: $1" ;;
    esac
done

terminal=''
cleanup() {
    if [ -n "$terminal" ]; then stty "$terminal" || :; fi
    if [ -n "${tmp:-}" ]; then rm -rf -- "$tmp"; fi
}
trap cleanup EXIT
trap 'exit 1' INT HUP TERM

password() {
    command="$1"
    shift
    if [ -n "$password_stdin" ]; then
        sing-man "$command" "$@"
        return
    fi
    [ -t 0 ] || die "Use an SSH terminal or pass the password on standard input with --password-stdin."
    terminal=$(stty -g)
    stty -echo
    printf 'Panel password: ' >&2
    IFS= read -r first || die "Password input cancelled."
    printf '\nConfirm password: ' >&2
    IFS= read -r second || die "Password input cancelled."
    stty "$terminal"
    terminal=''
    printf '\n' >&2
    [ "$first" = "$second" ] || die "Passwords differ."
    printf '%s\n' "$first" | sing-man "$command" "$@"
    unset first second
}

choose_bind() {
    [ -z "$bind" ] || return 0
    [ -t 0 ] || die "Set --bind to the management IP and HTTPS port."
    suggested=''
    if [ "$platform" = openwrt ]; then
        suggested=$(ubus call network.interface.lan status 2>/dev/null | jsonfilter -e '@["ipv4-address"][0].address') || suggested=''
    fi
    if [ -z "$suggested" ] && [ -n "${SSH_CONNECTION:-}" ]; then
        suggested=$(printf '%s\n' "$SSH_CONNECTION" | awk '{print $3}')
    fi
    printf 'Management IP [%s]: ' "$suggested" >&2
    IFS= read -r address || die "Address input cancelled."
    address="${address:-$suggested}"
    [ -n "$address" ] || die "A management IP is required."
    printf 'HTTPS port [%s]: ' "$port" >&2
    IFS= read -r selected_port || die "Port input cancelled."
    case "$address" in *:*) address="[$address]" ;; esac
    bind="$address:${selected_port:-$port}"
}

start_panel() {
    if [ "$platform" = openwrt ]; then
        if /etc/init.d/sing-man-worker running; then
            /etc/init.d/sing-man-worker restart
        else
            /etc/init.d/sing-man-worker start
        fi
        if /etc/init.d/sing-man running; then
            /etc/init.d/sing-man restart
        else
            /etc/init.d/sing-man start
        fi
    else
        systemctl restart sing-man-worker.service
        systemctl restart sing-man.service
    fi
}

setup_panel() {
    choose_bind
    password setup --bind "$bind" --names "$names"
    start_panel
    sing-man health
    printf 'Panel: https://%s/\n' "$bind"
}

installed() {
    if [ "$platform" = openwrt ]; then
        apk info --exists sing-man
    else
        [ "$(dpkg-query -W -f='${Status}' sing-man 2>/dev/null)" = 'install ok installed' ]
    fi
}

configure_debian_core_source() {
    if grep -rsq 'https://deb.sagernet.org' /etc/apt/sources.list /etc/apt/sources.list.d; then return; fi
    if apt-cache policy sing-box | grep -Eq 'Candidate: [0-9]'; then return; fi
    command -v gpg >/dev/null || return 1
    mkdir -m 0700 "$tmp/gpg"
    download https://sing-box.app/gpg.key "$tmp/sagernet.asc" || return 1
    fingerprint=$(gpg --batch --homedir "$tmp/gpg" --with-colons --show-keys "$tmp/sagernet.asc" | awk -F: '$1 == "pub" { count++ } $1 == "fpr" && count == 1 && !seen++ { print $10 } END { if (count != 1) exit 1 }') || return 1
    [ "$fingerprint" = 2C317FBD5D886B4E89BAE8DA6D9152172A2B2F0C ] || { printf '%s\n' 'Unexpected SagerNet APT key.' >&2; return 1; }
    install -D -m 0644 "$tmp/sagernet.asc" /etc/apt/keyrings/sing-man-sagernet.asc || return 1
    printf 'deb [arch=%s signed-by=/etc/apt/keyrings/sing-man-sagernet.asc] https://deb.sagernet.org/ * *\n' "$arch" > "$tmp/sagernet.list"
    install -m 0644 "$tmp/sagernet.list" /etc/apt/sources.list.d/sing-man-sagernet.list
}

verify_manifest() {
    if [ "$platform" = openwrt ]; then
        usign -V -p "$tmp/release.pub" -m "$1" -x "$2"
        return
    fi
    sed -n '2p' "$tmp/release.pub" | base64 -d > "$tmp/key.raw" || return 1
    sed -n '2p' "$2" | base64 -d > "$tmp/sig.raw" || return 1
    [ "$(wc -c < "$tmp/key.raw")" -eq 42 ] && [ "$(wc -c < "$tmp/sig.raw")" -eq 74 ] || return 1
    [ "$(head -c 2 "$tmp/key.raw")" = Ed ] && cmp -s -n 10 "$tmp/key.raw" "$tmp/sig.raw" || return 1
    # SubjectPublicKeyInfo prefix for a 32-byte Ed25519 key.
    { printf '\060\052\060\005\006\003\053\145\160\003\041\000'; tail -c 32 "$tmp/key.raw"; } > "$tmp/key.der" || return 1
    tail -c 64 "$tmp/sig.raw" > "$tmp/signature" || return 1
    openssl pkeyutl -verify -pubin -keyform DER -inkey "$tmp/key.der" -rawin -in "$1" -sigfile "$tmp/signature" >/dev/null
}

read_manifest() {
    read -r release target name digest size extra < "$1" || return 1
    [ -z "$extra" ] && [ "$target" = "$arch" ] || return 1
    [ -z "$version" ] || [ "$release" = "$version" ] || return 1
    case "$size" in *[!0-9]*|'') return 1 ;; esac
    case "$digest" in *[!a-f0-9]*|'') return 1 ;; esac
    [ "${#digest}" = 64 ]
}

verify_package() {
    [ "$(wc -c < "$1" | tr -d ' ')" = "$size" ] || return 1
    actual=$(sha256sum "$1") || return 1
    [ "${actual%% *}" = "$digest" ]
}

install_core() {
    if command -v sing-box >/dev/null; then return 0; fi
    if [ "$platform" = debian ]; then
        configure_debian_core_source || return 1
        sing-man install-core
        return
    fi
    if apk info --exists sing-box; then return 0; fi
    core_manifest="sing-box-openwrt-$arch.manifest"
    github_download "$base/$core_manifest" "$tmp/core.manifest" &&
        github_download "$base/$core_manifest.sig" "$tmp/core.manifest.sig" || return 1
    if ! verify_manifest "$tmp/core.manifest" "$tmp/core.manifest.sig" || ! read_manifest "$tmp/core.manifest"; then
        printf '%s\n' 'Invalid sing-box release manifest or signature.' >&2
        return 1
    fi
    core_version=${name#sing-box_}
    core_version=${core_version%_openwrt_"$arch".apk}
    if ! printf '%s\n' "$core_version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' ||
        [ "$name" != "sing-box_${core_version}_openwrt_$arch.apk" ]; then
        printf '%s\n' 'Invalid sing-box APK target.' >&2
        return 1
    fi
    github_download "https://github.com/SagerNet/sing-box/releases/download/v$core_version/$name" "$tmp/sing-box.apk" || return 1
    if ! verify_package "$tmp/sing-box.apk"; then
        printf '%s\n' 'Invalid sing-box APK checksum or size.' >&2
        return 1
    fi
    sing-man install-core "$core_version" "$tmp/sing-box.apk"
}

case "$action" in
    setup) setup_panel; exit ;;
    passwd) password passwd; exit ;;
    listen)
        [ -n "$bind" ] || die "Specify --bind <management-IP:port>."
        if [ -n "$names" ]; then exec sing-man listen --bind "$bind" --names "$names"; fi
        exec sing-man listen --bind "$bind" ;;
    uninstall)
        if installed; then sing-man uninstall; fi
        if [ -n "$purge" ]; then
            if [ "$platform" = debian ]; then dpkg --purge sing-man; fi
            rm -rf /etc/sing-man "$state"
        fi
        exit ;;
    update)
        if [ -z "$file$version" ]; then
            exec sing-man update app
        fi ;;
    install) ;;
    *) die "Usage: install-sing-man.sh install|setup|passwd|listen|update|uninstall" ;;
esac

apk_updated=''
if [ "$platform" = openwrt ]; then
    set --
    command -v curl >/dev/null || set -- "$@" curl ca-bundle
    if ! command -v usign >/dev/null; then set -- "$@" usign; fi
    if ! command -v flock >/dev/null; then set -- "$@" flock; fi
    if [ "$#" -gt 0 ]; then
        apk update
        apk_updated=1
        apk add "$@"
    fi
else
    set --
    command -v curl >/dev/null || set -- "$@" curl ca-certificates
    command -v openssl >/dev/null || set -- "$@" openssl
    command -v flock >/dev/null || set -- "$@" util-linux
    if [ "$#" -gt 0 ]; then
        apt-get update
        DEBIAN_FRONTEND=noninteractive apt-get -y --no-install-recommends install "$@"
    fi
fi

asset="sing-man-$platform-$arch.$extension"
tmp=$(mktemp -d)
if [ -n "$version" ]; then
    [ -z "$file$manifest$signature" ] || die "Choose a release version or local package files."
    printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9]+([.-][A-Za-z0-9]+)*)?$' || die "Invalid release version."
    if [ -n "$mirror" ]; then
        validate_mirror || die "Invalid HTTPS acceleration URL."
    elif [ -t 0 ] && [ -z "$password_stdin" ]; then
        choose_download 1 || die "Download selection cancelled."
    fi
    base="https://github.com/Leovikii/sing-man/releases/download/v$version"
    github_download "$base/$asset.manifest" "$tmp/$asset.manifest"
    github_download "$base/$asset.manifest.sig" "$tmp/$asset.manifest.sig"
    manifest="$tmp/$asset.manifest" signature="$tmp/$asset.manifest.sig"
else
    [ -z "$mirror" ] || die "HTTPS acceleration requires --version."
    file=${file:-./$asset}
    manifest=${manifest:-$file.manifest}
    signature=${signature:-$manifest.sig}
    cp -- "$manifest" "$tmp/local.manifest"
    cp -- "$signature" "$tmp/local.manifest.sig"
    manifest="$tmp/local.manifest" signature="$tmp/local.manifest.sig"
fi
saved_key=/etc/sing-man/release.pub
if [ -f "$saved_key" ]; then
    [ -z "$key" ] || cmp -s "$key" "$saved_key" || die "The installed release key differs."
    key="$saved_key"
fi
if [ -n "$key" ]; then
    [ -f "$key" ] || die "Release public key file not found."
    cp -- "$key" "$tmp/release.pub"
else
    printf '%s\n' "$RELEASE_KEY" > "$tmp/release.pub"
fi
verified="$tmp/verified.$extension"
verify_manifest "$manifest" "$signature" || die "Invalid release signature."
read_manifest "$manifest" && [ "$name" = "$asset" ] || die "Invalid package manifest."
if [ -n "$version" ]; then
    github_download "$base/$asset" "$verified"
else
    cp -- "$file" "$verified"
fi
verify_package "$verified" || die "Invalid package checksum or size."

mkdir -p /var/lock
exec 9>/var/lock/sm-manager.lock
flock -n 9 || die "Another Sing Man operation is in progress."
if [ -f "$saved_key" ]; then
    cmp -s "$tmp/release.pub" "$saved_key" || die "The installed release key differs."
fi
fresh=''
if ! installed; then fresh=1; fi
if [ "$platform" = openwrt ]; then
    if [ -n "$fresh" ] && [ -z "$apk_updated" ]; then apk update; fi
    apk add --allow-untrusted --force-reinstall "$verified"
else
    DEBIAN_FRONTEND=noninteractive apt-get -o Dpkg::Options::=--force-confold -y --no-install-recommends --allow-downgrades --reinstall install "$verified"
fi
[ "$(sing-man version)" = "Sing Man $release" ] || die "Installed application version mismatch."
mkdir -p "$state"
chmod 0700 "$state"
if [ ! -f "$saved_key" ]; then
    cp "$tmp/release.pub" "$saved_key"
    chmod 0600 "$saved_key"
fi
cp "$verified" "$state/app-current.$extension.tmp"
chmod 0600 "$state/app-current.$extension.tmp"
mv "$state/app-current.$extension.tmp" "$state/app-current.$extension"
if [ -n "$fresh" ] || [ ! -f /etc/sing-man/host.json ]; then
    if [ "$platform" = openwrt ]; then
        /etc/init.d/sing-man-worker enable
        /etc/init.d/sing-man enable
    else
        systemctl enable sing-man.service
    fi
fi
exec 9>&-
printf 'Installed Sing Man %s\n' "$release"
core_failed=''
if [ "$action" = install ] && [ -n "$version" ]; then
    if install_core; then
        printf '%s\n' 'sing-box is installed.'
    else
        core_failed=1
        printf '%s\n' 'Could not install sing-box. Re-run this command to retry.' >&2
    fi
fi
if [ -f /etc/sing-man/host.json ]; then
    start_panel
    sing-man health
elif [ -t 0 ] || [ -n "$password_stdin" ]; then
    setup_panel
else
    printf '%s\n' 'Initialize over SSH with: sh install-sing-man.sh setup'
fi
[ -z "$core_failed" ]
