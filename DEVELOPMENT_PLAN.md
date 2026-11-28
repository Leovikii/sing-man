# sing-man 图形版迁移开发计划与可行性研究

2026-11-28 · Windows 单程序界面评审通过

## 结论与交付范围

采用同仓库维护。`ui/` 是 `sing-ui` 的唯一维护位置，Desktop 和 WebUI 可在同一个 PR 中变更共享界面、宿主契约及适配器。第一阶段已迁移 WinBox 的 Windows 宿主并完成单 EXE 的界面交互评审。保留原实现的后端功能沿用 WinBox 基线，迁移改动按本轮回归结果验收。NSIS 安装和升级单独验收。同一套前端随后接入 OpenWrt 25.12，交付经过参考设备验证的 APK。Linux 桌面和 Debian 服务端 WebUI 按下文的接口边界在后续版本接入。 [Windows 评审记录](desktop/README.md#评审版验证记录)

| 产品 | 首发范围 | 运行与交付方式 |
| --- | --- | --- |
| 脚本 | Debian/Ubuntu、OpenWrt APK | `shell/` 继续单独构建、测试和发布 `sm.sh` |
| Desktop | Windows x64 | Tauri 2、WinBox Rust 宿主、WebView2。本阶段单 EXE，后续正式分发使用当前用户 NSIS |
| WebUI | OpenWrt 25.12 APK，首发以一台实测设备及其固件和架构为准 | Go HTTP 宿主内置静态资源，由独立 `procd` 服务托管并操作系统现有的 sing-box 服务 |

## 品牌与发布标识

所有正式客户端统一显示 **Sing Man**。窗口、托盘、浏览器标题、应用提示和后续安装器使用同一品牌。「关于」的系统平台显示 `Windows` 或 `OpenWrt`，同时保留应用和核心版本。下载项标题使用 `Sing Man · Windows` 或 `Sing Man · OpenWrt`，在 Release 的资产名或说明标明目标架构。Desktop 和 WebUI 是开发时区分宿主入口的内部标识。

共享品牌源文件是 [sing-man.svg](ui/src/assets/sing-man.svg)，取自 WinBox 的原始 `tray.svg`，移除了空白行中的缩进。四个托盘 SVG 原稿按原字节保存在 [桌面资源](desktop/frontend/icon/source/) 中。Windows 托盘继续使用对应 ICO。 [WinBox SVG 来源](https://github.com/Leovikii/WinBox/tree/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/frontend/src/assets/icon-builder/src)

## 研究依据

- `sing-ui` `52686b8` 已有 `FrontendApp` 和 `FrontendHost`。正式入口可以注入真实宿主，现有 Vite 默认入口加载的是模拟宿主。上一轮评估复跑了 TypeScript 检查及 11 项前端测试，均通过。 [前端契约](https://github.com/Leovikii/sing-ui/blob/52686b8a8bfd371a487f23a9c97586ac4ca39904/src/ui/host.ts) · [上一阶段开发计划](https://github.com/Leovikii/sing-ui/blob/52686b8a8bfd371a487f23a9c97586ac4ca39904/DEVELOPMENT_PLAN.md)
- 本机 `WinBox` `3af7d1e9` 对应 `v3.0.0`。源码已有进程生命周期、代理恢复、TUN 提权、托盘、原生 API、内核更新和 NSIS 工作流，要求 sing-box 1.14+ 和 Rust 1.97+。Windows 迁移的主要工作量在 IPC、产品能力接入和实机验证。 [WinBox 后端](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/docs/backend.md) · [WinBox 构建](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/docs/development.md) · [Tauri Windows 前置依赖](https://v2.tauri.app/start/prerequisites/)
- `sing-man` `3aba314` 的 OpenWrt 脚本已处理 APK 安装、`procd/ubus`、UCI 自启、配置校验和回滚。Go WebUI 可以沿用这些行为规范和测试场景。设备资源、包来源、实际配置路径和重启行为需用目标固件验证。 [脚本文档](README.md#openwrt-support-330) · [脚本服务封装](shell/src/lib/svc.sh) · [OpenWrt 25.12 发布公告](https://lists.openwrt.org/pipermail/openwrt-announce/2026-March/000081.html) · [sing-box 上游 init 脚本](https://github.com/SagerNet/sing-box/blob/v1.14.3/release/config/openwrt.init)

## 源码布局与平台边界

| 路径 | 边界 |
| --- | --- |
| `shell/` | 原 Bash 管理入口和测试 |
| `ui/` | `sing-ui` 共享 React 源码、样式、主题、契约、组件测试和独立预览 |
| `desktop/` | `frontend/` 保存桌面入口和 Tauri 适配器。`src-tauri/` 保存 WinBox Rust 后端、托盘资源及 NSIS 配置 |
| `webui/` | `frontend/` 保存浏览器入口和同源 HTTP 适配器。Go 服务和 OpenWrt 打包配方同属 WebUI |

根目录的 pnpm 工作区包含 `ui/`、`desktop/frontend/` 和 `webui/frontend/`。两套前端用 `workspace:*` 引用 `sing-ui` 私有工作区包，从统一入口使用组件、样式和宿主类型。以原 `sing-ui` 依赖版本和锁文件为基线生成一份根锁文件，两个宿主各自构建静态产物。以后有外部项目接入时，从同一目录发布带版本、类型和样式入口的包。现阶段工作区包直接满足两端协作和复用。 [sing-ui 接入说明](https://github.com/Leovikii/sing-ui/blob/52686b8a8bfd371a487f23a9c97586ac4ca39904/FRONTEND_HOST.md)

### 共享前端开发规范

1. **通用界面只改 `ui/`。** 标题栏、四卡仪表盘、配置预览、设置页骨架、通用控件、主题、资源与布局在共享包维护。宿主入口直接引用工作区包。新增通用界面功能时，重新构建各宿主即可使用该提交中的实现。
2. **样式和能力分开。** 宿主选择 `desktop` 或 `webui` 样式。`desktop` 延续 WinBox 的桌面观感和原生 Mica，`webui` 使用响应式布局与网页配色。平台能力通过类型化数据、回调或设置插槽接入。新增依赖后端的功能时，公共 UI 仍只维护一份，各宿主实现对应命令后启用该功能。
3. **平台专有逻辑留在宿主。** Windows 的托盘、权限交接、UWP、更新和现有档案编辑流程由迁入的 WinBox 实现，通过共享界面的操作入口接入。OpenWrt 的服务管理、端口范围和自启由 WebUI 宿主接入。
4. **公共改动在两种样式下验收。** 同一个 PR 更新公共功能、宿主接口和对应测试。公共 UI 或根锁文件变更时构建 Windows 正式前端及 WebUI 入口，检查主要交互、布局、缩放与错误状态。OpenWrt 宿主接入前用 WebUI 预览验证网页样式，接入后再增加路由器实测。 [当前前端接入规范](ui/FRONTEND_HOST.md)
5. **Windows 遵循 WinUI 3。** 使用 Fluent UI React v9 公开组件、主题令牌和 slot，延续 WinBox 的已验证交互及原生 DWM Mica。用生产构建检查默认和窄窗口的控件边界、缩放、键盘焦点、浅深主题和材质回退。 [设计与验收说明](ui/FRONTEND_HOST.md#winui-3-设计与验收)

共享组件通过 `FrontendHost` 读取快照、执行命令、读取配置原文，并以宿主能力控制设置和操作入口。桌面用 Tauri IPC 与事件，Mica、注册表、UAC、系统代理和通知留在 Windows 侧。未来 Linux 桌面复用桌面入口，按目标发行版实现进程、权限和网络适配。WebUI 的 HTTP 层按服务状态、配置、日志和自启定义接口，OpenWrt 实现使用 `procd/ubus` 和 UCI，未来 Debian 可替换为 `systemd` 和 `journalctl`。首发只实现 Windows 和 OpenWrt 适配器。

宿主契约优先复用现有 `read`、`execute`、`readConfiguration` 和 `subscribe`。Windows 把原生事件汇入状态，WebUI 初版复用页面可见时的低频刷新和操作完成后的状态查询。已确认停止、后端失联、等待权限和任务进行中分别显示。读取取消或客户端超时后，宿主仍负责收尾，界面重新读取实际结果。接口调整与实现端、调用方和回归用例放在同一个 PR。

### 阶段 0 · 固定基线和迁移源码

| 次序 | 操作 | 完成条件 |
| --- | --- | --- |
| 0.1 | 从 `sing-man` 的 `dev` 建集成分支，固定三个来源的完整提交。使用本机检出的 Git 已跟踪文件建立迁移清单 | 清楚记录每组文件的原路径、目标路径、来源提交和许可。文档及许可证随相关源码保留 |
| 0.2 | 将 `sing-ui` 的组件、样式、资源、测试、预览和相关文档迁入 `ui/`。建立 pnpm 工作区并核对依赖版本 | 全新检出可用锁文件安装。前端类型检查、既有测试和预览构建通过。共享 UI 的后续改动统一提交到 `sing-man/ui/` |
| 0.3 | 固定 WinBox `v3.0.0` 基线，导入 `src-tauri/`、托盘和安装器资源、后端回归、IPC 封装及必要的前端业务逻辑 | 保留 `Cargo.lock`、`build.rs` 和适用的源文件许可。用迁入的原版后端回归和单 EXE 验证构建。旧版安装器用于后续升级验收 |
| 0.4 | 校对 Tauri 的 `frontendDist`、构建钩子、托盘 `include_bytes!`、图标、manifest、NSIS 模板和 capability 配置 | 工作区干净构建产出各自 bundle。正式入口的依赖检查通过，演示宿主仅进入预览。源码导入提交和后续行为改动可分别审查 |

迁移只纳入源码、锁文件、必要资源和许可。原 `sing-ui` 提交可追溯导入来源，迁移后由本仓库接收共享 UI 变更。WinBox 来源仓库用于对照和旧版升级验证，迁入的 Windows 宿主随 `sing-man` 联调。构建结果和本机依赖缓存按构建产物管理。 [WinBox 打包配置](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/src-tauri/tauri.conf.json)

## 第一阶段 · Windows Desktop

1. **建立 Windows 构建。** 以 `v3.0.0` 前后端为迁移基线，保留其状态管理、功能流程及 Rust 锁文件。Windows 入口用共享标题栏、仪表盘、设置骨架和样式，平台专有功能以回调和插槽接入。当前构建入口见 [Windows 开发与评审](desktop/README.md)。
2. **接真实运行状态。** 先注册 Tauri 事件，再取初始快照，保留 `frontend_ready` 握手及原有快照与事件顺序。沿用 WinBox 已有的状态编排，由适配器把这一份状态转成 `HostSnapshot`。映射运行、启动/停止中、权限等待、核心或配置缺失、代理恢复失败。复用 `ApplyState`、模式保存、重启和授权编排。以后端最终快照和就绪事件确认操作结果，运行中切换失败时显示实际模式。系统代理恢复和退出清理由现有 Rust 路径负责。 [原 IPC 和状态契约](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/docs/backend.md#ipc)
3. **补齐产品功能。** 接通本地档案新建/编辑/选择/删除、订阅更新和原文预览、真实日志和流量、Dashboard、窗口和托盘、自启及关闭偏好。原文预览增加按档案 ID 读取已下载副本的受限 Rust 命令。共享设置页目前只覆盖一部分 WinBox 功能，内核安装/更新、应用更新、入站编辑、UWP、镜像、IPv6 和高级日志设置采用桌面专用界面承接。以功能对照表验收首次安装和已有用户两条路径。 [共享设置](https://github.com/Leovikii/sing-ui/blob/52686b8a8bfd371a487f23a9c97586ac4ca39904/src/ui/SettingsPage.tsx) · [WinBox 原 IPC](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/frontend/src/api/backend.ts)
4. **构建评审 EXE。** 评审版用独立应用标识及数据目录，与原 WinBox 区分单实例和自启项。交付内置前端的单程序 `SingMan.exe`，用于确认界面和实际功能。正式 NSIS 升级仍拟沿用 `com.leovikii.winbox` 和原数据路径，需显式识别旧 WinBox 的卸载记录、安装路径、快捷方式及自启项。正式包和旧客户端升级路径排在评审之后。 [WinBox 数据与发行](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/docs/architecture.md#数据与发行) · [Tauri Updater](https://v2.tauri.app/plugin/updater/)

| 验收场景 | 通过标准 |
| --- | --- |
| 首次使用 | 干净环境安装；核心缺失引导可完成下载并验证版本；缺少档案时可新建并下载，原文预览可用；初次启动以真实就绪为准 |
| 连接生命周期 | 逐项验证 Proxy、TUN、Mixed、启停与重启、运行中切换、UAC 同意或取消、内核异常退出、代理恢复和 Dashboard 跳转；日志和流量来自实际进程 |
| Windows 宿主 | 验证托盘关闭和还原、托盘退出、单实例、通知点击、重新登录自启、UWP 和入站设置；退出后恢复应用曾接管的代理 |
| 界面 | 在 400×720 窗口检查 100%、125%、150% 缩放、焦点、键盘交互、长文案、浅深主题、Mica 及回退外观；共享修改后复跑 WebUI 预览 |
| 升级与回退 | 用原 WinBox 安装器创建真实用户数据，验证新安装器就地升级、保留档案与设置、签名校验及卸载数据选项；异常时按备份和旧版安装器恢复 |

先运行共享前端、IPC 和 Rust 回归，在 Windows x64 测试环境用真实 sing-box 1.14+ 验证单 EXE。记录程序版本、SHA-256、实测结果和问题。上表的安装、升级、卸载及已安装通知协议项目安排在 NSIS 阶段。

Windows x64 单 EXE 的界面和交互已由用户评审通过。WinBox 直接复用的后端功能按原版基线接受，新增和改动路径的证据见回归记录。系统级验收及旧版安装迁移继续按上表跟踪。 [Windows 评审记录](desktop/README.md#评审版验证记录)

## 第二阶段 · OpenWrt WebUI

1. **验证设备和安装包。** 先用 OpenWrt 25.12 x86_64 虚拟机贯通启动与 APK 安装，再在选定路由器上复测。固定固件版本、设备架构、`apk --print-arch`、存储、内存、内核包来源和配置路径。构建时先生成 WebUI 静态产物，再由 Go 通过 `go:embed` 内置资源，按目标 OpenWrt 架构生成发布 APK。WebUI 通过指定管理网接口的 HTTPS 提供静态资源和同源 API。首次通过本机管理通道设置访问权限，配置、日志与写操作要求认证，写操作校验来源。服务命令、文件路径与配置下载按明确范围处理。sing-box 仍由系统包提供。 [Go embed](https://pkg.go.dev/embed) · [OpenWrt 25.12 发布公告](https://lists.openwrt.org/pipermail/openwrt-announce/2026-March/000081.html)
2. **接入原生服务。** 用 `ubus` 查询 `procd` 的真实运行状态，用原生 init 脚本启停和重启，按 UCI 读取配置与工作目录，以 `logread` 提供有限日志。`ubus` 查询失败显示状态不可用。识别既有 UCI、自启和配置，安装默认只探测，显式接管后开始写入。脚本在 OpenWrt 持有 `/var/lock/sm-manager.lock` 直到退出，WebUI 的写操作使用同一文件锁并在冲突时提示。回读时校验生效配置的版本或内容摘要，发现手工修改时刷新并要求重新确认。 [脚本锁定义](shell/src/config.sh) · [脚本先获取锁再进菜单](shell/src/entry.sh)
3. **实现配置应用与恢复。** 支持保存 HTTPS 订阅、下载、原文预览、按配置/常用端口/全部端口切换、恢复上一版和 Dashboard。保留下载原文和独立生成的候选文件。每次从原文生成配置，匹配 Linux 模板中 TCP、UDP 的端口分支，保留其余路由和 DNS 规则。模板不匹配时显示原因并保留现有配置。用实际内核和 UCI 工作目录校验候选，在目标目录内原子替换，并保存上一版、操作阶段和原运行状态。运行中的服务重启并通过就绪检查后提交模式和成功时间，失败恢复原文件与运行状态；已停止的服务只应用配置。重启时核对未完成操作并恢复，回滚失败保留恢复材料和具体错误。 [脚本配置更新](shell/src/modules/sb.sh) · [端口规则模板](https://github.com/Leovikii/misc/blob/d72766b3e141e7403329a6a1541de3f40224682d/sing-sub/templates/linux.json)
4. **验证自启和固件升级。** 保留既有安装的自启选择。全新部署沿用原方案的自启和约 30 秒启动延时默认值。延时只影响开机，由与原生自启互斥的开机路径实现，最终调用原生 sing-box init 并复查当前启用状态。手动启动立即生效，手动停止取消尚未执行的延迟启动。同机部署时让脚本识别延迟策略，启用/禁用操作共用同一份启动状态。现有脚本直接操作原生启动链接，启用延迟前须验证配套脚本的协作路径。验证开机调度、包升级改动启动链接后的恢复，以及 WebUI 卸载时恢复原生自启方式。保留设置的同架构 `sysupgrade` 分别核对持久配置清单和软件包恢复，提供待恢复提示及重装路径。 [OpenWrt rc.common](https://github.com/openwrt/openwrt/blob/openwrt-25.12/package/base-files/files/etc/rc.common) · [OpenWrt sysupgrade](https://openwrt.org/docs/guide-user/installation/generic.sysupgrade)

| 验收场景 | 通过标准 |
| --- | --- |
| 安装与访问 | 安装、重装和卸载 APK；缺少核心或 UCI 配置时有明确状态；断外网时手机和桌面浏览器仍可使用管理界面；无授权请求无法读取配置或变更服务 |
| 现有设备接管 | 审阅现有配置、实际 UCI 路径及自启状态后接管；保留已保存配置和自启选择；脚本占用锁时 WebUI 写操作可重试；多个浏览器的并发请求依次提交或得到冲突状态 |
| 运行与配置 | 真实启停和重启；测试下载失败、无效配置、模板不匹配、核心起不来、操作中断和恢复旧版；验证运行与停止两种原状态及手工改动保护 |
| 重启与升级 | 验证启用、禁用及延迟自启；延迟期间手动启停行为明确；验证升级和重装后自启、访问设置、持久配置与面板的恢复；卸载面板后原生工具仍可管理服务 |

在虚拟机和参考路由器分别记录结果。设备报告包含 APK 架构、固件版本、安装占用、空闲内存、首次加载和配置切换断流时间。WebUI 首发管理已安装的核心，内核安装和升级沿用脚本。是否加入 WebUI 在线升级由设备验证和后续评审决定。

## CI、发布与回退

Commit 消息、PR 标题和正文遵循极简英文规范。 [开发规则](AGENTS.md)

| 变更范围 | 合并前检查 |
| --- | --- |
| `ui/` 或前端工作区依赖 | 锁文件安装、类型检查、共享测试、两个正式入口构建和浏览器布局回归。若影响宿主行为，复跑各自适配器测试 |
| `desktop/` | Windows CI 构建前端和锁定依赖的 Rust 后端，执行 `cargo fmt`、`cargo test --locked`、Clippy 及 IPC 回归，产出未签名 x64 NSIS 测试件。发布候选另跑已安装 Windows 验收矩阵 |
| `webui/` | Go 单元和 API 测试，覆盖认证、错误映射、配置校验、冲突和中断恢复。生成目标架构 APK，发布候选另跑 OpenWrt 虚拟机及参考设备验收矩阵 |
| `shell/` 或 OpenWrt 共用规则 | 沿用 ShellCheck、脚本回归、Debian/Ubuntu 与 OpenWrt 自启测试；接入同机写锁、自启协调及版本选择的回归。脚本行为改动遵循现有 `SCRIPT_VERSION` 规则 |

构建产物分三路验收和发布。每个候选包记录 Git 提交、产品版本、目标架构、依赖锁文件和 SHA-256，并附平台验收结果。产品发布按自身验收放行，Windows 可先于 OpenWrt 交付。

- `sm.sh` 继续使用 `v*` 和仓库级 `/releases/latest`。Desktop 和 WebUI 分别用 `desktop-v*`、`webui-v*` 及独立下载入口，两者显式设置 `make_latest=false`。桌面更新按产品和 SemVer 选渠道，再从对应 tag 读取签名构件。脚本自更新回归覆盖混合 Release 列表及多页查询，确保图形版发布增多后仍能找到脚本正式版和预发布版。生成脚本发布说明时只选择脚本 tag。 [脚本发布工作流](.github/workflows/ci-release.yml) · [脚本自更新](shell/src/self.sh) · [GitHub Releases API](https://docs.github.com/en/rest/releases/releases)
- `sing-man` 和 `sing-ui` 仓库提供 GPLv3 文本，WinBox 主体源码为 MIT。建议组合产物按 GPLv3 的分发要求准备对应源码和构建材料，并保留 WinBox、NSIS 模板、图标及第三方依赖的适用声明。发布前核对各文件适用条款、源码提供方式和升级签名渠道。 [GPLv3](https://www.gnu.org/licenses/gpl-3.0.html) · [WinBox MIT 许可](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/LICENSE) · [sing-ui 第三方许可](https://github.com/Leovikii/sing-ui/tree/52686b8a8bfd371a487f23a9c97586ac4ca39904/LICENSES)

| 回退场景 | 恢复路径 |
| --- | --- |
| Windows 候选包引入回归 | 暂缓发布。先从托盘退出并验证代理恢复，使用已验证的卸载/降级路径恢复上一版 NSIS，再按需恢复事前备份的数据。正式发布后发现回归时优先发布签名修复版本，旧安装包和对应源码保留作手动恢复 |
| OpenWrt 面板或配置异常 | 配置提交失败由 WebUI 恢复上一份生效配置和原运行状态。包异常时用上一版、同固件架构的已校验 APK 重装并恢复持久数据。需要停用 WebUI 时，把启停与自启交回原生服务或脚本 |
| 共享 UI 导入或后续接入回归 | 保留可独立构建的基线提交。按产品撤回对应适配器改动，或在同一提交回退共享契约及调用方。复跑受影响构建和回归后再生成候选包 |

## 排期与待审阅事项

| 里程碑 | 预计人日 | 产物 |
| --- | ---: | --- |
| 原版基线、源码导入与构建入口 | 1 | 可复现的 WinBox 基线和锁文件构建 |
| Windows 真实接入与 UI 实测 | 3–5 | Windows x64 单 EXE、功能对照表和验收记录；评审后安排 NSIS |
| OpenWrt 真实接入、设备与固件验证 | 4–6 | 参考固件和架构的 APK、安装及恢复说明 |
| 发布渠道与跨入口回归 | 1–2 | 独立工作流、校验值、测试记录和对应源码清单 |

估算为 **9–14 人日**，假设 Windows 构建工具链、测试环境、OpenWrt 参考设备和发布配置可用，旧 WinBox 用户通过新版 NSIS 手动迁移。设备、签名或自动更新过渡方案的等待时间单独评估。Windows 优先交付。OpenWrt 正式支持范围由参考设备实测决定。

1. **Windows 发布身份与迁移。** 采用 WinBox 原应用标识、数据目录和手动就地升级的建议，或另定产品身份及旧客户端迁移方式。
2. **OpenWrt 首发设备。** 实施前指定参考路由器、固件和架构，并确认保留设置的同架构固件升级测试路径。
3. **正式发布配置。** 首个公开安装包前确定 updater 签名公钥和渠道、组合产物的对应源码提供方式，以及 OpenWrt APK 的签名与安装方式。

Windows 单 EXE 界面评审已通过。后续安排正式安装升级和 OpenWrt 设备验收。
