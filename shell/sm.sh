#!/bin/bash
#
# sm.sh - Sing-box / 系统工具一体化管理脚本
# 自动生成 — 修改请编辑 shell/src/* 后运行 `bash shell/build.sh`
#

set -uo pipefail

SCRIPT_VERSION="0.1.0-alpha.4"

# >>> src/config.sh
# ==============================================================================
# 全局常量、临时目录、信号陷阱
# ==============================================================================

SCRIPT_NAME="sm.sh"
PLATFORM=""
INSTALL_PATH="/usr/local/bin/$SCRIPT_NAME"
SAGERNET_GPG_FINGERPRINT="2C317FBD5D886B4E89BAE8DA6D9152172A2B2F0C"

STATE_DIR="/var/lib/sm"
CONFIG_URL_FILE="$STATE_DIR/default_url"
CONFIG_DATE_FILE="$STATE_DIR/config_last_update"
SB_CONFIG_DIR="/etc/sing-box"
SB_CONFIG_FILE="$SB_CONFIG_DIR/config.json"
SB_RELEASE_URL="https://api.github.com/repos/SagerNet/sing-box/releases/latest"
SB_BINARY_FILE="/usr/bin/sing-box"
SB_INIT_FILE="/etc/init.d/sing-box"
SB_UCI_FILE="/etc/config/sing-box"
TCPX_URL="https://github.com/ylx2016/Linux-NetSpeed/raw/master/tcpx.sh"
LOCK_FILE="/run/lock/sm-manager.lock"
SYSTEMCTL_TIMEOUT=30
APT_LOCK_TIMEOUT=60
APT_NETWORK_TIMEOUT=30

# 用 $'...' 在赋值时就把 \033 解析成真 ESC 字节，
# 让 read -p / printf "%s" 等不解析转义的场景也能正常带色
RED=$'\033[31m'
GREEN=$'\033[32m'
YELLOW=$'\033[33m'
BLUE=$'\033[34m'
PLAIN=$'\033[0m'

TMP_DIR=""
LOCK_HELD=0
_DEPS_CHECKED=0

runtime::set_platform_paths() {
    if sys::is_openwrt; then
        INSTALL_PATH="/usr/bin/$SCRIPT_NAME"
        STATE_DIR="/etc/sm"
        LOCK_FILE="/var/lock/sm-manager.lock"
    fi
    CONFIG_URL_FILE="$STATE_DIR/default_url"
    CONFIG_DATE_FILE="$STATE_DIR/config_last_update"
}

runtime::init_tmp() {
    [[ -n "$TMP_DIR" && -d "$TMP_DIR" ]] && return 0

    TMP_DIR=$(mktemp -d /tmp/sm_manager.XXXXXXXX) || {
        log::err "无法创建安全临时目录。"
        return 1
    }
    if ! chmod 0700 "$TMP_DIR"; then
        rm -rf -- "$TMP_DIR"
        TMP_DIR=""
        log::err "无法设置临时目录权限。"
        return 1
    fi
}

runtime::acquire_lock() {
    mkdir -p "$(dirname "$LOCK_FILE")" || {
        log::err "无法创建运行锁目录。"
        return 1
    }

    if ! command -v flock >/dev/null 2>&1; then
        log::err "系统缺少 flock 命令，无法安全防止多实例并发运行。"
        return 1
    fi
    exec 9>"$LOCK_FILE" || return 1
    if ! flock -n 9; then
        log::err "检测到另一个管理脚本实例正在运行，请稍后重试。"
        return 1
    fi
    LOCK_HELD=1
}

cleanup() {
    [[ -n "${TMP_DIR:-}" && -d "$TMP_DIR" ]] && rm -rf -- "$TMP_DIR"
    if [[ "${LOCK_HELD:-0}" -eq 1 ]]; then
        exec 9>&-
        LOCK_HELD=0
    fi
    return 0
}
trap cleanup EXIT
trap 'echo -e "\n${YELLOW}[WARN]${PLAIN} 接收到退出指令，脚本终止。"; exit 130' INT TERM HUP

# >>> src/lib/log.sh
# ==============================================================================
# log:: 日志输出
# ==============================================================================

log::info() { printf '%s[INFO]%s %s\n' "$GREEN" "$PLAIN" "$1"; }
log::warn() { printf '%s[WARN]%s %s\n' "$YELLOW" "$PLAIN" "$1"; }
log::err()  { printf '%s[ERROR]%s %s\n' "$RED" "$PLAIN" "$1"; }
log::step() { printf '%s[*]%s %s\n' "$BLUE" "$PLAIN" "$1"; }

# >>> src/lib/ui.sh
# ==============================================================================
# ui:: 终端 UI 工具（菜单/输入/确认）
# ==============================================================================

ui::clear()   { clear; }

# 缩进 1 空格让上下文呼吸，色调统一蓝色
ui::divider() { echo -e "${BLUE} ──────────────────────────────────────────────${PLAIN}"; }

# 不画封闭 box —— 含 CJK 字符时 printf "%-Ns" 永远对不齐右侧 │，
# 且 │ ─ 这些方框字在不同终端下宽度歧义（East Asian Ambiguous Width）
ui::header() {
    local title="$1" subtitle="${2:-}"
    ui::clear
    echo
    echo -e "${BLUE} ──────────────────────────────────────────────${PLAIN}"
    if [[ -n "$subtitle" ]]; then
        echo -e "  ${BLUE}❯${PLAIN} ${BLUE}${title}${PLAIN}  ${GREEN}${subtitle}${PLAIN}"
    else
        echo -e "  ${BLUE}❯${PLAIN} ${BLUE}${title}${PLAIN}"
    fi
    echo -e "${BLUE} ──────────────────────────────────────────────${PLAIN}"
}

ui::confirm() {
    local prompt="$1" ans
    read -r -p "$prompt (y/N): " ans || exit 130
    [[ "${ans,,}" == "y" ]]
}

ui::prompt() {
    local prompt="$1" varname="$2" flag="${3:-}"
    if [[ "$flag" == "-e" ]]; then
        read -e -r -p "$prompt" "${varname?}" || exit 130
    else
        read -r -p "$prompt" "${varname?}" || exit 130
    fi
}

ui::pause() { read -n 1 -s -r -p "按任意键继续..." || exit 130; echo; }

# >>> src/lib/sys.sh
# ==============================================================================
# sys:: 系统探测与基本环境
# ==============================================================================

sys::has_cmd() { command -v "$1" &>/dev/null; }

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

# >>> src/lib/version.sh
# ==============================================================================
# version:: SemVer 校验与比较
# ==============================================================================

version::is_valid() {
    local version="${1#v}"
    [[ "$version" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-([0-9A-Za-z-]+)(\.[0-9A-Za-z-]+)*)?(\+([0-9A-Za-z-]+)(\.[0-9A-Za-z-]+)*)?$ ]] || return 1

    local without_build="${version%%+*}"
    [[ "$without_build" == *-* ]] || return 0
    local prerelease="${without_build#*-}" identifier
    local identifiers=()
    IFS='.' read -r -a identifiers <<< "$prerelease"
    for identifier in "${identifiers[@]}"; do
        if [[ "$identifier" =~ ^[0-9]+$ && "$identifier" != "0" && "$identifier" == 0* ]]; then
            return 1
        fi
    done
}

version::is_prerelease() {
    local version="${1#v}"
    version::is_valid "$version" && [[ "${version%%+*}" == *-* ]]
}

# 输出 -1、0、1，分别表示左侧版本较小、相同、较大。
version::compare() {
    local left="${1#v}" right="${2#v}"
    local LC_ALL=C
    version::is_valid "$left" && version::is_valid "$right" || return 2

    left="${left%%+*}"
    right="${right%%+*}"
    local left_pre="" right_pre=""
    if [[ "$left" == *-* ]]; then
        left_pre="${left#*-}"
        left="${left%%-*}"
    fi
    if [[ "$right" == *-* ]]; then
        right_pre="${right#*-}"
        right="${right%%-*}"
    fi

    local left_core=() right_core=() index
    IFS='.' read -r -a left_core <<< "$left"
    IFS='.' read -r -a right_core <<< "$right"
    for index in 0 1 2; do
        if (( 10#${left_core[$index]} > 10#${right_core[$index]} )); then
            printf '1\n'
            return 0
        elif (( 10#${left_core[$index]} < 10#${right_core[$index]} )); then
            printf '%s\n' '-1'
            return 0
        fi
    done

    if [[ -z "$left_pre" && -z "$right_pre" ]]; then
        printf '0\n'
        return 0
    elif [[ -z "$left_pre" ]]; then
        printf '1\n'
        return 0
    elif [[ -z "$right_pre" ]]; then
        printf '%s\n' '-1'
        return 0
    fi

    local left_ids=() right_ids=() left_id right_id max
    IFS='.' read -r -a left_ids <<< "$left_pre"
    IFS='.' read -r -a right_ids <<< "$right_pre"
    max=${#left_ids[@]}
    (( ${#right_ids[@]} > max )) && max=${#right_ids[@]}
    for (( index=0; index<max; index++ )); do
        if (( index >= ${#left_ids[@]} )); then
            printf '%s\n' '-1'
            return 0
        elif (( index >= ${#right_ids[@]} )); then
            printf '1\n'
            return 0
        fi
        left_id="${left_ids[$index]}"
        right_id="${right_ids[$index]}"
        [[ "$left_id" == "$right_id" ]] && continue

        if [[ "$left_id" =~ ^[0-9]+$ && "$right_id" =~ ^[0-9]+$ ]]; then
            if (( 10#$left_id > 10#$right_id )); then
                printf '1\n'
            else
                printf '%s\n' '-1'
            fi
        elif [[ "$left_id" =~ ^[0-9]+$ ]]; then
            printf '%s\n' '-1'
        elif [[ "$right_id" =~ ^[0-9]+$ ]]; then
            printf '1\n'
        elif [[ "$left_id" > "$right_id" ]]; then
            printf '1\n'
        else
            printf '%s\n' '-1'
        fi
        return 0
    done
    printf '0\n'
}

version::gt() {
    local result
    result=$(version::compare "$1" "$2") || return 1
    [[ "$result" -gt 0 ]]
}

version::ge() {
    local result
    result=$(version::compare "$1" "$2") || return 1
    [[ "$result" -ge 0 ]]
}

# >>> src/lib/net.sh
# ==============================================================================
# net:: 网络下载（统一 UA / 超时 / 重试）
# ==============================================================================

net::fetch() {
    local url="$1" limit="${2:-60}"
    [[ "$url" == https://* ]] || {
        log::err "拒绝非 HTTPS 下载地址。"
        return 1
    }
    if sys::has_cmd curl; then
        curl --fail --location --compressed --retry 1 --retry-max-time "$limit" --connect-timeout 5 --max-time "$limit" \
            --proto '=https' --proto-redir '=https' \
            --silent --show-error -A "sing-box/1.0" "$url"
    else
        wget --https-only -q -O- -T "$limit" -t 2 --user-agent="sing-box/1.0" "$url"
    fi
}

net::download() {
    local url="$1" dest="$2"
    [[ "$url" == https://* ]] || {
        log::err "拒绝非 HTTPS 下载地址。"
        return 1
    }
    if sys::has_cmd curl; then
        curl --fail --location --retry 3 --connect-timeout 10 --max-time 180 \
            --proto '=https' --proto-redir '=https' \
            --silent --show-error -A "sing-box/1.0" -o "$dest" "$url"
    else
        wget --https-only -q -T 180 -t 3 --user-agent="sing-box/1.0" -O "$dest" "$url"
    fi
}

# >>> src/lib/pkg.sh
# ==============================================================================
# pkg:: 软件包管理（APT / APK）
# ==============================================================================

pkg::_apt() {
    apt-get \
        -o "DPkg::Lock::Timeout=${APT_LOCK_TIMEOUT}" \
        -o "Acquire::http::Timeout=${APT_NETWORK_TIMEOUT}" \
        -o "Acquire::https::Timeout=${APT_NETWORK_TIMEOUT}" \
        -o "Acquire::Retries=2" \
        "$@"
}

pkg::_apt_noninteractive() {
    DEBIAN_FRONTEND=noninteractive pkg::_apt "$@"
}

pkg::update() {
    if sys::is_openwrt; then
        if [[ "${1:-}" == "quiet" ]]; then apk update >/dev/null 2>&1; else apk update; fi
        return $?
    fi
    if [[ "${1:-}" == "quiet" ]]; then
        pkg::_apt update >/dev/null 2>&1
    else
        pkg::_apt update
    fi
}

pkg::install() {
    if sys::is_openwrt; then apk add "$@"; else pkg::_apt_noninteractive install -y "$@"; fi
}
pkg::install_quiet() { pkg::install "$@" >/dev/null 2>&1; }
pkg::purge()         { sys::require_system_tools && pkg::_apt_noninteractive purge -y "$@"; }

# 必须先补齐 flock 才能获取运行锁；这里只安装锁依赖，不做其他初始化。
pkg::ensure_lock_dep() {
    sys::has_cmd flock && return 0
    log::info "正在安装 flock…"
    local package="util-linux"
    sys::is_openwrt && package="flock"
    pkg::update && pkg::install "$package" && sys::has_cmd flock
}

# 静默模式失败时回退到 verbose 模式重跑，让用户看到真实 apt 错误
pkg::ensure_deps() {
    [[ $_DEPS_CHECKED -eq 1 ]] && return 0

    local missing=()
    local spec cmd package
    local command_packages=(
        "jq:jq"
    )
    if sys::is_openwrt; then
        command_packages+=("curl:curl" "install:coreutils-install" "cmp:diffutils"
            "realpath:coreutils-realpath" "timeout:coreutils-timeout" "uci:uci")
    else
        command_packages+=("tar:tar" "gpg:gnupg")
    fi

    for spec in "${command_packages[@]}"; do
        cmd="${spec%%:*}"
        package="${spec#*:}"
        sys::has_cmd "$cmd" || missing+=("$package")
    done

    # curl 与 wget 只需存在一个；全部缺失时优先安装 curl。
    if ! sys::is_openwrt && ! sys::has_cmd curl && ! sys::has_cmd wget; then
        missing+=("curl")
    fi

    # ca-certificates 没有同名命令，必须按软件包状态检查。
    if sys::is_openwrt; then
        apk info --exists ca-bundle >/dev/null 2>&1 || missing+=("ca-bundle")
    elif ! dpkg-query -W -f='${Status}' ca-certificates 2>/dev/null | grep -q '^install ok installed$'; then
        missing+=("ca-certificates")
    fi

    if [[ ${#missing[@]} -gt 0 ]]; then
        log::info "正在安装依赖：${missing[*]}"
        if ! pkg::update quiet; then
            log::warn "软件源索引刷新失败。"
            pkg::update || return 1
        fi
        if ! pkg::install_quiet "${missing[@]}"; then
            log::warn "正在重试安装依赖…"
            if ! pkg::install "${missing[@]}"; then
                log::err "依赖安装失败: ${missing[*]}"
                return 1
            fi
        fi
    fi
    _DEPS_CHECKED=1
}

pkg::add_gpg_key() {
    local url="$1" dest="$2" expected_fingerprint="${3:-}" mode="${4:-}"
    local staged
    staged=$(mktemp "${dest}.new.XXXXXXXX") || return 1
    if [[ "$mode" == "--dearmor" ]]; then
        if ! net::fetch "$url" | gpg --dearmor --yes -o "$staged"; then
            rm -f -- "$staged"
            return 1
        fi
    else
        if ! net::fetch "$url" > "$staged" || [[ ! -s "$staged" ]]; then
            rm -f -- "$staged"
            return 1
        fi
    fi
    if [[ -n "$expected_fingerprint" ]]; then
        local actual_fingerprint
        actual_fingerprint=$(gpg --batch --show-keys --with-colons "$staged" 2>/dev/null |
            awk -F: '$1 == "fpr" {print toupper($10); exit}')
        if [[ "$actual_fingerprint" != "${expected_fingerprint^^}" ]]; then
            rm -f -- "$staged"
            log::err "GPG 密钥指纹校验失败。"
            return 1
        fi
    fi
    chmod 0644 "$staged" || { rm -f -- "$staged"; return 1; }
    mv -f -- "$staged" "$dest"
}

pkg::write_repo() {
    local content="$1" dest="$2"
    local staged
    staged=$(mktemp "${dest}.new.XXXXXXXX") || return 1
    if ! printf '%s\n' "$content" > "$staged" || ! chmod 0644 "$staged"; then
        rm -f -- "$staged"
        return 1
    fi
    mv -f -- "$staged" "$dest"
}

# >>> src/lib/svc.sh
# ==============================================================================
# svc:: systemd / OpenWrt procd 服务封装
# ==============================================================================

svc::_require_systemd() {
    if ! sys::has_systemd; then
        log::err "当前环境未运行 systemd，无法管理系统服务。"
        return 1
    fi
}

svc::_procd() {
    local name="$1" action="$2"
    if [[ "$name" != "sing-box" || ! -x "$SB_INIT_FILE" ]] || ! sys::has_procd; then
        log::err "未找到可用的 OpenWrt procd / Sing-box init 服务。"
        return 1
    fi
    case "$action" in
        start|restart|enable)
            uci -q export sing-box >/dev/null || return 1
            if ! svc::_uci_allows_start; then
                # UCI 关闭时手动启动仍需保持有效自启关闭。
                if [[ "$action" != enable ]]; then
                    timeout "$SYSTEMCTL_TIMEOUT" "$SB_INIT_FILE" disable || return 1
                fi
                uci set sing-box.main.enabled=1 && uci commit sing-box || return 1
            fi ;;
    esac
    timeout "$SYSTEMCTL_TIMEOUT" "$SB_INIT_FILE" "$action"
}

svc::_action() {
    local name="$1" action="$2"
    if sys::is_openwrt; then
        svc::_procd "$name" "$action"
    else
        svc::_require_systemd && timeout "$SYSTEMCTL_TIMEOUT" systemctl "$action" "$name"
    fi
}

svc::is_active() {
    if sys::is_openwrt; then
        [[ "$1" == "sing-box" ]] || return 1
        timeout "$SYSTEMCTL_TIMEOUT" ubus call service list '{"name":"sing-box"}' 2>/dev/null |
            jq -e '."sing-box".instances // {} | any(.[]; .running == true)' >/dev/null 2>&1
    else
        sys::has_systemd && timeout "$SYSTEMCTL_TIMEOUT" systemctl is-active --quiet "$1"
    fi
}
svc::start()     { svc::_action "$1" start; }
svc::stop()      { svc::_action "$1" stop 2>/dev/null; }
svc::restart()   { svc::_action "$1" restart; }
svc::enable()    { svc::_action "$1" enable; }
svc::disable()   { svc::_action "$1" disable; }

# 与 OpenWrt config_get_bool 的原生真值一致。
svc::_uci_allows_start() {
    case "$(uci -q get sing-box.main.enabled)" in 1|on|true|yes|enabled) return 0 ;; *) return 1 ;; esac
}

# 只查询，不改变服务或 UCI；未知/超时不能显示为已关闭。
svc::autostart_state() {
    local name="$1" state rc=0
    if sys::is_openwrt; then
        if [[ "$name" != sing-box || ! -x "$SB_INIT_FILE" ]]; then echo not-found; return 0; fi
        if ! sys::has_procd; then echo unavailable; return 1; fi
        timeout "$SYSTEMCTL_TIMEOUT" "$SB_INIT_FILE" enabled >/dev/null 2>&1 || rc=$?
        case "$rc" in
            0)
                uci -q export sing-box >/dev/null 2>&1 || { echo unknown; return 1; }
                if svc::_uci_allows_start; then echo enabled; else echo blocked; fi ;;
            1) echo disabled ;;
            *) echo unknown; return 1 ;;
        esac
    else
        if ! sys::has_systemd; then echo unavailable; return 1; fi
        state=$(timeout "$SYSTEMCTL_TIMEOUT" systemctl is-enabled "$name" 2>/dev/null) || rc=$?
        if [[ "$rc" -ne 0 && "$rc" -ne 1 && "$rc" -ne 4 ]]; then echo unknown; return 1; fi
        case "$state" in
            enabled|disabled|masked|masked-runtime|enabled-runtime|static|indirect|alias|generated|transient|linked|linked-runtime|not-found) echo "$state" ;;
            *) echo unknown; return 1 ;;
        esac
    fi
}

svc::set_autostart() {
    local name="$1" desired="$2" state
    state=$(svc::autostart_state "$name") || { log::err "无法查询开机自启状态。"; return 1; }
    case "$state" in
        masked*) log::err "服务已被 systemd 屏蔽，请先自行解除 mask。"; return 1 ;;
        not-found) log::err "未找到服务，请先安装核心。"; return 1 ;;
    esac
    case "$desired" in
        enabled) svc::enable "$name" || return 1 ;;
        disabled) svc::disable "$name" || return 1 ;;
        *) return 1 ;;
    esac
    state=$(svc::autostart_state "$name") || return 1
    if [[ "$state" != "$desired" ]]; then
        log::err "开机自启设置未生效（$state），请检查原生服务配置。"
        return 1
    fi
}

# 包维护脚本可能改变开机启动；升级成功、失败和回滚均恢复原选择。
svc::restore_autostart() {
    local name="$1" previous="$2" current
    current=$(svc::autostart_state "$name") || return 1
    [[ "$current" == "$previous" ]] && return 0
    case "$previous" in
        enabled|disabled) svc::set_autostart "$name" "$previous" ;;
        blocked)
            sys::is_openwrt || return 1
            uci set sing-box.main.enabled=0 && uci commit sing-box &&
                timeout "$SYSTEMCTL_TIMEOUT" "$SB_INIT_FILE" enable &&
                [[ "$(svc::autostart_state "$name")" == blocked ]] ;;
        *) log::err "包更新改变了特殊自启状态（$previous → $current），请手动恢复。"; return 1 ;;
    esac
}

svc::wait_active() {
    local attempts=0
    while (( attempts < 5 )); do
        if svc::is_active "$1"; then
            # procd 异步启动；避免将启动后立即崩溃的进程误报为成功。
            if sys::is_openwrt; then sleep 1; fi
            svc::is_active "$1" && return 0
        fi
        ((attempts += 1))
        sleep 1
    done
    return 1
}

svc::log_hint() {
    if sys::is_openwrt; then printf 'logread -e sing-box'; else printf 'journalctl -u sing-box'; fi
}

svc::logs()      {
    if ! sys::is_openwrt; then svc::_require_systemd || return 1; fi
    trap - INT
    if sys::is_openwrt; then logread -f -e "$1"; else journalctl -u "$1" -f -o cat; fi
    trap 'echo -e "\n${YELLOW}[WARN]${PLAIN} 接收到退出指令，脚本终止。"; exit 130' INT TERM HUP
}

svc::ensure_running() {
    local name="$1"
    local ok_msg="${2:-$name 已启动}"
    local fail_msg="${3:-$name 启动失败，请检查 $(svc::log_hint)}"
    if ! svc::set_autostart "$name" enabled; then
        log::warn "无法设置 $name 开机启动。"
        return 1
    fi
    if ! svc::start "$name"; then
        log::warn "$fail_msg"
        return 1
    fi
    if svc::wait_active "$name"; then
        log::info "$ok_msg"
        return 0
    else
        log::warn "$fail_msg"
        return 1
    fi
}

RELEASE_KEY='untrusted comment: public key cd6db70ab0781a65
RWTNbbcKsHgaZZyS9P/JqdIAW/76EaIqHnig3XQ9nxLE+k6V6pnRwlft'
# Shared release selection, download and verification.
DEFAULT_MIRROR='https://gh-proxy.org'
RELEASE_REPO='https://github.com/Leovikii/sing-man/releases/download'
RELEASE_API='https://api.github.com/repos/Leovikii/sing-man/releases'

die() { printf '%s\n' "$*" >&2; exit 1; }
download() {
    http_status=$(curl -fsL --proto '=https' --proto-redir '=https' --connect-timeout 8 \
        --max-time "${3:-180}" -w '%{http_code}' -o "$2" "$1")
}

validate_mirror() {
    printf '%s\n' "$mirror" | grep -Eq '^https://[A-Za-z0-9.-]+(:[0-9]+)?(/[A-Za-z0-9._~/-]*)?$'
}

choose_download() {
    printf 'Download from GitHub: [1] Direct, [2] HTTPS acceleration [%s]: ' "$1" >&2
    IFS= read -r choice || return 1
    case "${choice:-$1}" in
        1) mirror='' ;;
        2)
            printf 'Acceleration URL [%s]: ' "$DEFAULT_MIRROR" >&2
            IFS= read -r mirror || return 1
            mirror=${mirror:-$DEFAULT_MIRROR}
            validate_mirror || { printf '%s\n' 'Invalid HTTPS acceleration URL.' >&2; return 1; }
            ;;
        *) printf '%s\n' 'Select 1 or 2.' >&2; return 1 ;;
    esac
}

github_download() {
    if download "${mirror:+${mirror%/}/}$1" "$2" "${3:-180}"; then return 0; fi
    [ "${http_status:-}" != 404 ] || return 4
    printf 'Could not download %s (HTTP %s).\n' "${1##*/}" "${http_status:-000}" >&2
    [ -t 0 ] && [ -z "$password_stdin" ] || return 1
    next=2
    [ -z "$mirror" ] || next=1
    choose_download "$next" || return 1
    if download "${mirror:+${mirror%/}/}$1" "$2" "${3:-180}"; then return 0; fi
    [ "${http_status:-}" != 404 ] || return 4
    return 1
}

valid_version() {
    printf '%s\n' "$1" | grep -Eq '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(alpha|beta|rc)\.(0|[1-9][0-9]*))?$'
}

select_version() {
    endpoint="$RELEASE_API/latest"
    [ "$channel" = stable ] || endpoint="$RELEASE_API?per_page=20"
    github_download "$endpoint" "$tmp/releases.json" 12 || return "$?"
    [ -s "$tmp/releases.json" ] || return 1
    if ! version=$(jq -r --arg asset "$1" --arg installed "$2" --arg channel "$channel" '
        def decimal:
            select(length > 0 and (. == "0" or (startswith("0") | not))
                and (explode | all(.[]; . >= 48 and . <= 57))) | tonumber;
        def order:
            split("-") as $parts | select($parts | length <= 2)
            | ($parts[0] | split(".")) as $core | select($core | length == 3)
            | [$core[] | decimal] as $base | select($base | length == 3)
            | if ($parts | length) == 1 then $base + [3, 0]
              else ($parts[1] | split(".")) as $pre | select($pre | length == 2)
                | {alpha: 0, beta: 1, rc: 2}[$pre[0]] as $stage | select($stage != null)
                | ($pre[1] | decimal) as $number | $base + [$stage, $number]
              end;
        (if type == "array" then . elif type == "object" and has("tag_name") then [.] else error("invalid release response") end)
        | map(select(.draft == false and ($channel != "stable" or .prerelease == false)
            and any(.assets[]; .name == $asset))
            | .tag_name | select(startswith("v")) | ltrimstr("v")
            | select($channel != "stable" or (contains("-") | not))
            | . as $version | {version: $version, order: order}
            | select($installed == "" or .order > ($installed | order)))
        | max_by(.order) | .version // empty
    ' "$tmp/releases.json"); then return 1; fi
    [ -n "$version" ] || return 4
    valid_version "$version"
}

verify_manifest() {
    if [ "$platform" = openwrt ]; then
        usign -V -p "$tmp/release.pub" -m "$1" -x "$2"
        return
    fi
    sed -n '2p' "$tmp/release.pub" | base64 -d > "$tmp/key.raw" || return 1
    sed -n '2p' "$2" | base64 -d > "$tmp/sig.raw" || return 1
    [ "$(wc -c < "$tmp/key.raw")" -eq 42 ] && [ "$(wc -c < "$tmp/sig.raw")" -eq 74 ] || return 1
    [ "$(head -c 2 "$tmp/key.raw")" = Ed ] && cmp -s -n 10 "$tmp/key.raw" "$tmp/sig.raw" || return 1
    # SubjectPublicKeyInfo prefix for a 32-byte Ed25519 key.
    { printf '\060\052\060\005\006\003\053\145\160\003\041\000'; tail -c 32 "$tmp/key.raw"; } > "$tmp/key.der" || return 1
    tail -c 64 "$tmp/sig.raw" > "$tmp/signature" || return 1
    openssl pkeyutl -verify -pubin -keyform DER -inkey "$tmp/key.der" -rawin -in "$1" -sigfile "$tmp/signature" >/dev/null
}

read_manifest() {
    read -r release target name digest size extra < "$1" || return 1
    [ -z "$extra" ] && [ "$target" = "$2" ] || return 1
    [ -z "$version" ] || [ "$release" = "$version" ] || return 1
    case "$size" in *[!0-9]*|'') return 1 ;; esac
    case "$digest" in *[!a-f0-9]*|'') return 1 ;; esac
    [ "${#digest}" = 64 ]
}

download_manifest() {
    manifest="$tmp/$1.manifest"
    signature="$manifest.sig"
    github_download "$base/$1.manifest" "$manifest" &&
        github_download "$base/$1.manifest.sig" "$signature"
}

verify_package() {
    [ "$(wc -c < "$1" | tr -d ' ')" = "$size" ] || return 1
    actual=$(sha256sum "$1") || return 1
    [ "${actual%% *}" = "$digest" ]
}

script_version() {
    sed -n -e "s/^INSTALLER_VERSION='\([^']*\)'$/\1/p" -e 's/^SCRIPT_VERSION="\([^"]*\)"$/\1/p' "$1"
}

stage_script_update() {
    download_manifest "$1" || die 'Could not download the script manifest.'
    verify_manifest "$manifest" "$signature" || die 'Invalid script signature.'
    read_manifest "$manifest" any && [ "$name" = "$1" ] || die 'Invalid script manifest.'
    github_download "$base/$1" "$tmp/script" || die 'Could not download the script.'
    verify_package "$tmp/script" && "$2" -n "$tmp/script" || die 'Invalid script download.'
    [ "$(script_version "$tmp/script")" = "$version" ] || die 'Script version does not match its manifest.'
}

replace_script() {
    [ -f "$1" ] && [ ! -L "$1" ] || die 'The installed script must be a regular file.'
    [ "$(script_version "$1")" = "$2" ] || die 'The script changed. Run it again.'
    replacement=$(mktemp "$1.update.XXXXXX") || die 'Could not stage the script replacement.'
    cp -- "$tmp/script" "$replacement" && chmod 0755 "$replacement" &&
        mv -f -- "$replacement" "$1" || die 'Could not replace the script.'
    replacement=''
}
# >>> src/self.sh
# ==============================================================================
# self:: 脚本自身的安装与卸载
# ==============================================================================

self::install_shortcut() {
    [[ "$(realpath "$0")" == "$(realpath "$INSTALL_PATH" 2>/dev/null)" ]] && return 0
    mkdir -p "$(dirname "$INSTALL_PATH")" || return 1
    if ! install -m 0755 "$0" "$INSTALL_PATH"; then
        log::err "无法安装 $INSTALL_PATH。"
        return 1
    fi
    log::info "启动命令：${GREEN}${SCRIPT_NAME}${PLAIN}"
}

self::update() (
    local selection channel=stable mirror='' password_stdin='' platform=$PLATFORM
    local tmp replacement='' status=0 version base
    local dependencies=()

    ui::prompt '更新渠道 [1 正式版 / 2 含预览版，默认 1]：' selection
    case "$selection" in
        ''|1) ;;
        2) channel=preview ;;
        *) log::err '无效选项。'; return 1 ;;
    esac

    sys::has_cmd curl || dependencies+=(curl)
    if sys::is_openwrt; then
        sys::has_cmd usign || dependencies+=(usign)
    else
        sys::has_cmd openssl || dependencies+=(openssl)
    fi
    if ((${#dependencies[@]})); then
        pkg::update && pkg::install "${dependencies[@]}" || die '无法安装更新所需的依赖。'
    fi

    tmp=$(mktemp -d "$TMP_DIR/update.XXXXXX") || die '无法创建更新目录。'
    trap 'rm -rf -- "$tmp"; if [[ -n "$replacement" ]]; then rm -f -- "$replacement"; fi' EXIT
    log::info '正在检查脚本更新…'
    select_version "$SCRIPT_NAME" "$SCRIPT_VERSION" || status=$?
    case "$status" in
        0) ;;
        4) log::info '所选渠道没有更新。'; return 0 ;;
        *) die '无法检查脚本更新。' ;;
    esac
    ui::confirm "将 $SCRIPT_NAME 从 v$SCRIPT_VERSION 更新到 v$version？" || return 0
    printf '%s\n' "$RELEASE_KEY" > "$tmp/release.pub" || die '无法写入发布公钥。'
    base="$RELEASE_REPO/v$version"
    stage_script_update "$SCRIPT_NAME" bash
    replace_script "$INSTALL_PATH" "$SCRIPT_VERSION"
    log::info "已更新至 v$version。请重新运行 $SCRIPT_NAME。"
)

self::uninstall() {
    if sys::has_cmd sing-box; then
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

# >>> src/modules/sb.sh
# ==============================================================================
# sb:: Sing-box 业务模块
# ==============================================================================

sb::status() {
    if svc::is_active sing-box; then
        echo -e "${GREEN}运行中${PLAIN}"
    elif sys::has_cmd sing-box; then
        echo -e "${RED}已停止${PLAIN}"
    else
        echo -e "${YELLOW}未安装${PLAIN}"
    fi
}

sb::autostart_status() {
    local state
    state=$(svc::autostart_state sing-box) || state="${state:-unknown}"
    case "$state" in
        enabled) echo -e "${GREEN}已启用${PLAIN}" ;;
        disabled) echo -e "${YELLOW}已关闭${PLAIN}" ;;
        blocked) echo -e "${YELLOW}未生效（UCI 已关闭）${PLAIN}" ;;
        masked*) echo -e "${RED}已屏蔽（masked）${PLAIN}" ;;
        enabled-runtime) echo -e "${YELLOW}临时启用（重启失效）${PLAIN}" ;;
        not-found) echo -e "${YELLOW}未安装服务${PLAIN}" ;;
        unavailable) echo -e "${YELLOW}不可用（服务管理器未运行）${PLAIN}" ;;
        unknown) echo -e "${YELLOW}未知（查询失败）${PLAIN}" ;;
        *) echo -e "${YELLOW}非独立自启（$state）${PLAIN}" ;;
    esac
}

sb::set_autostart() {
    if svc::set_autostart sing-box "$1"; then
        log::info "开机自启: $(sb::autostart_status)（当前运行状态不变）"
    else
        log::err "设置开机自启失败。"
        return 1
    fi
}

sb::version() {
    if sys::has_cmd sing-box; then
        sing-box version 2>/dev/null | head -n 1 | awk '{print $3}'
    else
        echo "N/A"
    fi
}

sb::install() {
    if sys::is_openwrt; then sb::install_openwrt; return $?; fi
    log::info "正在安装或更新 sing-box…"

    local had_package=0 was_active=0 autostart=""
    if sys::has_cmd sing-box; then
        had_package=1
        autostart=$(svc::autostart_state sing-box) || {
            log::err "无法读取原自启设置，已取消更新。"; return 1;
        }
        svc::is_active sing-box && was_active=1
    fi

    mkdir -p /etc/apt/keyrings
    pkg::add_gpg_key "https://sing-box.app/gpg.key" "/etc/apt/keyrings/sagernet.asc" \
        "$SAGERNET_GPG_FINGERPRINT" || {
        log::err "Sing-box GPG 密钥下载失败。"; return 1; }

    pkg::write_repo \
        "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/sagernet.asc] https://deb.sagernet.org/ * *" \
        /etc/apt/sources.list.d/sagernet.list || {
        log::err "写入 Sing-box 软件源失败。"
        return 1
    }

    if ! pkg::update quiet; then
        log::warn "正在重试刷新软件源…"
        pkg::update || return 1
    fi
    local install_rc=0
    pkg::install sing-box || install_rc=$?
    if [[ "$had_package" -eq 1 ]]; then
        svc::restore_autostart sing-box "$autostart" || return 1
        if [[ "$was_active" -eq 0 ]]; then
            svc::stop sing-box || return 1
        fi
    fi
    if [[ "$install_rc" -ne 0 ]]; then
        log::err "安装失败，请检查软件包输出及网络连接。"; return 1
    fi
    if [[ "$had_package" -eq 0 ]]; then
        svc::ensure_running sing-box "Sing-box 安装成功并已启动！"
    elif [[ "$was_active" -eq 1 ]]; then
        svc::restart sing-box && svc::wait_active sing-box || {
            log::err "核心已更新，但服务启动失败，请检查 $(svc::log_hint)。"; return 1;
        }
    fi
}

sb::uninstall() {
    if sys::is_openwrt; then sb::uninstall_openwrt; return $?; fi
    log::warn "即将卸载 Sing-box 及其软件源、密钥"
    ui::confirm "确认卸载?" || { log::info "取消卸载"; return; }

    svc::stop sing-box
    svc::disable sing-box
    if ! pkg::purge sing-box; then
        log::err "Sing-box 卸载失败，软件源和配置均未清理。"
        return 1
    fi

    rm -f /etc/apt/sources.list.d/sagernet.list
    rm -f /etc/apt/keyrings/sagernet.asc

    # 配置目录内有用户拉下来或手写的 config.json 以及历史证书目录，
    # 默认保留并询问是否清理
    if [[ -d "$SB_CONFIG_DIR" ]] && ui::confirm "是否同时删除配置目录 $SB_CONFIG_DIR?"; then
        rm -rf -- "$SB_CONFIG_DIR"
        log::info "$SB_CONFIG_DIR 已删除"
    fi

    log::info "Sing-box 已卸载"
}

sb::require_installed() {
    if sys::is_openwrt; then sb::require_openwrt_package || return 1; fi
    if ! sys::has_cmd sing-box; then
        log::warn "未安装 sing-box。"
        if ui::confirm "是否立即安装 Sing-box?"; then
            sb::install || return 1
        else
            return 1
        fi
    fi
    return 0
}

sb::get_default_url() {
    if [[ -n "$CONFIG_URL_FILE" && -f "$CONFIG_URL_FILE" ]]; then
        chmod 0700 "$(dirname "$CONFIG_URL_FILE")" 2>/dev/null || return 1
        chmod 0600 "$CONFIG_URL_FILE" 2>/dev/null || return 1
        cat "$CONFIG_URL_FILE"
    fi
}

sb::set_default_url() {
    local state_dir
    state_dir=$(dirname "$CONFIG_URL_FILE")
    mkdir -p "$state_dir" || return 1
    chmod 0700 "$state_dir" || return 1
    printf '%s\n' "$1" > "$CONFIG_URL_FILE" || return 1
    chmod 0600 "$CONFIG_URL_FILE"
}

sb::get_last_update_date() {
    if [[ -n "$CONFIG_DATE_FILE" && -f "$CONFIG_DATE_FILE" ]]; then
        chmod 0700 "$(dirname "$CONFIG_DATE_FILE")" 2>/dev/null || return 1
        chmod 0600 "$CONFIG_DATE_FILE" 2>/dev/null || return 1
        cat "$CONFIG_DATE_FILE"
    fi
}

sb::set_last_update_date() {
    local state_dir
    state_dir=$(dirname "$CONFIG_DATE_FILE")
    mkdir -p "$state_dir" || return 1
    chmod 0700 "$state_dir" || return 1
    date "+%Y-%m-%d %H:%M:%S" > "$CONFIG_DATE_FILE" || return 1
    chmod 0600 "$CONFIG_DATE_FILE"
}

sb::update_config_interactive() {
    if sys::is_openwrt; then sb::sync_openwrt_config_path || return 1; fi
    local default_url
    default_url=$(sb::get_default_url)
    local last_date
    last_date=$(sb::get_last_update_date)

    if [[ -n "$last_date" ]]; then
        echo -e "上次配置更新日期: ${YELLOW}${last_date}${PLAIN}"
    fi

    local new_url
    if [[ -z "$default_url" ]]; then
        ui::prompt "请输入配置下载链接: " new_url -e
        if [[ -z "$new_url" ]]; then
            log::err "链接不能为空，操作取消。"
            return 1
        fi
    else
        echo -e "当前已保存默认配置链接（为保护敏感信息不显示具体内容）"
        ui::prompt "配置链接（回车沿用）：" new_url -e
        [[ -z "$new_url" ]] && new_url="$default_url"
    fi

    if [[ ! "$new_url" =~ ^https://.+ ]]; then
        log::err "输入链接不合法，必须以 https:// 开头。"
        return 1
    fi

    local url="$new_url"
    mkdir -p "$TMP_DIR"
    local tmp_conf="$TMP_DIR/config.json"

    log::info "正在下载配置…"
    if ! net::download "$url" "$tmp_conf"; then
        log::err "下载失败，请检查 URL 是否正确或网络是否畅通。"
        return 1
    fi

    if [[ ! -s "$tmp_conf" ]]; then
        log::err "下载的文件为空或不存在，下载失败。"
        return 1
    fi
    chmod 0600 "$tmp_conf" || {
        log::err "无法限制临时配置文件权限。"
        return 1
    }

    log::step "正在校验配置…"
    if ! sing-box check -c "$tmp_conf"; then
        log::err "配置校验失败。请查看上方的 sing-box 错误。"
        return 1
    fi

    mkdir -p "$SB_CONFIG_DIR" || {
        log::err "无法创建配置目录 $SB_CONFIG_DIR。"
        return 1
    }
    local target_conf="$SB_CONFIG_FILE"

    if [[ -f "$target_conf" ]]; then
        if cmp -s -- "$target_conf" "$tmp_conf"; then
            log::info "配置文件校验通过，但内容未发生变化。"
            chmod 0600 "$target_conf" || return 1
            if [[ "$new_url" != "$default_url" ]] && ! sb::set_default_url "$new_url"; then
                log::err "保存默认配置链接失败。"
                return 1
            fi
            sb::set_last_update_date || log::warn "配置已验证，但保存更新时间失败。"
            return 0
        fi
    fi

    # 在目标目录内暂存，保证替换动作在同一文件系统内完成。
    local staged_conf backup_conf had_old=0
    staged_conf=$(mktemp "$SB_CONFIG_DIR/.config.json.new.XXXXXXXX") || {
        log::err "无法创建配置暂存文件。"
        return 1
    }
    backup_conf="$SB_CONFIG_DIR/.config.json.backup.$$"
    if ! install -m 0600 "$tmp_conf" "$staged_conf"; then
        rm -f -- "$staged_conf"
        log::err "无法写入配置暂存文件。"
        return 1
    fi

    if [[ -f "$target_conf" ]]; then
        had_old=1
        if ! cp -p -- "$target_conf" "$backup_conf"; then
            rm -f -- "$staged_conf"
            log::err "无法备份原配置，已取消更新。"
            return 1
        fi
    fi
    if ! mv -f -- "$staged_conf" "$target_conf"; then
        rm -f -- "$staged_conf" "$backup_conf"
        log::err "写入配置文件失败，原配置未被替换。"
        return 1
    fi
    if ui::confirm "是否重启 Sing-box 服务?"; then
        if svc::restart sing-box && svc::wait_active sing-box; then
            rm -f -- "$backup_conf"
            log::info "服务已重启。"
        else
            log::err "服务重启失败，正在恢复旧配置。"
            if [[ "$had_old" -eq 1 && -f "$backup_conf" ]]; then
                if mv -f -- "$backup_conf" "$target_conf" && chmod 0600 "$target_conf"; then
                    if ! { svc::restart sing-box && svc::wait_active sing-box; } >/dev/null 2>&1; then
                        log::err "旧配置已恢复，但服务仍无法启动，请检查 $(svc::log_hint)。"
                    fi
                else
                    log::err "自动恢复旧配置失败，请立即检查 $backup_conf。"
                fi
            else
                rm -f -- "$target_conf"
            fi
            return 1
        fi
    else
        rm -f -- "$backup_conf"
    fi

    if [[ "$new_url" != "$default_url" ]] && ! sb::set_default_url "$new_url"; then
        log::warn "配置已应用，但保存默认配置链接失败。"
    fi
    sb::set_last_update_date || log::warn "配置已应用，但保存更新时间失败。"
    log::info "配置已更新。"
}

# >>> src/modules/sb_openwrt.sh
# ==============================================================================
# OpenWrt: 官方 GitHub 正式版 APK，软件包与服务均使用原生机制
# ==============================================================================

sb::require_openwrt_package() {
    if ! apk info --exists sing-box >/dev/null 2>&1 &&
        { sys::has_cmd sing-box || [[ -e "$SB_INIT_FILE" || -L "$SB_INIT_FILE" ]]; }; then
        log::err "检测到非 APK 安装的 sing-box。请先备份并迁移。"
        return 1
    fi
    if sys::has_cmd sing-box && [[ "$(command -v sing-box)" != "$SB_BINARY_FILE" ]]; then
        log::err "PATH 中有另一个 sing-box。请先解决路径冲突。"; return 1
    fi
}

sb::sync_openwrt_config_path() {
    local configured
    configured=$(uci -q get sing-box.main.conffile) || configured=""
    configured="${configured:-/etc/sing-box/config.json}"
    if [[ "$configured" != /* ]]; then
        log::err "UCI 的 conffile 必须是绝对路径。"; return 1
    fi
    SB_CONFIG_FILE="$configured"
    SB_CONFIG_DIR=$(dirname "$configured")
}

sb::openwrt_asset() {
    local release="$1" version="$2" arch asset url digest
    arch=$(apk --print-arch) || return 1
    [[ "$arch" =~ ^[a-zA-Z0-9_-]+$ ]] || { log::err "无法识别 APK 架构。"; return 1; }
    asset="sing-box_${version}_openwrt_${arch}.apk"
    url="https://github.com/SagerNet/sing-box/releases/download/v${version}/${asset}"
    digest=$(jq -er --arg name "$asset" --arg url "$url" --arg tag "v$version" '
        select(.tag_name == $tag and .draft == false and .prerelease == false) |
        [.assets[] | select(.name == $name and .browser_download_url == $url)] |
        select(length == 1) | .[0].digest' <<< "$release") || {
        log::err "正式版缺少当前架构的官方 OpenWrt APK: $asset"; return 1;
    }
    if [[ ! "$digest" =~ ^sha256:([0-9a-fA-F]{64})$ ]]; then
        log::err "官方 APK 缺少有效 SHA-256 摘要，已取消安装。"; return 1
    fi
    printf '%s\t%s\n' "$url" "$digest"
}

sb::download_openwrt_apk() {
    local release="$1" version="$2" dest="$3" asset url digest actual
    asset=$(sb::openwrt_asset "$release" "$version") || return 1
    IFS=$'\t' read -r url digest <<< "$asset"
    local arch
    arch=$(apk --print-arch) || return 1
    log::info "正在下载官方 OpenWrt APK v$version ($arch)..."
    net::download "$url" "$dest" || return 1
    actual=$(sha256sum "$dest" | awk '{print $1}') || return 1
    digest="${digest#sha256:}"
    if [[ "${actual,,}" != "${digest,,}" ]]; then
        log::err "APK SHA-256 校验失败，未执行安装。"; return 1
    fi
}

sb::openwrt_release_version() {
    local release="$1" tag version
    tag=$(jq -er 'select(.draft == false and .prerelease == false) | .tag_name' <<< "$release") || return 1
    version="${tag#v}"
    version::is_valid "$version" && ! version::is_prerelease "$version" || return 1
    printf '%s\n' "$version"
}

sb::openwrt_release() {
    local url="$SB_RELEASE_URL"
    if [[ $# -ne 0 ]]; then url="${url%/latest}/tags/v$1"; fi
    net::fetch "$url" 8
}

# The server runs this entry under its own transaction lock.
sb::openwrt_worker() {
    local release version
    case "${1:-}" in
        service)
            case "${2:-}" in
                start|stop|restart|enable|disable) svc::_procd sing-box "$2" ;;
                *) return 2 ;;
            esac ;;
        check)
            release=$(sb::openwrt_release) || return 1
            version=$(sb::openwrt_release_version "$release") || return 1
            sb::openwrt_asset "$release" "$version" >/dev/null || return 1
            printf '%s\n' "$version" ;;
        download)
            version="${2:-}"
            version::is_valid "$version" && ! version::is_prerelease "$version" && [[ "${3:-}" == /* ]] || return 1
            release=$(sb::openwrt_release "$version") || return 1
            sb::download_openwrt_apk "$release" "$version" "$3" ;;
        *) return 2 ;;
    esac
}

sb::restore_openwrt_package() {
    local version="$1" was_active="$2" release
    local previous="$TMP_DIR/sing-box-previous.apk"
    log::warn "正在尝试通过原生 APK 恢复上一正式版 v$version..."
    release=$(sb::openwrt_release "$version") &&
        sb::download_openwrt_apk "$release" "$version" "$previous" &&
        apk add --allow-untrusted "$previous" || {
        log::err "原生 APK 回滚失败，配置已保留，请检查 $(svc::log_hint) 并手动恢复核心。"; return 1
    }
    if [[ "$was_active" -eq 1 ]]; then
        svc::start sing-box && svc::wait_active sing-box || {
            log::err "上一版 APK 已恢复，但服务仍无法启动，请检查 $(svc::log_hint)。"; return 1;
        }
    fi
}

sb::install_openwrt() {
    sb::require_openwrt_package || return 1
    sb::sync_openwrt_config_path || return 1
    if ! sys::has_procd; then
        log::err "当前环境缺少原生 procd / ubus，无法安装服务。"; return 1
    fi
    local release version current="" had_package=0 was_active=0 autostart=""
    log::info "正在检查 sing-box 正式版…"
    release=$(sb::openwrt_release) || return 1
    version=$(sb::openwrt_release_version "$release") || {
        log::err "GitHub 未返回有效的正式版。"; return 1;
    }
    if apk info --exists sing-box >/dev/null 2>&1; then
        had_package=1
        current=$(sb::version)
        if version::ge "$current" "$version"; then
            log::info "当前核心 v$current 已是最新或更新，无需替换。"; return 0
        fi
        autostart=$(svc::autostart_state sing-box) || {
            log::err "无法读取原自启设置，已取消更新。"; return 1;
        }
        svc::is_active sing-box && was_active=1
    fi
    local package="$TMP_DIR/sing-box.apk" extracted="$TMP_DIR/sing-box-package"
    sb::download_openwrt_apk "$release" "$version" "$package" || return 1
    rm -rf -- "$extracted" && mkdir -p "$extracted" || return 1
    # 官方 APK 未使用系统信任的仓库签名；仅对已核对 GitHub 摘要的本地文件放行。
    if ! apk extract --allow-untrusted --destination "$extracted" "$package"; then
        log::err "APK 提取失败，未执行安装。"; return 1
    fi
    local candidate="$extracted/usr/bin/sing-box" candidate_version config="$SB_CONFIG_FILE" new_config=0
    if ! candidate_version=$("$candidate" version | awk 'NR == 1 {print $3}') || [[ "$candidate_version" != "$version" ]]; then
        log::err "APK 核心无法运行或版本不匹配，未执行安装。"; return 1
    fi
    if [[ ! -f "$config" ]]; then
        config="$TMP_DIR/sing-box-default.json"
        printf '%s\n' '{"log":{"level":"info"},"inbounds":[],"outbounds":[{"type":"direct","tag":"direct"}]}' > "$config" || return 1
        new_config=1
    fi
    if ! "$candidate" check -c "$config"; then
        log::err "现有配置不兼容新核心，原软件包及服务未修改。"; return 1
    fi
    rm -rf -- "$extracted" || return 1
    # 不执行全局 upgrade；依赖与包文件的安装和配置保护交由 APK 处理。
    if ! apk add --allow-untrusted "$package"; then
        if [[ "$had_package" -eq 1 ]]; then
            svc::restore_autostart sing-box "$autostart" || log::err "恢复原自启设置失败。"
        fi
        log::err "Sing-box APK 安装失败，请检查 APK 输出及设备软件源。"; return 1
    fi
    if [[ "$had_package" -eq 1 ]]; then
        svc::restore_autostart sing-box "$autostart" || return 1
        if [[ "$was_active" -eq 0 ]]; then svc::stop sing-box || return 1; fi
    fi
    if [[ "$new_config" -eq 1 ]]; then
        # 官方示例含固定密码及监听端口；首次安装使用无入站的基础配置。
        mkdir -p "$SB_CONFIG_DIR" && install -m 0600 "$config" "$SB_CONFIG_FILE" || return 1
    fi
    if [[ "$had_package" -eq 0 ]]; then
        svc::ensure_running sing-box || return 1
    elif [[ "$was_active" -eq 1 ]]; then
        if ! { svc::restart sing-box && svc::wait_active sing-box; }; then
            log::err "新软件包启动失败。"
            svc::stop sing-box || log::warn "停止服务失败。"
            if version::is_valid "$current" && ! version::is_prerelease "$current"; then
                local rollback_rc=0
                sb::restore_openwrt_package "$current" "$was_active" || rollback_rc=$?
                svc::restore_autostart sing-box "$autostart" || return 1
                [[ "$rollback_rc" -eq 0 ]] || return 1
            fi
            return 1
        fi
    fi
    log::info "已安装 sing-box v$version。"
    if [[ "$new_config" -eq 1 ]]; then
        log::info "基础配置未监听端口。请应用实际配置，并设置网络及防火墙。"
    fi
}

sb::uninstall_openwrt() {
    sb::require_openwrt_package || return 1
    sb::sync_openwrt_config_path || return 1
    if ! apk info --exists sing-box >/dev/null 2>&1; then log::info "Sing-box APK 未安装。"; return 0; fi
    ui::confirm "确认通过 APK 卸载 Sing-box?（共享依赖将保留）" || return 0
    svc::stop sing-box && svc::disable sing-box || {
        log::err "停止服务或禁用开机启动失败，未卸载软件包。"; return 1;
    }
    # 避免 apk del 顺带移除因核心安装而引入的共享组件。
    local dependencies=() dependency dependency_info
    dependency_info=$(apk info --installed --depends sing-box) || return 1
    while IFS= read -r dependency; do
        [[ -z "$dependency" || "$dependency" == *' '* ]] || dependencies+=("$dependency")
    done < <(sed '1d;/^$/d' <<< "$dependency_info")
    if [[ ${#dependencies[@]} -gt 0 ]]; then
        apk add "${dependencies[@]}" || { log::err "无法保留 Sing-box 依赖，已取消卸载。"; return 1; }
    fi
    local backup
    backup=$(mktemp -d "$TMP_DIR/uninstall.XXXXXXXX") || return 1
    if [[ -f "$SB_CONFIG_FILE" ]]; then cp -p -- "$SB_CONFIG_FILE" "$backup/config" || return 1; fi
    if [[ -f "$SB_UCI_FILE" ]]; then cp -p -- "$SB_UCI_FILE" "$backup/uci" || return 1; fi
    apk del sing-box || { log::err "Sing-box APK 卸载失败，配置未清理。"; return 1; }
    hash -r
    if [[ -f "$backup/config" ]]; then
        mkdir -p "$(dirname "$SB_CONFIG_FILE")" && cp -p -- "$backup/config" "$SB_CONFIG_FILE" || return 1
    fi
    if [[ -f "$backup/uci" ]]; then
        mkdir -p "$(dirname "$SB_UCI_FILE")" && cp -p -- "$backup/uci" "$SB_UCI_FILE" || return 1
    fi
    if ui::confirm "是否同时删除配置文件 $SB_CONFIG_FILE 及 $SB_UCI_FILE?"; then
        rm -f -- "$SB_CONFIG_FILE" "$SB_UCI_FILE" || return 1
    fi
    log::info "Sing-box APK 已卸载。"
}

# >>> src/modules/tcp.sh
# ==============================================================================
# tcp:: TCP 网络优化（运行外部脚本）
# ==============================================================================

tcp::run() {
    sys::require_system_tools || return 1
    mkdir -p "$TMP_DIR"
    local tcp_local="$TMP_DIR/install_tcp.sh"

    log::info "正在下载 TCP 优化脚本..."
    if net::download "$TCPX_URL" "$tcp_local"; then
        chmod +x "$tcp_local"
        bash "$tcp_local"
    else
        log::err "TCP 脚本下载失败。"
        return 1
    fi
}

# >>> src/modules/ufw.sh
# ==============================================================================
# ufw:: UFW 防火墙业务模块
# ==============================================================================

ufw::is_installed() { ! sys::is_openwrt && sys::has_cmd ufw; }

# 加 timeout 防止某些 nf_tables 状态下 ufw status numbered 卡死
ufw::_status_numbered() {
    timeout 5 ufw status numbered 2>/dev/null
}

ufw::is_enabled() {
    sys::has_cmd ufw && LC_ALL=C timeout 5 ufw status verbose 2>/dev/null | head -n1 | grep -q "Status: active"
}

ufw::status_text() {
    if ! ufw::is_installed; then
        echo -e "${RED}未安装${PLAIN}"
    elif ufw::is_enabled; then
        echo -e "${GREEN}已启用${PLAIN}"
    else
        echo -e "${YELLOW}未启用${PLAIN}"
    fi
}

ufw::_require() {
    sys::require_system_tools || return 1
    if ! ufw::is_installed; then
        log::err "UFW 未安装，请先安装 UFW"
        return 1
    fi
}

ufw::_detect_ssh_ports() {
    local detected=""

    # SSH_CONNECTION: 客户端IP 客户端端口 服务端IP 服务端端口
    if [[ -n "${SSH_CONNECTION:-}" ]]; then
        local connection_port
        connection_port=$(awk '{print $4}' <<< "$SSH_CONNECTION")
        [[ "$connection_port" =~ ^[0-9]+$ ]] && detected+="$connection_port"$'\n'
    fi

    if sys::has_cmd sshd; then
        detected+=$(sshd -T 2>/dev/null | awk '$1 == "port" && $2 ~ /^[0-9]+$/ {print $2}')
        detected+=$'\n'
    fi

    printf '%s' "$detected" | awk '$1 >= 1 && $1 <= 65535' | sort -nu
}

ufw::_get_ssh_ports() {
    local detected input port
    local ports=()
    detected=$(ufw::_detect_ssh_ports)
    if [[ -n "$detected" ]]; then
        printf '%s\n' "$detected"
        return 0
    fi

    log::warn "未检测到 SSH 端口。请手动指定，以免失联。" >&2
    ui::prompt "SSH 端口（以空格分隔）：" input
    [[ -n "$input" ]] || return 1
    read -r -a ports <<< "$input"
    for port in "${ports[@]}"; do
        if [[ ! "$port" =~ ^[0-9]+$ ]] || (( port < 1 || port > 65535 )); then
            log::err "无效的 SSH 端口: $port" >&2
            return 1
        fi
        printf '%s\n' "$port"
    done | sort -nu
}

ufw::_rule_exists() {
    local spec="$1"
    LC_ALL=C timeout 5 ufw status 2>/dev/null |
        awk -v spec="$spec" '$1 == spec && $2 == "ALLOW" {found=1} END {exit !found}'
}

ufw::_rollback_added_rules() {
    local rules_name="$1" index
    local -n rules_ref="$rules_name"
    for (( index=${#rules_ref[@]}-1; index>=0; index-- )); do
        ufw --force delete allow "${rules_ref[$index]}" >/dev/null 2>&1 ||
            log::warn "自动回滚规则 ${rules_ref[$index]} 失败，请手动检查 UFW。"
    done
}

ufw::_ensure_allow() {
    local port="$1" proto="$2" comment="$3" added_name="$4"
    local spec="${port}/${proto}"
    local -n added_ref="$added_name"
    ufw::_rule_exists "$spec" && return 0
    if ufw::allow "$port" "$proto" "$comment"; then
        added_ref+=("$spec")
        return 0
    fi
    return 1
}

ufw::ensure_baseline_rules() {
    sys::require_system_tools || return 1
    local ssh_ports port
    # 通过 nameref 传给 _ensure_allow / _rollback_added_rules。
    # shellcheck disable=SC2034
    local added_rules=()
    if ! ssh_ports=$(ufw::_get_ssh_ports) || [[ -z "$ssh_ports" ]]; then
        log::err "未取得有效 SSH 端口；为避免失联，不会启用 UFW。"
        return 1
    fi

    log::warn "确保放行检测到的 SSH 端口及 80/443 端口 (TCP/UDP、IPv4/IPv6 双栈)"
    log::info "检测到 SSH 端口: $(tr '\n' ' ' <<< "$ssh_ports" | sed 's/[[:space:]]*$//')"
    while IFS= read -r port; do
        if ! ufw::_ensure_allow "$port" tcp "SSH TCP" added_rules ||
           ! ufw::_ensure_allow "$port" udp "SSH UDP" added_rules; then
            ufw::_rollback_added_rules added_rules
            return 1
        fi
    done <<< "$ssh_ports"

    if ! ufw::_ensure_allow 80 tcp "HTTP TCP" added_rules ||
       ! ufw::_ensure_allow 80 udp "HTTP UDP" added_rules ||
       ! ufw::_ensure_allow 443 tcp "HTTPS TCP" added_rules ||
       ! ufw::_ensure_allow 443 udp "HTTPS UDP" added_rules; then
        ufw::_rollback_added_rules added_rules
        return 1
    fi
}

ufw::install() {
    sys::require_system_tools || return 1
    if ufw::is_installed; then
        log::warn "UFW 已经安装，正在检查更新..."
        if ! pkg::update quiet; then
            log::err "软件源刷新失败，无法检查 UFW 更新。"
            return 1
        fi
        if apt list --upgradable 2>/dev/null | grep -q "^ufw/"; then
            log::info "发现 UFW 更新"
            if ui::confirm "是否更新 UFW?"; then
                if pkg::install_quiet ufw; then
                    log::info "UFW 更新完成"
                else
                    log::err "UFW 更新失败。"
                    return 1
                fi
            else
                log::info "跳过更新"
            fi
        else
            log::info "UFW 已是最新版本"
        fi
        ufw::ensure_baseline_rules
    fi

    log::info "正在安装 UFW..."
    if ! pkg::update quiet; then
        log::err "软件源刷新失败，无法安装 UFW。"
        return 1
    fi
    if ! pkg::install_quiet ufw; then
        log::err "UFW 安装失败"
        return 1
    fi

    log::info "UFW 安装成功"
    ufw::ensure_baseline_rules || return 1

    log::step "正在启用 UFW..."
    if echo "y" | ufw enable >/dev/null 2>&1; then
        log::info "UFW 已自动启用"
        return 0
    else
        log::err "UFW 启用失败"
        return 1
    fi
}

ufw::enable() {
    sys::require_system_tools || return 1
    ufw::_require || return
    ufw::ensure_baseline_rules || return 1
    if echo "y" | ufw enable >/dev/null 2>&1; then
        log::info "UFW 已启用"
        return 0
    else
        log::err "UFW 启用失败"
        return 1
    fi
}

ufw::disable() {
    sys::require_system_tools || return 1
    ufw::_require || return
    if ufw disable >/dev/null 2>&1; then
        log::info "UFW 已禁用"
        return 0
    else
        log::err "UFW 禁用失败"
        return 1
    fi
}

ufw::reload() {
    sys::require_system_tools || return 1
    ufw::_require || return
    if ufw reload >/dev/null 2>&1; then
        log::info "UFW 已重启"
        return 0
    else
        log::err "UFW 重启失败"
        return 1
    fi
}

ufw::uninstall() {
    sys::require_system_tools || return 1
    if ! ufw::is_installed; then
        log::warn "UFW 未安装"
        return
    fi
    log::warn "即将卸载 UFW 及其所有配置"
    ui::confirm "确认卸载?" || { log::info "取消卸载"; return; }

    ufw disable >/dev/null 2>&1
    if ! pkg::purge ufw >/dev/null 2>&1; then
        log::err "UFW 卸载失败，已保留现有配置。"
        return 1
    fi
    rm -rf /etc/ufw /lib/ufw /var/lib/ufw
    log::info "UFW 已完全卸载"
}

ufw::allow() {
    sys::require_system_tools || return 1
    local port="$1" proto="$2" comment="${3:-Port ${1}/${2}}"
    if ufw allow "${port}/${proto}" comment "$comment" >/dev/null 2>&1; then
        log::info "已放行 ${port}/${proto} (IPv4/IPv6)"
    else
        log::err "添加规则失败: ${port}/${proto}"
        return 1
    fi
}

ufw::list_numbered() {
    ufw::_require || return
    ufw::_status_numbered
}

ufw::add_rule_interactive() {
    ufw::_require || return
    log::info "规则适用于 IPv4 和 IPv6。"
    local input
    ui::prompt "端口/协议（如 2222/tcp）：" input

    if [[ ! "$input" =~ ^([0-9]+)/(tcp|udp)$ ]]; then
        log::err "格式错误，请使用 端口/协议 格式（输入: $input）"
        return 1
    fi
    local port="${BASH_REMATCH[1]}"
    local proto="${BASH_REMATCH[2]}"
    if (( port < 1 || port > 65535 )); then
        log::err "端口必须在 1-65535 范围内（输入: $port）"
        return 1
    fi
    local other="udp"
    [[ "$proto" == "udp" ]] && other="tcp"

    ufw::allow "$port" "$proto"
    if ui::confirm "是否同时放行 ${port}/${other}?"; then
        ufw::allow "$port" "$other"
    fi
}

ufw::delete_rule_interactive() {
    ufw::_require || return
    log::info "当前防火墙规则："
    ufw::_status_numbered

    if ! ufw::_status_numbered | grep -q "^\["; then
        log::warn "当前没有任何规则"
        return
    fi

    log::warn "仅在 IPv4/IPv6 规则内容严格一致且配对唯一时提供成对删除。"
    local rule_num
    ui::prompt "请输入要删除的规则编号 (0 取消): " rule_num
    if [[ ! "$rule_num" =~ ^[0-9]+$ ]] || [[ "$rule_num" == "0" ]]; then
        log::warn "取消删除"
        return
    fi

    local rules_raw rule_info
    rules_raw=$(ufw::_status_numbered)
    rule_info=$(echo "$rules_raw" | grep "^\[ *$rule_num\]" | sed 's/\x1b\[[0-9;]*m//g')
    if [[ -z "$rule_info" ]]; then
        log::err "无效的规则编号"
        return 1
    fi
    log::info "已选择规则: $rule_info"

    local selected_normalized selected_is_v6=0 line candidate_normalized candidate_is_v6 num
    local pair_candidates=() rules_to_delete=("$rule_num")
    [[ "$rule_info" == *"(v6)"* ]] && selected_is_v6=1
    selected_normalized=$(printf '%s\n' "$rule_info" |
        sed -E 's/^\[[[:space:]]*[0-9]+\][[:space:]]+//; s/[[:space:]]+\(v6\)//g; s/[[:space:]]+/ /g')
    while IFS= read -r line; do
        num=$(printf '%s\n' "$line" | sed -n 's/^\[ *\([0-9]\+\)\].*/\1/p')
        [[ -z "$num" || "$num" == "$rule_num" ]] && continue
        candidate_is_v6=0
        [[ "$line" == *"(v6)"* ]] && candidate_is_v6=1
        [[ "$candidate_is_v6" -eq "$selected_is_v6" ]] && continue
        candidate_normalized=$(printf '%s\n' "$line" |
            sed -E 's/^\[[[:space:]]*[0-9]+\][[:space:]]+//; s/[[:space:]]+\(v6\)//g; s/[[:space:]]+/ /g')
        [[ "$candidate_normalized" == "$selected_normalized" ]] && pair_candidates+=("$num")
    done < <(printf '%s\n' "$rules_raw" | sed 's/\x1b\[[0-9;]*m//g' | grep '^\[')

    if [[ ${#pair_candidates[@]} -eq 1 ]]; then
        if ui::confirm "检测到严格匹配的 IPv4/IPv6 对应规则 ${pair_candidates[0]}，是否一并删除?"; then
            rules_to_delete+=("${pair_candidates[0]}")
        fi
    elif [[ ${#pair_candidates[@]} -gt 1 ]]; then
        log::warn "检测到多个相似规则，无法安全判断配对，将只删除选中规则。"
    fi

    IFS=$'\n' read -r -d '' -a rules_to_delete < <(
        printf '%s\n' "${rules_to_delete[@]}" | sort -rn -u
        printf '\0'
    )
    log::warn "将删除规则编号: ${rules_to_delete[*]}"
    ui::confirm "确认删除?" || { log::warn "取消删除"; return; }

    for num in "${rules_to_delete[@]}"; do
        if echo "y" | ufw delete "$num" >/dev/null 2>&1; then
            log::info "已删除规则 $num"
        else
            log::err "删除规则 $num 失败"
            return 1
        fi
    done
    log::info "更新后的规则列表："
    ufw::_status_numbered
}

# >>> src/menu/sb_service.sh
# ==============================================================================
# menu::sb_service - Sing-box 服务管理子菜单
# ==============================================================================

menu::sb_service() {
    if sys::is_openwrt; then sb::require_openwrt_package || return 1; fi
    while true; do
        ui::header "Sing-box 服务管理"
        echo -e " 当前状态: $(sb::status)"
        echo -e " 开机自启: $(sb::autostart_status)"
        echo
        echo -e "  ${GREEN}1.${PLAIN} 启动服务"
        echo -e "  ${GREEN}2.${PLAIN} 停止服务"
        echo -e "  ${GREEN}3.${PLAIN} 重启服务"
        echo -e "  ${GREEN}4.${PLAIN} 实时日志（Ctrl+C 退出）"
        echo -e "  ${GREEN}5.${PLAIN} 卸载 Sing-box"
        echo -e "  ${GREEN}6.${PLAIN} 启用开机自启"
        echo -e "  ${GREEN}7.${PLAIN} 禁用开机自启"
        echo -e "  ${GREEN}0.${PLAIN} 返回"
        echo
        local opt
        ui::prompt " 请选择: " opt
        case "$opt" in
            1) svc::start sing-box && svc::wait_active sing-box && log::info "已启动" || log::err "启动失败，请检查 $(svc::log_hint)。" ;;
            2) svc::stop sing-box && log::info "已停止" ;;
            3) svc::restart sing-box && svc::wait_active sing-box && log::info "已重启" || log::err "重启失败，请检查 $(svc::log_hint)。" ;;
            4) svc::logs sing-box ;;
            5) ui::confirm "卸载 sing-box？" && sb::uninstall ;;
            6) sb::set_autostart enabled ;;
            7) sb::set_autostart disabled ;;
            0) return ;;
            *) log::err "无效选项" ;;
        esac
        [[ "$opt" != "4" && "$opt" != "0" ]] && ui::pause
    done
}

# >>> src/menu/ufw.sh
# ==============================================================================
# menu::ufw - UFW 顶层菜单及子菜单
# ==============================================================================

menu::ufw_manage() {
    sys::require_system_tools || return 1
    while true; do
        ui::header "UFW 防火墙管理"
        echo -e " 当前状态: $(ufw::status_text)"
        echo
        echo -e "  ${GREEN}1.${PLAIN} 安装 UFW"
        echo -e "  ${GREEN}2.${PLAIN} 启用 UFW"
        echo -e "  ${GREEN}3.${PLAIN} 禁用 UFW"
        echo -e "  ${GREEN}4.${PLAIN} 重启 UFW"
        echo -e "  ${GREEN}5.${PLAIN} 卸载 UFW"
        echo -e "  ${GREEN}0.${PLAIN} 返回"
        echo
        local opt
        ui::prompt " 请选择: " opt
        case "$opt" in
            1) ufw::install ;;
            2) ufw::enable ;;
            3) ufw::disable ;;
            4) ufw::reload ;;
            5) ufw::uninstall ;;
            0) return ;;
            *) log::err "无效选项" ;;
        esac
        [[ "$opt" != "0" ]] && ui::pause
    done
}

menu::ufw_rules() {
    sys::require_system_tools || return 1
    while true; do
        ui::header "UFW 规则管理"
        echo -e " 当前状态: $(ufw::status_text)"
        echo
        echo -e "  ${GREEN}1.${PLAIN} 添加规则"
        echo -e "  ${GREEN}2.${PLAIN} 删除规则"
        echo -e "  ${GREEN}3.${PLAIN} 查看当前规则"
        echo -e "  ${GREEN}0.${PLAIN} 返回"
        echo
        local opt
        ui::prompt " 请选择: " opt
        case "$opt" in
            1) ufw::add_rule_interactive ;;
            2) ufw::delete_rule_interactive ;;
            3) ufw::list_numbered ;;
            0) return ;;
            *) log::err "无效选项" ;;
        esac
        [[ "$opt" != "0" ]] && ui::pause
    done
}

menu::ufw() {
    sys::require_system_tools || return 1
    while true; do
        ui::header "UFW 防火墙"
        echo -e " 当前状态: $(ufw::status_text)"
        echo
        echo -e "  ${GREEN}1.${PLAIN} 管理服务"
        echo -e "  ${GREEN}2.${PLAIN} 管理规则"
        echo -e "  ${GREEN}0.${PLAIN} 返回"
        echo
        local opt
        ui::prompt " 请选择: " opt
        case "$opt" in
            1) menu::ufw_manage ;;
            2) menu::ufw_rules ;;
            0) return ;;
            *) log::err "无效选项"; ui::pause ;;
        esac
    done
}

# >>> src/menu/main.sh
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

# >>> src/entry.sh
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
