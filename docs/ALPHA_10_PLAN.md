# Alpha 10 开发方案

目标版本为 `0.1.0-alpha.10`。本阶段以 **Windows GUI 系统级内核服务化（方案 A：提权安装器自动注册按需内核服务 + Windows 统一单路径托管）** 为核心主题：将 Windows 端从“整进程提权运行”重构为“**始终普通权限的 GUI + 极简单职责特权内核服务**”，安装即用，日常切换模式、启用 TUN/组合模式、重启与开机自连**全程零 UAC 弹窗**；同时通过**按需启动、严格绑定 GUI 生命周期、零轮询事件驱动**保证笔记本续航与零后台负担，建立**三层系统代理关机/崩溃恢复机制**，并修复 Alpha 9 实测发现的体验问题。沿用现有仓库结构、共享 `ui/` 契约及发版流程。 [开发规范](DEVELOPMENT.md) · [开发进度](ALPHA_10_PROGRESS.md) · [Alpha 9 基线](ALPHA_9_PLAN.md) · [界面规范](UI_DESIGN.md)

## 实施优先级

按架构依赖与风险分为五个阶段执行，每阶段完成后同步更新 [Alpha 10 开发进度台账](ALPHA_10_PROGRESS.md)：

1. **P0 关机代理主动恢复、Alpha 9 实测问题修复与架构基础**：先落地 GUI `WM_ENDSESSION` 关机代理恢复（第一层兜底）与两项 Alpha 9 实测修复（WebUI 面板固定端口、GUI 入站/IPv6 覆盖默认开启），并确立 Windows 内核服务目录 ACL、Named Pipe 协议与状态机契约。
2. **P1 极简特权内核服务实现**：实现单职责 `sing-man-service`（SCM 按需托管、Job Object 监管 `sing-box`、GUI 进程句柄/管道断开秒级回收、电源休眠事件响应、`PRESHUTDOWN` 代理恢复、受保护目录内核安全安装及原生 Win32 API 服务注册/注销）。
3. **P2 普通权限 GUI 统一接入内核服务**：改造 `cmd/gui` 统一经由内核服务管理 `sing-box`，彻底移除整进程提权重启与本地直启双路径，实现跨权限 Dashboard 监听归属校验与日志/更新同步，并保持 UWP 豁免独立按需提权。
4. **P3 提权安装器闭环与共享契约对齐**：改造 NSIS 为管理员安装器（`RequestExecutionLevel admin`），安装至 `%ProgramFiles%\Sing Man\`、调用原生 Win32 API 自动注册按需服务、收尾降权启动普通权限 GUI；同步卸载/升级链路与 `ui/` 服务状态提示（如服务异常或缺失时的明确诊断反馈）。
5. **P4 实机验收与发版收口**：完成 Windows 物理机（含笔记本休眠唤醒、关机重启、Defender 启发式核查、免 UAC 全流程、崩溃强杀、卸载重装）及 Linux 回归验收，核对签名与发布草稿。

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
  - 运行期服务进程常驻内存目标 **≤ 10 MB**、空闲 CPU **0.00%**、定时器唤醒 **0 次/秒**。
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

---

## 八、验收标准

| 范围 | 验收项 |
| :--- | :--- |
| **自动化测试** | Go 单元测试与 `-race` 覆盖 Named Pipe 协议编解码、服务状态机（空闲超时退出、GUI 进程句柄断开回收）、受保护目录 ACL/防重解析点校验、内核包 SHA-256 独立复验与回滚、`WM_ENDSESSION` 与 `HKEY_USERS\<SID>` 代理恢复逻辑；`pnpm test` 覆盖共享契约与前端交互。 |
| **Windows 物理机（免 UAC 与生命周期）** | 验证提权安装器自动注册服务并在收尾**降权启动普通权限 GUI**（任务管理器/令牌核验为 Medium IL）；验证首次及后续切换 Proxy/TUN/Dual、启停、重启、开机自连 TUN **全程零 UAC**；验证 GUI 未连接时服务未运行（0 进程）、停止内核 10–15s 后服务自动退出、退出 GUI 后后台 0 进程、任务管理器强杀 GUI 后服务秒级回收 `sing-box` 并恢复代理退出。 |
| **笔记本续航与电源** | 验证服务运行期间空闲 CPU 接近 `0.00%`、内存 `≤ 10 MB`、无周期性唤醒；验证合盖休眠与唤醒后 TUN/连接状态恢复正常。 |
| **关机代理恢复（三层兜底）** | 验证在系统代理、TUN 与组合模式下，**保持开启系统代理不退出程序直接重启/关机**，再次开机登录前/自启运行前注册表 `ProxyEnable` 已恢复，无断网窗口；验证强杀 GUI 后服务自动恢复 `HKEY_USERS\<SID>` 代理。 |
| **安全、误报与卸载清理** | 验证普通用户无法修改 `%ProgramFiles%\Sing Man\` 与 `%ProgramData%\Sing Man\` 下的程序与内核文件、无法跨远程连接 Named Pipe、服务拒绝任意路径/篡改包；核查安装/卸载全程无 `powershell.exe`/`cmd.exe`/`sc.exe` 子进程并实测 Windows Defender 无误报；验证交互与静默卸载后服务已注销、`%ProgramFiles%\Sing Man` / `%ProgramData%\Sing Man` / `%LOCALAPPDATA%\Sing Man` 与注册表零残留。 |
| **Linux 回归与发版** | 确认共享 `ui/` 与 `internal/` 变更未破坏 Debian / OpenWrt 构建、WebUI 与 CLI 回归；验证 WebUI 重启后面板转发端口保持固定、无需重新点击面板连接按钮；验证 Windows 导入支持入站覆盖的配置时自动开启「覆盖入站」与「IPv6」且「代理所有端口」保持默认关闭；按 [发布规范](DEVELOPMENT.md#发布) 完成版本、变更日志、签名与可编辑 Release 草稿验收。 |
