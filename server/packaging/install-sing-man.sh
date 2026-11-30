#!/bin/sh
set -eu
umask 077
INSTALLER_VERSION='1.0.0'

if [ "$#" -eq 1 ] && [ "$1" = --version ]; then
    printf '%s\n' "$INSTALLER_VERSION"
    exit 0
fi

die() { printf '%s\n' "$*" >&2; exit 1; }
download() {
    if command -v curl >/dev/null; then
        curl -fsSL --proto '=https' --proto-redir '=https' --max-time 90 -o "$2" "$1"
    else
        wget -qO "$2" "$1"
    fi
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
case "$arch" in ''|*[!a-zA-Z0-9_-]*) die "Invalid package architecture." ;; esac

action="${1:-install}"
if [ "$#" -gt 0 ]; then shift; fi
file='' manifest='' signature='' key='' version='' purge='' bind='' names='' port=8443 password_stdin=''
while [ "$#" -gt 0 ]; do
    case "$1" in
        --file|--manifest|--signature|--key|--version|--bind|--port|--names)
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
    command -v gpg >/dev/null || die "Install gnupg to configure the signed sing-box APT source."
    mkdir -m 0700 "$tmp/gpg"
    download https://sing-box.app/gpg.key "$tmp/sagernet.asc"
    fingerprint=$(gpg --batch --homedir "$tmp/gpg" --with-colons --show-keys "$tmp/sagernet.asc" | awk -F: '$1 == "pub" { count++ } $1 == "fpr" && count == 1 && !seen++ { print $10 } END { if (count != 1) exit 1 }')
    [ "$fingerprint" = 2C317FBD5D886B4E89BAE8DA6D9152172A2B2F0C ] || die "Unexpected SagerNet APT key."
    install -D -m 0644 "$tmp/sagernet.asc" /etc/apt/keyrings/sing-man-sagernet.asc
    printf 'deb [arch=%s signed-by=/etc/apt/keyrings/sing-man-sagernet.asc] https://deb.sagernet.org/ * *\n' "$arch" > "$tmp/sagernet.list"
    install -m 0644 "$tmp/sagernet.list" /etc/apt/sources.list.d/sing-man-sagernet.list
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

if [ "$platform" = openwrt ]; then
    set --
    if ! command -v usign >/dev/null; then set -- "$@" usign; fi
    if ! command -v flock >/dev/null; then set -- "$@" flock; fi
    if [ "$#" -gt 0 ]; then
        apk update
        apk add "$@"
    fi
fi

asset="sing-man-$platform-$arch.$extension"
tmp=$(mktemp -d)
if [ -n "$version" ]; then
    printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9]+([.-][A-Za-z0-9]+)*)?$' || die "Invalid release version."
    base="https://github.com/Leovikii/sing-man/releases/download/sing-man-v$version"
    download "$base/$asset" "$tmp/$asset"
    download "$base/$asset.manifest" "$tmp/$asset.manifest"
    download "$base/$asset.manifest.sig" "$tmp/$asset.manifest.sig"
    file="$tmp/$asset" manifest="$tmp/$asset.manifest" signature="$tmp/$asset.manifest.sig"
fi
[ -n "$file" ] || file="./$asset"
[ -n "$manifest" ] || manifest="$file.manifest"
[ -n "$signature" ] || signature="$manifest.sig"
saved_key=/etc/sing-man/release.pub
if [ -f "$saved_key" ]; then
    [ -z "$key" ] || cmp -s "$key" "$saved_key" || die "The installed release key differs."
    key="$saved_key"
fi
[ -f "$key" ] || die "Pass the trusted release public key with --key on first installation."
verified="$tmp/verified.$extension"
cp -- "$file" "$verified"
cp -- "$manifest" "$tmp/manifest"
cp -- "$signature" "$tmp/manifest.sig"
cp -- "$key" "$tmp/release.pub"
if [ "$platform" = openwrt ]; then
    usign -V -p "$tmp/release.pub" -m "$tmp/manifest" -x "$tmp/manifest.sig" || die "Invalid release signature."
else
    command -v openssl >/dev/null || die "Install openssl before verifying a Debian release."
    sed -n '2p' "$tmp/release.pub" | base64 -d > "$tmp/key.raw"
    sed -n '2p' "$tmp/manifest.sig" | base64 -d > "$tmp/sig.raw"
    if [ "$(wc -c < "$tmp/key.raw")" -ne 42 ] || [ "$(wc -c < "$tmp/sig.raw")" -ne 74 ]; then die "Invalid release signature format."; fi
    if [ "$(head -c 2 "$tmp/key.raw")" != Ed ] || ! cmp -s -n 10 "$tmp/key.raw" "$tmp/sig.raw"; then die "Release signature key mismatch."; fi
    # SubjectPublicKeyInfo prefix for a 32-byte Ed25519 key.
    { printf '\060\052\060\005\006\003\053\145\160\003\041\000'; tail -c 32 "$tmp/key.raw"; } > "$tmp/key.der"
    tail -c 64 "$tmp/sig.raw" > "$tmp/signature"
    openssl pkeyutl -verify -pubin -keyform DER -inkey "$tmp/key.der" -rawin -in "$tmp/manifest" -sigfile "$tmp/signature" >/dev/null || die "Invalid release signature."
fi
read -r release target name digest size extra < "$tmp/manifest"
if [ -n "$extra" ] || [ "$target" != "$arch" ] || [ "$name" != "$asset" ]; then die "Package manifest target mismatch."; fi
[ -z "$version" ] || [ "$release" = "$version" ] || die "Release version mismatch."
case "$digest" in *[!a-f0-9]*|'') die "Invalid package checksum." ;; esac
[ "${#digest}" = 64 ] || die "Invalid package checksum length."
[ "$(wc -c < "$verified" | tr -d ' ')" = "$size" ] || die "Invalid package size."
actual=$(sha256sum "$verified")
[ "${actual%% *}" = "$digest" ] || die "Package checksum mismatch."

mkdir -p /var/lock
exec 9>/var/lock/sm-manager.lock
flock -n 9 || die "Another Sing Man operation is in progress."
fresh=''
if ! installed; then fresh=1; fi
if [ "$platform" = openwrt ]; then
    if [ -n "$fresh" ]; then apk update; fi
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
if [ -n "$fresh" ]; then
    if [ "$platform" = openwrt ]; then
        /etc/init.d/sing-man-worker enable
        /etc/init.d/sing-man enable
    else
        systemctl enable sing-man.service
        (configure_debian_core_source) || printf '%s\n' 'Configure a signed APT source for sing-box before using core updates.' >&2
    fi
fi
exec 9>&-
printf 'Installed Sing Man %s\n' "$release"
if [ -f /etc/sing-man/host.json ]; then
    start_panel
    sing-man health
elif [ -t 0 ] || [ -n "$password_stdin" ]; then
    setup_panel
else
    printf '%s\n' 'Initialize over SSH with: sh install-sing-man.sh setup'
fi
