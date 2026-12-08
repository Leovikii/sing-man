# Beta 2 开发方案

目标版本拟定为 `0.1.0-beta.2`。以 `0.1.0-beta.1` 为基线，聚焦 Windows 断网与睡眠场景下的内核生命周期与续航体验优化，并承接 Beta 1 未在真实 Linux/OpenWrt 设备完成的验证与三平台发布验收。[Beta 2 验收台账](BETA_2_PROGRESS.md) · [Beta 1 结项台账](https://github.com/Leovikii/sing-man/blob/0f16288febbe829ff243d7877fb75f0e0a95fb46/docs/BETA_1_PROGRESS.md) · [开发规范](DEVELOPMENT.md)

## 开发任务

| 优先级 | 编号 | 任务 | 状态 |
| --- | --- | --- | --- |
| P0 | B2-W1 | Windows 断网与睡眠自动暂停内核并在恢复网络后重建连接 | 已实现，待设备验收 |
| P1 | B2-W2 | Windows 允许 GUI 随当前用户权限自然启动（兼容提权桌面与管理员启动） | 已实现，待设备验收 |
| P1 | B2-S1 | Linux/OpenWrt WebUI 面板缓存与低频轮询实机验收（承接 B1-S3） | 已完成 |
| P1 | B2-S2 | CLI 安装脚本交互菜单简化与下载加速默认关闭 | 已实现，待发布验收 |
| P1 | B2-R1 | 三平台安装、原位升级与发布验收 | 待验收 |

### B2-W1 Windows 断网与睡眠自动暂停内核并在恢复网络后重建连接

- **背景**　Beta 1 实机验收中，笔记本经历 1 小时 Modern Standby（S0）且系统主动断开网络（`Kernel-Power 172: Disconnected`）后唤醒时，虽然内核全程保活未报错，但残留的 `strict_route: true` TUN 网卡与僵死连接导致 Windows NCSI 连通性探测在唤醒后约 36 秒内受限，直到 `WLAN-AutoConfig 4003` 重置 Wi-Fi 驱动才恢复转发。另一方面，断网与真正睡眠期间强行保活内核既无实用收益，又占用内存并增加后台重试耗电。
- **设计方案（统一网络与电源状态机，零周期轮询）**
  1. **暂停条件（仅按真实断网/睡眠触发，避免误杀与震荡）**：
     - 收到 `PBT_APMSUSPEND`（S3 睡眠/休眠），**或**已经可用的物理 IPv4/IPv6 默认路由全部消失并连续缺失 4 秒。服务监听默认路由与接口状态变化，排除 Wintun 等软件网卡。短时 Wi-Fi 漫游及保有物理路由的息屏不触发暂停。
     - **禁止**在内核运行期间依据 Windows NCSI 连通性失败自动停核，避免代理节点波动或 NCSI 误报引发“停核 → 物理网通 → 拉起 → 波动再停”的启停死循环。
     - 仅当断网或睡眠前内核正在运行且开启自动连接时，服务才停止 `sing-box`、恢复系统代理并记录暂停。服务空闲 12 秒后退出。桌面保留停核状态的只读视图，唤醒后仍可识别服务已完成的暂停。
  2. **恢复条件（无 TUN 干扰的干净重连）**：
     - 桌面结合电源唤醒与路由事件等待物理默认路由稳定 1.25 秒。`smart` 在 Windows 报告网络需要登录或直连探测未通过时保持停核，网络连通性变化后可在同一默认路由上重新探测，直连满足智能规则时进入 `standby`。`always` 在路由稳定后直接启动内核。恢复完成或进入 `standby` 后注销恢复监听。
  3. **手动控制优先**：
     - 不阻止用户在无网络或受限网络下手动启动、重启或停止内核；任何手动停止/切换配置操作均立即清除“待恢复”标记并取消路由监听。
- **审计修复**　启动成功且服务确认策略后复位 `autoStopped`。每轮恢复使用自己的唤醒通道，并按 Windows SDK 声明接口和连通性通知回调参数。
- **验收**
  - 单元测试覆盖：物理默认路由消失防抖后自动暂停并记录先前运行态、短时瞬断不误停、原本停止状态唤醒不自动拉起、恢复路由后按 `smart`/`always` 重建并注销监听、手动启动/停止优先于自动策略。
  - 物理机验收（Modern Standby 笔记本）：检查长时合盖断网、唤醒后恢复及 `WLAN-AutoConfig 4003`；`smart` 验证无外网与 Captive Portal 保持停核、认证后可重新判断，`always` 验证物理路由恢复后直接启动；短时息屏不断网时连接保持不中断。补验原 `B1-W2` 断网冷启动和 `B1-W3` 窗口可见态 60 秒探测；检查停核后服务空闲退出、运行稳态私有工作集 ≤ 10 MB、空闲 CPU 接近 0%。

### B2-W2 Windows 允许 GUI 随当前用户权限自然启动

- **背景**　在内置 `Administrator`、关闭 UAC（或未启用 `FilterAdministratorToken`）的提权桌面，以及用户主动以管理员权限启动的场景下，`cmd/winservice/desktop_windows.go` 的 `checkMediumToken` 拒绝 `--desktop-launch`，`cmd/gui/main_windows.go` 的 `IsElevated()` 也会导致 GUI 静默退出（退出码 1，`-H windowsgui` 无提示）。
- **设计方案**
  - 移除 `cmd/gui/main_windows.go` 的 `IsElevated()` 硬拦截，允许用户手动以管理员权限运行 GUI。
  - 保留 `cmd/winservice/desktop_windows.go` 在正常 UAC 桌面下的降权启动；仅当 `explorer.exe` 本身为同用户提权态时，放行 `--desktop-launch` 与 `--desktop-update-failed` 走同用户回退启动（复用现有维护回退分支，异步拉起）。
  - UWP 编辑无需提权。保存有变更时，已提权的 GUI 直接写入并回读确认，普通 GUI 继续使用现有的同用户 UAC 助手。
- **验收**
  - 正常开启 UAC 的 Windows 环境：安装器及原位升级依然降权至 Medium Integrity（`check-windows-install.ps1` 断言通过），手动提权启动与单实例托盘唤醒正常。
  - 提权桌面（内置 `Administrator` / 关闭 UAC）：安装完成自动拉起及开始菜单手动启动正常，内核启停与卸载正常。
  - 同一用户分别从两种权限启动，验证单实例唤醒、WebView2、代理恢复和更新退出。UWP 保存验证无变更、取消 UAC、同用户授权、已提权直接写入及回读。

### B2-S1 Linux/OpenWrt WebUI 面板缓存与低频轮询实机验收

- 承接 Beta 1 `B1-S3` 已实现但尚未在真实设备验证的部分：在 Debian WSL 与 OpenWrt 上验证 WebUI 面板代理 3 秒目标缓存、新上游连接归属复核及稳态 60 秒低频轮询。

### B2-S2 CLI 安装脚本交互菜单简化与下载加速默认关闭

- **背景**　当前交互菜单仅提供“安装/卸载”，安装时默认开启第三方 `gh-proxy.org` 下载加速并先查询 `/releases/latest`：在仓库尚无正式版时，404 响应会打印“下载失败、请关闭加速重试”的误导提示，且 `gh-proxy.org` 对 `api.github.com` 偶发 403 限流会导致直接退出、无法进入预发行提示。
- **方案**
  - 交互主菜单提供 `1. Install`、`2. Install preview` 和 `3. Uninstall`。预览入口与 `install --preview` 都从正式版和预发行版中选最新合格版本。
  - 交互安装与非交互安装均默认直连。交互提示为 `Enable download acceleration? [y/N]`，命令行用 `--accelerate` 开启加速，保留 `--direct`。
  - 删除“正式版 404 后二次询问预发行”的分支，不增加复杂重试循环；仅在开启加速且非 404 失败时提示关闭加速重试，避免无正式版时误导排查。
  - 落地时同步更新 `shell/downloads/install-sing-man.sh`、脚本单测以及 `AGENTS.md` / `docs/DEVELOPMENT.md` / `docs/SERVER.md` 中的安装脚本默认加速说明。

### B2-R1 发布验收

- Windows 物理机使用已安装 WebView2 的环境验证全新安装和从 Beta 1 原位升级，检查档案、内核服务、Dashboard、卸载中文文案及 `B2-W1` 断网/睡眠自动暂停与恢复。WebView2 缺失时的下载与重试仅做代码核查。
- Debian WSL 和 OpenWrt 验证正式包的安装和原位升级，检查既有配置、管理入口及面板稳态轮询。
- 发布前同步版本与变更日志，核对三个正式安装包的签名清单、大小和 SHA-256，通过发布流程产出可编辑的 GitHub 预发行版。[发布规范](DEVELOPMENT.md#发布)
