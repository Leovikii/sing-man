if [ "$#" -eq 1 ] && [ "$1" = --version ]; then
    printf '%s\n' "$INSTALLER_VERSION"
    exit 0
fi

[ "$(id -u)" = 0 ] || die 'Run this installer as root.'
case "$(sed -n 's/^ID=//p' /etc/os-release | tr -d '"')" in
    openwrt)
        platform=openwrt extension=apk state=/usr/lib/sing-man/state
        arch=$(apk --print-arch)
        ;;
    debian)
        platform=debian extension=deb state=/var/lib/sing-man
        arch=$(dpkg --print-architecture)
        [ -d /run/systemd/system ] || die 'Debian requires a running systemd.'
        ;;
    *) die 'Sing Man supports OpenWrt and Debian.' ;;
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
    if download "${relay:+$relay/}$1" "$2" "${3:-180}" "${4:-67108864}"; then return 0; fi
    printf 'Download failed for %s (HTTP %s).\n' "${1##*/}" "${http_status:-000}" >&2
    if [ -n "$relay" ] && [ "${http_status:-}" != 404 ]; then
        printf '%s\n' 'Disable download acceleration to retry directly.' >&2
    fi
    [ "${http_status:-}" != 404 ] || return 4
    return 1
}

action=${1:-menu}
if [ "$#" -gt 0 ]; then shift; fi
file='' manifest='' signature='' version='' channel=stable relay='' acceleration_choice=''
while [ "$#" -gt 0 ]; do
    case "$1" in
        --direct) relay=''; acceleration_choice=1; shift ;;
        --accelerate) relay=$DEFAULT_MIRROR; acceleration_choice=1; shift ;;
        --preview) channel=preview; shift ;;
        --file|--manifest|--signature|--version)
            [ "$#" -ge 2 ] || die "Missing value for $1."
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
    [ -t 0 ] || die 'Use install or uninstall without a terminal.'
    printf 'Sing Man\n1. Install\n2. Install preview\n3. Uninstall\n> '
    IFS= read -r choice || exit 0
    case "$choice" in
        1) action=install; channel=stable ;;
        2) action=install; channel=preview ;;
        3) action=uninstall ;;
        *) exit 0 ;;
    esac
fi
case "$action" in
    install) ;;
    uninstall)
        umask 022
        if [ -x /usr/bin/sing-man ]; then exec /usr/bin/sing-man uninstall; fi
        if [ -e /etc/sing-man/core-origin.json ] || [ -L /etc/sing-man/core-origin.json ]; then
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
    *) die 'Usage: install-sing-man.sh [install [--accelerate|--direct] [--preview]|uninstall]' ;;
esac
[ -z "$version" ] || valid_version "$version" || die 'Invalid release version.'
if [ -z "$file$acceleration_choice" ] && [ -t 0 ]; then
    printf 'Enable download acceleration? [y/N] '
    IFS= read -r answer || exit 0
    case "$answer" in
        y|Y|yes|YES) relay=$DEFAULT_MIRROR ;;
        ''|n|N|no|NO) ;;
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
    [ -z "$version" ] || die 'Choose a local package or release version.'
    if [ -z "$manifest" ]; then
        manifest="$file.manifest"
        [ -f "$manifest" ] || manifest="$(dirname -- "$file")/$asset.manifest"
    fi
    signature=${signature:-$manifest.ed25519}
else
    [ -z "$manifest$signature" ] || die 'Use --file for a local package.'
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
    download_manifest "$asset" "$RELEASE_METADATA/v$version" || die 'Could not download the release manifest.'
fi
saved_key=/etc/sing-man/release.pub
printf '%s\n' "$RELEASE_KEY" > "$tmp/release.pub"
verify_manifest "$manifest" "$signature" "$tmp/release.pub" || die 'Invalid release signature.'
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
    github_download "$base/$name" "$verified" || die 'Could not download the application package.'
fi
verify_package "$verified" || die 'Invalid package checksum or size.'

mkdir -p /var/lock
exec 9>/var/lock/sm-manager.lock
flock -n 9 || die 'Another Sing Man operation is in progress.'
# Compare under the device lock in case another update finished during download.
if [ -x /usr/bin/sing-man ]; then
    installed=$(/usr/bin/sing-man version) || die 'Could not read the installed version.'
    allow_install_version "$release" "${installed#Sing Man }" || die 'Invalid installed version or attempted downgrade.'
fi
for pending in app.pending core.pending configuration.pending; do
    [ ! -e "$state/$pending" ] || die 'A Sing Man operation is unfinished.'
done
for target in app core remove-core; do
    job="$state/update-$target.json"
    if [ -f "$job" ] && grep -Eq '"state"[[:space:]]*:[[:space:]]*"updating"' "$job"; then
        die 'A Sing Man update is still in progress.'
    fi
done
restart_webui=''
if [ -f /etc/sing-man/cli-mode.json ] && grep -Eq '"webUI"[[:space:]]*:[[:space:]]*true' /etc/sing-man/cli-mode.json; then
    restart_webui=1
fi
if [ -f "$saved_key" ]; then
    printf '%s\n' "$LEGACY_RELEASE_KEY" > "$tmp/legacy.pub"
    cmp -s "$tmp/release.pub" "$saved_key" || cmp -s "$tmp/legacy.pub" "$saved_key" || die 'The installed release key differs.'
fi
if [ "$platform" = openwrt ]; then
    (umask 022; apk add --allow-untrusted --force-reinstall "$verified")
else
    (umask 022; DEBIAN_FRONTEND=noninteractive apt-get -o Dpkg::Options::=--force-confold -y --no-install-recommends --reinstall install "$verified")
fi
[ "$(sing-man version)" = "Sing Man $release" ] || die 'Installed application version mismatch.'
mkdir -p "$state"
chmod 0700 "$state"
if ! cmp -s "$tmp/release.pub" "$saved_key"; then
    key_stage=$(mktemp "$saved_key.XXXXXX")
    cp "$tmp/release.pub" "$key_stage" && mv -f "$key_stage" "$saved_key" || {
        rm -f "$key_stage"
        die 'Could not save the release key.'
    }
fi
rm -f -- "$state/app-current.$extension"
rm -rf -- "$tmp"
exec 9>&-
printf 'Installed Sing Man %s\n' "$release"
umask 022
if [ -n "$restart_webui" ]; then
    sing-man restart || die 'Could not restart the WebUI. Run sing-man restart to retry.'
fi
if [ -t 0 ]; then sing-man; else sing-man init; fi
