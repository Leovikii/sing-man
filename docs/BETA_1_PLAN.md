# Beta 1 开发方案

目标版本拟定为 `0.1.0-beta.1`。以 `0.1.0-alpha.10` 为基线，本版本聚焦 Windows 睡眠唤醒与断网自动连接稳定性、通用端口覆盖规则简化，以及三平台升级验收。[Beta 1 验收台账](BETA_1_PROGRESS.md) · [Alpha 10 结项台账](https://github.com/Leovikii/sing-man/blob/31b5c963e24fa24d84bc5cc2778cbaf8c718cacb/docs/ALPHA_10_PROGRESS.md) · [开发规范](DEVELOPMENT.md)

## 开发任务

| 优先级 | 编号 | 任务 | 状态 |
| --- | --- | --- | --- |
| P0 | B1-C1 | 简化端口覆盖为通用布尔裁剪（兼容单 UDP 及嵌套规则） | 待开发 |
| P0 | B1-W2 | Windows 睡眠唤醒与启动无网络自动连接恢复 | 待开发 |
| P1 | B1-R1 | 三平台安装、原位升级与发布验收 | 待验收 |
| — | B1-W1 | Windows 内核服务兼容 Dashboard 模板目录写法 | 无限期推迟 |

### B1-C1 简化端口覆盖规则

- **背景**　旧版 [端口覆盖](../internal/configuration/ports.go) 强绑定 `DR`/`BR` 标签、必须同时含 TCP+UDP 分支及固定 `or` 嵌套层级；新版 sing-box 1.14 模板移除 TCP 端口白名单、仅保留 UDP（非 `443/8443`）且外层嵌套 `!clash_mode=global` 或使用独立顶层规则后，端口覆盖无法激活。
- **拟议处理**　改为按出站类型（`direct` / Windows `bridge`）与 `action: bypass` 过滤目标规则，递归裁剪未取反 `logical and` 中的取反端口门控叶节点（`network` 为 `tcp`/`udp` + `invert: true` 的非空 `port` 列表 + 可选 `!clash_mode=global`），按布尔逻辑移除空分支并展平单分支 `or`。不再硬编码标签名或固定分支数，实现时同步更新 [开发规范](DEVELOPMENT.md#不限端口覆盖)。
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
     - 异步通知（`logs`、`suspend`、`resume`、`coreExited`）采用尽力投递：写超时（`net.Error.Timeout()`）时**禁止关闭控制管道**，仅丢弃本次通知并置位待补发标记（待收到下一次 GUI RPC 或恢复事件时合并补发一次 `logs` / 状态同步）；仅在真实断管（如 `ERROR_BROKEN_PIPE`）或 `watchPeer` 检测到 GUI 进程退出时才清理内核与系统代理。
     - 收到 `PBT_APMSUSPEND`（事件 4）时暂停向管道推送 `logs`，直到收到 `PBT_APMRESUMEAUTOMATIC`（事件 18）或下一次 RPC 到达时恢复并补发一次 `logs`，避免待机期间无效唤醒管道与 CPU。
     - 命名管道输出缓冲适当放大（如 8 KiB），保持无周期性定时器。
  2. **GUI 侧复用现有窗口监听电源唤醒（0 额外线程/内存）**：
     - 复用 [会话窗口](../cmd/gui/session_windows.go) 已有的 `GetMessageW` 线程处理 `WM_POWERBROADCAST`（`PBT_APMRESUMEAUTOMATIC` / `PBT_APMRESUMESUSPEND`），唤醒后刷新 Dashboard 并在处于可恢复的自动连接状态时触发一次防抖恢复检查。
  3. **按需注册内核路由变化事件，取代轮询（空闲 0 CPU、0 定时器）**：
     - 使用 Windows IP Helper API `NotifyRouteChange2`（`iphlpapi.dll`），**仅在需要等待网络恢复自动连接时注册**（例如 `autoConnectMode != "off"` 且因无网络停留在 `networkUnverified` / `networkTimeout`，或开机/唤醒时内核意外离线且非用户手动停止）。
     - 在调用 `smartConnection` 前先用本机路由表快速判断是否存在默认路由：无默认路由时直接跳过无效的 4 秒 HTTP 探测并等待路由事件；收到路由变化回调后做短防抖（约 1~1.5 秒合并 Wi-Fi 关联与 DHCP 连续事件），仅在默认路由就绪时发起一次探测/启动。
     - 一旦内核启动成功、进入 `standby`、或用户执行任何手动操作（启动/停止/切换配置/关闭自动连接），立即调用 `CancelMibChangeNotify2` 注销监听。同一路由环境下探测失败不循环重试，防止无外网局域网或强制门户反复探测耗电。
- **验收**
  - 单元测试覆盖：服务侧异步事件写超时不断管且不杀内核、待机暂停与恢复补发日志、真实对端退出仍清理内核；GUI 侧断网启动 -> 路由就绪事件触发自动连接、用户手动停止后立即取消监听、相同网络失败不循环重试。
  - 物理机验收（Modern Standby 笔记本）：运行中合盖待机并断网唤醒，确认 `sing-box` 不被服务误杀且无误报 `error`；断网冷启动或断网唤醒后恢复 Wi-Fi，确认无需手动干预即可自动连接；核对空闲期服务私有工作集 ≤ 10 MB、CPU 接近 0%、无周期性定时器唤醒。[Windows 验收基线](DEVELOPMENT.md#windows)

### B1-R1 发布验收

- Windows 物理机使用已安装 WebView2 的环境验证全新安装和从 Alpha 10 原位升级，检查档案、内核服务、Dashboard 及 Modern Standby 睡眠唤醒与断网自动连接。WebView2 缺失时的下载与重试仅做代码核查。
- Debian WSL 和 OpenWrt 验证正式包的安装和原位升级，检查既有配置和管理入口。
- 发布前同步版本与变更日志，核对三个正式安装包的签名清单、大小和 SHA-256，通过发布流程产出可编辑的 GitHub 预发行版。[发布规范](DEVELOPMENT.md#发布)
