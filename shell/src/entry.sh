# ==============================================================================
# 入口
# ==============================================================================

main() {
    if [[ "${1:-}" == --version && $# -eq 1 ]]; then
        printf '%s\n' "$SCRIPT_VERSION"
        return
    fi
    sys::require_root
    sys::require_supported /etc/os-release || exit 1
    runtime::set_platform_paths
    if [[ "${1:-}" == --openwrt-worker ]]; then
        sys::is_openwrt || return 1
        shift
        sb::openwrt_worker "$@"
        return
    fi
    runtime::init_tmp || exit 1
    pkg::ensure_lock_dep || { log::err "运行锁依赖准备失败。"; exit 1; }
    runtime::acquire_lock || exit 1
    if sys::is_openwrt && [[ -x /etc/init.d/sing-man-core-boot ]] &&
        /etc/init.d/sing-man-core-boot enabled >/dev/null 2>&1; then
        log::err "Sing Man 正在管理延迟自启，请通过 WebUI 管理 Sing-box。"
        exit 1
    fi
    pkg::ensure_deps || { log::err "依赖准备失败，无法继续。"; exit 1; }
    self::install_shortcut || exit 1
    menu::main
}

main "$@"
