# Beta 1 开发方案

目标版本拟定为 `0.1.0-beta.1`。以 `0.1.0-alpha.10` 为基线，本版本聚焦 Windows 睡眠唤醒与断网自动连接稳定性、通用端口覆盖规则简化，以及三平台升级验收。[Beta 1 验收台账](BETA_1_PROGRESS.md) · [Alpha 10 结项台账](https://github.com/Leovikii/sing-man/blob/31b5c963e24fa24d84bc5cc2778cbaf8c718cacb/docs/ALPHA_10_PROGRESS.md) · [开发规范](DEVELOPMENT.md)

## 开发任务

| 优先级 | 编号 | 任务 | 状态 |
| --- | --- | --- | --- |
| P0 | B1-C1 | 简化端口覆盖为通用布尔裁剪（兼容单 UDP 及嵌套规则） | 已完成 |
| P0 | B1-W2 | Windows 睡眠唤醒与启动无网络自动连接恢复 | S0 保活通过，待补测断网自连 |
| P0 | B1-U1 | 共享前端状态守卫、更新并发锁与安全渲染加固 | 已完成 |
| P0 | B1-S1 | Linux/OpenWrt 服务端会话安全与生命周期边界修复 | 已完成 |
| P0 | B1-W3 | Windows 笔记本能耗优化、低频更新与服务稳定性收口 | 稳态基线通过，待 B1-W4 后补验可见态 |
| P0 | B1-W4 | 修复 Windows GUI 跨权限面板监听归属校验导致超时 | 已实现，待安装态验收 |
| P1 | B1-W5 | 修复 Windows 安装与卸载程序中文文案乱码 | 已实现，待中文 Windows 验收 |
| P0 | B1-S2 | 复审回归与跨平台边界收口 | 已完成 |
| P1 | B1-S3 | Linux/OpenWrt WebUI 面板代理短时缓存与稳态低频轮询对齐 | 已实现，待设备验收 |
| P1 | B1-C2 | 共享更新安全、Windows 下载加速策略对齐与服务细节加固 | 已完成 |
| P1 | B1-U2 | WebUI 登录与首次设密页视觉及异常态优化 | 已完成 |
| P1 | B1-R1 | 三平台安装、原位升级与发布验收 | 待验收 |
| — | B1-W1 | Windows 内核服务兼容 Dashboard 模板目录写法 | 无限期推迟 |

### B1-C1 简化端口覆盖规则

- **背景**　旧版 [端口覆盖](../internal/configuration/ports.go) 强绑定 `DR`/`BR` 标签、必须同时含 TCP+UDP 分支及固定 `or` 嵌套层级；新版 sing-box 1.14 模板移除 TCP 端口白名单、仅保留 UDP（非 `443/8443`）且外层嵌套 `!clash_mode=global` 或使用独立顶层规则后，端口覆盖无法激活。
- **实现**　按出站类型（`direct` / Windows `bridge`）识别目标规则，接受省略动作、`route` 和 `bypass`。递归裁剪未取反 `logical and` 中的端口旁路组合（`network` 为 `tcp`/`udp`、`invert: true` 的非空 `port` 列表及可选 `!clash_mode=global`），移除空分支并展平单分支 `or`。保留地域和私网等其他匹配。 [开发规范](DEVELOPMENT.md#不限端口覆盖)
- **验收**　单元测试覆盖新版 `win` / `linux`（嵌套 `!clash_mode=global` + 单 UDP）、`momo`（顶层独立规则）以及旧版 TCP+UDP 模板回归，并验证非直连出站、非取反端口规则和 Linux 拒绝 Windows 桥接模板等负例。

### B1-W1 Windows Dashboard 模板兼容性（无限期推迟）

- **状态决策**　无限期推迟，暂不在 `0.1.0-beta.1` 落地。现有模板侧直接使用单层目录名（如 `dashboard`）即可通过校验。
- **复现条件**　在 Alpha 10 Windows GUI 中新建或更新订阅档案。订阅返回的 sing-box 配置含 API 服务，`services[0].dashboard.path` 为 `./dashboard`。下载完成后，服务在应用配置前报 `kernel configuration field path must use a filename in the service working directory`。
- **版本差异**　Alpha 9 直接调用 `sing-box check`。Alpha 10 的 Windows 内核服务先检查配置中的文件路径，当前检查拒绝包含目录分隔符的值。`./dashboard` 与 `dashboard` 都指向工作目录下的同一个 Dashboard 目录。[路径校验](../internal/winservice/config_windows.go) · [sing-box API 服务文档](https://sing-box.sagernet.org/configuration/service/api/)
- **后续重启建议**　若日后需面向外部常见 sing-box 订阅模板放开该写法，无需为 API 服务的 `dashboard.path` 单独写特判或改写 JSON，直接在 [config_windows.go](../internal/winservice/config_windows.go) 的 `localFilename()` 中剥离最多一层 `./` 前缀（`strings.TrimPrefix(path, "./")`），再复用原有 `filepath.IsLocal`、禁止 `/\:` 及禁止 `.`/尾随空格与点校验即可；这样可一行统一安全兼容 `./dashboard`、`./ui`、`./cache.db`，同时继续拒绝 `./`、`./.`、`./..`、`./../outside`、`./a/b`、`././foo` 与绝对路径，且不改动订阅原文。

### B1-W2 Windows 睡眠唤醒与启动无网络自动连接恢复

- **复现条件**　在 Alpha 10 Windows 物理机（启用 `autoConnectMode = smart` 或 `always`）上出现两类叠加现象：① 开机/刚启动时电脑无网络，自动连接在 4 秒内探测失败并停留在 `networkUnverified` / `networkTimeout`（或 `error`），联网后不再自动连接；② 笔记本合盖进入 Windows Modern Standby（新型待机）后，唤醒时内核已停止且界面报错 `error`，即使网络随后恢复也不会自动重连。
- **根因**
  1. **服务侧待机误断管杀核**：[控制会话](../internal/winservice/service_windows.go) 的 `s.write` 对所有消息（含每 150ms 推送的 `logs` 和 `suspend` 通知）统一设 2 秒写超时，超时即 `conn.Close()`；[命名管道](../internal/winservice/pipe_windows.go) 默认缓冲较小。Modern Standby 冻结桌面进程 `sing-man.exe` 时，SYSTEM 权限的 `sing-man-service.exe` 推送日志写满超时并主动关管，触发 `servePeer` 退出与 `e.stop()` 杀掉 `sing-box`。唤醒后 GUI 读到管道 EOF，在 [服务监听](../cmd/gui/service_windows.go) 中将状态置为 `error`。
  2. **启动无网即放弃**：[启动流程](../cmd/gui/core_windows.go) 的 `startAtLogin()` 只在 `ApplicationStarted` 执行一次，[网络探测](../cmd/gui/startup_windows.go) 最多 2 轮（总超时 4 秒）即永久退出，无网络恢复监听。
  3. **GUI 缺少独立电源与路由唤醒**：[会话窗口](../cmd/gui/session_windows.go) 仅监听关机/注销消息，不监听 `WM_POWERBROADCAST`；服务未连接或待机断管时 GUI 收不到 `resume`，即使收到 `resume` 也只刷新 Dashboard，不触发自动连接恢复。
- **设计方案（性能与续航优先，零周期轮询）**
  1. **服务侧区分 RPC 响应与异步通知（保核、防待机唤醒）**：
     - 异步通知（`logs`、`suspend`、`resume`、`coreExited`）以一条命名管道消息写入完整 IPC 帧。未写入数据即超时时保留控制管道，等下一次 GUI RPC 或恢复事件再合并补发日志与状态变化。真实断管或 `watchPeer` 检测到 GUI 进程退出时仍清理内核与系统代理。
     - B1-W2 初版暂停并补发 `logs`；B1-W3 已移除内核日志转发，异步状态通知继续沿用完整帧、超时保留管道与恢复补发的规则。
     - 命名管道输出缓冲适当放大（如 8 KiB），保持无周期性定时器。
  2. **GUI 侧复用现有窗口监听电源唤醒（0 额外线程/内存）**：
     - 复用 [会话窗口](../cmd/gui/session_windows.go) 已有的 `GetMessageW` 线程处理 `WM_POWERBROADCAST`（`PBT_APMRESUMEAUTOMATIC` / `PBT_APMRESUMESUSPEND`），唤醒后刷新 Dashboard 并在处于可恢复的自动连接状态时触发一次防抖恢复检查。
  3. **按需注册内核路由变化事件，取代轮询（空闲 0 CPU、0 定时器）**：
     - 使用 Windows IP Helper API `NotifyRouteChange2`（`iphlpapi.dll`），**仅在需要等待网络恢复自动连接时注册**（例如 `autoConnectMode != "off"` 且因无网络停留在 `networkUnverified` / `networkTimeout`，或开机/唤醒时内核意外离线且非用户手动停止）。
     - 在调用 `smartConnection` 前先用本机路由表快速判断是否存在默认路由：无默认路由时直接跳过无效的 4 秒 HTTP 探测并等待路由事件；收到路由变化回调后做短防抖（约 1~1.5 秒合并 Wi-Fi 关联与 DHCP 连续事件），仅在默认路由就绪时发起一次探测/启动。
     - 一旦内核启动成功、进入 `standby`、或用户执行任何手动操作（启动/停止/切换配置/关闭自动连接），立即调用 `CancelMibChangeNotify2` 注销监听。同一路由环境下探测失败不循环重试，防止无外网局域网或强制门户反复探测耗电。
- **验收**
  - 单元测试覆盖：服务侧异步事件写超时不断管且不杀内核、待机暂停与恢复补发日志、真实对端退出仍清理内核；GUI 侧断网启动 -> 路由就绪事件触发自动连接、用户手动停止后立即取消监听、相同网络失败不循环重试。
  - **审计补丁**　唤醒后通过短时 `Status` 确认内核是否在线，超时保留控制管道并继续接收迟到回复。唤醒后的恢复窗口内，确认目标内核退出或控制管道断开后仅安排一次自动恢复。手动操作同步清除挂起任务并使用代际标识，旧任务退出时只清除自己的状态。 [唤醒探测](../cmd/gui/automatic_windows.go) · [控制客户端](../internal/winservice/client_windows.go)
  - 物理机验收（Modern Standby 笔记本）：运行中合盖待机并断网唤醒，确认 `sing-box` 不被服务误杀且无误报 `error`；断网冷启动或断网唤醒后恢复 Wi-Fi，确认无需手动干预即可自动连接；核对空闲期服务私有工作集 ≤ 10 MB、CPU 接近 0%、无周期性定时器唤醒。[Windows 验收基线](DEVELOPMENT.md#windows)

### B1-U1 共享前端状态守卫、更新并发锁与安全渲染加固

- **问题来源**　Beta 1 全面审计。
- **修复项**
  1. **不可启动状态电源开关保护（High）**：[ServiceHostWindow.tsx](../ui/src/ui/ServiceHostWindow.tsx) 的 `powerBusy` 未包含 `!canStart && status !== 'running'`，导致 `recoveryFailed`、`coreMissing`、`configMissing`、`kernelServiceUnavailable` 状态下仍可点击顶栏电源开关；同时 [core_windows.go](../cmd/gui/core_windows.go) 的 `coreAction` 在校验前无条件清空 `b.status`，会直接抹除 `recoveryFailed`（系统代理恢复失败）状态。需在前端禁用开关并在 Windows 后端拒绝 `recoveryFailed` 下的启动/重启且校验后再清状态。
  2. **异步更新检查并发锁（Medium）**：Windows 端 `checkUpdate` 立即返回 `state: "checking"` 并在后台持有 `b.download` 锁，但前端 `installing` 未计入 `checking`，并发操作会触发后端互斥报错。需在 `ServiceHostWindow.tsx` 将 `checking` 纳入更新忙碌状态。
  3. **面板与更新说明纵深防御（Medium）**：[ServiceShell.tsx](../ui/src/ui/ServiceShell.tsx) 的 `DashboardFrame` 在渲染 `sandbox="allow-scripts allow-same-origin ..."` 的 iframe 前校验 URL 协议为 `http:`/`https:` 且与管理端不同源；[UpdateAction.tsx](../ui/src/ui/UpdateAction.tsx) 与 [changelog.ts](../ui/src/ui/changelog.ts) 对未签名的远程 Release Notes 增加 DOM 级白名单净化，并在 `window.open` 前二次校验协议。
  4. **异步队列与契约细节（Medium / Low）**：[useAppearance.ts](../ui/src/ui/useAppearance.ts) 异步保存队列增加卸载与 `store` 切换守卫；补齐 `ServiceHostWindow.tsx` 配置覆盖区 `ipv6Override !== undefined` 守卫、`browserOnly` 路径传递，以及 `takeUpdateRollback`、`LoopbackSettings.save` 与 `cmd/cli/frontend/src/client.ts` 轮询定时器的中止清理。
- **验收**　前端 `tsc --noEmit` 与 `pnpm test` 覆盖不可启动状态开关禁用、`recoveryFailed` 保护及更新检查锁定。

### B1-S1 Linux/OpenWrt 服务端会话安全与生命周期边界修复

- **问题来源**　Beta 1 全面审计。
- **修复项**
  1. **WebUI 登出同步撤销 Dashboard 会话（Medium）**：[http.go](../internal/server/http.go) 的 `POST /api/v1/logout` 仅清除 `sing-man-session`，未撤销 [session.go](../internal/dashboard/session.go) 中的 `sing-man-dashboard` 服务端令牌与浏览器 Cookie（12 小时内仍可操作代理面板）。需新增 `Revoke` 并在登出时同步撤销与清除。
  2. **独立二进制删除生效配置同步关自启（Medium）**：[configuration.go](../internal/manager/configuration.go) 的 `removeActiveConfiguration` 仅在 `core.Package` 为真时关闭自启，导致独立二进制模式下删配置后重启反复拉起无配置的 `sing-box`。需改为只要 `core.Version != ""` 即统一关闭自启。
  3. **WebUI 切换回滚脱离已取消上下文（Medium）**：[initialize.go](../cmd/cli/initialize.go) 的 `configureWebUITo` 回滚路径复用外部 `ctx`，中断时回滚会因 `context.Canceled` 失败。需改用 `context.WithoutCancel(ctx)` 并附带独立超时。
  4. **OpenWrt 内核卸载与重装边界（Medium）**：[core_update.go](../internal/manager/core_update.go) 卸载内核后回写保留配置前未重建可能被 `apk del` 删除的配置目录（`/etc/sing-box`）；卸载保留配置后重装内核因 `config != nil` 跳过 `state.Boot` 恢复分支。需回写前 `os.MkdirAll` 并将自启恢复条件移出 `config == nil` 分支。
  5. **低危稳定性与边界收敛（Low）**：`preferences.json` 读写（`manager.go` / `tui_pages.go`）加 `manager.Lock()`；`platform.go` 解析 `/etc/os-release` 前先 `strings.TrimSpace`；`setupCredentials` 透传 worker 静态校验错误；`updates.go` 异步更新等锁增加超时及已消亡 `"updating"` 任务恢复；`WorkerListener` 显式收紧父目录权限 `0750`；OpenWrt 卸载脚本修改 `/etc/shadow` 后确保权限 `0600`。
- **验收**　Linux `go test -race ./...` 与 `go vet ./...` 通过，新增单元测试覆盖登出撤销 Dashboard Cookie、独立二进制删配置关自启及 OpenWrt 卸载重建配置目录与重装恢复自启。

### B1-W3 Windows 笔记本能耗优化、低频更新与服务稳定性收口

- **背景**　全面复审与笔记本能耗专项审计发现：托盘常驻跑代理流量时，日志每 `150ms` 经管道推送并复用 `b.notify()`，持续触发服务读盘 `core/version`、GUI 同步与 `Shell_NotifyIconW` 唤醒 `explorer.exe`；窗口可见时 Dashboard `ready` 态每 `15s` 做双端全量 TCP 表扫描；日志切片头部前移造成高频重分配；`requestConsoleStop` 的异步 `CTRL_C_EVENT` 与 `defer` 反注册存在误杀服务自身的竞态。
- **最佳性能方案与修复项**
  1. **移除内核日志转发**：Windows GUI 的「日志」页只记录 Sing Man 程序自身的启停、配置应用、更新失败、代理恢复等事件，复用现有日志界面。sing-box 运行日志从嵌入的 Dashboard 查看。同步删除 Windows 管道的 `Logs` RPC、`logs` 事件与增量读取、供转发使用的 256 KiB 缓冲、GUI 的内核日志副本，以及对应的合并与补拉逻辑。程序日志按事件刷新界面，独立于托盘刷新。 [服务端](../internal/winservice/engine_windows.go) · [GUI](../cmd/gui/service_windows.go)
  2. **保留必要诊断与面板状态**：服务侧继续读取子进程输出，仅保留有界的当前内核启动诊断和 Dashboard 下载状态。复用现有下载状态判定，将状态按内核会话保存，只在状态变化时通知 GUI，重连时通过状态快照同步。GUI 继续显示等待、下载、失败和就绪，内核输出留在服务侧。Dashboard 的原生日志通道照常运行。 [启动诊断](../internal/winservice/engine_windows.go) · [面板状态](../internal/dashboard/dashboard.go)
  3. **Tooltip 去重与版本缓存**：[main_windows.go](../cmd/gui/main_windows.go) 仅在提示文字变化时调用 `tray.SetTooltip`。[engine_windows.go](../internal/winservice/engine_windows.go) 在服务启动时读取一次 `installedVersion`，在内核安装、卸载或回滚后更新缓存，状态 RPC 直接使用缓存。
  4. **Dashboard 低频保底与内存回收**：[dashboard_windows.go](../cmd/gui/dashboard_windows.go) 将 `ready` 态探测周期由 `15s` 放宽至 `60s`，唤醒、窗口恢复和重试仍即时触发，`dashboard.Probe` 使用 GUI 生命周期上下文。程序日志保留有界内存队列。[install_windows.go](../internal/winservice/install_windows.go) 在大包解压安装结束后调用一次 `debug.FreeOSMemory()`，实测服务私有工作集是否达到 ≤ 10 MB。
  5. **控制台停止与 RPC 超时**：[process_windows.go](../internal/winservice/process_windows.go) 使用短命的隐藏辅助进程附加到目标内核的私有控制台并发送 `CTRL+C`，主服务留在目标控制台之外。温和停止失败时沿用 Job Object 终止内核。[client_windows.go](../internal/winservice/client_windows.go) 仅在已发出的只读请求持续占用通道、超过独立的硬超时后才断开。普通排队超时返回调用者，进行中的安装和配置检查继续执行。唤醒状态探测的短超时继续保留会话并接收迟到回复。
- **验收**　Windows 原生回归覆盖 GUI 日志只含 Sing Man 事件、代理流量不触发内核日志 IPC、原有启动诊断与 Dashboard 状态和原生日志仍可用、温和停止与超时回退、只读请求硬超时与正常慢操作排队。物理机用相同代理流量对比托盘、最小化和窗口可见三态的跨进程唤醒及服务私有工作集，核对空闲与稳态 ≤ 10 MB，并回归 B1-W2 的睡眠唤醒。
- **复审补齐项**
  1. **停止和重启超时保留运行状态（Medium）**：[core_windows.go](../cmd/gui/core_windows.go) 区分服务确认退出和 RPC 未获回应。排队超时或退出未确认时保留运行状态、Dashboard 和系统代理，管道断开由原有清理流程处理。重启失败且服务确认原内核已退出时回滚原配置。
  2. **低危边角（Low）**：[service_windows.go](../internal/winservice/service_windows.go) 在握手响应前清除先前的暂停状态，握手后即可发送待处理事件。[engine_windows.go](../internal/winservice/engine_windows.go) 的启动和配置检查诊断共用 750 字节上限，按 UTF-8 字符边界截取。

### B1-W4 修复 Windows GUI 跨权限面板监听归属校验导致超时

- **复现条件**　在 `0.1.0-beta.1` Windows 物理机安装态下启动内核，系统浏览器直接访问 `http://127.0.0.1:9090/dashboard/` 及 gRPC-Web `GetVersion` 均正常返回 `200 OK`，但 Sing Man GUI 窗口在首次启动与重启后均于 30 秒后报「面板就绪超时」（与 `B1-W3` 解耦内核日志无关）。
- **根因**　`B1-C2` 为防 PID 复用，在 [dashboard_windows.go](../cmd/gui/dashboard_windows.go) 的 `serviceOwnsListener` 与 `serveDashboard` 中将本地检查改为 `winservice.OwnsListenerInstance`（[process_windows.go](../internal/winservice/process_windows.go)）。该函数对 `sing-box.exe` 调用 `OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION | SYNCHRONIZE)` 查询创建时间；普通桌面用户权限的 `sing-man.exe` 访问 `LocalSystem` 权限的 `sing-box.exe` 必然报 `ERROR_ACCESS_DENIED` 返回 `false`，导致 `serviceOwnsListener` 在发送 `VerifyListener` 前直接短路、`watchDashboard` 始终跳过 `ProbePrepared` 并 30 秒超时，托管面板的 `serveDashboard` 也会恒返回 `404`。单测因同用户权限运行未触发跨权限拒绝。
- **修复方案**
  1. GUI 通过 `VerifyListener` 查询服务，由 `LocalSystem` 权限的服务检查监听归属，GUI 核对回复的 PID、创建时间和当前会话。托管面板先检查请求授权，再对每条新上游连接执行同一校验，并复用已校验的连接。
  2. 面板页面与 API 都通过探测才标记就绪。下载日志只用于显示状态。已确认归属的托管面板首次返回 `404` 时，按 `2 → 4 → 8 → 15s` 退避，最多等待两分钟。普通启动等待保留 30 秒，超时后提示重试。
  3. 就绪后每 60 秒检查。窗口隐藏时暂停定时探测，恢复可见时立即检查。探测只请求页面入口和 API。
- **验收**　单元测试覆盖 GUI 侧无法 `OpenProcess` 目标进程时经 `VerifyListener` 正常通过且仍拒绝错误实例/PID；Windows 物理机安装态（普通用户 GUI + `LocalSystem` 服务）验证直连面板与自动补齐的托管面板在冷启动与重启后均可正常加载。

### B1-W5 修复 Windows 安装与卸载程序中文文案乱码

- **复现条件**　在中文 Windows 上运行由英文构建机产出的 `0.1.0-beta.1` 卸载程序，确认页标题与说明显示乱码；安装程序正常流程仅展示 NSIS 内置 `MUI_PAGE_INSTFILES` 文案因此未显现，但安装/卸载失败弹窗的自定义中文文案同样受影响。
- **根因**　[installer.nsi](../cmd/gui/installer.nsi) 按当前用户系统语言在英文（默认）与简体中文间自动切换，文件为无 BOM UTF-8，但 [build.ps1](../cmd/gui/build.ps1) 调用 `makensis.exe` 时未传 `/INPUTCHARSET UTF8`。英文 GitHub Actions 构建机（CP1252）按系统 ANSI 代码页读取脚本，导致脚本内的自定义中文 `LangString` 全部编译为乱码。
- **拟议修复**　在 [build.ps1](../cmd/gui/build.ps1) 调用 `makensis.exe` 时补充 `/INPUTCHARSET UTF8` 参数，使所有自定义中文 `LangString` 按 UTF-8 正确编译。
- **验收**　通过 CI 或英文代码页环境重新构建 Windows 安装包，在中文 Windows 上核对卸载确认页标题/说明及失败提示文案显示正常，英文系统仍正常回退英文。

### B1-S2 复审回归与跨平台边界收口

- **背景**　Beta 1 修复复审检出的新引入回归与残余防御性边界项。
- **修复项**
  1. **`PanelHandler` `MaxBytesReader` 回归（Medium）**：[http.go](../internal/server/http.go) 第 220 行将 `r.Body` 改为 `request.Body`，修复 `PanelRequest` 返回副本后 chunked 面板请求绕过请求体上限的问题。
  2. **登出撤销的会话期限与容量（Medium）**：[http.go](../internal/server/http.go) 与 [session.go](../internal/dashboard/session.go) 使用有界的内存会话表，按登录 ID 跟踪最近一次签发的有效期。续期与登出使用同一份会话状态，登出立即删除当前登录并撤销其 Dashboard 链接、Cookie 和活动连接。先裁剪过期会话，容量仍满时暂拒新登录；有效会话继续使用。WebUI 进程重启后需重新登录。
  3. **防御性边界小修（Low）**：[core_update.go](../internal/manager/core_update.go) 的 `recoverCore` 独立二进制回滚前重建配置父目录、`reinstalledCoreBoot` 仅在 `hasConfig` 为真时恢复自启；[client.ts](../cmd/cli/frontend/src/client.ts) 异步 job 结束后检查 `signal.aborted`；[useAppearance.ts](../ui/src/ui/useAppearance.ts) 切换 `store` 读失败时重置 `desired`/`saved`；[corefetch/release.go](../internal/corefetch/release.go) 显式拦截空 Hostname；[shell/common/release.sh](../shell/common/release.sh) 补 `--max-redirs 5` 并同步重建 `shell/downloads/install-sing-man.sh`；[main.go](../cmd/cli/main.go) 与 [updates.go](../internal/manager/updates.go) 回滚上下文统一超时与脱离取消。
- **验收**　Linux `go test -race ./...`、`go vet ./...`、前端 `pnpm test` 及 Shell 脚本产物比对与验签回归全部通过。补测分块面板请求体限额、生效续期与登出的并发、容量耗尽和过期释放、重启后旧会话失效。
- **复审补齐项**
  1. **配置父目录缺失时继续回滚（Medium）**：[core_update.go](../internal/manager/core_update.go) 在卸载和回滚时共用配置恢复逻辑。路径安全且无备份时跳过缺失目录。有备份时先校验现存祖先目录，再创建缺失目录并校验配置路径后写入。
  2. **低危边角（Low）**：[shell/build.sh](../shell/build.sh) 复用发布的版本校验并拒绝多行版本号。[release_test.go](../internal/corefetch/release_test.go) 覆盖重定向目标主机名为空的情形。

### B1-S3 Linux/OpenWrt WebUI 面板代理短时缓存与稳态低频轮询对齐

- **背景**　对比 Windows GUI（`B1-W3` 已将稳态面板探测放宽至 `60s`，且 `serveDashboard` 零读盘、零子进程）与 Linux/OpenWrt WebUI，服务端存在两处高频开销，在 OpenWrt 弱算力路由器上影响尤为明显：
  1. [dashboard.go](../internal/manager/dashboard.go) 的 `proxyDashboard` 对面板的**每一个 HTTP 请求**（包括几十个静态资源加载与每秒 API 轮询）都重复调用 `platform.DashboardTarget`（fork `ubus`/`uci` 或 `systemctl show`）、读盘解析 `config.json`，并全量遍历 `/proc/<pid>/fd`（`Readlink` 全部活跃 socket）及 `/proc/<pid>/net/tcp`。
  2. [client.ts](../cmd/cli/frontend/src/client.ts) 的 WebUI 稳态轮询仍为 `15s`，每次 `GET /api/v1/snapshot` 都在服务端同步执行 `platform.Read`、fork `logread`/`journalctl` 并脱敏 120 行日志、读盘校验配置摘要、扫 `/proc` 与 HTTP `Probe`。
- **拟议修复**
  1. **面板代理目标短时缓存**：在 Linux `Manager` 中缓存 `(pid, startTime, endpoint)` 3 秒。命中时检查进程实例，每条新上游连接在发送 HTTP 数据前复核端口归属，并复用已校验的连接。经 WebUI 启停、重启或变更配置时主动失效，代理失败也会失效。外部变更通过进程实例检查和缓存到期重新发现。
  2. **稳态轮询周期对齐 `60s`**：将 [client.ts](../cmd/cli/frontend/src/client.ts) 的稳态默认轮询间隔由 `15000` 放宽至 `60000`（保留更新中 `1.5s` 与等待 Dashboard 就绪 `3s`，页面恢复可见或上线时仍即时刷新），将网页打开期间的路由器常规轮询开销降低 75%。
  3. **跨平台差异保留边界**：Linux/OpenWrt 保持按需读取系统日志（`logread`/`journalctl`）与 `snapshot` 实时回读系统状态，以兼容无 Dashboard 或外部 SSH 修改的场景。
- **验收**　Linux `go test -race ./...` 覆盖面板代理缓存命中、过期刷新与配置变更/进程重启失效；`pnpm build:webui` 与 `pnpm test` 通过；在 OpenWrt / Debian 验证打开 Dashboard 与稳态停留时的流畅度及轮询间隔。

### B1-C2 共享更新安全、Windows 下载加速策略对齐与服务细节加固

- **问题来源**　Beta 1 全面审计。
- **修复项**
  1. **Windows 内核下载加速策略对齐（Medium）**：[install_windows.go](../internal/winservice/install_windows.go) 硬编码 `Direct: true` 直连 `api.github.com` 校验摘要，与 GUI 默认开启 `gh-proxy`（[update_windows.go](../cmd/gui/update_windows.go)）存在冲突，受限网络下即使开启加速也会安装失败。需明确并统一受限网络策略或文档/错误提示（注：`corefetch` 开启 `gh-proxy` 时元数据与包同源属于 [开发规范](DEVELOPMENT.md#内核下载与更新) 已记录的已知权衡，持续追踪）。
  2. **Windows 应用更新提权 TOCTOU 收敛（Medium）**：[update_windows.go](../cmd/gui/update_windows.go) 在普通用户可写目录校验安装包后先等 `b.action.Lock()` 再 `runas` 提权执行，存在同用户进程替换窗口。需优先交由受保护服务目录暂存，或先持锁校验并收紧文件共享写权限。
  3. **共享更新防降级与防内网重定向（Medium）**：[apprelease/release.go](../internal/apprelease/release.go) 的 `Fetch` 补齐使用 `current` 的防降级校验及 `!Preview` 拒绝预发行校验；[corefetch/release.go](../internal/corefetch/release.go) 与 `apprelease` 重定向复用公网 IP 校验拦截内网/环回 SSRF，并拒绝内嵌凭据。
  4. **低危兼容与 Windows 服务细节（Low）**：[ports.go](../internal/configuration/ports.go) 的 `isPortGate` 兼容单端口标量 `uint16`；[engine_windows.go](../internal/winservice/engine_windows.go) 记录异常退出代理恢复错误并确保 WinINet 刷新；[process_windows.go](../internal/winservice/process_windows.go) 清除匿名管道读端继承标志并对称注销 `SetConsoleCtrlHandler`；[dashboard_windows.go](../cmd/gui/dashboard_windows.go) 本地 PID 校验增加进程创建时间防 PID 复用；[uwp_windows.go](../cmd/gui/uwp_windows.go) 跳过单个 `ERROR_ACCESS_DENIED` 子键并记录超时残留进程；[shell/build.sh](../shell/build.sh) 与 [shell/common/release.sh](../shell/common/release.sh) 补齐引号、单行 manifest 与防八进制 `size` 校验。
- **验收**　Windows 与 Linux Go 单元测试覆盖防降级、内网重定向拦截、单端口标量规则与服务边界用例，Shell 脚本重新构建并与 `shell/downloads/install-sing-man.sh` 保持一致。

### B1-U2 WebUI 登录与首次设密页视觉及异常态优化

- **范围**　登录页实现位于 [main.tsx](../cmd/cli/frontend/src/main.tsx) 与 [sign-in.css](../cmd/cli/frontend/src/sign-in.css)。[共享词表](../ui/src/ui/translations.ts) 增加「显示密码」和「隐藏密码」两条，显隐复用 [共享图标按钮](../ui/src/ui/Button.tsx)。复用现有设计令牌与 Fluent UI 公开组件。
- **优化项**
  1. **品牌锚点与标题层级**：卡片顶部放置 `24×24` 品牌图标（复用 [sing-man.svg](../ui/src/assets/sing-man.svg)）与页面级标题（`--ui-title-size` / `--ui-title-line`，即 `20/28`、`font-weight: 600`），不添加冗余副标题。
  2. **浮面层次与留白**：居中卡片宽度调整为 `min(100%, 380px)`，内距改用 `var(--ui-dialog-padding)`（宽窗 `24px`、窄屏 `16px`），背景使用 `var(--colorNeutralBackground1)` 并在 `@media (forced-colors: none)` 下增加 `box-shadow: var(--shadow8)`，卡片入场复用 `250ms cubic-bezier(0,0,0,1)` 上浮淡入（尊重 `prefers-reduced-motion`）。
  3. **操作重心与密码显隐**：登录、首次设密和连接失败卡片的主按钮采用通栏样式。密码输入框通过 Fluent `<Input contentAfter={...} />` 和共享图标按钮提供显隐切换，图标与本地化可访问名称随状态更新。
  4. **状态瑕疵修复**：连接失败提示与「重试」按钮收进居中卡片内，避免在 `100dvh` 网格中被上下撑开；首次设密的确认密码字段补齐 `validationState={confirmation && confirmation !== password ? 'error' : 'none'}`。
- **验收**　`pnpm build:webui` 与 `pnpm test` 通过；在宽窗/窄屏及浅色/深色/高对比度主题下核对登录、首次设密与连接失败三态排版、密码显隐与无障碍名称。

### B1-R1 发布验收

- Windows 物理机使用已安装 WebView2 的环境验证全新安装和从 Alpha 10 原位升级，检查档案、内核服务、Dashboard 及 Modern Standby 睡眠唤醒与断网自动连接。WebView2 缺失时的下载与重试仅做代码核查。
- Debian WSL 和 OpenWrt 验证正式包的安装和原位升级，检查既有配置和管理入口。
- 发布前同步版本与变更日志，核对三个正式安装包的签名清单、大小和 SHA-256，通过发布流程产出可编辑的 GitHub 预发行版。[发布规范](DEVELOPMENT.md#发布)
