# ==============================================================================
# menu::main - 主菜单
# ==============================================================================

menu::main() {
    while true; do
        local opt last=5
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
        if ! sys::is_openwrt; then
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
            1)  sb::install; ui::pause ;;
            2)  if sb::require_installed; then menu::sb_service; else ui::pause; fi ;;
            3)  sb::require_installed && sb::update_config_interactive; ui::pause ;;
            4)  self::uninstall; ui::pause ;;
            5)  if self::update && [[ "$(script_version "$INSTALL_PATH")" != "$SCRIPT_VERSION" ]]; then exit 0; fi
                ui::pause ;;
            6)  menu::ufw ;;
            7)  tcp::run; ui::pause ;;
            0)  exit 0 ;;
            *)  log::err "无效选项。"; ui::pause ;;
        esac
    done
}
