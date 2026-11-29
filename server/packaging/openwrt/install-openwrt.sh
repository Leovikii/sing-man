#!/bin/sh
set -eu
umask 077

die() { printf '%s\n' "$*" >&2; exit 1; }

[ "$(id -u)" = 0 ] || die "Run this installer as root."
command -v apk >/dev/null || die "OpenWrt APK is required."
grep -Eq '^ID="?openwrt"?$' /etc/os-release || die "OpenWrt is required."

action="${1:-install}"
if [ "$#" -gt 0 ]; then shift; fi
file='' manifest='' signature='' key='' version='' purge=''
while [ "$#" -gt 0 ]; do
    case "$1" in
        --file|--manifest|--signature|--key|--version)
            [ "$#" -ge 2 ] || die "Missing value for $1."
            case "$1" in
                --file) file="$2" ;;
                --manifest) manifest="$2" ;;
                --signature) signature="$2" ;;
                --key) key="$2" ;;
                --version) version="$2" ;;
            esac
            shift 2 ;;
        --purge) purge=1; shift ;;
        *) die "Unknown option: $1" ;;
    esac
done

case "$action" in
    uninstall)
        if apk info --exists sing-man; then
            sing-man uninstall
        fi
        if [ -n "$purge" ]; then
            rm -rf /etc/sing-man /usr/lib/sing-man/state
        fi
        exit ;;
    update)
        if [ -z "$file$version" ]; then
            exec sing-man update app
        fi ;;
    install) ;;
    *) die "Usage: install-openwrt.sh install|update|uninstall" ;;
esac

command -v usign >/dev/null || die "usign is required to verify the release."
arch=$(apk --print-arch)
case "$arch" in ''|*[!a-zA-Z0-9_-]*) die "Invalid APK architecture." ;; esac
asset="sing-man-openwrt-$arch.apk"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

if [ -n "$version" ]; then
    case "$version" in *[!a-zA-Z0-9.-]*|.*|-*) die "Invalid release version." ;; esac
    base="https://github.com/Leovikii/sing-man/releases/download/webui-v$version"
    wget -qO "$tmp/$asset" "$base/$asset"
    wget -qO "$tmp/$asset.manifest" "$base/$asset.manifest"
    wget -qO "$tmp/$asset.manifest.sig" "$base/$asset.manifest.sig"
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
[ -n "$key" ] && [ -f "$key" ] || die "Pass the trusted release public key with --key on first installation."
cp "$file" "$tmp/verified.apk"
cp "$manifest" "$tmp/verified.manifest"
cp "$signature" "$tmp/verified.manifest.sig"
cp "$key" "$tmp/release.pub"
usign -V -p "$tmp/release.pub" -m "$tmp/verified.manifest" -x "$tmp/verified.manifest.sig" || die "Invalid release signature."
read -r release target name digest size extra < "$tmp/verified.manifest"
[ -z "$extra" ] && [ "$target" = "$arch" ] && [ "$name" = "$asset" ] || die "APK manifest target mismatch."
case "$digest" in *[!a-f0-9]*|'') die "Invalid APK checksum." ;; esac
[ "${#digest}" = 64 ] || die "Invalid APK checksum length."
[ "$(wc -c < "$tmp/verified.apk" | tr -d ' ')" = "$size" ] || die "Invalid APK size."
actual=$(sha256sum "$tmp/verified.apk")
[ "${actual%% *}" = "$digest" ] || die "APK checksum mismatch."
command -v flock >/dev/null || die "flock is required."
mkdir -p /var/lock
exec 9>/var/lock/sm-manager.lock
flock -n 9 || die "Another Sing Man operation is in progress."
if ! apk info --exists sing-man; then
    apk update
fi
apk add --allow-untrusted --force-reinstall "$tmp/verified.apk"
mkdir -p /usr/lib/sing-man/state
chmod 0700 /usr/lib/sing-man/state
if [ ! -f "$saved_key" ]; then
    cp "$tmp/release.pub" "$saved_key"
    chmod 0600 "$saved_key"
fi
cp "$tmp/verified.apk" /usr/lib/sing-man/state/app-current.apk.tmp
mv /usr/lib/sing-man/state/app-current.apk.tmp /usr/lib/sing-man/state/app-current.apk
/etc/init.d/sing-man-worker enable
/etc/init.d/sing-man enable
exec 9>&-
relaunch() {
    if "/etc/init.d/$1" running >/dev/null 2>&1; then
        "/etc/init.d/$1" restart
    else
        "/etc/init.d/$1" start
    fi
}
relaunch sing-man-worker
relaunch sing-man
printf 'Installed Sing Man %s\n' "$release"
if [ ! -f /etc/sing-man/host.json ]; then
    printf '%s\n' 'Run sing-man setup with the management IP and a password on standard input.' \
        'Then run /etc/init.d/sing-man start.'
fi
