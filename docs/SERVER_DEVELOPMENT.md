# Sing Man 服务端开发规范

2026-11-29 · OpenWrt 首发设计与开发基线

服务端是一个内嵌共享前端的 Go HTTP 程序。OpenWrt 由 `procd` 托管，Debian 由 `systemd` 托管，两者共用安装脚本、浏览器界面和 SSH 管理命令。Windows Desktop 通过 Tauri 接入 `ui/`。 [前端宿主契约](FRONTEND_HOST.md) · [共享界面规范](UI_DESIGN.md)

## 交付范围与当前进度

| 项目 | 状态 | 证据或完成条件 |
| --- | --- | --- |
| Windows 和共享 UI 初版 | 已完成评审 | `dev` 基线 `004f71a`，Windows `3.0.1-test.19`。已记录前端生产构建、测试及 Edge 回归。正式 NSIS 安装和升级另行验收。 [评审记录](../desktop/README.md#评审版验证记录) |
| OpenWrt 脚本 | 已实现 | `sm.sh` 已实现上游 APK、配置更新、原生启停、自启及回滚，并有 OpenWrt 测试。行为及用例作为服务端迁移基线。 [脚本实现](../shell/src/modules/sb_openwrt.sh) · [脚本测试](../shell/tests/openwrt.sh) |
| OpenWrt WebUI | 测试版 | `0.1.0-test.14` 已通过签名更新部署到 OpenWrt 25.12.6 x86_64 QEMU。Edge 实测英文 `1040×720` 鼠标与中文 `320×520` 触控，验证了检查中和已是最新版切换时的按钮尺寸、版本行高度和再次检查。正式支持范围随后按参考路由器和固件验证。 [安装与构建](../server/README.md) |
| Linux x64 通用构建 | 测试产物已构建 | `linux/amd64` 静态可执行文件在 Debian 运行版本命令，与 OpenWrt APK 内的可执行文件逐字节一致。 |
| Debian 服务 | Alpha 评审 | 同一后端通过 DEB 和 systemd 部署，使用 APT 管理 sing-box 包并通过 journal 读取日志。首批评审目标为 Debian 13 amd64。 |

WebUI 包含 sing-box 安装、检查更新和更新，Sing Man 自更新，启停、重启、自启及开机延迟，HTTPS 配置档案的新建、选择、编辑、删除、原文预览及更新，日志、外观、语言和 Dashboard。已识别的 Linux 模板可独立提供「代理所有端口」。OpenWrt 使用配置原有的 `inbounds`，按能力隐藏入站覆盖、关联模式控件和 Windows 专有设置。 [端口覆盖规则](../DEVELOPMENT_PLAN.md#不限端口覆盖)

| 产物 | 内容与用途 |
| --- | --- |
| `sing-man-linux-x64.tar.gz` | Linux x86_64 诊断归档。内含可执行文件 `sing-man`、许可与构建信息，可直接解压验收版本。 |
| `sing-man-openwrt-<apk-arch>.apk` | 同一版本 Go 程序，附 OpenWrt 服务脚本、权限和包元数据。x86_64 APK 优先复用通用构建的同一份 ELF，并在目标固件核对 SHA-256 与运行结果。其他架构按 OpenWrt SDK 目标和设备实测放行。sing-box 由页面独立安装，APK 的依赖只声明管理服务自身需要的组件。 |
| `sing-man-debian-amd64.deb` | 复用同一服务器 ELF，声明 Debian 依赖并安装 systemd 单元。 |
| `install-sing-man.sh` | 从产品 tag 下的 `server/packaging/` 获取的通用 `sh` 入口。识别平台和包架构，验签后用 APK 或 APT 安装。提供初始化、监听变更、密码重置、更新和卸载。 |

OpenWrt 使用 APK 安装，Debian 使用 DEB 安装，两种包与诊断归档共享代码、版本和前端产物。首个产品预览使用 `0.1.0-alpha.1`。 [OpenWrt 25.12 发布公告](https://lists.openwrt.org/pipermail/openwrt-announce/2026-March/000081.html) · [Go embed](https://pkg.go.dev/embed)

## 文件结构与依赖方向

以下是目标结构。随实际功能建立目录和文件。

```text
ui/                             共享 React 组件、主题、文案、宿主契约
desktop/                        Windows 桌面宿主和 Tauri 适配器
shell/                          sm.sh 源码、构建和行为回归
server/
  go.mod                        Linux 服务端 Go 模块
  cmd/sing-man/                 serve、worker、version、setup、update 等命令分发
  frontend/                     浏览器入口、同源 HTTP 适配器及契约测试
  assets/                       Go 内嵌入口，前端构建生成 assets/dist/
  internal/
    server/                     HTTP 路由、登录、会话、资源和 Dashboard 代理
    manager/                    启停、自启、配置事务、持久状态及任务状态
    update/                     发布选择、验签、下载、预检和更新事务
    platform/
      openwrt/                  procd、ubus、UCI、logread、APK 和设备探测
      platform.go              按系统分流，接入 Debian 的 systemd、APT 和 journalctl
  packaging/
    install-sing-man.sh         OpenWrt 与 Debian 共用的 SSH 安装和维护入口
    release.pub                 服务器发布公钥
    openwrt/                    SDK 包配方、init 脚本和固件升级保留清单
    debian/                     systemd 单元和 Debian 包维护脚本
  tests/integration/            虚拟机、真实服务及升级恢复测试入口
.github/workflows/ci.yml         服务端及其他宿主的 PR 验证
.github/workflows/release.yml    合并后的产品发布
```

- `server/frontend` 通过 `workspace:*` 消费 `sing-ui`，正式入口注入同一个 HTTP `FrontendHost`。平台能力来自后端快照。外观和语言读取共享默认值，前端同源加载并适配视口。 [共享契约](../ui/src/ui/host.ts) · [共享偏好](../ui/preferences.defaults.json)
- Go 命令入口组装应用和平台实现。HTTP 与 CLI 共用 `manager` 和 `update`。平台适配器提供设备探测与必要的系统调用，配置应用、版本策略和任务生命周期由上层统一处理。接口随首个调用方定义，例如服务 `Status/Start/Stop/Restart`、自启 `Read/Set`、日志 `Tail` 和包操作。仅在有实际调用时扩充。
- `serve` 使用无特权账号。`worker` 运行需要权限的操作，用独立的监督单元和受限 Unix socket 连接，固定消息类型和参数。IPC 校验文件权限及对端身份，串行协调系统变更。SSH CLI 复用操作入口。首次部署或服务不可用时，由 SSH 安装脚本和本地恢复命令处理。
- 运行环境检测读取系统标识并确认服务管理器可用。未实现的 Linux 宿主仍可输出版本和诊断信息，管理命令明确报告平台能力不可用。OpenWrt 平台路径和包管理命令集中在 `platform/openwrt` 和 OpenWrt 打包目录。

### 数据与文件归属

| OpenWrt 路径 | 用途 |
| --- | --- |
| `/usr/bin/sing-man`、`/etc/init.d/sing-man` | APK 文件。构建时记录文件和维护脚本，按包生命周期管理。更新任务使用独立的监督单元。 |
| `/etc/sing-man/` | 管理地址、TLS 文件、认证配置、外观偏好、档案清单及自启策略。`profiles/` 保存各档案最近一次取得的订阅原文。配置和密钥限制访问权限。 |
| `/usr/lib/sing-man/state/` | 设备本地持久状态，保存回滚材料、事务阶段和有限的任务结果。旧包只保留回滚所需版本。 |
| `/var/run/sing-man/` | socket、进程状态和本次开机的临时调度信息。 |
| `/var/lock/sm-manager.lock` | 与现有 `sm.sh` 协作的写锁。程序从系统命令获取真实状态。 |
| 原有 `/etc/config/sing-box` 和 UCI 指向的配置、工作目录 | 核心原生状态。按接管范围变更。尊重已验证的自定义绝对路径与工作目录。 |

Debian 使用 `/etc/sing-man` 保存配置，`/var/lib/sing-man` 保存持久状态，`/run/sing-man` 保存运行时文件。写入前校验路径归属，避免跟随可被低权限用户修改的目录或链接。配置及状态使用同文件系统临时文件、`fsync` 和原子改名写入。状态格式含 `schemaVersion`。先写可回滚的变更记录，再执行外部副作用。升级期间保留上一版本可读的数据，必要时随应用一起恢复快照。

## 面板初始化与 SSH 管理

OpenWrt 和 Debian 共用本节规范。面板管理地址、HTTPS 端口和管理员密码均通过 SSH 配置。统一安装脚本负责引导初始化和提供后续管理入口，调用 `sing-man` CLI 完成校验及写入，再通过各自的服务管理器应用配置。初始化完成后，浏览器提供登录入口。

- **初次安装。** OpenWrt 安装脚本读取 LAN 接口的地址供管理员确认，Debian 安装脚本让管理员明确选择管理网地址。监听具体的管理网 IPv4 或 IPv6 地址，默认端口为 `8443`，初始化时可指定其他端口。通过主机的防火墙将面板访问限制在管理网。没有可用的管理地址时，提示通过 SSH 完成配置。初始化完成前，管理服务保持关闭或仅监听回环。启动成功后打印完整的 HTTPS 访问地址。
- **凭据和 HTTPS。** 首次安装由管理员在 SSH 中设置密码，交互输入关闭回显并二次确认。无人值守安装从标准输入读取密码。持久化时保存加盐哈希，避免将密码写入命令行参数、日志或终端输出。证书覆盖实际访问的管理 IP 或域名，可沿用管理员提供的受信证书。反代部署显式配置受信代理和外部地址。
- **安装后管理。** 通过 SSH 变更管理地址和端口或重置密码。变更地址或端口前校验地址、端口占用和证书覆盖范围，应用后通过 HTTPS 健康检查确认，失败时恢复原配置和访问地址。密码重置独立于初始化，更新密码哈希和会话密钥，使旧会话失效。应用配置时仅重载或重启面板服务，保持 sing-box 的运行状态。常规升级沿用已有管理配置。

统一安装脚本通过 `setup` 引导未初始化的安装，`passwd` 重置密码，`listen --bind <管理地址>:<端口>` 变更监听地址。交互初始化也可直接在 `install` 时完成。无人值守使用 `--bind` 与 `--password-stdin`。换管理 IP 或域名时须先准备覆盖新地址的证书。 [安装步骤](../server/README.md#install)

首次安装启用 Sing Man 管理服务开机启动，服务在完成面板初始化后才提供 HTTPS。OpenWrt 使用两个 `procd` 服务分别托管面板和工作进程。Debian 的 `sing-man.service` 通过 systemd 启动工作进程。面板和 sing-box 各自管理启停及自启策略。 [手动启停与开机启动](../server/README.md#manage-the-panel-service)

## HTTP、共享界面与访问权限

| HTTP 入口 | 职责 |
| --- | --- |
| `GET /api/v1/snapshot` | 实际服务状态、能力、当前版本、配置摘要、日志尾部及 Dashboard 状态。 |
| `GET`、`PUT /api/v1/preferences` | 主题、配色、语言等偏好。 |
| `GET /api/v1/configuration?profileId=<id>` | 读取指定档案最后一次成功取得的订阅原文。省略 ID 读取当前档案。 |
| `POST /api/v1/commands` | 执行已声明的启停、配置、自启、检查更新和安装更新，回读快照。更新目标为 `app` 或 `core`。异步安装在快照中返回任务 ID。 |
| `GET /api/v1/jobs/{id}` | 在浏览器重新连接后查询更新结果。快照也携带最近一次任务的状态。 |

能力、结果、错误和版本状态使用类型化字段。错误覆盖内核缺失、状态查询失败、配置被外部修改、操作冲突、架构缺失、验签失败、磁盘不足、依赖不满足和需要手动恢复。占锁和配置版本冲突通过带错误通知的快照表达，前端可读取实际状态。状态查询失败显示「状态不可用」。长任务用轮询，快照也提供当前任务 ID，页面刷新后可继续读取结果。服务端为进行中的安装提交去重。后台标签页暂停轮询。浏览器断线或取消请求后，已接收的写操作由设备收尾。 [共享快照和命令](FRONTEND_HOST.md#当前共享契约)

把 Windows 现有的版本行操作和更新状态收进 `ui/`，复用版本行、应用升级确认、进度和错误反馈。Tauri 与 HTTP 各自映射能力。应用版本在初始化时独立读取。内核版本缺失时提供安装入口。配置页、应用设置和日志保持共享排列，内核及应用操作各自报告状态。设备端写命令还要校验能力。 [版本行规范](UI_DESIGN.md#服务状态与更新) · [Windows 更新入口](../desktop/frontend/src/components/SettingsPage.tsx)

- HTTP 服务只读取自身所需凭据，更新签名公钥和设备写入数据由特权侧管理。配置原文、日志、命令和任务结果要求认证。会话 Cookie 使用 `Secure`、`HttpOnly` 和 `SameSite`，写请求校验同源及 CSRF，验证 `Host`，限制登录和请求体。
- Dashboard 按生效配置优先选原生面板，其次选已配置的 Clash 面板。内嵌同源代理只面向已确认属于当前核心的回环端点和受信面板资源，限制路由和方法，且管理 API 与核心 API 分离。验证资源路径、实时连接及 HTTPS 下的恢复行为。外部或不可安全内嵌的面板走已验证的浏览器入口。核心停止、重启或面板下载失败时，管理界面仍提供配置和更新。 [官方 Dashboard 配置](https://sing-box.sagernet.org/configuration/service/api/#dashboard)
- 订阅下载允许 HTTPS，禁止 URL 内嵌账号密码，逐跳校验重定向、地址和大小。默认拒绝访问回环、链路本地和内网地址，私有订阅由管理员明确授权目标。响应、错误和日志对订阅令牌、密钥和请求头脱敏。原生命令使用固定可执行文件和独立参数，设置退出超时。

## OpenWrt 服务与配置

**接管和运维**。安装时探测包、`/etc/init.d/sing-box`、UCI 和 `ubus`，把发现的配置路径、自启及运行状态交给用户确认。已接管的服务调用原生 init 脚本。`ubus` 成功且确认实例未运行才报告停止。启动和重启后确认实例在有界时间内持续运行，核心与 Dashboard 分别判断。`logread` 读取有限条数及字节的 sing-box 日志。日志页的「清空」只清空当前查看记录，设备日志由 OpenWrt 管理。 [脚本的服务语义](../shell/src/lib/svc.sh) · [上游 OpenWrt 服务脚本](https://raw.githubusercontent.com/SagerNet/sing-box/v1.14.3/release/config/openwrt.init)

**自启和延迟**。自启选择、`rc.d` 链接、UCI `main.enabled` 和当前运行状态分别回读。保留既有设备自启选择。全新受管核心按计划默认开启自启，延迟 30 秒，在应用有效配置后生效。零延迟用原生启动链接，非零延迟由单独的开机任务负责，并与原生链接互斥。到期持同一写锁并复核启用状态。Sing Man 手动启动立即执行，手动停止取消当前开机任务，修改开关本身保持运行状态。APK 更新和回滚后复核链接。取消接管或卸载时，把当前选择还原到原生启动方式。 [OpenWrt rc.common](https://github.com/openwrt/openwrt/blob/openwrt-25.12/package/base-files/files/etc/rc.common)

**配置档案与应用事务**。OpenWrt 与桌面复用浮层配置卡、配置页及弹窗。首次升级读取旧订阅为选中的 `sing-box` 档案，并保留原文、更新时间、端口开关和已生效配置。已接管内核时，新建下载并校验订阅，首个档案自动选中并应用。接管内核前可以登记来源，接管后再更新。编辑名称或地址后可手动更新。每个档案独立保留订阅原文和端口开关。删除已应用的当前档案须先停机，删除后清空选择并暂停自启，应用下一份配置后恢复已保存的自启策略。

更新和切换从目标档案生成候选，按当前核心和 UCI `workdir` 执行 `sing-box check -c <候选文件> -D <workdir>`。生效前持锁复核配置文件摘要，检测 SSH 或其他程序的修改。保存旧文件与原运行状态，再原子替换。运行中重启并确认就绪后提交，停机时只应用文件。失败时还原，重新读取真实状态并返回原因。端口覆盖只修改已识别的 TCP/UDP 分支，保留原有入站、DNS 和其余路由。 [现有脚本的配置操作](../shell/src/modules/sb.sh) · [端口覆盖规则](../DEVELOPMENT_PLAN.md#不限端口覆盖)

写入由实际执行的一侧持相同文件锁。`sm.sh` 未接入延迟策略前，与 WebUI 同机时只按原生启动方式管理，开启延迟前完成脚本写入口委托和并发验收。系统原生工具的外部写入依靠应用前摘要与状态复核来识别。

## 安装、应用更新与内核更新

### 一键部署和应用更新

| 命令或入口 | 设备行为 |
| --- | --- |
| `sh install-sing-man.sh install --version <版本>` | 检查 root、宿主及架构，补齐依赖。从直连或指定 HTTPS 加速地址获取并验签应用包。缺少 sing-box 时安装内核。首次安装在同一 SSH 会话初始化面板，失败可重跑。 |
| `sh install-sing-man.sh install` | 验证并安装当前目录的 APK 或 DEB 及签名清单，可用 `--file` 指定本地包。可通过 APK 或 APT 手动安装，随后在 SSH 初始化管理面板。 |
| `sh install-sing-man.sh update` | 调用 `sing-man update app` 提交同一设备任务。程序无法运行时通过 SSH 安装指定的 `--file <已发布的本地包>`，离线同时提供签名清单。 |
| 面板「更新应用」 | 提交相同任务。界面重连后通过任务 ID 读取最终状态。 |
| `sh install-sing-man.sh uninstall` | 停止管理服务，撤销本应用的调度和 WebUI 包，保留原有内核、配置和共享依赖。另提供显式 `--purge` 清理 Sing Man 数据。 |

1. 先确认平台、安装方式、版本、网络和可用空间，验签并下载新包，校验本地保留的上一个 APK 或 DEB 可用于回退。持久记录目标版本、恢复材料和当前版本。下载时保持原服务运行。
2. 由独立于 HTTP 服务的更新进程持锁安装，将日志和阶段写到磁盘。OpenWrt 通过 APK 安装和回退。Debian 通过 APT 安装新版，通过本地 `dpkg` 离线回退。包的维护脚本只处理处于其生命周期内的服务和文件。Linux x64 归档用于诊断。
3. 重启管理进程，用本机健康检查确认目标版本、关键读路径和静态资源。`serve` 与 `worker` 交换协议版本，监督单元在旧进程完成交接后运行新 worker，再检查读写通道。浏览器从旧资源恢复时刷新 HTML，带内容散列的静态资源可缓存。就绪超时用本机旧包及数据快照回退。启动时恢复未完成任务，回滚受阻时保留材料并提示 SSH 恢复步骤。

### 安装和更新 sing-box

| 设备状态 | 首发来源与操作 |
| --- | --- |
| 全新设备，安装完整面板能力 | 默认安装 SagerNet 正式 Release 中匹配 APK 架构的 `1.14+` 内核。APK 提供原生服务与 UCI，空配置使用无监听的最小文件，等待应用有效配置。 |
| 已安装 OpenWrt 源的 sing-box | 保持原软件源及服务。确认接管后可以控制核心并从配置的软件源检查和升级。能力按真实版本和构建特性开放。 |
| 已安装可验证的 SagerNet APK | 保持 SagerNet 渠道。接管后允许按该渠道更新，更新记录保存包和二进制来源证据。 |
| 来源不明、同名变体、手工二进制或服务冲突 | 先展示检测结果与冲突，只有验证来源及回装材料后才开放相应更新。版本号相同不足以证明包来源。 |

SagerNet 路径沿用现有脚本的精确名称 `sing-box_<版本>_openwrt_<apk-arch>.apk`，校验固定发布者、正式版和 Release SHA-256。只对已验真的本地上游包按设备的 APK 流程放行。固件相关依赖由匹配当前固件的受信软件源解析和安装，按目标 APK 的实际依赖检查。关注 `kmod-tun`、`kmod-inet-diag`、`kmod-nft-queue` 与 `firewall4`。设备缺包或内核 ABI 不匹配时在停服务前给出原因。更新仅针对所选产品。 [SagerNet APK 定义](https://raw.githubusercontent.com/SagerNet/sing-box/v1.14.3/.fpm_openwrt) · [OpenWrt 软件源构建配方](https://github.com/openwrt/packages/blob/openwrt-25.12/net/sing-box/Makefile)

安装前提取候选程序，并确认实际版本、可执行性及当前配置兼容性。记录原 APK、UCI、配置、链接和运行状态，断外网仍能回装旧版。实际安装前复核设备状态。原来运行则确认新版持续运行，原来停止则继续停止。失败以本地旧包还原，并复核服务和自启状态。界面分别展示下载、验证、安装、重启、成功、已回滚和恢复失败。首次安装失败时收回本次新建的服务状态，并保留用户数据。 [脚本基线](../shell/src/modules/sb_openwrt.sh) · [GitHub Release 资产字段](https://docs.github.com/en/rest/releases/assets)

### OpenWrt 固件升级与重装

- 通过 LuCI 的 Attended Sysupgrade 请求镜像前，检查构建清单。官方构建服务器取不到 GitHub 单独分发的 `sing-man`，在高级模式从本次构建清单去掉它。使用 SagerNet 的同名 `sing-box` 时，若仍需该上游版本，也从构建清单去掉 `sing-box`，避免新镜像安装 OpenWrt 软件源里的另一个版本。原本使用 OpenWrt 源的内核可随源继续管理。 [LuCI 25.12 包清单实现](https://github.com/openwrt/luci/blob/openwrt-25.12/applications/luci-app-attendedsysupgrade/htdocs/luci-static/resources/view/attendedsysupgrade/overview.js#L548)
- 升级前用 `sysupgrade -l` 验证保留必要配置、凭据、上次确认的核心来源和自启策略。收敛备份范围到明确文件，不打包二进制、旧 APK、socket 或未完成事务。高权限凭据的备份按设备备份权限处理。引导脚本记录预期包源及版本，用于刷机后核对。
- 固件更新后通过 SSH 一键重装 Sing Man，按已保留的计划识别缺少的内核或来源变化，确认后恢复受管核心。恢复后重新检查依赖、自启和 Dashboard。已有生效配置通过新固件下的实际内核校验后才恢复运行。正式支持前在参考设备上完成一次保留设置的真实固件升级与重装。 [OpenWrt `sysupgrade` 实现](https://github.com/openwrt/openwrt/blob/openwrt-25.12/package/base-files/files/sbin/sysupgrade)

## 构建、发布与开发约定

1. 从根工作区锁文件安装依赖，先构建浏览器入口生成 `server/assets/dist`，并将 `ui/preferences.defaults.json` 作为 Go 的默认值输入。然后由 Go 内嵌产物并构建目标架构的 `sing-man`。Linux x64 优先使用 `GOOS=linux GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0`。以实际产物校验 ELF、资源、`sing-man version`、构建版本和工作区提交。
2. 锁定 Go、Node、pnpm 和目标 OpenWrt SDK。先用虚拟机的 `x86_64` 验证 SDK 打包、独立升级任务、包文件替换和卸载，再增加参考路由器架构。维护每个目标的 firmware、APK arch、Go arch、包 ABI 和已验证内核渠道对照。设置版本和包修订号的映射，并通过 APK 排序测试确认同版本修订和回退。
3. Windows 和两个服务器宿主使用同一 `v<version>` 发布标签，产品预览设置 `make_latest=false`。服务器用一套 `usign` 密钥签署三份应用清单和一份 OpenWrt 首次安装用的内核清单。安装命令固定版本并核对脚本 SHA-256，脚本内置发布公钥并在安装前验证清单和包。生产私钥仅供合并后的签名任务使用。 [仓库发布约定](../DEVELOPMENT_PLAN.md#ci发布与回退) · [发布密钥设置](RELEASE.md)
4. 生成嵌入资源后运行 `go test ./...`、`go vet ./...`、前端类型检查和适配器测试。OpenWrt 根文件系统容器用于包与 CLI 冒烟。真实 `procd`、重启、固件升级和管理网访问用虚拟机与参考设备。CI 固定依赖和构建版本，并用临时密钥验证签名路径。`ui/` 或锁文件变更复跑浏览器和 Windows 构建与回归。`shell/` 变更验证 OpenWrt APK 内部的运维入口。提交和 PR 文案使用极简英文。 [仓库开发规则](../AGENTS.md) · [CI 和发布设计](../DEVELOPMENT_PLAN.md#ci发布与回退)

## 开发顺序与验收

| 里程碑 | 当前状态 | 交付及通过条件 |
| --- | --- | --- |
| 1. 双产物骨架 | QEMU 测试版通过 | `server/`、内嵌前端、Linux x64 归档及 x86_64 APK。OpenWrt SDK 25.12.6 构建，usign 签名清单，SSH 安装和 HTTPS 初始化。 |
| 2. OpenWrt 真实服务 | QEMU 测试版通过 | 使用真实 `procd` 和 `ubus` 验证无核心、启停、重启、日志和延迟自启。脚本回归覆盖 UCI、自启和锁。 |
| 3. 配置和共享界面 | QEMU 测试版通过 | HTTPS 下载、预览、配置校验失败、端口冲突时回滚以及模板端口控制。Edge 在 1040 和 390 px 验证实际页面及官方 Dashboard，桌面回归通过。 |
| 4. 内核和应用更新 | QEMU 测试版通过 | 测试真实 SagerNet 1.14.6 首装、从 1.14.5 升级及运行状态保留。签名测试源验证应用更新和启动失败时的旧 APK 回滚。 |
| 5. 正式首发验收 | 后续 | 在参考路由器实测固件和 APK 架构、文件占用、闪存与 `/tmp` 峰值、空闲内存、首屏和断流时间。验证首次安装自选端口、SSH 密码重置、监听变更回滚，以及真实跨版本固件升级、重装和卸载。 |
| 6. Debian 服务 | Alpha 评审 | 使用 DEB、`systemd` 和 `journalctl`。按同一 SSH 规范验收初始化、自选端口、改址、密码重置和回滚，另验服务权限、配置升级和开机启动。按实际 Debian 版本发布支持矩阵。 |

优先在里程碑 1 验证 x86_64 通用 ELF 能在目标 OpenWrt 运行，以及 APK 升级能让独立更新进程存活。若发现平台 ABI 差异，保留同一源码和构建参数来源，按 SDK 目标出单独 ELF，并在发布矩阵记录差异。每个里程碑合并前更新状态、关联提交、构建版本和验证记录。OpenWrt 实机记录是标记架构正式支持的依据。

### 0.1.0-alpha.1 审查记录

- WSL Debian 13 验证了签名 DEB 安装、systemd 服务和 worker 启停、自选 HTTPS 端口、修改端口、密码重置令旧会话失效、从签名 APT 源安装 sing-box 1.14.6、内核启停和自启设置。卸载保留了内核和面板配置，重装后沿用原 HTTPS 地址及密码。
- WSL 中的 OpenWrt 25.12.6 x86_64 QEMU 验证了统一脚本验签安装 APK、HTTPS 登录和 API 冒烟检查。两个服务器都通过了签名测试源从 Alpha.1 更新至实验版的测试。Debian 另验证了已验证的候选包无法启动时，使用已有 DEB 离线回滚并恢复 HTTPS。两个测试环境均回到 Alpha.1。
- Edge 加载 Dark Reader 4.9.135 后访问两个服务端登录页，验证系统切到深色或在深色下刷新时，扩展的动态主题均未覆盖面板配色。WSL 复核了 APK、DEB 与诊断归档的测试签名和清单，并确认三者内嵌同一服务端可执行文件。
- WSL 通过 Go 测试与 `go vet`、生产前端构建、12 项前端测试、ShellCheck 和 46 项 shell 回归。本地评审包使用测试签名。正式签名与首个 GitHub 预览发行版在审查后办理。
- 配置操作定稿后重新构建并复核 APK、DEB 和诊断归档的清单、测试签名与内嵌程序。用统一 SSH 安装脚本在 OpenWrt QEMU 和 WSL Debian 重装，验证现有面板设置、服务状态、HTTPS 登录、API 冒烟以及实际提供的定稿前端资源。独立 systemd 单元通过自启与运行状态回归。

### 0.1.0-test.7 验收记录

- 目标为 OpenWrt `25.12.6`、`x86_64`、Linux 内核 `6.12.112`。分别验证了 Go 测试和 `go vet`、12 项前端测试、桌面与服务端生产构建、Edge 共享 UI 回归、46 项 Shell 回归及 ShellCheck。
- QEMU 上使用真实的 APK、`procd` 和 `ubus`。内核运行期间升级保持运行与自启状态。普通重启后 SSH 恢复时内核仍停机，约 47 秒时确认内核已运行，符合开机后调度 30 秒的设置。
- 本地 HTTPS 签名源验证应用重启和状态续读。故意提供无法启动 WebUI 的候选包，设备从已缓存的 APK 回到上一版。
- test.6 用同一 25.12.6 固件实际刷写，保留管理凭据、网络、核心配置及自启策略。确认两个外部 APK 均需重装。重装后恢复原 HTTPS 登录，面板重新安装 sing-box 1.14.6 并读回自启和延迟。QEMU 的自定义扩容分区在刷写后按原配置恢复到 2 GiB。卸载后，内核持续运行，自启交还原生服务，签名安装包可重装。
- test.7 经 WebUI 签名升级上线。重新验证复用 `sm.sh` 后的启停、重启、自启和版本检查。Edge 桌面与移动视口通过应用更新提示、配置及应用设置、日志和真实 Dashboard。APK 与 Linux 归档使用本地测试签名，含相同 ELF。APK SHA-256 为 `dd84ba216a4da35e8f8a30242e8f8eeb10667ffcd16b66812ab424ff05fba5a8`，Linux 归档为 `333d9a7c05e67732e643a365a83371cd8341426d76456e450d0ca7bc94d05e1e`。

### 0.1.0-test.8 界面复用

浮窗、配置页、覆盖开关、关于区、版本行、更新提示和说明、通知及 Dashboard 状态由 `ui/` 统一提供。OpenWrt、桌面及预览入口只根据宿主能力提供字段内容和操作。测试版通过签名更新部署至 QEMU。APK SHA-256 为 `90e1d892111684591613ccc674a139b6fb1442f54405d9f43819d69195c0941a`。

### 0.1.0-test.9 窄屏回归

共享通知在底部显示，成功通知自动收起。桌面和共享预览在生产构建后通过 Edge 回归，覆盖配置保存后立即切换设置页签。QEMU 通过签名更新安装 test.9，实际面板通过 1040×720 鼠标和 390×520 触控视口测试，验证配置字段与按钮尺寸、编辑、两处端口开关同步、应用设置、日志复制和嵌入 Dashboard。APK SHA-256 为 `59c8a671796aa8073b6d15db099eff00b04be7594f3df0525567dc8ff75b74dd`。

### 0.1.0-test.10 配置档案

QEMU 从 test.9 通过 WebUI 签名更新。旧订阅、预览原文、更新时间、恢复入口、端口开关和自启设置升级后保持一致。实测新建请求重试、编辑、按档案预览、运行中切换及端口冲突回滚。删除当前档案后启动被拦截，选择下一档案后恢复已保存的自启设置。实际面板在 Edge 通过 1040×720 鼠标及 390×520 触控视口验证配置卡、控件尺寸、新建弹窗及预览。APK SHA-256 为 `418b065153881f5131e87aa7923a71f5d18932769b4110806566fdb077c22574`。

### 0.1.0-test.11 移除手动恢复

共享配置页删除「恢复上一版」，服务端只保存各档案最近一次取得的订阅原文。QEMU 通过 WebUI 签名升级后，档案、预览原文和内核运行状态与升级前一致。端口冲突实测确认自动回滚原配置文件、选中档案及运行状态。实际面板在 Edge 通过 1040×720 鼠标及 390×520 触控视口复测。APK SHA-256 为 `521abeeeb0829627e478766695aee2b31e17c482b3f008afe674f2c438100723`。

### 0.1.0-test.12 标签页图标

WebUI 直接引用桌面使用的共享主 Logo。QEMU 通过签名升级，实测标签页图标返回 `image/svg+xml`，内容与共享 SVG 一致。APK SHA-256 为 `9d7c0100d08af747eba2d022f2a5f7bd11fafb43ee03f7a5b2ab9535e0762ac2`。
