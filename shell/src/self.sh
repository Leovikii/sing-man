# ==============================================================================
# self:: 脚本自身的安装与卸载
# ==============================================================================

self::install_shortcut() {
    [[ "$0" -ef "$INSTALL_PATH" ]] && return 0
    local staged
    mkdir -p "$(dirname "$INSTALL_PATH")" || return 1
    staged=$(mktemp "$INSTALL_PATH.setup.XXXXXXXX") || return 1
    if ! { cp "$0" "$staged" && chmod 0755 "$staged" && mv -f "$staged" "$INSTALL_PATH"; }; then
        rm -f "$staged"
        log::err "无法安装 $INSTALL_PATH。"
        return 1
    fi
    log::info "启动命令：${GREEN}${SCRIPT_NAME}${PLAIN}"
}

self::update() (
    local mirror='' password_stdin='' platform=$PLATFORM
    local tmp replacement='' status=0 version base
    local dependencies=()

    sys::has_cmd curl || dependencies+=(curl)
    sys::has_cmd jq || dependencies+=(jq)
    if sys::is_openwrt; then
        sys::has_cmd usign || dependencies+=(usign)
        [[ -s /etc/ssl/cert.pem || -s /etc/ssl/certs/ca-certificates.crt ]] || dependencies+=(ca-bundle)
    else
        sys::has_cmd openssl || dependencies+=(openssl)
        [[ -s /etc/ssl/certs/ca-certificates.crt ]] || dependencies+=(ca-certificates)
    fi
    if ((${#dependencies[@]})); then
        pkg::update && pkg::install "${dependencies[@]}" || die '无法安装更新所需的依赖。'
    fi

    tmp=$(mktemp -d "$TMP_DIR/update.XXXXXX") || die '无法创建更新目录。'
    trap 'rm -rf -- "$tmp"; if [[ -n "$replacement" ]]; then rm -f -- "$replacement"; fi' EXIT
    log::info '正在检查脚本更新…'
    printf '%s\n' "$RELEASE_KEY" > "$tmp/release.pub" || die '无法写入发布公钥。'
    stage_script_update "$SCRIPT_NAME" bash "$SCRIPT_VERSION" || status=$?
    case "$status" in
        0) ;;
        4) log::info '仓库没有更新的脚本版本。'; return 0 ;;
        *) die '无法检查脚本更新。' ;;
    esac
    ui::confirm "将 $SCRIPT_NAME 从 v$SCRIPT_VERSION 更新到 v$version？" || return 0
    replace_script "$INSTALL_PATH" "$SCRIPT_VERSION"
    log::info "已更新至 v$version。请重新运行 $SCRIPT_NAME。"
)

self::uninstall() {
    if sys::has_cmd sing-box && ! sys::core_managed; then
        if ui::confirm "卸载 sing-box？"; then
            sb::uninstall
        else
            log::info "已保留 sing-box。"
        fi
        echo
    fi

    if ! sys::is_openwrt && ufw::is_installed; then
        if ui::confirm "卸载 UFW 并删除防火墙规则？"; then
            ufw::uninstall
        else
            log::info "已保留 UFW"
        fi
        echo
    fi

    if ui::confirm "删除 $SCRIPT_NAME 及其设置？"; then
        [[ -f "$INSTALL_PATH" ]] && rm -f "$INSTALL_PATH" && log::info "脚本文件已删除: $INSTALL_PATH"
        rm -rf -- "$STATE_DIR"
        log::info "已卸载 $SCRIPT_NAME。"
        exit 0
    else
        log::info "已保留管理脚本。"
    fi
}
