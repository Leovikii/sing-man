INSTALLER_ASSET='install-sing-man.sh'

if [ "$#" -eq 1 ] && [ "$1" = --version ]; then
    printf '%s\n' "$INSTALLER_VERSION"
    exit 0
fi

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

action="${1:-menu}"
if [ "$#" -gt 0 ]; then shift; fi
file='' manifest='' signature='' key='' version='' purge='' bind='' names='' port=8443 password_stdin='' mirror='' channel=stable
while [ "$#" -gt 0 ]; do
    case "$1" in
        --file|--manifest|--signature|--key|--version|--bind|--port|--names|--mirror|--channel)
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
                --channel) channel="$2" ;;
            esac
            shift 2 ;;
        --purge) purge=1; shift ;;
        --password-stdin) password_stdin=1; shift ;;
        *) die "Unknown option: $1" ;;
    esac
done
case "$channel" in stable|preview) ;; *) die 'Choose the stable or preview channel.' ;; esac
[ -z "$mirror" ] || validate_mirror || die 'Invalid HTTPS acceleration URL.'
[ -z "$version" ] || valid_version "$version" || die 'Invalid release version.'

terminal=''
cleanup() {
    if [ -n "$terminal" ]; then stty "$terminal" || :; fi
    if [ -n "${tmp:-}" ]; then rm -rf -- "$tmp"; fi
    if [ -n "${replacement:-}" ]; then rm -f -- "$replacement"; fi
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
    sing-man restart
    sing-man health
}

setup_panel() {
    choose_bind
    password setup --bind "$bind" --names "$names"
    start_panel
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

install_core() {
    if command -v sing-box >/dev/null; then return 0; fi
    if [ "$platform" = debian ]; then
        configure_debian_core_source || return 1
        sing-man install-core
        return
    fi
    if apk info --exists sing-box; then return 0; fi
    download_manifest "sing-box-openwrt-$arch" "$metadata_base" || return 1
    if ! verify_manifest "$manifest" "$signature" || ! read_manifest "$manifest" "$arch"; then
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

menu() {
    [ -t 0 ] || die 'Use an SSH terminal or run an explicit command, such as install.'
    accent='' reset=''
    if [ -t 1 ] && [ "${TERM:-dumb}" != dumb ] && [ -z "${NO_COLOR:-}" ]; then
        accent=$(printf '\033[1;36m')
        reset=$(printf '\033[0m')
    fi
    divider='----------------------------------------'
    while :; do
        if current=$(sing-man version 2>/dev/null); then
            current=${current#Sing Man }
        else
            current='Not installed'
        fi
        label='Stable only'; [ "$channel" = stable ] || label='Include previews'
        printf '\n%sSing Man%s\n%s\n' "$accent" "$reset" "$divider"
        printf '  %-15s %s\n' 'Installed app' "$current" 'Installer' "$INSTALLER_VERSION" 'Update channel' "$label"
        printf '%s\n\n' "$divider"
        printf '  %s%s%s  %s\n' \
            "$accent" 1 "$reset" 'Install or repair' \
            "$accent" 2 "$reset" 'Update Sing Man' \
            "$accent" 3 "$reset" 'Uninstall Sing Man'
        printf '\n  %s%s%s  %s\n' "$accent" 4 "$reset" 'Update installer'
        printf '  %s%s%s  %s\n' "$accent" 5 "$reset" 'Change update channel'
        printf '\n  %s%s%s  %s\n\nOption [0-5]: ' "$accent" 0 "$reset" 'Exit'
        IFS= read -r selection || return 0
        clear_settings=''
        case "$selection" in
            1) command=install ;;
            2) command=update ;;
            3) printf 'Uninstall Sing Man and keep sing-box and its configuration? [y/N] '
               IFS= read -r answer || return 0
               case "$answer" in y|Y) command=uninstall ;; *) continue ;; esac
               printf 'Also delete Sing Man settings? [y/N] '
               IFS= read -r answer || return 0
               case "$answer" in y|Y) clear_settings=1 ;; esac ;;
            4) command=self-update ;;
            5) if [ "$channel" = stable ]; then channel=preview; else channel=stable; fi; continue ;;
            0) return 0 ;;
            *) printf '%s\n' 'Choose a menu item.'; continue ;;
        esac
        set -- "$command" --channel "$channel"
        [ -z "$mirror" ] || set -- "$@" --mirror "$mirror"
        [ -z "$clear_settings" ] || set -- "$@" --purge
        if sh "$0" "$@"; then
            if [ "$command" = self-update ] && [ "$(sh "$0" --version)" != "$INSTALLER_VERSION" ]; then
                return 0
            fi
        else
            printf '%s\n' 'Operation failed. See the message above.' >&2
        fi
    done
}

case "$action" in
    menu) menu; exit ;;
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
    install|update|self-update) ;;
    *) die "Usage: install-sing-man.sh [install|update|uninstall|self-update|setup|passwd|listen]" ;;
esac

apk_updated=''
if [ "$platform" = openwrt ]; then
    set --
    command -v curl >/dev/null || set -- "$@" curl ca-bundle
    if ! command -v usign >/dev/null; then set -- "$@" usign; fi
    if ! command -v flock >/dev/null; then set -- "$@" flock; fi
    if [ -z "$file$version" ] && ! command -v jq >/dev/null; then set -- "$@" jq; fi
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
    if [ -z "$file$version" ] && ! command -v jq >/dev/null; then set -- "$@" jq; fi
    if [ "$#" -gt 0 ]; then
        apt-get update
        DEBIAN_FRONTEND=noninteractive apt-get -y --no-install-recommends install "$@"
    fi
fi

tmp=$(mktemp -d)
if [ "$action" = self-update ]; then
    [ -z "$file$version$key$manifest$signature" ] || die 'Script updates use the repository download.'
    printf '%s\n' "$RELEASE_KEY" > "$tmp/release.pub"
    selection_status=0
    stage_script_update "$INSTALLER_ASSET" sh "$INSTALLER_VERSION" || selection_status=$?
    if [ "$selection_status" -eq 4 ]; then
        printf '%s\n' 'No newer script is available in the repository.'
        exit 0
    fi
    [ "$selection_status" -eq 0 ] || die 'Could not check for a script update.'
    mkdir -p /var/lock
    exec 9>/var/lock/sm-manager.lock
    flock -n 9 || die 'Another Sing Man operation is in progress.'
    replace_script "$0" "$INSTALLER_VERSION"
    printf 'Installer updated to %s. Run it again to continue.\n' "$version"
    exit
fi

asset="sing-man-$platform-$arch.$extension"
if [ -n "$file" ]; then
    [ -z "$version$mirror" ] || die 'Choose a release or a local package.'
    if [ -z "$manifest" ]; then
        manifest="$file.manifest"
        [ -f "$manifest" ] || manifest="$(dirname -- "$file")/$asset.manifest"
    fi
    signature=${signature:-$manifest.sig}
    cp -- "$manifest" "$tmp/local.manifest"
    cp -- "$signature" "$tmp/local.manifest.sig"
    manifest="$tmp/local.manifest" signature="$tmp/local.manifest.sig"
else
    [ -z "$manifest$signature" ] || die 'Use --file for a local package.'
    if [ -z "$mirror" ] && [ -t 0 ] && [ -z "$password_stdin" ]; then
        choose_download 1 || die "Download selection cancelled."
    fi
    current=''
    case "$action" in
        install)
            if [ -z "$version" ] && installed; then
                version=$(sing-man version) || die 'Could not read the installed version.'
                version=${version#Sing Man }
                valid_version "$version" || die 'Invalid installed version.'
            fi ;;
        update)
            current=$(sing-man version) || die 'Install Sing Man first.'
            current=${current#Sing Man }
            valid_version "$current" || die 'Invalid installed version.' ;;
    esac
    selection_status=0
    [ -n "$version" ] || select_version "$asset" "$current" || selection_status=$?
    if [ "$selection_status" -ne 0 ]; then
        [ "$selection_status" -eq 4 ] || die 'Could not check for a release.'
        if [ "$channel" = stable ] && [ "$action" = install ] && [ -t 0 ] && [ -z "$password_stdin" ]; then
            printf 'No stable release is available. Install a preview release? [y/N] '
            IFS= read -r answer || exit 0
            case "$answer" in y|Y) channel=preview; select_version "$asset" '' || die 'No preview release is available.' ;; *) exit 0 ;; esac
        elif [ "$action" = install ]; then
            die "No release is available in the $channel channel."
        else
            printf 'No newer release is available in the %s channel.\n' "$channel"
            exit 0
        fi
    fi
    if [ "$action" = update ]; then
        if [ -t 0 ] && [ -z "$password_stdin" ]; then
            printf 'Update Sing Man from %s to %s? [y/N] ' "$current" "$version"
            IFS= read -r answer || exit 0
            case "$answer" in y|Y) ;; *) exit 0 ;; esac
        fi
        sing-man update app "$version" "$mirror"
        exit
    fi
    base="$RELEASE_REPO/v$version"
    metadata_base="$RELEASE_METADATA/v$version"
    download_manifest "$asset" "$metadata_base" || die 'Could not download the release manifest.'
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
read_manifest "$manifest" "$arch" && valid_version "$release" &&
    [ "$name" = "${asset%.*}-$release.$extension" ] || die "Invalid package manifest."
if [ -z "$file" ]; then
    github_download "$base/$name" "$verified"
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
exec 9>&-
if [ -n "$fresh" ] || [ ! -f /etc/sing-man/host.json ]; then
    sing-man enable
fi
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
elif [ -t 0 ] || [ -n "$password_stdin" ]; then
    setup_panel
else
    printf '%s\n' 'Initialize over SSH with: sh install-sing-man.sh setup'
fi
[ -z "$core_failed" ]
