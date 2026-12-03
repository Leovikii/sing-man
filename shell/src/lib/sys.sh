# ==============================================================================
# sys:: 系统探测与基本环境
# ==============================================================================

sys::has_cmd() { command -v "$1" &>/dev/null; }

sys::core_managed() {
    sys::is_openwrt && [[ -x /etc/init.d/sing-man-core-boot ]] &&
        /etc/init.d/sing-man-core-boot enabled >/dev/null 2>&1
}

sys::has_systemd() {
    sys::has_cmd systemctl && [[ -d /run/systemd/system ]] &&
        [[ "$(cat /proc/1/comm 2>/dev/null)" == "systemd" ]]
}

sys::has_procd() { [[ -r /etc/rc.common && -x /sbin/procd ]] && sys::has_cmd ubus; }

sys::require_root() {
    [[ $EUID -ne 0 ]] && { log::err "请使用 root 用户运行此脚本 (sudo -i)"; exit 1; }
}

sys::is_openwrt() { [[ "${PLATFORM:-}" == "openwrt" ]]; }

sys::require_system_tools() {
    if sys::is_openwrt; then
        log::err "此功能仅支持 Debian。"
        return 1
    fi
}

sys::require_supported() {
    local release_file="${1:-/etc/os-release}"
    local ID="" VERSION_ID=""
    if [[ ! -r "$release_file" ]]; then
        log::err "无法识别系统。支持 Debian 和 OpenWrt 25+（APK）。"
        return 1
    fi
    # shellcheck disable=SC1090
    source "$release_file"
    PLATFORM=""
    if [[ "$ID" == "openwrt" ]]; then
        if [[ ! "$VERSION_ID" =~ ^([0-9]{2,})\. ]] ||
            (( 10#${BASH_REMATCH[1]:-0} < 25 )) || ! sys::has_cmd apk; then
            log::err "需要 OpenWrt 25 或更新版本，并使用 APK。"
            return 1
        fi
        PLATFORM="openwrt"
        return 0
    fi
    if [[ "$ID" != debian ]]; then
        log::err "不支持 ${ID:-未知系统}。支持 Debian 和 OpenWrt 25+（APK）。"
        return 1
    fi
    PLATFORM="debian"
}
