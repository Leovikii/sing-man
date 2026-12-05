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
    if download "${relay:+$relay/}$1" "$2" "${3:-180}"; then return 0; fi
    printf 'Download failed for %s (HTTP %s).\n' "${1##*/}" "${http_status:-000}" >&2
    if [ -n "$relay" ]; then
        printf '%s\n' 'Disable download acceleration to retry directly.' >&2
    fi
    [ "${http_status:-}" != 404 ] || return 4
    return 1
}

action=${1:-menu}
if [ "$#" -gt 0 ]; then shift; fi
file='' manifest='' signature='' version='' channel=stable relay=$DEFAULT_MIRROR direct_choice=''
while [ "$#" -gt 0 ]; do
    case "$1" in
        --direct) relay=''; direct_choice=1; shift ;;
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
    printf 'Sing Man\n1. Install\n2. Uninstall\n> '
    IFS= read -r choice || exit 0
    case "$choice" in
        1) action=install ;;
        2) action=uninstall ;;
        *) exit 0 ;;
    esac
fi
case "$action" in
    install) ;;
    uninstall) exec sing-man uninstall ;;
    *) die 'Usage: install-sing-man.sh [install [--direct|--preview]|uninstall]' ;;
esac
[ -z "$version" ] || valid_version "$version" || die 'Invalid release version.'
if [ -z "$file$direct_choice" ] && [ -t 0 ]; then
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
    command -v usign >/dev/null || set -- "$@" usign
    command -v flock >/dev/null || set -- "$@" flock
    [ "$#" -eq 0 ] || { apk update && apk add "$@"; } || die 'Could not prepare installer tools.'
else
    command -v openssl >/dev/null || set -- "$@" openssl
    command -v flock >/dev/null || set -- "$@" util-linux
    [ "$#" -eq 0 ] || { apt-get update && DEBIAN_FRONTEND=noninteractive apt-get -y --no-install-recommends install "$@"; } ||
        die 'Could not prepare installer tools.'
fi

tmp=$(mktemp -d)
cache=''
trap 'rm -rf -- "$tmp"; if [ -n "$cache" ]; then rm -f -- "$cache"; fi' EXIT
trap 'exit 1' INT HUP TERM
asset="sing-man-$platform-$arch.$extension"
if [ -n "$file" ]; then
    [ -z "$version" ] || die 'Choose a local package or release version.'
    if [ -z "$manifest" ]; then
        manifest="$file.manifest"
        [ -f "$manifest" ] || manifest="$(dirname -- "$file")/$asset.manifest"
    fi
    signature=${signature:-$manifest.sig}
else
    [ -z "$manifest$signature" ] || die 'Use --file for a local package.'
    selection=0
    [ -n "$version" ] || select_version "$asset" '' || selection=$?
    if [ "$selection" -eq 4 ] && [ "$channel" = stable ] && [ -t 0 ]; then
        printf 'No stable release is available. Install a preview? [y/N] '
        IFS= read -r answer || exit 0
        case "$answer" in
            y|Y|yes|YES)
                channel=preview
                select_version "$asset" '' || die 'No eligible preview release found.'
                ;;
            *) exit 0 ;;
        esac
    elif [ "$selection" -ne 0 ]; then
        die "Could not select a $channel release."
    fi
    base="$RELEASE_REPO/v$version"
    download_manifest "$asset" "$RELEASE_METADATA/v$version" || die 'Could not download the release manifest.'
fi
saved_key=/etc/sing-man/release.pub
if [ -f "$saved_key" ]; then
    cp "$saved_key" "$tmp/release.pub"
else
    printf '%s\n' "$RELEASE_KEY" > "$tmp/release.pub"
fi
verify_manifest "$manifest" "$signature" || die 'Invalid release signature.'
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
if [ -f "$saved_key" ]; then
    cmp -s "$tmp/release.pub" "$saved_key" || die 'The installed release key differs.'
fi
if [ "$platform" = openwrt ]; then
    apk add --allow-untrusted --force-reinstall "$verified"
else
    DEBIAN_FRONTEND=noninteractive apt-get -o Dpkg::Options::=--force-confold -y --no-install-recommends --reinstall install "$verified"
fi
[ "$(sing-man version)" = "Sing Man $release" ] || die 'Installed application version mismatch.'
mkdir -p "$state"
chmod 0700 "$state"
if [ ! -f "$saved_key" ]; then
    cp "$tmp/release.pub" "$saved_key"
    chmod 0600 "$saved_key"
fi
cache=$(mktemp "$state/app-current.XXXXXX")
cp "$verified" "$cache"
chmod 0600 "$cache"
mv "$cache" "$state/app-current.$extension"
cache=''
exec 9>&-
printf 'Installed Sing Man %s\n' "$release"
if [ -t 0 ]; then sing-man; else sing-man init; fi
