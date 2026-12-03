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
file='' manifest='' signature='' key='' version='' purge='' bind='' names='' port=8443 password_stdin='' mirror='' channel=stable core_preview=''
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
        --core-preview) core_preview=1; shift ;;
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
    silent=''
    if [ "$platform" = openwrt ]; then
        # The default BusyBox ash can turn off echo without an external stty.
        silent=1
    else
        if ! command -v stty >/dev/null; then
            apt-get update && DEBIAN_FRONTEND=noninteractive apt-get -y --no-install-recommends install coreutils ||
                die "Could not install terminal support (coreutils)."
        fi
        terminal=$(stty -g) || die "Could not read terminal settings."
        stty -echo || die "Could not disable terminal echo."
    fi
    printf 'Panel password: ' >&2
    IFS= read -r ${silent:+-s} first || die "Could not read the password without terminal echo."
    printf '\nConfirm password: ' >&2
    IFS= read -r ${silent:+-s} second || die "Could not read the password confirmation without terminal echo."
    if [ -n "$terminal" ]; then
        stty "$terminal" || die "Could not restore terminal settings."
        terminal=''
    fi
    printf '\n' >&2
    [ "$first" = "$second" ] || die "Passwords differ."
    password_status=0
    printf '%s\n' "$first" | sing-man "$command" "$@" || password_status=$?
    unset first second
    return "$password_status"
}

choose_bind() {
    [ -z "$bind" ] || return 0
    [ -t 0 ] || die "Set --bind to the management IP and HTTPS port."
    if [ "$action" != listen ]; then
        while :; do
            printf 'Allow public WebUI access? [y/N] ' >&2
            IFS= read -r public_access || die "Access selection cancelled."
            case "$public_access" in
                y|Y|yes|YES) address='::'; break ;;
                ''|n|N|no|NO) address=127.0.0.1; break ;;
                *) printf '%s\n' 'Enter y or n.' >&2 ;;
            esac
        done
    else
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
        [ -n "$address" ] || die 'Enter a management IP.'
    fi
    while :; do
        printf 'HTTPS port [%s]: ' "$port" >&2
        IFS= read -r selected_port || die "Port input cancelled."
        selected_port="${selected_port:-$port}"
        case "$selected_port" in
            *[!0-9]*) ;;
            *) if [ "${#selected_port}" -le 5 ] && [ "$selected_port" -ge 1 ] && [ "$selected_port" -le 65535 ]; then break; fi ;;
        esac
        printf '%s\n' 'Enter a port from 1 to 65535.' >&2
    done
    case "$address" in *:*) address="[$address]" ;; esac
    bind="$address:$selected_port"
}

start_panel() {
    sing-man restart >&2 || return
    sing-man health "$@"
}

setup_panel() {
    selected_bind=$bind
    while :; do
        choose_bind
        if password setup --bind "$bind" --names "$names"; then break; fi
        [ -z "$selected_bind$password_stdin" ] && [ -t 0 ] || return 1
        printf 'Retry WebUI setup with different access settings or port? [y/N] ' >&2
        IFS= read -r setup_answer || return 1
        case "$setup_answer" in y|Y) bind='' ;; *) return 1 ;; esac
    done
    panel_url=$(start_panel --url) || return
    printf 'Panel: %s\n' "$panel_url"
}

installed() {
    if [ "$platform" = openwrt ]; then
        apk info --exists sing-man
    else
        [ "$(dpkg-query -W -f='${Status}' sing-man 2>/dev/null)" = 'install ok installed' ]
    fi
}

install_core() {
    set -- install-core
    connection=${core_connection:-$mirror}
    [ -z "$connection" ] || set -- "$@" --connection "$connection"
    [ -z "$core_preview" ] || set -- "$@" --preview
    sing-man "$@"
}

choose_core_download() {
    printf 'Download from GitHub: [1] Direct, [2] HTTPS acceleration, [3] HTTP/SOCKS5 proxy [1]: ' >&2
    IFS= read -r choice || return 1
    case "${choice:-1}" in
        1) ;;
        2) printf 'Acceleration URL [%s]: ' "$DEFAULT_MIRROR" >&2
           IFS= read -r core_connection || return 1
           core_connection=${core_connection:-$DEFAULT_MIRROR} ;;
        3) printf 'Proxy URL (http:// or socks5://): ' >&2
           IFS= read -r core_connection || return 1
           [ -n "$core_connection" ] || return 1 ;;
        *) printf '%s\n' 'Select 1, 2 or 3.' >&2; return 1 ;;
    esac
}

install_core_with_space() {
    core_status=0
    if [ "$platform" = openwrt ] && [ -t 0 ] && [ -f "$EXPANSION_PENDING" ]; then
        printf '%s\n' 'A root partition expansion is pending.'
        expansion_status=0
        openwrt_expand || expansion_status=$?
        [ "$expansion_status" -eq 0 ] || [ "$expansion_status" -eq 2 ] || return 1
    fi
    install_core || core_status=$?
    if [ "$core_status" -eq 28 ] && [ "$platform" = openwrt ] && [ -t 0 ]; then
        printf '%s\n' 'There is not enough disk space to install sing-box.'
        expansion_status=0
        openwrt_expand || expansion_status=$?
        if [ "$expansion_status" -eq 0 ] || [ "$expansion_status" -eq 2 ]; then
            core_status=0
            install_core || core_status=$?
        fi
    fi
    return "$core_status"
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
        kernel_label='Stable only'; [ -z "$core_preview" ] || kernel_label='Include previews'
        printf '  %-15s %s\n' 'Kernel channel' "$kernel_label"
        printf '%s\n\n' "$divider"
        printf '  %s%s%s  %s\n' \
            "$accent" 1 "$reset" 'Install or repair' \
            "$accent" 2 "$reset" 'Update Sing Man' \
            "$accent" 3 "$reset" 'Uninstall Sing Man'
        printf '\n  %s%s%s  %s\n' "$accent" 4 "$reset" 'Update installer'
        printf '  %s%s%s  %s\n' "$accent" 5 "$reset" 'Change update channel'
        printf '  %s%s%s  %s\n' \
            "$accent" 6 "$reset" 'Set up WebUI' \
            "$accent" 7 "$reset" 'Reset WebUI password' \
            "$accent" 8 "$reset" 'Change WebUI address'
        if [ "$platform" = openwrt ]; then
            printf '  %s%s%s  %s\n' "$accent" 9 "$reset" 'Expand OpenWrt root partition'
        fi
        printf '  %s%s%s  %s\n' "$accent" 10 "$reset" 'Change kernel channel'
        printf '  %s%s%s  %s\n' "$accent" 11 "$reset" 'Install or retry sing-box'
        printf '\n  %s%s%s  %s\n\nOption [0-11]: ' "$accent" 0 "$reset" 'Exit'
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
            6) command=setup ;;
            7) command=passwd ;;
            8) command=listen ;;
            9) [ "$platform" = openwrt ] || { printf '%s\n' 'Choose a menu item.'; continue; }
               command='expand' ;;
            10) if [ -z "$core_preview" ]; then core_preview=1; else core_preview=''; fi; continue ;;
            11) command='kernel' ;;
            0) return 0 ;;
            *) printf '%s\n' 'Choose a menu item.'; continue ;;
        esac
        set -- "$command" --channel "$channel"
        [ -z "$mirror" ] || set -- "$@" --mirror "$mirror"
        [ -z "$core_preview" ] || set -- "$@" --core-preview
        [ -z "$clear_settings" ] || set -- "$@" --purge
        if sh "$0" "$@"; then
            if [ "$command" = self-update ] && [ "$(sh "$0" --version)" != "$INSTALLER_VERSION" ]; then
                set -- menu --channel "$channel"
                [ -z "$mirror" ] || set -- "$@" --mirror "$mirror"
                [ -z "$core_preview" ] || set -- "$@" --core-preview
                exec sh "$0" "$@"
            fi
        else
            printf '%s\n' 'Operation failed. See the message above.' >&2
        fi
    done
}

case "$action" in
    menu) menu; exit ;;
    expand) [ "$platform" = openwrt ] || die 'Expansion is available on OpenWrt.'
            openwrt_expand; exit ;;
    kernel) installed || die 'Install Sing Man first.'
            if [ -z "$mirror" ] && [ -t 0 ]; then choose_core_download || exit 1; fi
            install_core_with_space
            printf '%s\n' 'sing-box is installed.'
            exit ;;
    setup) setup_panel; exit ;;
    passwd) password passwd; exit ;;
    listen)
        choose_bind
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
    *) die "Usage: install-sing-man.sh [install|update|uninstall|self-update|setup|passwd|listen|kernel|expand]" ;;
esac

if [ "$action" = self-update ]; then
    [ -z "$file$version$key$manifest$signature" ] || die 'Script updates use the repository download.'
fi
if [ "$platform" = debian ] && [ "$action" != self-update ]; then
    systemd_state=$(systemctl show --property=SystemState --value) || die 'Could not contact the running systemd service manager.'
    case "$systemd_state" in ''|offline|unknown) die 'Could not contact the running systemd service manager.' ;; esac
fi

set --
if [ -z "$file" ] && { [ "$action" != update ] || [ -z "$version" ]; }; then
    command -v curl >/dev/null || set -- "$@" curl
    if [ ! -s /etc/ssl/certs/ca-certificates.crt ] && [ ! -s /etc/ssl/cert.pem ]; then
        if [ "$platform" = openwrt ]; then set -- "$@" ca-bundle
        else set -- "$@" ca-certificates; fi
    fi
    if [ -z "$version" ] && ! command -v jq >/dev/null; then set -- "$@" jq; fi
fi
if [ "$action" != update ] || [ -n "$file" ]; then
    if [ "$platform" = openwrt ]; then
        command -v usign >/dev/null || set -- "$@" usign
        command -v flock >/dev/null || set -- "$@" flock
    else
        command -v openssl >/dev/null || set -- "$@" openssl
        command -v flock >/dev/null || set -- "$@" util-linux
    fi
fi
apk_updated=''
if [ "$#" -gt 0 ]; then
    printf 'Preparing dependencies: %s\n' "$*"
fi
if [ "$platform" = openwrt ]; then
    if [ "$#" -gt 0 ]; then
        apk update
        apk_updated=1
        apk add "$@"
    fi
else
    if [ "$#" -gt 0 ]; then
        apt-get update
        DEBIAN_FRONTEND=noninteractive apt-get -y --no-install-recommends install "$@"
    fi
fi

tmp=$(mktemp -d)
if [ "$action" = self-update ]; then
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
    if [ -z "$file" ] && [ -n "$fresh" ] && [ -z "$apk_updated" ]; then apk update; fi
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
    if install_core_with_space; then
        printf '%s\n' 'sing-box is installed.'
    else
        core_failed=1
        printf '%s\n' 'Could not install sing-box. Use Install or retry sing-box to continue.' >&2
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
