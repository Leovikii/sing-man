# Alpha 10 开发方案

目标版本为 `0.1.0-alpha.10`。本阶段以 **Windows GUI 系统级内核服务化（方案 A：提权安装器自动注册按需内核服务 + Windows 统一单路径托管）** 与 **Linux CLI 极简交互 TUI** 为核心主题：Windows 端从“整进程提权运行”重构为“**始终普通权限的 GUI + 极简单职责特权内核服务**”，安装即用、全程零 UAC、零轮询保笔记本续航并建立**三层系统代理关机/崩溃恢复机制**；Linux 端以零新增依赖的极简控件化 TUI 彻底替换旧编号 CLI 菜单；同时修复 Alpha 9 实测发现的体验问题。沿用现有仓库结构、共享 `ui/` 契约及发版流程。 [开发规范](DEVELOPMENT.md) · [开发进度](ALPHA_10_PROGRESS.md) · [Alpha 9 基线](ALPHA_9_PLAN.md) · [界面规范](UI_DESIGN.md)

## 实施优先级

按架构依赖与风险分为五个阶段执行，每阶段完成后同步更新 [Alpha 10 开发进度台账](ALPHA_10_PROGRESS.md)：

1. **P0 关机代理主动恢复、Alpha 9 实测问题修复与架构基础**：先落地 GUI `WM_ENDSESSION` 关机代理恢复（第一层兜底）与两项 Alpha 9 实测修复（WebUI 面板固定端口、GUI 入站/IPv6 覆盖默认开启），并确立 Windows 内核服务目录 ACL、Named Pipe 协议与状态机契约。
2. **P1 极简特权内核服务实现**：实现单职责 `sing-man-service`（SCM 按需托管、Job Object 监管 `sing-box`、GUI 进程句柄/管道断开秒级回收、电源休眠事件响应、`PRESHUTDOWN` 代理恢复、受保护目录内核安全安装及原生 Win32 API 服务注册/注销）。
3. **P2 普通权限 GUI 统一接入内核服务**：改造 `cmd/gui` 统一经由内核服务管理 `sing-box`，彻底移除整进程提权重启与本地直启双路径，实现跨权限 Dashboard 监听归属校验与日志/更新同步，并保持 UWP 豁免独立按需提权。
4. **P3 提权安装器闭环与共享契约对齐**：改造 NSIS 为管理员安装器（`RequestExecutionLevel admin`），安装至 `%ProgramFiles%\Sing Man\`、调用原生 Win32 API 自动注册按需服务、收尾降权启动普通权限 GUI；同步卸载/升级链路与 `ui/` 服务状态提示（如服务异常或缺失时的明确诊断反馈）。
5. **P4 审计收口、Linux CLI TUI 升级与发版验收**：收口一轮代码审计发现的并发竞态与安全加固项，落地零新增依赖的 Linux CLI 控件化 TUI（彻底替换旧编号菜单），完成 Windows 物理机与 Debian/OpenWrt 终端实测，核对签名与发布草稿。

---

## 一、总体架构与职责边界（单路径服务模式）

将 Windows 侧拆分为两层，边界与 Linux 侧无特权 `serve` + 特权 `worker` 保持一致；Windows 端不再维护“本地直启 / 服务托管”双套内核执行链路，统一由内核服务托管 `sing-box`：

| 层级 | 运行权限 | 安装/运行路径 | 职责范围 | 明确不包含 |
| :--- | :--- | :--- | :--- | :--- |
| **GUI（`sing-man.exe`）** | 始终 **普通权限（Medium IL）** | 程序在 `%ProgramFiles%\Sing Man\`；用户配置/档案/WebView2 在 `%LOCALAPPDATA%\Sing Man\` | 界面与 WebView2、系统托盘、系统代理（`HKCU`）、配置与订阅管理、应用与内核下载、Dashboard 本地代理、单实例窗口唤起、按需提权 UWP 豁免助手（`runUWPHelper`） | 不再以管理员整进程重启运行 GUI，不再直接拉起本地 `sing-box.exe` |
| **内核服务（`sing-man-service`）** | **LocalSystem（High IL）** | 服务二进制在 `%ProgramFiles%\Sing Man\`；托管内核与运行态在 `%ProgramData%\Sing Man\` | 仅管理受保护目录内的 `sing-box.exe`：生命周期托管（Job Object）、崩溃/退出检测、日志环形缓冲、监听归属/PID 报告、运行配置校验与写入、内核包校验与原子替换、电源休眠事件感知、`PRESHUTDOWN` 及 GUI 崩溃时的系统代理兜底恢复 | 不含 UI/网络下载、不托管 UWP 环回豁免（`CheckNetIsolation.exe`）、不做周期性后台轮询 |

### 1. 安装即用与低误报设计
- **一次提权安装，日常零 UAC**：NSIS 安装器使用 `RequestExecutionLevel admin`，一次性完成 `%ProgramFiles%\Sing Man\` 部署、`%ProgramData%\Sing Man\` ACL 初始化与 `sing-man-service` 注册；此后无论使用系统代理、TUN 还是组合模式，以及开机自启自动连接，**全程零 UAC 弹窗**。
- **安装收尾降权启动 GUI**：提权安装器（及 `/UPDATE` 升级完成）启动 `sing-man.exe` 时，必须通过桌面用户令牌降权启动（如 Explorer 令牌 / `ShellExecAsUser`），严禁以管理员权限拉起首帧 GUI，确保 WebView2 与用户数据路径（`%LOCALAPPDATA%\Sing Man\`）始终落在当前登录用户上下文。
- **防 Windows Defender 启发式误报**：
  - 安装器与卸载器**严禁**通过 `powershell.exe`、`cmd.exe` 或 `sc.exe` 注册服务或修改权限；服务安装、DACL 配置、目录 ACL 锁定、升级与注销全部由自研 Go 程序通过原生 Win32 API（`golang.org/x/sys/windows/svc/mgr`、`SetNamedSecurityInfo` 等）执行。
  - 不使用 UPX 加壳或混淆；为 `sing-man.exe`、服务可执行文件与 NSIS 安装包写入完整的 PE VersionInfo（产品名、描述、版本号）与标准 Manifest；发布环境配置 `WINDOWS_SIGNING_PFX` 时一并完成 Authenticode 签名。

---

## 二、生命周期同步与笔记本性能设计

即使服务在安装时已注册，仍严格遵循**「按需启动 + 严格绑定 GUI 生命周期 + 零轮询事件驱动」**原则，保证对笔记本续航、散热与 Modern Standby（S0ix）零负面影响：

### 1. 服务生命周期状态机

| 场景 | 服务状态 | 具体行为 |
| :--- | :--- | :--- |
| **系统开机 / 仅启动 GUI（未连接）** | **未运行** | 服务注册类型为 `SERVICE_DEMAND_START`（手动/按需），开机不自启、不常驻；未连接时后台 **0 进程、0 内存、0 唤醒**。 |
| **点击启动 / 开机自动连接** | **无 UAC 按需拉起** | 安装时通过 Service DACL 授予本机交互用户（`INTERACTIVE` / `S-1-5-4`）`SERVICE_START \| SERVICE_STOP \| SERVICE_QUERY_STATUS` 权限（拒绝远程网络登录）；普通权限 GUI 直接调用 `StartService()` 无 UAC 拉起服务，随后通过 Named Pipe 启动 `sing-box`。 |
| **切换配置 / 切换模式重启内核** | **保持运行** | 仅在服务内部重启 `sing-box` 子进程，避免反复经由 Windows SCM 启停带来延迟。 |
| **用户点击停止（GUI 仍运行）** | **短缓冲后自动退出** | `sing-box` 停止后进入 `10–15s` 空闲宽限期；期间若无新的启动/管理指令，服务自动干净退出，释放全部内存。 |
| **正常退出 GUI** | **立即停核并停服** | GUI 先通过管道停止 `sing-box`、恢复 `HKCU` 系统代理，再发送关停指令或 `SERVICE_CONTROL_STOP` 停止服务；退出后后台 **0 进程**。 |
| **GUI 异常崩溃 / 任务管理器强杀** | **内核事件感知 → 立即回收自退** | 服务建立会话时持有 GUI 进程句柄（`OpenProcess(SYNCHRONIZE)`）并监听主控 Named Pipe 断开；操作系统内核瞬间触发等待事件（零轮询），服务立即执行代理兜底恢复、通过 Job Object 回收 `sing-box` 后退出，杜绝孤儿内核劫持网络。 |

### 2. 零轮询与电源管理
- **100% 事件驱动**：
  - Named Pipe `Accept()` 阻塞在 Windows IOCP；
  - `sing-box` 与 GUI 存活监控均阻塞在内核对象句柄 `WaitForMultipleObjects`；
  - 日志从 stdout/stderr 管道被动读取并写入固定上限（约 256 KiB）环形缓冲，沿用 `bufio.Reader.ReadLine()` 防超长行阻塞；
  - Dashboard 探活保留在 GUI 窗口可见时执行，服务进程不做任何周期性定时器轮询。
  - 运行期服务进程私有工作集（Private Working Set）目标 **≤ 10 MB**、空闲 CPU **0.00%**、定时器唤醒 **0 次/秒**。
- **电源与休眠事件（`SERVICE_ACCEPT_POWEREVENT`）**：
  - 服务订阅 `PBT_APMSUSPEND`（休眠前）与 `PBT_APMRESUMEAUTOMATIC`（唤醒后），向 GUI 推送电源唤醒事件或检查 `sing-box` 与 TUN 状态，缓解笔记本合盖唤醒后连接假死问题。

---

## 三、三层系统代理关机与崩溃恢复机制

所有 Windows 用户（含仅使用系统代理模式）开箱即享完整三层兜底，彻底解决“开启系统代理后未退出程序直接关机/重启导致下次开机短暂断网”的痛点：

| 层级 | 触发时机 | 执行者 | 覆盖场景与技术要求 |
| :--- | :--- | :--- | :--- |
| **第一层（主动）** | 关机 / 重启 / 注销（`WM_QUERYENDSESSION` / `WM_ENDSESSION`） | **GUI 进程**（启动时通过 `SetProcessShutdownParameters` 提高关机优先级） | 覆盖正常关机/重启/注销（含无主窗口仅托盘驻留场景）。收到会话结束通知时，不等待 `sing-box` 退出，优先在 `<10ms` 内同步写回 `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings` 恢复代理并删除 `proxy.json`，再快速通知服务停核。 |
| **第二层（服务兜底）** | `SERVICE_CONTROL_PRESHUTDOWN` 或 GUI 异常崩溃退出 | **内核服务（`LocalSystem`）** | 覆盖 GUI 卡死被系统强杀、进程崩溃或来不及响应 `WM_ENDSESSION` 的场景。服务使用 `SERVICE_ACCEPT_PRESHUTDOWN`（在用户注册表配置单元卸载前触发，区别于普通 `SHUTDOWN`），依据会话登记的 `UserSID` 与代理备份直接写入 **`HKEY_USERS\<UserSID>\Software\Microsoft\Windows\CurrentVersion\Internet Settings`** 恢复代理（`<5ms`），随后清理代理备份标记、停核并退出。 |
| **第三层（已有）** | 下次启动 `sing-man.exe` | **GUI 启动流程**（`cmd/gui/main_windows.go`） | 覆盖物理断电、蓝屏、笔记本耗尽电量关机等非正常掉电场景，保持现有 `backend.restoreProxy()` 逻辑不变。 |

---

## 四、安全红线与权限隔离（防本地提权 LPE）

引入 `LocalSystem` 服务必须从设计阶段杜绝本地提权、任意命令执行与符号链接劫持：

### 1. 受保护目录与禁止执行用户可写路径
- **绝对禁止** `LocalSystem` 服务执行或加载 `%LOCALAPPDATA%` 下的任何可执行文件或 DLL。
- 服务可执行文件安装在 `%ProgramFiles%\Sing Man\`（天然仅 `SYSTEM`、`Administrators`、`TrustedInstaller` 可写）；托管内核与运行态目录统一存放在 `%ProgramData%\Sing Man\` 下，创建时通过显式 SDDL 锁定权限（`SYSTEM` 与 `Administrators` 完全控制，普通用户仅只读或无写权限，禁用不安全继承）：
  - `%ProgramFiles%\Sing Man\sing-man.exe`（GUI）与 `%ProgramFiles%\Sing Man\sing-man-service.exe`（或同二进制以 `--service` 入口运行，优先评估独立轻量子二进制或共用二进制以控制体积）
  - `%ProgramData%\Sing Man\core\sing-box.exe`（托管内核）
  - `%ProgramData%\Sing Man\run\`（运行态配置与临时校验目录，仅 `SYSTEM` 与 `Administrators` 可读写）
- 创建受保护目录与解压/写入文件前拒绝重解析点（Reparse Point / Junction / Symlink）。

### 2. 结构化白名单 Named Pipe IPC
- 管道路径：`\\.\pipe\sing-man-service`（复用仓库已引入的 `github.com/Microsoft/go-winio`）。
- 启用 `PIPE_REJECT_REMOTE_CLIENTS`，并通过显式 SDDL 仅允许 `SYSTEM`、`Administrators` 与本机交互用户（`INTERACTIVE`）连接；服务端通过 `GetNamedPipeClientProcessId` 打开客户端进程令牌，校验其为非远程交互会话（Session ID > 0）并绑定当前会话 `UserSID`，同一时刻仅允许单个 GUI 控制会话接管内核。
- 仅暴露固定结构化 JSON RPC 指令，**绝不接受任意可执行路径或任意命令行参数**：
  - `handshake`（登记 GUI PID、版本核对、事件流绑定）
  - `status`（内核运行状态、PID、版本、启动模式、最近错误）
  - `start` / `stop` / `restart`（传入配置内容，由服务写入 `%ProgramData%\Sing Man\run\config.json` 并通过受保护 `sing-box check` 校验后启动）
  - `logs`（增量拉取或订阅环形日志缓冲）
  - `verifyListener`（核验指定本地回环端口的监听进程是否属于当前受管 `sing-box` PID，供普通权限 GUI 的 Dashboard 代理校验归属）
  - `syncProxyBackup`（向服务同步/清除当前会话的系统代理恢复快照，供 `PRESHUTDOWN` / 崩溃兜底）
  - `installCore` / `removeCore`（在 `SYSTEM` 独占临时目录内校验并原子替换 `%ProgramData%\Sing Man\core\`）
  - `shutdown`（正常退出 GUI 时请求服务停核并自退）

### 3. 托管内核安全安装与更新
- 沿用 `internal/corefetch` 单一下载加速开关与官方 Release 校验规则。
- 普通权限 GUI 负责版本查询与压缩包下载。服务仅向 GitHub 官方 API 查询所选版本的附件元数据，独立取得可信大小和 SHA-256，再校验管道传来的压缩包：
  1. 在 `%ProgramData%\Sing Man\run\` 下创建 `SYSTEM` 独占临时目录；
  2. 以官方元数据限定写入长度，压缩包落盘至独占目录后校验 SHA-256；
  3. 仅提取白名单目标文件（拒绝路径穿越与重解析点），执行受保护目录内的 `sing-box version` 验证版本匹配；
  4. 原子替换 `%ProgramData%\Sing Man\core\` 并保留回滚备份，失败自动回滚。

### 4. UWP 豁免边界保持不变
- UWP 环回豁免维持现有 `cmd/gui/uwp_windows.go` 的按需提权短命助手 `runUWPHelper`，**不并入** `sing-man-service`，保持服务最小权限面。

---

## 五、GUI、契约与提权安装器变更

### 1. Windows GUI 宿主改造（`cmd/gui/`）
- **统一单路径服务控制**：移除整进程提权重启（`startElevated` / UAC 重启交接）与本地直启 `sing-box` 逻辑，所有模式（Proxy / TUN / Dual）统一通过 Named Pipe 驱动 `sing-man-service`。
- **服务异常处理**：若用户手动禁用或删掉了服务，GUI 在启动或连接时给出明确的状态提示（提示重新运行安装器修复），不再尝试静默绕过权限边界。
- **跨权限 Dashboard 归属核验**：普通权限 GUI 查询监听端口 PID 后，结合服务侧 `verifyListener` 确认该 PID 确为当前受管 `sing-box`，解决普通权限无法 `OpenProcess` `SYSTEM` 进程的问题。
- **应用自更新（`/UPDATE`）**：普通权限 GUI 下载并验签安装包后，通过 `ShellExecuteExW("runas")` 拉起新安装包执行 `/S /UPDATE /D=<installDir>`（弹一次 UAC），由提权安装器原子更新程序与服务并降权重启 GUI。

### 2. 共享契约与界面（`ui/`）
- 在 `ui/src/ui/host.ts` 中移除不再需要的 Windows 整进程提权待授权耦合（如适用），补充可选的内核服务异常状态提示，保持 `ui/` 契约简洁且不影响 Linux 宿主。
- 复用 `ui/` 现有消息条与对话框组件，不新增私有按钮或布局规格。

### 3. NSIS 提权安装器与卸载器（`cmd/gui/installer.nsi`）
- **权限与路径**：切换为 `RequestExecutionLevel admin`，默认安装目录改为 `$PROGRAMFILES64\Sing Man`（`%ProgramFiles%\Sing Man`），卸载注册表写入 `HKLM`（64 位视图），开始菜单快捷方式按全机器或标准策略创建。
- **WebView2**：安装包不得捆绑运行库或引导程序。缺失时由安装器从 Microsoft 下载并安装，失败时提供重试。缺失路径仅做代码核查，安装验收使用已安装 WebView2 的 Windows 环境。 [安装包规范](DEVELOPMENT.md#安装包)
- **安装流程**：等待旧实例退出 → 停止旧服务（如存在）→ 释放 `sing-man.exe` 与服务文件 → 调用原生 Go 子命令安装/更新 `sing-man-service`（`SERVICE_DEMAND_START` + `INTERACTIVE` DACL + `%ProgramData%\Sing Man\` ACL）→ 校验安装结果 → **降权以当前桌面用户启动 `sing-man.exe`** 并关闭安装窗口。
- **原位升级（`/UPDATE`）**：原子替换 `%ProgramFiles%\Sing Man\` 内程序与服务文件、同步服务配置与版本、保留 `%LOCALAPPDATA%\Sing Man\` 与 `%ProgramData%\Sing Man\core\` 现有数据，随后降权启动新版 GUI。
- **完整卸载（交互与静默 `/S`）**：卸载器同样以 `admin` 运行，先通知运行中的 GUI 退出并恢复系统代理 → 调用原生 Go 子命令停止并注销 `sing-man-service`、删除 `%ProgramData%\Sing Man\` → 清理 `%ProgramFiles%\Sing Man\`、开始菜单与 `HKLM` 注册表，以及当前用户的 `%LOCALAPPDATA%\Sing Man\` 与自启注册表项，确保零残留。

---

## 六、Alpha 9 实测问题修复

以下两项为 Alpha 9 实机测试发现的体验问题，纳入 Alpha 10 的 P0 阶段优先修复：

### 1. WebUI 面板转发端口固定化（避免重启后反复点击连接）
- **现状问题**：`cmd/cli/main.go:568` 的 `serve()` 每次启动以 `net.Listen("tcp", net.JoinHostPort(host, "0"))` 随机分配独立面板端口。由于浏览器 `localStorage` 按 Origin（协议 + 主机 + 端口）隔离，WebUI 服务每次重启都会变更面板来源，导致面板丢失已保存的连接状态，用户需要重新点击面板的连接/授权按钮。
- **修复方案**：
  - 保留“管理入口与面板使用同一监听地址上的独立端口”的同源隔离设计，取消每次重启随机选口。
  - 面板使用按管理端口推导的固定端口（默认 `9091 → 9092`），支持在 `host.json` 设置 `panelPort`。监听失败时保留管理入口并记录日志，管理员可改用空闲的固定端口，`serve` 继续以无特权身份运行。
  - 验证 WebUI 服务重启后，浏览器访问面板复用同一 Origin，无需再次点击面板连接按钮；管理会话 Cookie 与面板独立源边界仍满足 Alpha 9 安全要求。

### 2. Windows GUI 导入支持入站覆盖的配置时默认开启「覆盖入站」与「IPv6」
- **现状问题**：`cmd/gui/backend_windows.go` 虽然默认开启配置覆盖总开关（`b.state.Overrides = true`），但新建/导入档案时 `Profile.Inbound` 保持零值 `false`，导致支持入站覆盖的配置模板导入后不会自动启用「覆盖入站」及依赖它的「IPv6」选项。
- **修复方案**：
  - 在 `cmd/gui/backend_windows.go` 的 `configure()` 新建档案分支中，先调用 `profile.readCapabilities()` 探测模板能力；当配置支持入站覆盖（`len(profile.capabilities.modes) != 0`）时，默认将 `profile.Inbound` 设为 `true`（`profile.NoIPv6` 保持默认 `false`，即支持 IPv6 时同步默认开启 IPv6 覆盖），再执行 `prepareProfile()` 校验。
  - 已有档案更新订阅或修改名称时保留用户既有的开关偏好，不强行改回开启。
  - **端口范围覆盖（`AllPorts` / `portOverride`）继续保持全平台（Windows / Debian / OpenWrt）默认关闭**。

---

## 七、一轮代码审计收口项

### 1. 服务生命周期与客户端并发竞态（高）
- **空闲自动退出与新握手/RPC 竞态**（`internal/winservice/service_windows.go:64-80, 181-260`）：`listener.Accept()` 之后至首个 RPC 执行 `s.busy.Store(true)` 之前 `s.active()` 为 `false`，空闲定时器触发或 `select` 伪随机选中 `<-idle.C` 会中途切断刚建立的握手或已读取的请求。改为 `Accept()` 后立即标记忙碌，并用互斥锁 + `stopping` 状态原子协调空闲退出与新连接/请求接管。
- **`Connect()` 撞上服务空闲退出时缺少重试**（`internal/winservice/client_windows.go:34-59`、`pipe_windows.go:40-51`）：`startService()` 刚看到 `svc.Running` 后服务空闲退出导致管道关闭，`DialPipeAccess` 仅重试 `ERROR_PIPE_BUSY`，引发误报 `ErrUnavailable`。在 `Connect()` 的上下文期限内遇 `ERROR_FILE_NOT_FOUND` / `ERROR_PIPE_NOT_CONNECTED` / `EOF` 时循环退避重试 `startService → dial → Handshake`。
- **`engine.start()` 启动期退出竞态**（`internal/winservice/engine_windows.go:123-158`、`process_windows.go:224-235`）：入口先检 `ctx.Err()`；将 450ms `started()` 移至设置 `e.core = p` 及拉起异常退出监控协程之前，避免启动期秒退导致返回陈旧 `PID != 0`、`lastError` 被覆写及误发 `coreExited`。
- **`Client.events` 日志突发挤占关键事件**：按事件类型合并重复通知，由独立协程投递，避免控制端忙于 RPC 时漏掉生命周期或电源事件。

### 2. 系统代理恢复与内核更新状态闭环（高）
- **`WM_ENDSESSION` 阻塞风险**（`cmd/gui/main_windows.go:142-146`、`platform_windows.go:229-251`）：`main_windows.go` 改为先调用 `backend.cancel()` 再调用 `backend.endSession()`，并为 `enableProxy` 内的 `SyncProxyBackup` 设置短超时（2–3s），防止关机时 `endSession()` 阻塞在 `b.proxyMu`。
- **`Restart` 与回滚双失败遗漏恢复代理**（`cmd/gui/core_windows.go:287-296`）：新核启动失败且 `restoreCandidate` 回滚也失败时补调 `b.restoreProxy()`，若恢复失败置 `b.status = "recoveryFailed"`，避免内核已停但系统代理仍指向死端口。
- **残留 `core.previous` 触发二次更新静默降级**（`internal/winservice/install_windows.go:105-140, 216-226`）：写入 `core.pending` 前先对残留 `backup` 执行 `checkNoReparse` + `os.RemoveAll`，清理失败则中止更新；同时在 `removeCore()`（`L244-260`）一并清理 `core.previous`，防止下次服务启动时复活已卸载旧内核。

### 3. 安全边界、双栈归属与跨模块健壮性（中）
- **Named Pipe 完整性级别与客户端令牌校验**（`internal/winservice/pipe_windows.go:18, 58-113`）：`pipeSDDL` 增加 Medium Integrity Label（`S:(ML;;NW;;;ME)`），拦截低完整性沙盒进程；`clientPeer()` 改为 `LockOSThread` + `ImpersonateNamedPipeClient` + `OpenThreadToken` + `RevertToSelf` 直接核验真实令牌的 `TokenIntegrityLevel`、`TokenSessionId` 与 `TokenUser`，消除 `pinnedPID` 无效复查与 PID 复用窗口。
- **禁用 `external_ui_download_url`**（`internal/winservice/config_windows.go:54-62`）：在 `checkConfigPaths` 中拒绝 `experimental.clash_api.external_ui_download_url`，防止非特权客户端诱使 `LocalSystem` 下的 `sing-box` 下载并解压任意远程压缩包至 `%ProgramData%\Sing Man\run\`。
- **客户端超时与服务/监听健壮性**：
  - `internal/winservice/client_windows.go`：请求发出后超时则关闭连接，防止迟到响应被当成下一请求的响应。释放 RPC 锁前收敛取消回调，同时覆盖阻塞写入。
  - `internal/winservice/listener_windows.go:32-40`：`includeDualStack` 为真时无条件合并 IPv4 与 IPv6 监听 PID，修复双栈共存漏检。
  - `internal/winservice/scm_windows.go:47-62`：`StopService()` 同步忽略 `ERROR_SERVICE_CANNOT_ACCEPT_CTRL`，避免服务正处于空闲退出时中断停止/升级/注销。
- **GUI 状态同步、配置更新收敛、安装器与 WebUI**：
  - `cmd/gui/update_windows.go:149-151, 252-271` & `cmd/gui/core_windows.go:349-367`：`removeCore` 若服务已停核但删目录失败同步清 `b.core`；`stopCore` 与 `InstallCore` 在 `restoreProxy()` 失败时进入 `recoveryFailed`。
  - `cmd/gui/backend_windows.go:627-633`：已有档案更新配置且 `Raw` 变更时，按新 `capabilities` 收敛已失效的 `Inbound`/`Mode`/`AllPorts`，避免更新被拒绝且 UI 隐藏开关无法关闭。
  - `cmd/gui/installer.nsi:164-170`：升级备份 `sing-man-service.exe` 补充 20×200ms 重试循环，避免 SCM 刚报停止时遇文件短暂占用误触回滚。
  - `cmd/cli/main.go:496-506` & `cmd/cli/initialize.go:170-181`：WebUI 运行中将管理端口改至当前面板固定端口（如 `9091 → 9092`）时，保留非特权端口检查但跳过前置占口探测，交由服务重启与既有回滚链路验证。

### 4. 低优打磨与遗留清理（低）
- `internal/winservice/scm_windows.go:111-130`：`CreateService` 成功但 `SetServiceObjectSecurity` 失败时回滚删除新建服务。
- `internal/winservice/proxy_windows.go:36` & `service_windows.go:321-325`：`RestoreProxy` 与 `SyncProxyBackup` 拦截空 `snapshot.Owned`。
- `internal/winservice/service_windows.go`：临时运行配置保留到进程退出，下一次控制会话开始前清理残留。
- `internal/winservice/process_windows.go`：超 16 KiB 单行日志保留截断前缀后丢弃续段。控制处理器随每次控制台附加注册，由 `FreeConsole` 重置。
- `cmd/gui/installer.nsi:96-103` & `cmd/gui/core_windows.go:108-132`：`/UPDATE` 下 `EnsureWebView` 失败跳转 `failed` 拉起失败提示；`Retry` 恢复服务连接后同步刷新 `b.coreVersion`。
- `internal/server/http.go:103-107, 155-159`：`acceptsLocalDestination` 与 `PanelHandler` 兼容端口 80 省略 `:80` 的 `Host` 头。
- 清理已废弃代码与补齐 CI 检查：移除 `ui/src/ui/ServiceShell.tsx` / `translations.ts` / `text.ts` 残留的 `permissionPending` 及旧提权文案与 `cmd/gui/uwp_windows.go:207-211` 不可达分支；`.github/scripts/check-windows-install.ps1` 的 `finally` 块补 `try/catch` 防止掩盖主测试失败并增加全用户开始菜单 `Sing Man.lnk` 校验。

### 5. 二轮复审微调项
- **[中] `/S /UPDATE` 前置失败回拉 `--update-failed` 互斥锁竞态**（`cmd/gui/installer.nsi:227-240`）：`EnsureWebView` 或 `--verify-install` 位于 `quit:` 之前，若此时失败跳转 `failed:`，并发退出的旧 `sing-man.exe` 可能仍持有单实例互斥锁导致新拉起的 `--update-failed` 静默退出。在 `failed:` 的 `$Updating == "1"` 分支调用 `--desktop-update-failed` 前先执行 `ExecWait '"$INSTDIR\sing-man-service.exe" --desktop-quit' $0`。
- **[低] 服务修复后 `Retry` 清除陈旧 `error` 状态**（`cmd/gui/backend_windows.go:527-539`）：`Status` 成功后同步将 `b.status = ""`，避免 `startAtLogin()` 留下的 `"error"` 在服务恢复后顶替正常状态。
- **[低] `Connect()` 重试列表补充 `windows.ERROR_NO_DATA`**（`internal/winservice/client_windows.go:64-67`）：覆盖服务端空闲退出关闭管道瞬间 `WriteFrame` 返回 232 错误码的场景。
- **[低] `requestConsoleStop()` 控制台处理器**：每次成功附加控制台后注册处理器，在分离前保持有效。Windows 附加或分离控制台时会重置处理器表。 [Microsoft 文档](https://learn.microsoft.com/windows/console/setconsolectrlhandler)
- **[低] 残留文案与 `httpDestination` 细节**（`ui/src/ui/translations.ts:115, 273-274`、`internal/server/http.go:115-120`）：移除 3 条无引用旧文案（`"Authorize"`、`"TUN and Dual need approval"`、`"About auto connect"`）；`httpDestination` 补充 `port != ""` 及方括号地址 `Is6()` 校验。

---

## 八、Linux CLI 极简交互 TUI（Debian / OpenWrt）

将 Debian / OpenWrt 上无参数运行 `sing-man` 时的编号文本菜单升级为**零新增依赖、参照 WebUI 控件直观展示状态的极简 TUI**，兼顾 OpenWrt 体积与精简 SSH/串口终端兼容性。

### 1. 入口边界与替换策略
- **彻底替换旧编号菜单**：无参数运行 `sing-man` 直接进入唯一 TUI，删除 `cmd/cli/menu.go` 中的旧编号循环，不再维护双套交互菜单。
- **非交互终端行为**：通过 `TCGETS` 检测 `stdin`/`stdout` 是否为 TTY 且 `TERM != "dumb"`；非交互终端（管道、重定向、脚本误调用无参 `sing-man`）直接打印命令行帮助并提示使用子命令。
- **子命令完全不变**：`sing-man status`、`sing-man core restart`、`sing-man init ...` 等所有 CLI 子命令的用法、输出与退出码保持不变，底层与 TUI 共用同一套 `internal/manager` 与平台逻辑。
- **CLI 命令范围**：保留安装和脚本自动化、SSH 运维、诊断与恢复入口。本版保留 `setup` 及其 `--names` 用法，常规初始化使用 `init`。`serve`、`worker`、`boot`、`prepare-uninstall` 和 `apply-update` 继续由服务、安装包和更新任务调用，公开帮助保持隐藏。档案和外观等交互操作沿用 TUI 或 WebUI。

### 2. 技术选型与终端兼容约束
- **复用既有依赖**：保持 `CGO_ENABLED=0` 静态编译，使用 `golang.org/x/sys/unix` 处理终端和信号，以现有版本的 `github.com/rivo/uniseg` 计算显示宽度和字素边界。以相同工具链构建并记录 Debian 和 OpenWrt 安装包的实际体积增量。
- **备用屏与状态安全恢复**：进入 TUI 启用备用屏（`\x1b[?1049h`，类 `htop`/`vim`），退出后恢复原终端历史不刷屏；通过 `defer` 与 `SIGINT`/`SIGTERM` 信号处理确保任何退出路径都恢复原始 `termios`、显示光标、关闭鼠标/粘贴模式并退出备用屏。
- **基础 VT100 / 16 色与尺寸自适应**：仅使用基础 16 色与终端属性（加粗、反显、弱化、绿/红状态点），不依赖真彩色或特殊图标字体；适配 `80×24` 常见终端尺寸，监听 `SIGWINCH` 动态重绘并按显示宽度安全截断长行，防止中文折行错位。

### 3. 界面布局与四个标签页
采用 **「顶部精简状态栏 + 4 标签页切换 + 页内直观控件 + 底部反馈与快捷键栏」** 布局，所有状态与操作留在 TUI 内部完成，无需跳回原始命令行提示：

- **顶部状态栏**：展示品牌与版本、`sing-box` 运行状态及 WebUI 监听状态，下方紧接标签栏 `[1 内核] [2 配置] [3 WebUI] [4 系统]`（支持 `1-4`、`Tab` 与鼠标点击切换）。
- **四个标签页**（完整覆盖现有 CLI 菜单能力，并遵循 WebUI 规则与中英文偏好）：
  1. **`[1 内核]`**：服务操作按钮组（`[ 启动 ] [ 停止 ] [ 重启 ] [ 日志 ]`）、即时开关（`开机自启`、`延迟启动`、`下载加速`、`包含 sing-box 预发行版`）、内核版本行与 `[ 检查更新 ] [ 安装/更新 ] [ 卸载 ]`。
  2. **`[2 配置]`**：配置档案列表（高亮当前选中与启用档案）及操作按钮（`[ 设为当前 ] [ 新建/编辑 ] [ 导入本地 ] [ 更新订阅 ] [ 预览 ] [ 删除 ]`）；下方放置「配置覆盖」总开关（关闭时折叠子项，WebUI 停用时隐藏），展开后提供「代理所有端口」开关（默认关闭）与「日志级别」选项器。
  3. **`[3 WebUI]`**：WebUI 启用/停用开关、当前监听地址/端口与固定面板端口展示、修改监听地址/端口入口、修改与重置 WebUI 凭据入口。
  4. **`[4 系统]`**：语言选项器（`跟随系统 / English / 简体中文`，即时生效）、Sing Man 版本行与程序更新（含预发行通道开关）、故障恢复（`recover-app` / `recover-core`）及卸载 Sing Man（卸载完成后自动退出 TUI）。
- **底部栏**：上方一行展示最近操作反馈（成功/错误/异步任务进度），末行仿 `htop` 展示上下文快捷键提示（如 `↑/↓ 移动  ←/→ 切换  Space/Enter 触发  1-4/Tab 切页  q 退出`）。

### 4. 六类核心极简自研控件与交互
- **`Tabs`**：顶部模块标签页，`1-4`、`Tab` 或鼠标点击切换。
- **`Switch`**：`[● 开启]` / `[  关闭]`，`Space`/`Enter` 或鼠标点击即时翻转并保存。
- **`Select`**：`< 简体中文 >` / `< info >`，`←`/`→` 或鼠标点击循环切换并保存。
- **`Buttons`**：同组横向排布，`←`/`→` 移动焦点，`Enter` 或鼠标点击触发。
- **`List`**：配置档案列表，`↑`/`↓`（及 `k`/`j`）或鼠标选择并支持超出高度自动滚屏。
- **`Modal`（表单 / 确认 / 只读查看器）**：
  - **表单弹窗（`TextInput` / 密码框）**：承载新建/编辑档案、导入文件路径、编辑监听地址/端口（预填当前值）与修改 WebUI 凭据（掩码密码 `••••`）；按 UTF-8 字素处理 `←`/`→`/`Home`/`End`/`Backspace`/`Delete`，启用 **Bracketed Paste（`\x1b[?2004h`）** 防止粘贴长订阅 URL 误触发快捷键，支持超宽文本水平滚动。
  - **确认弹窗**：卸载、删除档案、重置凭据等危险操作弹出确认并明示目标名称，**默认焦点在 `[ 取消 ]`**。
  - **只读查看器（`Pager`）**：内核日志与配置预览在 TUI 内提供可滚动视图（`↑`/`↓`/`PgUp`/`PgDn`/鼠标滚轮，`Esc`/`q` 关闭）。
- **鼠标支持**：启用标准 SGR 鼠标模式（`\x1b[?1000h\x1b[?1006h`），渲染时记录控件命中坐标；不支持鼠标的串口或旧终端自动忽略，纯键盘完整可用。

### 5. 异步非阻塞耗时任务刷新
- 下载/安装/更新内核、更新程序本体、拉取订阅等耗时操作在后台 goroutine 执行，不阻塞主事件循环与窗口重绘。
- 复用 `internal/manager` 既有的任务状态与 `RunDir`（`tmpfs`）下载进度，在底部状态栏或进度弹窗内实时展示百分比（`0–99%`）与阶段（`安装中…` / `已完成` / `失败原因`），任务结束后自动重读并刷新所有控件状态。

### 6. TUI 审计收口项
- **[高] 未闭合 Bracketed Paste 锁死输入**（`cmd/cli/tui_terminal.go:85-99`）：为粘贴态增加无输入超时（1–2s 自动中止/结算），并允许 `Ctrl+C` 或超 `maxTUIInput` 时安全退出粘贴态，防止结束序列丢失导致键盘全部失效。
- **[高] 异步更新失败状态误报与进度遮挡**（`cmd/cli/tui_pages.go:458-469`、`tui.go:141-168`）：在 `collect()` 跟踪 `coreUpdate`/`appUpdate` 状态迁移（`"updating"` → `"installError"`/`"success"`/`"latest"`）更新底部反馈，避免后台失败后回落显示「操作已完成」；后续快照成功时清除快照引发的 `feedbackErr`，且活跃 `"updating"` 进度优先显示不被陈旧错误遮挡。
- **[中] 转义序列解析边界**（`cmd/cli/tui_terminal.go:132-146`）：CSI 参数扫描限定在 `0x20..0x3f`，遇非法字节仅丢弃 `d.buffer[:end]`；消费 OSC/DCS/APC 至 ST（`\x1b\\` 或 `\x07`，带上限），防止非 CSI 序列或 `Alt+<key>` 拆出字符误触 TUI 快捷键。
- **[中] 自启状态与无内核开关对齐**（`cmd/cli/tui_pages.go:69-76, 172-177`）：`state.bootKnown` 保留 `localErr == nil && err == nil` 校验；`core.Version == ""`（未安装内核）时与 WebUI 一致隐藏开机自启与延迟启动开关，避免展示必报错入口。
- **[低] 退出帧、信号与滚动细节**：
  - `cmd/cli/tui_terminal.go:218-241` & `tui.go:165-166`：`screen.collect()` 置 `screen.quit = true` 后立即 `break`，避免多画一帧与空等 50ms。
  - `cmd/cli/tui.go:281-285`：忙碌时按 `q` 同步清 `s.feedbackErr = false`。
  - `cmd/cli/tui_terminal.go:42, 241`：用持续 `signal.Notify` 保护终端恢复至 `defer` 完成；空闲无任务时放宽 `unix.Poll` 超时减少 OpenWrt 唤醒。
  - `cmd/cli/tui_modal.go:74-75, 155-172`：`Pager` 水平滚动按最长行宽封顶；输入框右缘滚动多左移一字素避免光标落在 `"…"` 上。
  - `cmd/cli/tui.go:368-373` & `internal/winservice/process_windows.go:221`：`layoutCells` 补 `len(cells) == 0` 保护；修正 `FreeConsole` 注释。

### 7. TUI 极简排版与视觉对齐（复现 GUI Fluent 卡片 + Catppuccin 风格）
在保持零新增依赖与精简体积的前提下，参照 [UI_DESIGN.md](UI_DESIGN.md) 与 [catppuccin.ts](../ui/src/ui/catppuccin.ts) 将 Sing Man GUI 的设置菜单风格复现至 TUI，并**严格按 `uniseg.StringWidth` 显示宽度排版，保证中文（双宽字符）与英文界面同样整齐美观**：
- **限宽居中容器 + 圆角设置卡片**：宽终端下主内容列限宽约 `76–88` 列并水平居中（呼应 GUI 设置页限宽居中），`80×24` / `60×20` 窄屏自动铺满可用宽度；按功能区块使用细圆角框线（`╭─ 标题 ──╮` / `│ ... │` / `╰──────╯`）组织卡片，彻底消除左上角空荡感与行间粘连。
- **Catppuccin Mocha 强调色 + 自动降级**：读取 `/etc/sing-man/preferences.json` 的 `colorScheme`（`pink` `#f5c2e7` / `mauve` `#cba6f7` / `blue` `#89b4fa`），在 TrueColor 终端（`COLORTERM=truecolor|24bit`）精确渲染 Catppuccin Mocha 强调色及语义绿（`#a6e3a1`）/危险红（`#f38ba8`），在普通 SSH/串口终端自动降级为标准 ANSI 16 色；可在「系统」页同步切换配色方案。
- **清爽页签栏与前缘强调竖条**：顶部左放品牌与版本、右放内核与 WebUI 状态点；下方采用 Fluent 风格清爽页签（选中页签以强调色加粗 + 底部短横线 `━━━━` 标记，保留 `1–4`/`Tab`/鼠标点击切换，告别硬括号与均分大空白）；卡片内当前焦点行左侧使用强调色竖条 `┃` 标记（呼应 GUI 前缘竖条）。
- **卡片内右对齐控件与主次按钮分层**：开关与选项行左侧显示标签，右缘对齐控件。开启态用语义绿色 `● 开启`/`● On`，关闭态用暗灰 `○ 关闭`/`○ Off`。同组同级按钮按最长文案的显示宽度等宽排列，间距 2 格，窄屏换行。每组最多一个强调主操作，次要按钮用中性色，卸载、删除和重置用危险红，禁用按钮用暗灰。
- **克制底栏与反馈行**：抛弃 `htop` 风格的反显按键色块，底部使用柔和单行快捷键提示（`↑↓ 移动 · ←→ 切换 · Space/Enter 确认 · 1-4 页签 · q 退出`）与语义反馈行（绿 `✓` / 红 `✗` / 文本进度条），在 `80×24` 与 `60×20` 中英文环境下均按显示宽度安全截断不折行。

### 8. TUI 二轮审计收口、异步反馈优化与自启默认延迟
- **[高] 卡片纵向滚动裁切**（`cmd/cli/tui_layout.go:233-236`）：记录首个与末个可聚焦行索引；聚焦首项时向上滚至 `0`（跨卡片向上移动时带出当前卡片顶栏），聚焦末项时向下滚至 `len(lines)-1` 露出最后一张卡片的 `╰───╯` 底边框，修复窄屏滚动后顶部卡片标题/内核状态行与底边框永久不可见的问题。
- **[高] TUI 异步操作与表单提交反馈闭环**（`cmd/cli/tui.go:161-217`、`tui_modal.go:41-52`、`tui_pages.go`）：
  - **动态 Spinner 与具象动作文案**：`s.task` 携带明确动作说明（如「正在下载配置…」「正在更新订阅…」「正在检查更新…」「正在重启 sing-box…」），`s.busy` 期间以 ~120ms 驱动轻量 Spinner 动画并在忙碌时弱化页面操作按钮，彻底消除“点击无视觉反馈像卡死”的问题。
  - **表单提交保活、失败不丢输入**：新建/编辑配置、导入本地配置、修改监听地址、修改 WebUI 凭据 4 类表单弹窗在点击 `[ 保存 ]` 后保持打开并进入提交中状态（显示 Spinner、禁止重复提交）；失败时在弹窗内就地展示错误并保留全部已填内容供直接修改重试。
  - **结果同帧回传快照，消除空白闪烁**：`s.task` 在后台执行成功后顺带读取最新 `tuiSnapshot` 随 `tuiResult` 一并回传，关闭弹窗与刷新档案列表/控件状态在同一帧完成，消除「回到配置页先显示“暂无配置”、过一会才刷出新配置」的割裂感。
- **[中] Linux 开机自启默认联动开启启动延迟**：`setCoreBoot` 与 `saveSettings` 共用开启规则。自启从关切到开且没有显式设置延迟时，默认启用延迟。用户可在 TUI 或 WebUI 独立调整延迟。非交互式 `core enable` / `core disable` 继续控制开机自启。
- **[中] `controlString`、`tuiField.window` 与局部 `preferences.json` 边界修复**：
  - `cmd/cli/tui_terminal.go:98-119, 326`：`d.controlString` 增加 `0x03`（`Ctrl+C`）立即脱困与 `maxTUIInput` 字节上限，并移除将裸字节 `0x9c` 视为 ST 的误判（仅认 `\a` 与 `\x1b\\`）。
  - `cmd/cli/tui_modal.go:166-171` & `main_test.go:182-185`：`tuiField.window()` 按右侧首字素宽度计算滚动条件（`caret+rightWidth > width && caret+firstRight >= width`），避免双宽中文/Emoji 下光标落在 `"…"` 上并收紧测试断言。
  - `cmd/cli/preferences.go:25-31`：`readPreferences()` 先加载 `shared.DefaultPreferences` 再叠加 `preferences.json`，修复局部配置文件缺少 `colorScheme` 时渲染蓝色却显示「粉色」的问题。
- **[低] 切页保持当前档案选中**：`cmd/cli/tui.go:223-226, 244-266` 切入「配置」页时初始化聚焦到 `s.profile` 对应行，避免 `clampFocus` 将活跃档案选中态重置为列表第 1 项。

### 9. TUI 三轮复审微调项
- **[中] TUI 自启关闭态隐藏启动延迟开关**（`cmd/cli/tui_pages.go:215-217`）：与 WebUI（`ui/src/ui/ApplicationSettings.tsx:39-44`）对齐，在 `!s.state.boot` 时隐藏 `Startup delay` 行，避免自启关闭态手动关掉延迟后开启自启又被后端 `startupDelayForChange` 覆写为 `true` 的预期冲突。
- **[低] `preferences.json` 显式空串兜底**（`cmd/cli/preferences.go:24-36`）：反序列化到临时结构体后仅用非空字段覆盖 `DefaultPreferences`，防止旧/手工文件中的 `""` 覆写默认配色或主题。
- **[低] Spinner 唤醒条件与测试补全**（`cmd/cli/tui_terminal.go:304, 332`、`internal/manager/manager_test.go:40-61`）：120ms Spinner 唤醒补充 `screen.spinnerX != 0` 条件；`TestStartupDelayDefaultsOnlyWhenEnabling` 补充非零 `State` 与关闭自启回归用例。

---

## 九、验收标准

| 范围 | 验收项 |
| :--- | :--- |
| **自动化测试** | Go 单元测试与 `-race` 覆盖 Named Pipe 协议编解码、服务状态机（空闲超时退出、GUI 进程句柄断开回收）、受保护目录 ACL/防重解析点校验、内核包 SHA-256 独立复验与回滚、`WM_ENDSESSION` 与 `HKEY_USERS\<SID>` 代理恢复逻辑；`pnpm test` 覆盖共享契约与前端交互。 |
| **Windows 物理机（免 UAC 与生命周期）** | 验证提权安装器自动注册服务并在收尾**降权启动普通权限 GUI**（任务管理器/令牌核验为 Medium IL）；验证首次及后续切换 Proxy/TUN/Dual、启停、重启、开机自连 TUN **全程零 UAC**；验证 GUI 未连接时服务未运行（0 进程）、停止内核 10–15s 后服务自动退出、退出 GUI 后后台 0 进程、任务管理器强杀 GUI 后服务秒级回收 `sing-box` 并恢复代理退出。 |
| **笔记本续航与电源** | 验证服务运行期间空闲 CPU 接近 `0.00%`、私有工作集 `≤ 10 MB`、无周期性唤醒；验证合盖休眠与唤醒后 TUN/连接状态恢复正常。 |
| **关机代理恢复（三层兜底）** | 验证在系统代理、TUN 与组合模式下，**保持开启系统代理不退出程序直接重启/关机**，再次开机登录前/自启运行前注册表 `ProxyEnable` 已恢复，无断网窗口；验证强杀 GUI 后服务自动恢复 `HKEY_USERS\<SID>` 代理。 |
| **安全、误报与卸载清理** | 验证普通用户无法修改 `%ProgramFiles%\Sing Man\` 与 `%ProgramData%\Sing Man\` 下的程序与内核文件、无法跨远程连接 Named Pipe、服务拒绝任意路径/篡改包；核查安装/卸载全程无 `powershell.exe`/`cmd.exe`/`sc.exe` 子进程并实测 Windows Defender 无误报；验证交互与静默卸载后服务已注销、`%ProgramFiles%\Sing Man` / `%ProgramData%\Sing Man` / `%LOCALAPPDATA%\Sing Man` 与注册表零残留。 |
| **Linux 回归与发版** | 确认共享 `ui/` 与 `internal/` 变更未破坏 Debian / OpenWrt 构建、WebUI 与 CLI 子命令回归；验证 WebUI 重启后面板转发端口保持固定、无需重新点击面板连接按钮；验证 Linux TUI 在 `cmd/cli/main_test.go` 按键驱动测试及 Debian/OpenWrt SSH 实机终端下（含 `80×24`、中文对齐、备用屏退出恢复、键盘与 SGR 鼠标、表单粘贴、日志查看、异步进度与非 TTY 帮助提示）全部正常；验证 Windows 导入支持入站覆盖的配置时自动开启「覆盖入站」与「IPv6」且「代理所有端口」保持默认关闭；按 [发布规范](DEVELOPMENT.md#发布) 完成版本、变更日志、签名与可编辑 Release 草稿验收。 |
