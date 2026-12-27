usage() {
    cat <<'EOF'
Usage: install-sing-man.sh [install | uninstall]
  install [--preview | --version VERSION] [--accelerate | --direct]
  install --file PACKAGE [--manifest FILE] [--signature FILE]
  uninstall   Remove Sing Man, settings, credentials and caches
  --version   Show the installer version
EOF
}
if [ "$#" -eq 1 ] && [ "$1" = --version ]; then
    printf '%s\n' "$INSTALLER_VERSION"
    exit 0
fi
printf 'Sing Man Installer %s\n' "$INSTALLER_VERSION"
case "${1:-}" in -h|--help) usage; exit 0 ;; esac

[ "$(id -u)" = 0 ] || die 'Run this installer as root.'
if [ -f /etc/openwrt_release ]; then
    families=openwrt
else
    families=$(sed -n 's/^ID=//p;s/^ID_LIKE=//p' /etc/os-release | tr -d "\"'" | tr '[:space:]' ' ')
fi
case " $families " in
    *" openwrt "*)
        for tool in /usr/bin/apk /bin/ubus /sbin/uci /sbin/procd; do
            [ -x "$tool" ] || die "Required OpenWrt command unavailable: $tool"
        done
        platform=openwrt extension=apk state=/usr/lib/sing-man/state
        arch=$(apk --print-arch)
        ;;
    *" debian "*|*" ubuntu "*)
        for tool in /usr/bin/dpkg /usr/bin/apt-get /usr/bin/systemctl; do
            [ -x "$tool" ] || die "Required Debian command unavailable: $tool"
        done
        platform=debian extension=deb state=/var/lib/sing-man
        arch=$(dpkg --print-architecture)
        [ -d /run/systemd/system ] || die 'Debian requires a running systemd.'
        ;;
    *) die 'Sing Man requires an OpenWrt or Debian based system.' ;;
esac
case "$platform:$arch" in
    openwrt:x86_64|debian:amd64) ;;
    *) die "No Sing Man package for $platform ($arch)." ;;
esac

check_space() {
    available=$(df -Pk "$1" | awk 'NR == 2 { print $4 }')
    case "$available" in ''|*[!0-9]*) die "Could not check available space on $1." ;; esac
    [ "$available" -ge "$2" ] || die "$1 needs $2 KiB, $available KiB available."
}

github_download() {
    if download "$1" "$2" "${3:-180}" "${4:-67108864}"; then return 0; fi
    printf 'Download failed for %s (HTTP %s).\n' "${1##*/}" "${http_status:-000}" >&2
    [ "${http_status:-}" != 404 ] || return 4
    return 1
}

action=${1:-menu}
if [ "$#" -gt 0 ]; then shift; fi
[ "$action" = install ] || [ "$#" -eq 0 ] || die 'Options require install.'
download_failed() {
    if [ -n "$relay" ] && [ "$http_status" != 404 ]; then
        printf '%s\n' 'Disable download acceleration to retry directly.' >&2
    fi
    die "$1"
}

file='' manifest='' signature='' version='' channel=stable relay=$DEFAULT_MIRROR acceleration_choice=''
while [ "$#" -gt 0 ]; do
    case "$1" in
        --direct|--accelerate)
            [ -z "$acceleration_choice" ] || die 'Choose either --direct or --accelerate.'
            if [ "$1" = --direct ]; then relay=''; fi
            acceleration_choice=1
            shift ;;
        --preview) channel=preview; shift ;;
        --file|--manifest|--signature|--version)
            [ "$#" -ge 2 ] && [ -n "$2" ] || die "Missing value for $1."
            case "$2" in --*) die "Missing value for $1." ;; esac
            case "$1" in
                --file) file="$2" ;;
                --manifest) manifest="$2" ;;
                --signature) signature="$2" ;;
                --version) version="$2" ;;
            esac
            shift 2 ;;
        *) die "Unknown option: $1" ;;
    esac
done
if [ "$action" = menu ]; then
    [ -t 0 ] || die 'Specify install or uninstall.'
    printf '1. Install\n2. Install preview\n3. Uninstall\n0. Exit\n> '
    IFS= read -r choice || exit 0
    case "$choice" in
        1) action=install; channel=stable ;;
        2) action=install; channel=preview ;;
        3) action=uninstall ;;
        0) exit 0 ;;
        *) die 'Choose 0, 1, 2 or 3.' ;;
    esac
fi
case "$action" in
    install) ;;
    uninstall)
        umask 022
        if [ -t 0 ]; then
            printf 'Remove Sing Man, settings, WebUI credentials and caches? [y/N] '
            IFS= read -r answer || exit 0
            case "$answer" in y|Y|yes|YES) ;; *) exit 0 ;; esac
        fi
        if [ -x /usr/bin/sing-man ]; then exec /usr/bin/sing-man app uninstall; fi
        printf '%s\n' 'Removing Sing Man, settings, WebUI credentials and caches.' >&2
        if [ -e "$state/core-origin.json" ] || [ -L "$state/core-origin.json" ]; then
            die 'Restore the Sing Man executable before uninstalling so it can restore the original sing-box configuration.'
        fi
        if { [ "$platform" = debian ] && systemctl is-enabled --quiet sing-man-core-boot.service; } ||
            { [ "$platform" = openwrt ] && [ -x /etc/init.d/sing-man-core-boot ] && /etc/init.d/sing-man-core-boot enabled; }; then
            die 'Restore the Sing Man executable before uninstalling so it can restore native sing-box startup.'
        fi
        if [ "$platform" = debian ]; then
            dpkg --purge sing-man
        elif apk info --exists sing-man; then
            apk del sing-man
        fi
        for path in /etc/sing-man "$state" /var/run/sing-man /var/lock/sm-manager.lock; do
            if [ -e "$path" ] || [ -L "$path" ]; then die "Uninstall did not clear $path."; fi
        done
        exit 0
        ;;
    *) usage >&2; exit 1 ;;
esac
if [ -n "$file" ]; then
    [ -z "$version$acceleration_choice" ] && [ "$channel" = stable ] || die 'Use --file without online options.'
else
    [ -z "$manifest$signature" ] || die 'Use --file for a local package.'
    [ -z "$version" ] || [ "$channel" = stable ] || die 'Choose either --preview or --version.'
fi
[ -z "$version" ] || valid_version "$version" || die 'Invalid release version.'
if [ -z "$file$acceleration_choice" ] && [ -t 0 ]; then
    printf 'Enable download acceleration? [Y/n] '
    IFS= read -r answer || exit 0
    case "$answer" in
        ''|y|Y|yes|YES) ;;
        n|N|no|NO) relay='' ;;
        *) die 'Choose yes or no.' ;;
    esac
fi

check_space "${TMPDIR:-/tmp}" 1024
check_space /usr 16384
set --
if [ -z "$file" ]; then
    command -v curl >/dev/null || set -- "$@" curl
    if [ -z "$version" ] && ! command -v jq >/dev/null; then
        if [ "$platform" != openwrt ] || ! command -v jsonfilter >/dev/null; then set -- "$@" jq; fi
    fi
    if [ ! -s /etc/ssl/certs/ca-certificates.crt ]; then
        if [ "$platform" = openwrt ]; then set -- "$@" ca-bundle
        else set -- "$@" ca-certificates; fi
    fi
fi
if [ "$platform" = openwrt ]; then
    command -v openssl >/dev/null || set -- "$@" openssl-util
    command -v flock >/dev/null || set -- "$@" flock
    [ "$#" -eq 0 ] || (umask 022; apk update && apk add "$@") || die 'Could not prepare installer tools.'
else
    command -v openssl >/dev/null || set -- "$@" openssl
    command -v flock >/dev/null || set -- "$@" util-linux
    [ "$#" -eq 0 ] || (umask 022; apt-get update && DEBIAN_FRONTEND=noninteractive apt-get -y --no-install-recommends install "$@") ||
        die 'Could not prepare installer tools.'
fi

tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
trap 'exit 1' INT HUP TERM
asset="sing-man-$platform-$arch.$extension"
if [ -n "$file" ]; then
    if [ -z "$manifest" ]; then
        manifest="$file.manifest"
        [ -f "$manifest" ] || manifest="$(dirname -- "$file")/$asset.manifest"
    fi
    signature=${signature:-$manifest.ed25519}
else
    selection=0
    [ -n "$version" ] || select_version "$asset" || selection=$?
    if [ "$selection" -eq 4 ] && [ "$channel" = stable ]; then
        die 'No eligible stable release found. Choose Install preview or run sh install-sing-man.sh install --preview.'
    elif [ "$selection" -eq 4 ]; then
        die 'No eligible release found for preview installation.'
    elif [ "$selection" -ne 0 ]; then
        die "Could not select a $channel release."
    fi
    base="$RELEASE_REPO/v$version"
    if ! download_manifest "$asset" "${relay:+$relay/}$RELEASE_METADATA/v$version"; then
        download_failed 'Could not download the release manifest.'
    fi
fi
printf '%s\n' "$RELEASE_KEY" > "$tmp/release.pub"
verify_manifest "$manifest" "$signature" "$tmp/release.pub" 2>/dev/null || die 'Invalid release signature.'
read_manifest "$manifest" "$arch" && valid_version "$release" &&
    [ "$name" = "${asset%.*}-$release.$extension" ] || die 'Invalid package manifest.'
needed=$(( (size + 1023) / 1024 ))
check_space "$tmp" "$needed"
check_space /usr "$((needed * 3))"
state_mount=$state
while [ ! -d "$state_mount" ]; do state_mount=$(dirname "$state_mount"); done
check_space "$state_mount" "$needed"
verified="$tmp/verified.$extension"
if [ -n "$file" ]; then
    cp -- "$file" "$verified"
else
    if ! github_download "${relay:+$relay/}$base/$name" "$verified"; then
        download_failed 'Could not download the application package.'
    fi
fi
verify_package "$verified" || die 'Invalid package checksum or size.'

mkdir -p /var/lock
exec 9>/var/lock/sm-manager.lock
flock -n 9 || die 'Another Sing Man operation is in progress.'
# Compare under the device lock in case another update finished during download.
if [ -x /usr/bin/sing-man ] && installed=$(/usr/bin/sing-man version); then
    installed=${installed#Sing Man }
else
    # A missing or damaged executable must not bypass downgrade protection.
    if [ "$platform" = debian ]; then
        installed=$(dpkg-query -W -f='${Version}' sing-man 2>/dev/null) || [ "$?" = 1 ] || die 'Could not read the package database.'
        installed=$(printf '%s' "$installed" | tr '~' '-')
    else
        installed=$(apk --no-network list --installed --manifest sing-man)
        installed=$(printf '%s' "$installed" | sed -E 's/^sing-man //;s/-r0$//;s/_(alpha|beta|rc)/-\1./')
    fi
fi
if [ -n "$installed" ] || [ -e /usr/bin/sing-man ]; then
    allow_install_version "$release" "$installed" || die 'Invalid installed version or attempted downgrade.'
fi
for pending in core.pending configuration.pending; do
    [ ! -e "$state/$pending" ] || die 'A Sing Man operation is unfinished.'
done
for target in app core remove-core; do
    job="$state/update-$target.json"
    if [ -f "$job" ] && grep -Eq '"state"[[:space:]]*:[[:space:]]*"updating"' "$job"; then
        # A live worker holds the lock. Allow the same queue timeout as staleUpdate.
        queued=$(sed -n 's/.*"queuedAt":[[:space:]]*\([0-9][0-9]*\).*/\1/p' "$job")
        [ "$target" = app ] && [ -n "$queued" ] && [ "$queued" -le "$(($(date +%s) - 60))" ] ||
            die 'A Sing Man update is still in progress.'
    fi
done
restart_webui=''
if [ -f /etc/sing-man/settings.json ] && grep -Eq '"webUI"[[:space:]]*:[[:space:]]*true' /etc/sing-man/settings.json; then
    restart_webui=1
fi
if [ "$platform" = openwrt ]; then
    set -- add --allow-untrusted --force-reinstall
    if [ -n "$file" ] && apk info --exists ca-bundle >/dev/null 2>&1; then
        set -- --repositories-file /dev/null --no-network "$@"
    fi
    (umask 022; apk "$@" "$verified")
else
    (umask 022; DEBIAN_FRONTEND=noninteractive apt-get -o Dpkg::Options::=--force-confold -y --no-install-recommends --reinstall install "$verified")
fi
[ "$(sing-man version)" = "Sing Man $release" ] || die 'Installed application version mismatch.'
rm -f "$state/app.pending" "$state/update-app.json"
mkdir -p "$state"
chmod 0700 "$state"
rm -rf -- "$tmp"
exec 9>&-
printf 'Installed Sing Man %s\n' "$release"
umask 022
if [ -n "$restart_webui" ]; then
    sing-man webui restart || die 'Could not restart the WebUI. Run sing-man webui restart to retry.'
fi
if [ -t 0 ] && [ -t 1 ] && [ "${TERM:-}" != dumb ]; then sing-man; else sing-man init; fi
