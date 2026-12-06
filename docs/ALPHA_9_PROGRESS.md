# Alpha 9 开发进度台账

`0.1.0-alpha.9` · 进行中（P5 卸载清理加固、OpenWrt 接管自启修复与三轮复审收口） · 2026-12-06

[开发方案](ALPHA_9_PLAN.md) · [开发规范](DEVELOPMENT.md) · [Alpha 8 台账](ALPHA_8_PROGRESS.md)

## 开发基线与启动顺序

- 开发基线为 `dev` 的 `a48917a`（Alpha 8 结项）。Alpha 9 按干净首装和旧版完整卸载后重装验收，Linux 重装时重新设置 WebUI 凭据。既有升级结果保留为旧鉴权方案的历史记录。 [Alpha 8 Release](https://github.com/Leovikii/sing-man/releases/tag/v0.1.0-alpha.8)
- 首批启动 A9-S2 和 A9-S4。A9-S1 暂缓，按现有下载路径继续推进其他修复。A9-P1 依赖 A9-S2/S3，A9-U4 的 Dashboard 重试沿用 A9-S3 确定的打开方式。
- 每项进入「待验收」时记录变更与可复验结果，进入「已完成」前补齐对应平台、环境和构建版本。A9-R1 汇总三平台验收、签名与发布准备。

## 立项核对

| 任务 | 基线证据与开工条件 |
| --- | --- |
| A9-S1 | `corefetch.Resolve` 与附件下载共用加速路径。先验证可信元数据在目标网络的可达性，以及稳定版与预发行的摘要覆盖。 |
| A9-S2 / A9-S3 / A9-S4 | Windows 与 Linux 共用 Dashboard 路径规则，Linux WebUI 管理和面板共用来源。用两种 Dashboard 和实际浏览器验证隔离及实时连接。Windows 面板凭据分别覆盖内嵌和外部打开。 |
| A9-S5 / A9-S7 | 订阅已按解析后的 IP 建连，并支持显式私有主机授权。保留这些行为。登录的来源记录和密码计算预算独立验收。 |
| A9-B2 | `.onInit` 覆盖安装目录，现有 CI 明确检查普通安装忽略 `/D=`。新增仅供升级路径使用的验收用例。 |
| A9-B5 | Shell 安装器已使用设备锁。将待恢复事务检查放在锁内，并验证普通历史状态、纯 CLI、启用 WebUI 的升级以及重启失败。 |
| A9-U1 / A9-U2 | 共享预览页已引用原稿，CLI 引用层级待修，GUI 缺少声明。`VersionRow` 完成态会把状态显示在左侧，右侧回到检查按钮。测试应覆盖完成态的右侧标签与下次检查入口。 |

## 任务清单与跟踪

状态约定：`待办` · `进行中` · `待验收` · `已完成` · `暂缓`

WSL Debian 13 跑 Go 测试、race 检查、`go vet`、前端单测和 Chromium 回归。本轮 Linux 卸载重装与历史原位升级使用 WSL 内的 Debian 13 / OpenWrt 25.12.6 隔离 QEMU 快照和测试密钥。Windows 原生 Go 验收使用本机 sing-box 二进制的临时副本。NSIS 自定义目录回归使用专用注册名和测试程序，正式应用目录及物理路由器均未参与。

### P0 安全加固

| 编号 | 模块 | 任务摘要 | 主要涉及文件 | 状态 | 验收记录 |
| --- | --- | --- | --- | --- | --- |
| A9-S1 | 内核更新 | 为内核安装包建立独立信任链 | `internal/corefetch/release.go`, `internal/manager/core_update.go`, `cmd/gui/update_windows.go` | 暂缓 | 先推进其他修复 |
| A9-S2 | Dashboard 代理 | 校验路径和方法、清理代理头并保留实时连接 | `internal/dashboard/`, `internal/server/http.go`, `cmd/gui/dashboard_windows.go` | 已完成 | Go 路径和代理测试通过；Debian QEMU 的真实 sing-box 验证 Clash WebSocket 和原生 gRPC-Web |
| A9-S3 | WebUI 沙箱 | Linux 面板使用独立 HTTP 来源及一次性连接链接 | `internal/server/http.go`, `ui/src/ui/ServiceShell.tsx` | 已完成 | Chromium 验证面板无法读取父页面且同源面板 API 可用，真实内核验证两种面板可代理 |
| A9-S4 | 会话与鉴权 | 校验会话密钥与 `host.json`，验证 SSH 重置恢复、IPv6 Host、WebSocket Origin 及 Windows 面板一次性凭据 | `internal/server/auth.go`, `internal/server/http.go`, `cmd/cli/main.go`, `cmd/gui/dashboard_windows.go` | 待验收 | 登录、密钥长度、IPv6 Host、一次性链接失效和桌面分区 Cookie 自动测试通过，待 WebView2 内嵌与外部浏览器原生联验 |
| A9-S5 | 订阅 | 更新特殊用途地址策略，保留逐主机私有订阅授权并验证重定向与拨号 | `internal/configuration/subscription.go` | 已完成 | WSL Go 测试覆盖特殊地址、私有主机授权及重定向 |
| A9-S6 | 文件与脚本安全 | 检查文件权限与 `WorkerListener` 的 UID/GID，限制安装器下载大小，校验安装阶段 `umask` 和 Release Notes 链接属性 | `internal/store/store.go`, `internal/server/socket.go`, `shell/build.sh`, `shell/common/release.sh`, `shell/installer/main.sh`, `ui/src/ui/changelog.ts` | 已完成 | WSL 脚本验签与篡改拒绝通过，Chromium 验证发布说明链接属性 |
| A9-S7 | 登录限流 | IPv6 `/64` 来源聚合，限制密码计算并发与来源表容量 | `internal/server/http.go` | 已完成 | Go 自动测试覆盖同子网冷却、并发上限、容量淘汰和满表接纳新来源 |

### P1 核心缺陷修复

| 编号 | 模块 | 任务摘要 | 主要涉及文件 | 状态 | 验收记录 |
| --- | --- | --- | --- | --- | --- |
| A9-B1 | Windows IPC | 给互斥锁和 IPC 事件设置当前用户权限及 Medium-IL 标签 | `cmd/gui/main_windows.go`, `cmd/gui/platform_windows.go` | 待验收 | Windows 原生同级令牌测试通过显式描述符、唤起和退出事件，待跨完整性级别验证 |
| A9-B2 | Windows 安装器 | 普通安装保持固定目录，`/UPDATE` 支持已核验的安装目录并原位替换 | `cmd/gui/installer.nsi`, `.github/scripts/check-windows-install.ps1` | 已完成 | Windows 原生 NSIS 夹具通过固定目录、含空格注册目录升级、拒绝无效目录、保留数据和卸载，已接入 CI |
| A9-B3 | Windows 状态与代理 | 托盘与提权自启同步，停止超时恢复代理，验证提权交接失败与取消 | `cmd/gui/main_windows.go`, `cmd/gui/backend_windows.go`, `cmd/gui/core_windows.go` | 待验收 | 已实现提权确认和取消恢复；Windows 原生真实内核启停、重启、代理恢复通过，待 UAC 和托盘人工验收 |
| A9-B4 | Windows 内核与日志 | 修复备份、临时目录、超长日志、下载锁、退出取消、托盘、Mica、端口冲突与 UWP 批量调用 | `cmd/gui/update_windows.go`, `cmd/gui/core_windows.go`, `cmd/gui/backend_windows.go`, `cmd/gui/platform_windows.go`, `cmd/gui/uwp_windows.go` | 待验收 | Windows 原生内核生命周期、端口归属及 UWP 枚举通过，待实测 UAC 批量写入与旧版 DWM |
| A9-B5 | Linux 后端与 CLI | 修复无内核配置覆盖、安装器事务与服务重启，以及应用下载超时、镜像和未验证文件清理 | `internal/manager/configuration.go`, `shell/installer/main.sh`, `internal/apprelease/release.go`, `cmd/cli/initialize.go` | 已完成 | Debian 和 OpenWrt 快照通过 Alpha 8 原位升级、事务拦截、配置保留、纯 CLI 和 WebUI 路径。Debian 注入重启失败，安装器报告错误并可重新启动 |
| A9-B6 | 后端状态与解析 | 修复解析、维护锁、事务恢复、内核卸载和 CLI 状态显示 | `internal/configuration/`, `internal/dashboard/dashboard.go`, `internal/server/http.go`, `internal/manager/`, `internal/platform/`, `cmd/cli/` | 已完成 | Go 边界测试通过；Debian QEMU 使用真实 sing-box 验证后台卸载、鉴权轮询和缓存清理 |
| A9-B7 | 前端交互缺陷 | 修复 Toast、弹窗、日志清空与复制、UWP 保存、安装禁用状态、关窗、预览、登录及外观 | `ui/src/ui/`, `cmd/cli/frontend/src/main.tsx` | 待验收 | Chromium 验证连续通知与键盘焦点；待原生窗口关闭及 UWP 保存交互 |

### P2 性能优化

| 编号 | 模块 | 任务摘要 | 主要涉及文件 | 状态 | 验收记录 |
| --- | --- | --- | --- | --- | --- |
| A9-P1 | Dashboard 代理 | 按已核验的内核会话复用连接，验证会话切换和监听归属 | `internal/dashboard/dashboard.go`, `internal/manager/dashboard.go`, `cmd/gui/dashboard_windows.go` | 已完成 | 自动测试每个内核会话复用同一连接、换代重新建连；归属继续在每次代理请求核验 |
| A9-P2 | 轮询与锁优化 | 合并 Debian 查询、缓存 Windows 档案能力、将磁盘和注册表写移出快照锁、流式备份和验包、限制递归、缩短写锁持有 | `internal/platform/platform.go`, `cmd/gui/backend_windows.go`, `cmd/gui/platform_windows.go`, `internal/configuration/ports.go`, `internal/manager/`, `internal/apprelease/release.go` | 已完成 | Go 与 Windows 原生测试覆盖变更路径；Dashboard 和核心状态复用查询结果 |
| A9-P3 | 前端性能 | 去除重复可见性监听、下沉定时器并隐藏暂停、复用日志和列表结果及观察器 | `cmd/gui/frontend/src/main.tsx`, `ui/src/ui/` | 已完成 | 三宿主构建和 Chromium 响应式工具栏、焦点回归通过 |

### P3 交互与 UI 设计

| 编号 | 模块 | 任务摘要 | 主要涉及文件 | 状态 | 验收记录 |
| --- | --- | --- | --- | --- | --- |
| A9-U1 | 品牌 Favicon | 修复 CLI WebUI 引用并补齐 GUI，验证三宿主均能加载共享品牌 SVG | `cmd/cli/frontend/index.html`, `cmd/gui/frontend/index.html`, `ui/index.html`, `ui/src/assets/sing-man.svg` | 已完成 | CLI、GUI 与预览构建均产出带哈希的共享 SVG。Chromium 检查三个生产产物的图标请求返回 200，Linux 包安装后也能加载。 |
| A9-U2 | 更新状态展示 | 内核与程序本体的更新状态统一在右侧控件，保留无障碍读屏播报 | `ui/src/ui/UpdateAction.tsx`, `ui/src/styles.css`, `docs/UI_DESIGN.md` | 已完成 | Chromium 对两行的八种状态验证可见标签、进度条及无重复副标题 |
| A9-U3 | 规范一致性 | 破坏性弹窗共用危险色及安全焦点、顶栏共用图标提示、统一次要和主要按钮的顺序 | `ui/src/ui/` | 已完成 | Chromium 验证工具栏、窄屏溢出、卸载弹窗默认聚焦取消及关闭后的焦点返回 |
| A9-U4 | 易用性与适配 | Dashboard 超时与外部打开、UWP 搜索与批量选择、档案字段校验、更新日志语义和日志框高度 | `ui/src/ui/`, `ui/src/styles.css` | 待验收 | 已实现，真实 Dashboard 两种协议通过；待 Windows 原生 UWP 授权及写入验收 |
| A9-U5 | 页面切换动效 | 为主页↔设置页（叠层保活 `iframe`）、设置三页签（方向微移）、Dashboard 就绪与登录进入补齐符合 WinUI 3 规范的动效，支持 `prefers-reduced-motion` 并修复 `BottomSheetMotion.exit` 缓动 | `ui/src/ui/motion.ts`, `ui/src/ui/ServiceShell.tsx`, `ui/src/ui/service-shell.css`, `cmd/cli/frontend/src/main.tsx` | 已完成 | Chromium 验证登录尊重减少动态效果，Dashboard 切到设置及返回时保留同一 iframe，仅请求一次连接。 |

### P4 WebUI 鉴权与登录体验改造

| 编号 | 模块 | 任务摘要 | 主要涉及文件 | 状态 | 验收记录 |
| --- | --- | --- | --- | --- | --- |
| A9-A1 | 首次设密与会话模型 | 取消后端自动生成高熵密码；新增未设密态与一次性创建账号密码 API（原子写入）；登录校验账号+密码；实现「记住此设备（30 天）」与活跃滑动续期，改密/重置轮换 `SessionKey`；**不做旧版 `host.json` 兼容与迁移**（旧版测试直接卸载重装） | `internal/server/auth.go`, `internal/server/http.go`, `internal/server/auth_test.go`, `internal/server/http_test.go` | 已完成 | WSL Go 与 race 覆盖首次设置、错误账号、Origin、Cookie 和主动续期。Debian 13 与 OpenWrt 25.12.6 QEMU 卸载重装后实测浏览器首次设密与 SSH 重置，旧会话失效。 |
| A9-A2 | WebUI 登录与设密页 | 前端按 `setupRequired` 切换「首次设置账号密码」与「账号+密码登录」界面；新增「记住此设备（30 天）」开关；补齐 `autocomplete` 适配密码管理器 | `cmd/cli/frontend/src/main.tsx`, `cmd/cli/frontend/src/client.ts`, `cmd/cli/frontend/src/sign-in.css` | 已完成 | Debian、OpenWrt 实际 WebUI 的 Chromium 验证账号密码、密码确认、自动填充属性、30 天 Cookie 及退出登录。 |
| A9-A3 | CLI 与文档同步 | `sing-man init` 输出 WebUI 地址及首次设密提示。CLI 菜单支持查看凭据状态、修改账号密码及重置为首次设密。更新非交互参数、smoke 脚本和文档。 | `cmd/cli/initialize.go`, `cmd/cli/menu.go`, `cmd/cli/main.go`, `cmd/cli/tests/integration/smoke.sh`, `docs/SERVER.md`, `docs/DEVELOPMENT.md` | 已完成 | Debian 和 OpenWrt QEMU 验证初始化提示、CLI 重置及非交互设密。无效监听地址失败后，仍可用有效地址完成设密。 |

### 二轮代码复审增量修复

| 编号 | 级别 | 模块 | 任务摘要 | 主要涉及文件 | 状态 | 验收记录 |
| --- | --- | --- | --- | --- | --- | --- |
| A9-F1 | 高 | 前端 Favicon | 修复 CLI/GUI 生产构建 Favicon 路径越出 Vite Root 导致 404，改为 Vite 打包资源或内联注入 | `cmd/cli/frontend/index.html`, `cmd/gui/frontend/index.html`, `ui/src/frontend.tsx`, `cmd/cli/frontend/src/main.tsx` | 已完成 | 三个 Vite 生产构建均正确重写 SVG 链接，原 404 未复现。Chromium 生产产物 HTTP 检查和 Linux 安装包实测通过，保留共享原稿引用。 |
| A9-F2 | 高 | 前端 Toast | `ServiceNotification` 使用 `useEventCallback` 稳定 `onDismiss`，修复父组件每 3s 重渲染重置 Toast 自动消失倒计时 | `ui/src/ui/ServiceShell.tsx`, `ui/src/ui/ServiceHostWindow.tsx` | 已完成 | 稳定 Toast 关闭回调。Chromium 验证通知自动消失后可继续展示下一条。 |
| A9-F3 | 高 | Linux 升级恢复 | 修复 `RecoverApp` 锁前检查 `app.pending` 导致的 TOCTOU 竞态，以及 `worker()` 在 `errBusy` 时误拉起 `recover-app` | `internal/manager/app_update.go`, `cmd/cli/main.go` | 待验收 | 锁内复核升级标记，区分已提交与恢复失败，设备繁忙时跳过重复拉起。WSL Go 和 race 测试通过。 |
| A9-F4 | 高 | Windows 双栈归属 | `ownsWindowsListener` 启用双栈查询，修复 `:port` / 省略 `listen` 时系统代理超时与 Dashboard 探测失败 | `cmd/gui/platform_windows.go` | 已完成 | Windows 原生测试启动双栈监听并通过 IPv4 回环连接，确认按 PID 正确识别。 |
| A9-F5 | 中 | 安全 · Dashboard 连接 | 将 `GET /api/v1/dashboard` 改为 `POST` 返回 JSON，修复纯 HTTP 局域网/公网下 `Sec-Fetch-Site` 缺失导致的面板同站续签与槽位耗尽 | `internal/server/http.go`, `cmd/cli/frontend/src/client.ts` | 待验收 | Go 测试验证错误或缺失的 Origin 被拒绝、端口隔离及一次性链接。Chromium 验证以 POST 建连并保活 iframe，待真实面板重新联验。 |
| A9-F6 | 中 | 安全 · Windows UWP | `runUWPHelper` 校验应用数据目录 `uwp-*.json`、`IsRegular()` + `io.LimitReader` 消除 TOCTOU 与无界读盘；启动清理残留 `uwp-*.json`/`check-*.json` | `cmd/gui/uwp_windows.go`, `cmd/gui/backend_windows.go` | 待验收 | 限制提权助手读取目录、文件类型和大小，清理残留。原生 UWP 枚举通过，待实际 UAC 批量写入验证。 |
| A9-F7 | 中 | CLI / GUI 锁与快照 | `sing-man setup` 先读密码再持设备锁；Windows `Execute` 同步保存更新选项并释放 `b.action` 后再启动后台更新并返回快照 | `cmd/cli/main.go`, `cmd/gui/backend_windows.go`, `cmd/gui/update_windows.go` | 已完成 | CLI 在读密码后取设备锁。Windows 同步保存更新选项，释放动作锁后开始后台下载；构建和原生 Go 测试通过。 |
| A9-F8 | 中 | 前端交互边界 | 本地 JSON 选择清 `fieldError`；`DashboardFrame` 外部打开透传 `url` 避免 CLI 误调 `dashboard` 命令；`confirmRemoveCore` 补 `busy` 锁与加载态；日志序号归零自动重置清空水位 | `ui/src/ui/ProfileConfiguration.tsx`, `ui/src/ui/ServiceHostWindow.tsx` | 待验收 | 已修复本地文件错误清理、面板链接透传、卸载等待状态及日志清空水位。Chromium 危险弹窗焦点通过。 |
| A9-F9 | 低 | 后端 / NSIS / UI 打磨 | `ScrubResponse` 多 `Location` 与 `Referrer-Policy` 清洗、`validPath("//")`、`PanelHandler` 413、`apprelease.Fetch` 省二次 API、`uninstall-core` 读 `core.Direct`、安装器提前清 `$tmp`；NSIS `/UPDATE` 路径校验与 TLS 1.2、`trayError` 一次性消费、`startAtLogin` 取消、`activateCore` 重试；`ProductDialog` 焦点、`VersionRow` 重启定宽、`LoopbackDialog` 等宽按钮、统一 `<IconButton>` 与 HTML meta 对齐 | `internal/dashboard/`, `internal/server/http.go`, `internal/apprelease/release.go`, `cmd/cli/`, `shell/installer/main.sh`, `cmd/gui/`, `ui/src/ui/` | 待验收 | WSL Go、签名、脚本与 Chromium 焦点测试通过，Windows 独立注册名的 NSIS 测试覆盖尾部反斜杠、拒绝非登记路径和完全卸载。待实测缺少 WebView2 的联网首装。 |

### P5 卸载清理加固、OpenWrt 接管自启修复与三轮复审收口

| 编号 | 级别 | 模块 | 任务摘要 | 主要涉及文件 | 状态 | 验收记录 |
| --- | --- | --- | --- | --- | --- | --- |
| A9-C1 | 严重 | Linux 卸载阻塞 | `PrepareUninstall` 持锁后不再因陈旧 `*.pending`/`updating` 报错阻塞卸载；`PrepareUninstall` 与 `DisableCoreHelper` 用 `errors.Join` 始终停禁全部服务 | `internal/manager/updates.go`, `internal/platform/panel.go` | 已完成 | Debian 13 与 OpenWrt 25.12.6 QEMU 中，活跃设备锁阻止卸载，只有陈旧 `app.pending` 和更新状态时能正常卸载。 |
| A9-C2 | 高 | Linux 包脚本与残留 | 修复 Debian `postrm` `deluser`/`delgroup` `set -e` 中断、`prerm` `deconfigure` 误清与无 systemd 软链残留；修复 OpenWrt `post-deinstall.sh` `rmdir` 阻断删用户与 `/etc/rc.d/` 兜底；校验临时文件 `.sing-man-candidate-*` 移出 `/etc/sing-box/`；CLI 卸载后自动退出防重建锁文件；`dpkg --purge` 纳入 4m 超时 | `cmd/cli/packaging/debian/prerm`, `cmd/cli/packaging/debian/postrm`, `cmd/cli/packaging/openwrt/post-deinstall.sh`, `internal/manager/configuration.go`, `cmd/cli/menu.go`, `internal/platform/openwrt/openwrt.go`, `cmd/cli/main.go`, `shell/installer/main.sh` | 已完成 | WSL 包检查与两平台 QEMU 卸载通过，缺少 CLI 可执行文件时可由安装脚本清除已登记的包。保留系统既有 sing-box 及其配置。 |
| A9-C3 | 高 | Windows 卸载与残留 | NSIS `RMDir /r` 增加重试防 WebView2 锁竞态；损坏 `proxy.json` 不阻塞卸载；缺失 `sing-man.exe` 时回退调用 `sing-man.exe.old --prepare-uninstall`；清理 `core-rollback-*`/`removed-core-*`/`running.json` 与 `StartupApproved\Run` | `cmd/gui/installer.nsi`, `cmd/gui/main_windows.go`, `cmd/gui/backend_windows.go`, `cmd/gui/update_windows.go` | 待验收 | Windows 原生 Go 验证损坏代理快照。隔离 NSIS 验证长占用失败、短占用自动重试、`.old` 交接、告警后继续卸载和启动注册清理。待真实 WebView2 进程及系统代理联验。 |
| A9-O1 | 高 | OpenWrt 接管自启 | 既有 `/etc/init.d/sing-box` 缺少 UCI `sing-box.main` 节时使用原生脚本控制启停与自启，保留延迟偏好并记录实际错误 | `internal/platform/openwrt/openwrt.go`, `internal/manager/manager.go` | 已完成 | OpenWrt 25.12.6 QEMU 验证无 UCI 配置时可启动、重启及切换自启，延迟服务到期后成功拉起测试用原生服务。卸载 Sing Man 后原生自启、二进制及内核配置保留。 |
| A9-F10 | 高 | 前端 Mica 与动效 | `.service-settings-layer` 改为 `--window-surface` 并在 Windows 11 原生 Mica 下保持透明（非激活 `iframe` 隐藏防透底）；移除重启按钮外层重复 `<Tooltip>`；消除窄屏切页签横向滚动条与 CLI 登录入场纵向滚动条闪烁 | `ui/src/ui/service-shell.css`, `ui/src/ui/ServiceShell.tsx`, `cmd/cli/frontend/src/sign-in.css` | 待验收 | Chromium 验证设置层在原生 Mica 标记下透明、底层 Dashboard 隐藏且 iframe 保活，工具栏窄屏回归通过。待 Windows 原生 Mica 视觉验收。 |
| A9-F11 | 中 | 前端设密页与低优打磨 | 设密失败不卸载表单（仅 409 时刷新身份、`409` 重置 `error`/`confirmation`、确认密码框清 `error`、`submit` 补 `canSubmit`）；补齐 `init -h` `--username`、`validUsername` UTF-8、`passwd` `SetOutput(io.Discard)`、`removeCore` `renameCore`、`startAtLogin` 二次校验、`installer.nsi` 语言顺序及 `DEVELOPMENT.md`/`SERVER.md` 同步 | `cmd/cli/frontend/src/main.tsx`, `cmd/cli/main.go`, `internal/server/auth.go`, `cmd/gui/update_windows.go`, `cmd/gui/core_windows.go`, `cmd/gui/installer.nsi`, `docs/DEVELOPMENT.md`, `docs/SERVER.md` | 已完成 | Chromium 验证普通失败及限流保留原表单、焦点和输入，409 切换登录并清空密码。通过 Go 构建、race、Windows 原生测试及安装脚本测试。 |
| A9-F12 | 高 | 四轮复审最终收口 | 设置退场时继续隐藏 Mica 底层面板，Debian 跳过未加载服务，登录冲突切回设密，NSIS 对两个可执行文件均重试。CLI 显式空用户名和重置互斥，自启延迟判断一致，缺失二进制时保护延迟自启恢复。 | `ui/src/ui/service-shell.css`, `cmd/cli/packaging/debian/prerm`, `cmd/cli/frontend/src/client.ts`, `cmd/gui/installer.nsi`, `cmd/cli/main.go`, `internal/manager/manager.go`, `cmd/cli/menu.go`, `shell/installer/main.sh` | 已完成 | Chromium 验证设置层卸载前底层保持隐藏，且登录与设密能双向切换。Debian 13 QEMU 验证空用户名互斥、延迟自启保护及缺少二进制和 unit 时清除安装。隔离 NSIS 验证 `.old` 文件锁释放后卸载成功。原生 Mica 视觉联验仍见 A9-F10。 |

### 发版

| 编号 | 模块 | 任务摘要 | 主要涉及文件 | 状态 | 验收记录 |
| --- | --- | --- | --- | --- | --- |
| A9-R1 | 版本与交付 | 核对版本与变更日志，记录三平台构建、干净首装及旧版卸载重装、失败恢复、签名与发布草稿检查 | `VERSION`, `docs/CHANGELOG.md`, `.github/workflows/` | 待验收 | Debian 13 与 OpenWrt 25.12.6 QEMU 通过本地 Alpha 8 包卸载、Alpha 9 重装和浏览器首次设密。另一组旧构建卸载后仍留下凭据和证书，清理后使用最终构建复验通过。Windows 生产安装包已构建，卸载重装通过隔离 NSIS 测试程序验收。测试签名、篡改拒绝及模拟 Release 草稿通过。待生产签名、Windows 实际应用重装及原生交互复验。 |
