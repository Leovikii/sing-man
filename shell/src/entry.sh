# ==============================================================================
# 入口
# ==============================================================================

main() {
    sys::require_root
    sys::require_supported /etc/os-release || exit 1
    runtime::set_platform_paths
    runtime::init_tmp || exit 1
    menu::main
}

main "$@"
