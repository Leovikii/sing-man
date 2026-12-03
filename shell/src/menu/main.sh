# ==============================================================================
# menu::main - 主菜单
# ==============================================================================

menu::run() (
    local operation=$1
    shift
    if [[ "$operation" == core ]] && sys::core_managed; then
        log::err "Sing Man 正在管理延迟自启，请通过 WebUI 管理 Sing-box。"
        return 1
    fi
    pkg::ensure_lock_dep || { log::err "运行锁依赖准备失败。"; return 1; }
    runtime::acquire_lock || return 1
    "$@"
)

menu::core_action() {
    case "$1" in
        install) pkg::ensure_deps && sb::install ;;
        service)
            if ! sys::has_cmd sing-box; then pkg::ensure_deps || return 1; fi
            sb::require_installed && menu::sb_service ;;
        config) pkg::ensure_deps && sb::require_installed && sb::update_config_interactive ;;
    esac
}

menu::update_toolkit() {
    self::install_shortcut && self::update
}

menu::main() {
    while true; do
        local opt last=5 service_status
        ui::header 'Sing Man · sm.sh' "v$SCRIPT_VERSION"
        echo -e "  sing-box  $(sb::version) · $(sb::status)"
        echo -e "  开机自启  $(sb::autostart_status)"
        if ! sys::is_openwrt; then echo -e "  UFW       $(ufw::status_text)"; fi
        ui::divider
        echo -e "  ${GREEN}1.${PLAIN} 安装或更新 sing-box"
        echo -e "  ${GREEN}2.${PLAIN} 服务与日志"
        echo -e "  ${GREEN}3.${PLAIN} 更新配置"
        echo -e "  ${GREEN}4.${PLAIN} 卸载"
        echo -e "  ${GREEN}5.${PLAIN} 更新脚本"
        if sys::is_openwrt; then
            echo -e "  ${GREEN}8.${PLAIN} 扩大 OpenWrt 根分区"
            last=8
        else
            echo
            echo -e "  ${GREEN}6.${PLAIN} UFW 防火墙"
            echo -e "  ${GREEN}7.${PLAIN} TCP 优化"
            last=7
        fi
        echo
        echo -e "  ${GREEN}0.${PLAIN} 退出"
        ui::prompt " 选项 [0-$last]：" opt
        if [[ "$opt" =~ ^[67]$ ]] && ! sys::require_system_tools; then
            ui::pause
            continue
        fi
        case "$opt" in
            1)  menu::run core menu::core_action install; ui::pause ;;
            2)  # The service submenu handles Ctrl+C from its log viewer.
                trap ':' INT
                service_status=0
                menu::run core menu::core_action service || service_status=$?
                trap 'runtime::interrupt' INT
                [[ "$service_status" -eq 0 ]] || ui::pause ;;
            3)  menu::run core menu::core_action config; ui::pause ;;
            4)  menu::run tools self::uninstall; ui::pause ;;
            5)  if menu::run tools menu::update_toolkit && [[ "$(script_version "$INSTALL_PATH")" != "$SCRIPT_VERSION" ]]; then exit 0; fi
                ui::pause ;;
            6)  menu::run tools menu::ufw ;;
            7)  menu::run tools tcp::run; ui::pause ;;
            8)  if sys::is_openwrt; then openwrt_expand; else log::err "仅支持 OpenWrt。"; fi; ui::pause ;;
            0)  exit 0 ;;
            *)  log::err "无效选项。"; ui::pause ;;
        esac
    done
}
