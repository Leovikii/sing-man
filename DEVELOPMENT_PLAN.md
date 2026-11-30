# sing-man 图形版迁移开发计划与可行性研究

2026-11-28 · Windows 单程序界面评审通过

2026-11-29 · 统一界面与官方面板设计确认，开始 Windows 客户端验证

## 结论与交付范围

采用同仓库维护。`ui/` 是 `sing-ui` 的唯一维护位置，Desktop 和 WebUI 可在同一个 PR 中变更共享界面、宿主契约及适配器。Windows 宿主沿用 WinBox 后端基线，单 EXE 评审与 NSIS 验收分别记录。服务器预览覆盖 OpenWrt 25.12 x86_64 与 Debian 13 amd64，两者共用 Go 宿主、安装脚本及 SSH 配置流程。Linux 桌面另行接入。 [Windows 评审记录](desktop/README.md#评审版验证记录) · [服务端开发规范](docs/SERVER_DEVELOPMENT.md)

| 产品 | 首发范围 | 运行与交付方式 |
| --- | --- | --- |
| 脚本 | Debian/Ubuntu、OpenWrt APK | `shell/` 保存管理脚本源码、构建入口和测试。独立安装由用户从指定源码构建并手动更新 |
| Desktop | Windows x64 | Tauri 2、WinBox Rust 宿主、WebView2。评审用单 EXE，预览发行使用当前用户 NSIS |
| WebUI | OpenWrt 25.12 x86_64 APK、Debian 13 amd64 DEB，另产出 Linux x64 诊断归档 | Go HTTP 宿主内置共享 UI。OpenWrt 通过 `procd` 托管，Debian 通过 `systemd` 托管 |

## 品牌与发布标识

所有正式客户端统一显示 **Sing Man**。窗口、托盘、浏览器标题、应用提示和后续安装器使用同一品牌。「关于」的系统平台显示 `Windows` 或 `OpenWrt`，同时保留应用和核心版本。下载项标题使用 `Sing Man · Windows` 或 `Sing Man · OpenWrt`。Desktop 和 WebUI 是开发时区分宿主入口的内部标识。

| 场景 | 命名 |
| --- | --- |
| 仓库、应用命令、包名 | `sing-man`，全小写，单词之间用连字符 |
| Windows 可执行文件 | `sing-man.exe` |
| Windows x64 单程序评审件 | `sing-man-windows-x64.exe` |
| Windows x64 NSIS Release 资产 | `sing-man-windows-x64-setup.exe` |

图形程序的 Release 资产名标明目标系统和架构。

共享品牌源文件是 [sing-man.svg](ui/src/assets/sing-man.svg)，取自 WinBox 的原始 `tray.svg`，移除了空白行中的缩进。四个托盘 SVG 原稿按原字节保存在 [桌面资源](desktop/frontend/icon/source/) 中。Windows 托盘继续使用对应 ICO。 [WinBox SVG 来源](https://github.com/Leovikii/WinBox/tree/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/frontend/src/assets/icon-builder/src)

## 研究依据

- `sing-ui` `52686b8` 已有 `FrontendApp` 和 `FrontendHost`。正式入口可以注入真实宿主，现有 Vite 默认入口加载的是模拟宿主。上一轮评估复跑了 TypeScript 检查及 11 项前端测试，均通过。 [前端契约](https://github.com/Leovikii/sing-ui/blob/52686b8a8bfd371a487f23a9c97586ac4ca39904/src/ui/host.ts) · [上一阶段开发计划](https://github.com/Leovikii/sing-ui/blob/52686b8a8bfd371a487f23a9c97586ac4ca39904/DEVELOPMENT_PLAN.md)
- 本机 `WinBox` `3af7d1e9` 对应 `v3.0.0`。源码已有进程生命周期、代理恢复、TUN 提权、托盘、原生 API、内核更新和 NSIS 工作流，要求 sing-box 1.14+ 和 Rust 1.97+。Windows 迁移的主要工作量在 IPC、产品能力接入和实机验证。 [WinBox 后端](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/docs/backend.md) · [WinBox 构建](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/docs/development.md) · [Tauri Windows 前置依赖](https://v2.tauri.app/start/prerequisites/)
- `sing-man` `3aba314` 的 OpenWrt 脚本已处理 APK 安装、`procd/ubus`、UCI 自启、配置校验和回滚。Go WebUI 可以沿用这些行为规范和测试场景。设备资源、包来源、实际配置路径和重启行为需用目标固件验证。 [脚本文档](README.md#openwrt-support-330) · [脚本服务封装](shell/src/lib/svc.sh) · [OpenWrt 25.12 发布公告](https://lists.openwrt.org/pipermail/openwrt-announce/2026-March/000081.html) · [sing-box 上游 init 脚本](https://github.com/SagerNet/sing-box/blob/v1.14.3/release/config/openwrt.init)

## 源码布局与平台边界

| 路径 | 边界 |
| --- | --- |
| `VERSION` | 发布设计中的统一产品版本，供桌面构建、服务器构建和 tag 校验使用 |
| `shell/` | Bash 管理脚本源码、单文件构建入口和回归测试 |
| `ui/` | `sing-ui` 共享 React 源码、样式、主题、契约、组件测试和独立预览 |
| `desktop/` | `frontend/` 保存桌面入口和 Tauri 适配器。`src-tauri/` 保存 WinBox Rust 后端、托盘资源及 NSIS 配置 |
| `server/` | 浏览器入口、Go 服务端和平台适配器。`packaging/` 保存通用 SSH 安装脚本、发布公钥和各平台打包文件。 [文件结构](docs/SERVER_DEVELOPMENT.md#文件结构与依赖方向) |

根目录的 pnpm 工作区包含 `ui/`、`desktop/frontend/` 和 `server/frontend/`。图形宿主用 `workspace:*` 引用 `sing-ui` 私有工作区包，从统一入口使用组件、样式和宿主类型。根目录维护同一份锁文件，各宿主分别构建静态产物。 [前端宿主接入](docs/FRONTEND_HOST.md)

### 共享前端开发规范

设计、尺寸、文案和验收统一遵守前端设计规范。Tauri IPC 与 HTTP 承接同一宿主契约。Windows 对接原生能力，OpenWrt 对接 `procd/ubus` 和 UCI，Debian 对接 `systemd` 和 `journalctl`。 [前端设计规范](docs/UI_DESIGN.md) · [前端宿主接入](docs/FRONTEND_HOST.md)

### 统一界面与官方面板

主内容区在运行时嵌入完整的官方 sing-box Dashboard，保留官方面板的导航、主题及流量、组、连接和日志功能。Sing Man 外壳负责核心生命周期、配置和宿主设置。设置页占用同一主内容区，返回时恢复官方面板在本次运行中的页面位置。核心停机时保留顶栏和设置入口。核心运行但面板失联时，在内容区显示连接错误及重试入口。 [官方面板源码](https://github.com/SagerNet/sing-box-dashboard) · [面板托管配置](https://sing-box.sagernet.org/configuration/service/api/#dashboard)

Windows 按配置选择面板。先用已启用的官方 Dashboard，再用已配置的 Clash 面板。两者都缺少时，在生成的运行配置中补本机官方 Dashboard。在 `services` 的 `type: api` 服务中设 `dashboard: false` 或 `dashboard.enabled: false` 可关闭自动补齐，已有 Clash 面板仍可使用。保留订阅原文及用户配置的监听、认证和面板设置。 [宿主契约](docs/FRONTEND_HOST.md#dashboard-接入)

Windows 可编辑时默认启用入站覆盖。OpenWrt 和按配置运行的 Debian 由宿主固定关闭并隐藏其设置。端口覆盖能力独立声明。 [宿主契约](docs/FRONTEND_HOST.md#当前共享契约)

先在 Windows WebView2 验证面板鉴权、实时数据、权限隔离、启停和重启恢复。OpenWrt 使用独立于核心的管理服务，验证 HTTPS 同源加载、管理端鉴权和面板恢复。 [宿主对接](docs/FRONTEND_HOST.md#统一界面的宿主接入) · [评审记录](desktop/README.md#评审版验证记录)

### 不限端口覆盖

「代理所有端口」在服务浮层和「设置 → 配置 → 配置覆盖」共用当前配置的状态，默认关闭并按配置的端口规则运行。宿主确认支持端口覆盖时提供此选项。首版识别已知模板里的 TCP／UDP 反选分支，Windows 有桥接规则时同时覆盖 `BR` 和 `DR` 两组，保留原来的动作、规则顺序、DNS、私网和其他分流。开启后，已接管的各 TCP／UDP 目的端口进入原有分流。接管方式与官方面板路由模式仍有各自的操作。

每个配置保存自己的覆盖状态。后端从订阅原文生成运行配置，用当前核心校验候选配置。运行中切换时，候选核心就绪后提交；失败则恢复上一份可用配置。订阅更新时重新识别，结构变化时提示先关闭覆盖并保留上次成功的版本。Windows 先验证已知模板、未知模板和两组分支缺失任一组的情况，OpenWrt 接入时验证实际端口流向和服务恢复。

### 阶段 0 · 固定基线和迁移源码

| 次序 | 操作 | 完成条件 |
| --- | --- | --- |
| 0.1 | 从 `sing-man` 的 `dev` 建集成分支，固定三个来源的完整提交。使用本机检出的 Git 已跟踪文件建立迁移清单 | 清楚记录每组文件的原路径、目标路径、来源提交和许可。文档及许可证随相关源码保留 |
| 0.2 | 将 `sing-ui` 的组件、样式、资源、测试、预览和相关文档迁入 `ui/`。建立 pnpm 工作区并核对依赖版本 | 全新检出可用锁文件安装。前端类型检查、既有测试和预览构建通过。共享 UI 的后续改动统一提交到 `sing-man/ui/` |
| 0.3 | 固定 WinBox `v3.0.0` 基线，导入 `src-tauri/`、托盘和安装器资源、后端回归、IPC 封装及必要的前端业务逻辑 | 保留 `Cargo.lock`、`build.rs` 和适用的源文件许可。用迁入的后端功能回归和单 EXE 验证构建 |
| 0.4 | 校对 Tauri 的 `frontendDist`、构建钩子、托盘 `include_bytes!`、图标、manifest、NSIS 模板和 capability 配置 | 工作区干净构建产出各自 bundle。正式入口的依赖检查通过，演示宿主仅进入预览。源码导入提交和后续行为改动可分别审查 |

迁移只纳入源码、锁文件、必要资源和许可。原 `sing-ui` 提交可追溯导入来源，迁移后由本仓库接收共享 UI 变更。WinBox 源码作为行为基线，迁入的 Windows 宿主随 `sing-man` 联调。构建结果和本机依赖缓存按构建产物管理。 [WinBox 打包配置](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/src-tauri/tauri.conf.json)

## 第一阶段 · Windows Desktop

以下是 Windows 迁移基线和发布验收。嵌入官方面板的验证安排见[统一界面与官方面板](#统一界面与官方面板)。

1. **建立 Windows 构建。** 以 `v3.0.0` 前后端为迁移基线，保留其状态管理、功能流程及 Rust 锁文件。Windows 入口用共享标题栏、仪表盘、设置骨架和样式，平台专有功能以回调和插槽接入。当前构建入口见 [Windows 开发与评审](desktop/README.md)。
2. **接真实运行状态。** 先注册 Tauri 事件，再取初始快照，保留 `frontend_ready` 握手及原有快照与事件顺序。沿用 WinBox 已有的状态编排，由适配器把这一份状态转成 `HostSnapshot`。映射运行、启动/停止中、权限等待、核心或配置缺失、代理恢复失败。复用 `ApplyState`、模式保存、重启和授权编排。以后端最终快照和就绪事件确认操作结果，运行中切换失败时显示实际模式。系统代理恢复和退出清理由现有 Rust 路径负责。 [原 IPC 和状态契约](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/docs/backend.md#ipc)
3. **补齐产品功能。** 接通本地档案新建/编辑/选择/删除、订阅更新和原文预览、真实日志和流量、Dashboard、窗口和托盘、自启及关闭偏好。原文预览增加按档案 ID 读取已下载副本的受限 Rust 命令。共享设置页目前只覆盖一部分 WinBox 功能，内核安装/更新、应用更新、入站编辑、UWP、镜像、IPv6 和高级日志设置采用桌面专用界面承接。以功能对照表验收首次使用和已有 Sing Man 数据的场景。 [共享设置](https://github.com/Leovikii/sing-ui/blob/52686b8a8bfd371a487f23a9c97586ac4ca39904/src/ui/SettingsPage.tsx) · [WinBox 原 IPC](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/frontend/src/api/backend.ts)
4. **构建评审 EXE。** 评审版使用独立的应用标识、数据目录和自启项。已交付内置前端的单程序供评审，后续构建的可执行文件命名为 `sing-man.exe`。正式 NSIS 包使用 Sing Man 自身的安装标识、应用数据目录、快捷方式和自启项。 [评审版构建](desktop/README.md#构建单程序评审版) · [Tauri Updater](https://v2.tauri.app/plugin/updater/)

| 验收场景 | 通过标准 |
| --- | --- |
| 首次使用 | 干净环境安装；核心缺失引导可完成下载并验证版本；缺少档案时可新建并下载，原文预览可用；初次启动以真实就绪为准 |
| 连接生命周期 | 逐项验证 Proxy、TUN、Mixed、启停与重启、运行中切换、UAC 同意或取消、内核异常退出、代理恢复及评审版从浏览器打开 Dashboard 的行为。日志和流量来自实际进程 |
| Windows 宿主 | 验证托盘关闭和还原、托盘退出、单实例、通知点击、重新登录自启、UWP 和入站设置；退出后恢复应用曾接管的代理 |
| 界面 | 在 400×720 窗口检查 100%、125%、150% 缩放、焦点、键盘交互、长文案、浅深主题、Mica 及回退外观；共享修改后复跑 WebUI 预览 |
| 升级与回退 | 在已安装的 Sing Man 版本间验证升级、档案和设置保留、签名校验及卸载数据选项。失败后使用上一可用的 Sing Man 安装包和数据备份恢复 |

先运行共享前端、IPC 和 Rust 回归，在 Windows x64 测试环境用真实 sing-box 1.14+ 验证单 EXE。记录程序版本、SHA-256、实测结果和问题。上表的安装、升级、卸载及已安装通知协议项目安排在 NSIS 阶段。

Windows x64 单 EXE 的界面和交互已由用户评审通过。WinBox 直接复用的后端功能按原版基线接受，新增和改动路径的证据见回归记录。系统级验收继续按上表跟踪。 [Windows 评审记录](desktop/README.md#评审版验证记录)

### WinBox 过渡发布

Sing Man 首发按全新产品验收。各宿主实现当前安装、数据和更新契约，升级测试从已安装的 Sing Man 版本开始。WinBox 旧安装、旧数据和迁移属于 WinBox 仓库范围。 [WinBox 仓库](https://github.com/Leovikii/WinBox) · [Sing Man Releases](https://github.com/Leovikii/sing-man/releases)

## 第二阶段 · OpenWrt WebUI

通过同一 Go 服务端构建 OpenWrt APK、Debian DEB 和 Linux x64 诊断归档。服务端提供面板安装和更新 sing-box、更新 Sing Man、服务与自启控制、配置管理和 Dashboard。正式放行前在虚拟机和参考设备验证离线回滚、固件升级和重装。 [服务端开发规范](docs/SERVER_DEVELOPMENT.md) · [开发顺序与验收](docs/SERVER_DEVELOPMENT.md#开发顺序与验收)

OpenWrt 与 Debian 共用 `install-sing-man.sh`，通过 SSH 引导设置面板管理地址、HTTPS 端口和管理员密码。首次初始化可选端口，后续变更和密码重置也通过 SSH 管理。 [面板初始化与 SSH 管理](docs/SERVER_DEVELOPMENT.md#面板初始化与-ssh-管理)

## CI、发布与回退

Commit 消息、PR 标题和正文遵循极简英文规范。 [开发规则](AGENTS.md)

下列是 Alpha.1 的发布设计。仓库管理员的密钥与 GitHub 设置步骤见[首发准备](docs/RELEASE.md)。

| 变更范围 | 合并前检查 |
| --- | --- |
| `ui/` 或前端工作区依赖 | 锁文件安装、类型检查、共享测试、桌面和 WebUI 入口构建及宽窄布局回归。若影响宿主行为，复跑各自适配器测试 |
| `desktop/` | Windows CI 构建前端和锁定依赖的 Rust 后端，执行 `cargo fmt`、`cargo test --locked`、Clippy 及 IPC 回归，产出未签名 x64 NSIS 测试件。发布候选另跑已安装 Windows 验收矩阵 |
| `server/` | Go 单元和 API 测试、通用 Linux x64 构建、APK 和 DEB 安装及冒烟测试。预览覆盖 OpenWrt 虚拟机和 Debian 13，参考路由器的实测用于确认 OpenWrt 正式支持范围。 [服务端发布规范](docs/SERVER_DEVELOPMENT.md#构建发布与开发约定) |
| `shell/` 或 OpenWrt 共用规则 | 沿用 ShellCheck、脚本回归、Debian/Ubuntu 与 OpenWrt 自启测试；接入同机写锁、自启协调及版本选择的回归。CI 核对 `SCRIPT_VERSION` 与产品版本 |

### 开发与合并

1. 推送到 `dev` 后跑受影响的构建和回归。`shell/` 或相关构建配置变化时，运行 `bash shell/build.sh`，并把生成的 `shell/sm.sh` 作为短期 Actions Artifact 供设备测试。OpenWrt APK 继续从同一提交构建并封装内部 `sm.sh`。
2. `ci.yml` 对每个指向 `main` 的 PR 启动，基于 PR 的合并结果验证受影响的任务。共享 UI、依赖锁文件、产品版本或发布配置变化触发完整矩阵。沿用仓库分支规则要求的 `Main branch gate` 汇总检查。规则要求分支使用最新 `main` 并通过检查后合并。同一 PR 有新提交时取消旧跑次。启用 merge queue 时同步接入 `merge_group`。 [WinBox CI/CD](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/.github/workflows/build-and-release.yml) · [GitHub 必需检查](https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/collaborating-on-repositories-with-code-quality-features/troubleshooting-required-status-checks)
3. 用同一次工作流的构建产物完成后续测试。同一 runner 上的前端产物供浏览器测试和打包复用。缓存 pnpm store、Go 依赖和编译结果、Rust 依赖和编译结果，以及按版本和 SHA-256 固定的 OpenWrt SDK。构建任务按平台并行。PR 验证使用未签名的 Windows 评审包及临时服务器验签密钥。

### 产品版本与脚本交付

- 根目录 `VERSION` 是 Windows、OpenWrt、Debian 和 `sm.sh` 共用的版本，对应 `sing-man-v<version>` 标签。首个 Alpha 为 `0.1.0-alpha.1`。CI 核对版本字段及 APK、DEB 包版本映射。
- `server/packaging/install-sing-man.sh` 为 OpenWrt 和 Debian 共用的仓库文件。Release 说明链接到同一产品 tag 下的脚本与 `server/packaging/release.pub`。脚本从 `1.0.0` 独立记版本，安装行为或命令接口变化时递增。独立的 `--version` 显示脚本版本，`install --version <version>` 选择目标产品版本。脚本更新随下一次产品发行交付。
- `sm.sh` 退出独立的 `v*` Release 渠道，移除自更新和频道菜单。旧 Release 及对应 tag 已清理。独立用户从已审阅的提交或新产品 tag 构建并手动替换安装文件。 [构建与手动更新](README.md#build-and-install-smsh)

### 合并后发布

1. `release.yml` 只监听 `push` 到 `main`。轻量任务先比较推送前后的产品版本，再查精确的远端 `refs/tags/sing-man-v<version>`。版本未递增或同版本已完整公开时结束。首次导入统一版本视为首发。孤立 tag、草稿提交冲突或远端查询失败时报错。
2. 需要发版时，从合并提交的 SHA 构建交付件。Windows 首发沿用 WinBox 的 Tauri Updater 签名流程，并用应用内置公钥验签。服务器先构建，再在 `release` 环境用一套 usign 密钥签 APK、DEB 与诊断归档的外部清单。只有发布任务需要 `contents: write`。签名任务只取得各自使用的凭据。
3. 发布任务串行排队，写入前再查远端 tag。把资产上传到绑定本次合并 SHA 的草稿，验证文件清单、大小、签名、SHA-256 和更新 URL，再公开发布。失败时重跑原合并 SHA，可续用绑定同一 SHA 的草稿。公开后核对 tag、匿名下载及更新发现。 [GitHub Actions 触发规则](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#push) · [GitHub 并发设置](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#concurrency) · [GitHub 草稿发布](https://cli.github.com/manual/gh_release_create)

每个候选包记录 Git 提交、产品版本、目标架构、依赖锁文件、SHA-256 和平台验收结果。发布候选覆盖 Windows 已安装版、Debian 13 与 OpenWrt 虚拟机的首次安装、签名更新、篡改拒绝及设置保留。公开后的修复通过递增产品版本发布。

Action 版本以实装时的上游最新版为准，引用固定完整 commit SHA，并在注释标明版本。2026-11-30 核对的版本为 `actions/checkout` 7.0.1、`pnpm/setup` 3.2.0、`actions/setup-go` 7.1.0、`Swatinem/rust-cache` 2.9.3、`actions/cache` 6.1.0、`actions/upload-artifact` 7.0.2、`actions/download-artifact` 8.0.2。发布使用 runner 自带的 `gh`。 [Checkout](https://github.com/actions/checkout/releases/latest) · [pnpm](https://github.com/pnpm/setup/releases/latest) · [Go](https://github.com/actions/setup-go/releases/latest) · [Rust cache](https://github.com/Swatinem/rust-cache/releases/latest) · [Actions cache](https://github.com/actions/cache/blob/v6.1.0/RELEASES.md) · [Upload](https://github.com/actions/upload-artifact/releases/latest) · [Download](https://github.com/actions/download-artifact/releases/latest)

`sing-man` 和 `sing-ui` 仓库提供 GPLv3 文本，WinBox 主体源码为 MIT。建议组合产物按 GPLv3 的分发要求准备对应源码和构建材料，并保留 WinBox、NSIS 模板、图标及第三方依赖的适用声明。发布前核对各文件适用条款、源码提供方式和升级签名渠道。 [GPLv3](https://www.gnu.org/licenses/gpl-3.0.html) · [WinBox MIT 许可](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/LICENSE) · [sing-ui 第三方许可](https://github.com/Leovikii/sing-ui/tree/52686b8a8bfd371a487f23a9c97586ac4ca39904/LICENSES)

### `0.1.0-alpha.1` 预览发行

审查通过后，从同一份经审查的源码构建正式签名资产，再为对应提交创建 `sing-man-v0.1.0-alpha.1`。完整资产上传到 GitHub 草稿后核对签名、大小、SHA-256 和更新元数据，再以 `prerelease=true`、`make_latest=false` 公开发布。发布后检查下载与更新入口。 [GitHub Releases API](https://docs.github.com/en/rest/releases/releases#create-a-release)

| 目标 | 发行资产 |
| --- | --- |
| Windows x64 | `sing-man-windows-x64-setup.exe`、`sing-man-windows-x64-setup.exe.sig`、`latest.json` |
| OpenWrt 25.12.6 x86_64 | `sing-man-openwrt-x86_64.apk` 及其 `.manifest`、`.manifest.sig` |
| Debian 13 amd64 | `sing-man-debian-amd64.deb` 及其 `.manifest`、`.manifest.sig` |
| Linux x64 诊断 | `sing-man-linux-x64.tar.gz` 及其 `.manifest`、`.manifest.sig` |
| 发布校验与说明 | `SHA256SUMS`、`release-notes.txt`。发行说明给出同 tag 的安装脚本、公钥及对应源码 |

- Windows 在 `desktop/` 用生产配置执行 `node frontend/node_modules/@tauri-apps/cli/tauri.js build --target x86_64-pc-windows-msvc -- --locked`。受控环境通过 `TAURI_SIGNING_PRIVATE_KEY` 提供与生产配置公钥匹配的签名密钥。`latest.json` 的 `version` 为 `0.1.0-alpha.1`。`platforms.windows-x86_64-nsis.url` 指向此标签下的 NSIS 安装器，`signature` 为对应 `.exe.sig` 的文件内容。 [Tauri updater](https://v2.tauri.app/plugin/updater/)
- 服务器从同一 ELF 打包三个交付件，再用发布私钥签清单。用 `release.pub` 对三份清单验签，逐份比对版本、架构、文件名、SHA-256 和大小。 [服务端构建与验签](server/README.md#build-and-verify)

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
| OpenWrt 服务端和 Linux 通用构建 | 按服务端里程碑跟踪 | APK、Linux x64 通用二进制、安装与双更新、参考固件验收和恢复说明。 [服务端进度](docs/SERVER_DEVELOPMENT.md#开发顺序与验收) |
| 发布渠道与跨入口回归 | 1–2 | 独立工作流、校验值、测试记录和对应源码清单 |

表中工期保留 Windows 迁移及共用发布基线的原估算。OpenWrt 正式支持范围由参考设备实测决定。WinBox 过渡版本及设备、签名的等待时间单独评估。

1. **Windows 发布身份。** 核对 Sing Man 自身的应用标识、安装及数据目录，以及 Tauri Updater 发布公钥。
2. **OpenWrt 首发设备。** 实施前指定参考路由器、固件和架构，并确认保留设置的同架构固件升级测试路径。
3. **正式发布配置。** 按首发手册准备生产密钥、GitHub 仓库设置和对应源码，先演练 CI、草稿发布及失败重试。 [首发准备](docs/RELEASE.md)

Windows 单 EXE 界面评审已通过。后续安排正式安装升级和 OpenWrt 设备验收。
