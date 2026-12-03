if [ "$#" -eq 1 ] && [ "$1" = --version ]; then
    printf '%s\n' "$SCRIPT_VERSION"
    exit 0
fi

# BusyBox ash runs this launcher before reaching the Bash-specific body.
if [ -z "${BASH_VERSION:-}" ]; then
    if ! command -v bash >/dev/null 2>&1; then
        if [ "$(id -u)" != 0 ] || ! grep -Eq '^ID=("openwrt"|openwrt)$' /etc/os-release; then
            printf '%s\n' 'Bash is unavailable. Run as root on a supported system.' >&2
            exit 1
        fi
        until apk update && apk add bash && command -v bash >/dev/null 2>&1; do
            printf '%s\n' 'Could not install Bash from the OpenWrt package sources.' >&2
            [ -t 0 ] || exit 1
            printf 'Retry dependency setup? [y/N] ' >&2
            IFS= read -r answer || exit 1
            case "$answer" in y|Y) ;; *) exit 1 ;; esac
        done
    fi
    exec bash "$0" "$@"
fi

set -uo pipefail
