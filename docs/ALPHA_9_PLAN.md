# Alpha 9 开发方案

目标版本为 `0.1.0-alpha.9`。本阶段聚焦于 Windows GUI、Linux CLI/WebUI 与安装器的安全加固、缺陷修复、性能优化和交互一致性。沿用现有目录与发版规范，按干净首装和旧版完整卸载后重装验收。 [开发规范](DEVELOPMENT.md) · [开发进度](ALPHA_9_PROGRESS.md) · [Alpha 8 基线](ALPHA_8_PLAN.md) · [界面规范](UI_DESIGN.md)

## 实施优先级

按风险与收益分为五个阶段执行，每阶段完成后同步更新 [Alpha 9 开发进度台账](ALPHA_9_PROGRESS.md)：

1. **P0 安全加固**：补齐内核下载信任链、Dashboard 代理隔离与路径校验、会话密钥校验、订阅 SSRF 拦截与登录防 DoS。
2. **P1 核心缺陷修复**：修复 Windows 提权 IPC/安装器 `/D=`/托盘通知/代理恢复、Linux 无内核覆盖与安装器升级重启、前端 Toast 丢失与弹窗焦点回归。
3. **P2 性能优化**：消除 Dashboard 代理与 Debian/Windows 状态轮询的重复子进程/表遍历/JSON 解析与连接重建，优化前端重渲染与日志过滤。
4. **P3 交互与 UI 打磨**：补齐网页品牌 Favicon、统一版本更新状态展示至右侧按钮、统一破坏性弹窗与按钮顺序、补齐 UWP 搜索与 Dashboard 加载兜底。
5. **P4 WebUI 鉴权体验改造与二轮复审收口**：重构 WebUI 首次登录设置账号密码与 30 天滑动会话，并修复二轮代码复审发现的高/中/低优缺陷。
6. **P5 卸载清理加固、OpenWrt 接管自启修复与三轮复审收口**：修复三平台卸载阻塞与附属文件/服务/代理残留、修复 OpenWrt 接管既有 `sing-box` 无法开启自启与延迟启动，并收口前端 Mica 遮挡、重复 Tooltip 与设密页体验细节。

---

## 一、安全加固（P0）

### 1. 内核下载信任链与安装包校验

本项暂缓，保留现有内核下载路径，先推进其他修复。 [开发进度](ALPHA_9_PROGRESS.md)

- **现状问题**：`internal/corefetch/release.go` 默认开启加速时，GitHub Release 元数据（含 `asset.Digest`）与安装包附件均经由 `gh-proxy.org` 获取；Linux 侧 `internal/manager/core_update.go` 随后以 root 执行 `apk add --allow-untrusted` 或 `apt-get install <local.deb>`，若中转节点被劫持可同时伪造摘要与安装包。
- **方案要求**：
  - Windows、Debian 和 OpenWrt 继续共用 `internal/corefetch`。拟直连 GitHub API 获取 SagerNet 官方 Release 元数据并绑定版本、平台、架构、文件名、大小和 SHA-256。下载加速维持单开关且默认开启，用于附件传输。可信元数据不可达、缺少摘要或校验失败时停止安装并说明失败步骤，保留现有内核和恢复材料。
  - 先核对稳定版和预发行在三平台上的官方附件覆盖，以及 OpenWrt 设备直连 GitHub API 的可达性。若考虑上游签名作为替代信任来源，先确认三平台附件覆盖、可信公钥分发及轮换方式，再纳入篡改拒绝测试。

### 2. Dashboard 代理路径校验与同源沙箱隔离
- **现状问题**：
  - `internal/dashboard/dashboard.go` 的 `AllowedPath` 直接使用 `strings.HasPrefix`，未规范化或拒绝 `..` 路径段；Windows 侧 `cmd/gui/dashboard_windows.go` 直接挂载在 `http.Server` 上，可通过 `PUT /proxies/../configs` 等路径穿越绕过方法/前缀限制。
  - CLI WebUI（`internal/server/http.go`）将 `/dashboard/` 与 `/ui/` 代理在与 `/api/v1/` 相同的源下，前端 `ui/src/ui/ServiceShell.tsx` 中 `iframe` 同时设置 `allow-scripts allow-same-origin`，导致同源沙箱失效，第三方面板脚本可访问 `window.parent` 并携带会话 Cookie 调用 `/api/v1/commands`。
- **方案要求**：
  - 在 `AllowedPath` 与 `dashboard.Proxy` 的 `Rewrite` 钩子中拒绝非 clean 路径，显式拦截 `..` 段及原始路径中的 `%2e` / `%2f`。
  - CLI WebUI 先验证独立源方案与现有 HTTP/LAN 部署的兼容性，覆盖主机名、IPv4、IPv6，及原生 Dashboard、Clash 页面、实时连接和浏览器打开。端口差异本身无法隔离 Cookie。管理会话与面板凭据需各自限定用途和作用域，代理响应的重定向、Cookie 与跨源头也纳入检查。用实际浏览器验收面板和管理接口之间的权限边界。
  - `internal/server/http.go` 的 `Web.dashboard` 从已废弃的 `Director` 迁移至 `Rewrite`，显式清除 `Cookie`、`Authorization` 与不可信的 `X-Forwarded-*` 头；同步补齐 `/providers` 精确路由与 WebSocket `Origin` 大小写不敏感比对。
  - Windows 侧 `cmd/gui/dashboard_windows.go` 的连接入口使用一次性短期凭据换取独立的 `HttpOnly` 面板会话。凭据按每次打开签发，随内核会话变化失效。验证 Wails 内嵌窗口重复打开与外部浏览器分别授权。

### 3. 会话认证、SSRF 与限流加固
- **会话密钥校验**。`Site.authorized` 拒绝短于 32 字节的密钥。WebUI 启动时校验 `host.json` 的会话密钥、盐和哈希长度，按当前生成格式验收。保留 SSH 密码重置和重启恢复入口，验证重置后旧会话失效。统一带端口与无端口的 IPv6 Host 解析。
- **订阅地址策略**。参考 IANA 特殊用途地址登记表，预编译项目拒绝的地址段并记录策略依据。保留管理员逐主机授权私有订阅的能力。验收默认拒绝、授权生效、每次重定向重新判断、IPv4 映射 IPv6 与解析后按审核过的 IP 建连。
- **登录限流防 DoS**。对 IPv6 按 `/64` 聚合，同时保留设备级密码计算并发预算。单独验证来源配额、表容量、短时拥塞恢复和正常登录，确保低内存 OpenWrt 上的资源使用有界。
- **权限与边界细节**：
  - `internal/store/store.go`：`write()` 先在 `0600` 权限下完成 `Write` 与 `Sync`，再执行 `Chown`/`Chmod` 与 `Rename`，并用 `committed` 标志保护 `defer os.Remove`；`Replace()` 对 `info.Sys().(*syscall.Stat_t)` 使用安全断言。
  - `internal/server/socket.go`：`WorkerListener` 校验 `uid >= 0 && gid >= 0`。
  - `shell/build.sh` & `shell/common/release.sh` & `shell/installer/main.sh`：`curl` 按资产类型增加 `--max-filesize` 限制（元数据 2M、清单/签名 4K、安装包 64M）；执行 `apt-get`/`apk`/`sing-man` 时使用 `umask 022`，仅对临时目录与凭据保持 `umask 077`。
  - `ui/src/ui/changelog.ts`：生成的 `<a>` 标签直接附带 `target="_blank" rel="noopener noreferrer"`，防止中键/右键打开绕过 `onClick`。

---

## 二、核心缺陷修复（P1）

### 1. Windows GUI 与 NSIS 安装器
- **提权单实例互斥锁与 IPC 权限**（`cmd/gui/main_windows.go`、`cmd/gui/platform_windows.go`）：为 `CreateMutex` / `CreateEvent` 传入显式 `SECURITY_ATTRIBUTES`（当前用户 SID 权限 + Medium-IL SACL `S:(ML;;NW;;;ME)`），确保 TUN/Mixed 管理员运行时，普通权限快捷方式唤起窗口、NSIS `--request-quit` 与 `--prepare-uninstall` 均可正常通信。
- **NSIS `/D=` 更新路径修复**（`cmd/gui/installer.nsi`）。保留普通安装的固定目录及现有 CI 断言。升级模式验证目标对应现有 Sing Man 安装后原位替换，覆盖含空格路径、无效目标、设置保留和更新后启动。按该行为扩展 `.github/scripts/check-windows-install.ps1`。
- **托盘与提权启动同步通知前端**（`cmd/gui/main_windows.go`、`cmd/gui/backend_windows.go`）：`trayAction` 无论成功或失败均调用 `backend.notify()`；提权自动启动 `Execute(start)` 捕获错误写入 `trayError` 并触发 `notify()`。
- **内核停止超时兜底恢复系统代理**（`cmd/gui/core_windows.go`）：`stopCore()` 超时时仍执行强杀与 `b.restoreProxy()`，杜绝系统代理指向失效本地端口。
- **提权与内核切换健壮性**：
  - `coreAction()` 的提权交接同时处理停核失败、用户取消 UAC 和提权实例未就绪。验收取消后原实例可继续操作，并明确运行中内核和系统代理的恢复行为。
  - `activateCore()`（`cmd/gui/update_windows.go`）使用唯一备份目录名，并依据 `os.Stat(current)` 而非 `previous != ""` 决定是否移走旧目录。
  - `newBackend()` 启动时清理遗留的 `update-*` 临时更新目录（忽略锁定文件）。
  - `collectLogs()` 改用 `bufio.Reader.ReadLine()`（丢弃超长行续段），防止单行日志超 256 KiB 导致子进程管道阻塞死锁。
  - 更新下载使用独立锁，仅在切换激活阶段持有 `b.action`；`restoreCore()` 与 `versionAt()` 透传 `b.context` 以响应退出取消。
  - 次要修复：运行中但 `mode == ""` 时托盘不显示停止图标（`main_windows.go`）；`SetWindowTheme` 将 Win10/Win11 21H2 不支持 Mica（属性 38）视为非致命（`platform_windows.go`）；`saveProfile` 收紧第 3 分支条件为 `profile.Address == "" && input.Content == ""`（`backend_windows.go`）；端口冲突检测补齐 `:9090` 无主机写法与 IPv6 `::` 双栈冲突（`core_windows.go`、`platform_windows.go`）；`SetUWPExemptions` 通过临时文件或分批传递 SID 避免 `ShellExecuteExW` 命令行超限（`uwp_windows.go`）。

### 2. 共享后端与 Linux CLI / 安装器
- **无内核状态下的配置覆盖与 WebUI 切换**（`internal/manager/configuration.go`、`cmd/cli/initialize.go`）：`applyOverridesLocked()` 在 `core.Version == ""` 时保存偏好并直接返回，避免调用不存在的 `/usr/bin/sing-box` 报错。
- **安装脚本事务检查与升级重启**（`shell/installer/main.sh`）。在现有设备锁内核对 `manager.CheckMaintenance()` 对应的待恢复事务和 `updating` 状态，正常历史记录允许升级。沿用 Go 的服务管理入口，在已有且启用 WebUI 的设备升级后检查新版本及服务健康。首装与纯 CLI 模式分别验收。
- **应用下载与镜像参数修复**（`internal/apprelease/release.go`）：取消 `http.Client.Timeout = 70s` 全程硬截断，改用 Transport 超时 + 5 分钟上下文超时；校验失败时删除未验证文件；`releaseBase` 对 `mirror` 做 `validUpdateMirror` 校验并在 `expected == ""` 时一致生效。
- **JSON 与边界条件修复**：
  - `internal/configuration/inbounds.go`、`ports.go`：用 `json.Unmarshal` 解析字符串字段，替代原始字节比对（修复 `\u0074un` 等合法转义漏判）。
  - `internal/dashboard/dashboard.go`、`internal/configuration/dashboard.go`：将 `"dashboard": null` 视为未配置。
  - HTTP 请求体超限统一返回 `413`，覆盖 WebUI 登录、转发至 worker 时的读取错误和 worker 自身解码上限。验证边界值及超限时无写入。
  - `internal/dashboard/dashboard.go`：检查 `http.NewRequestWithContext` 错误；使用 `netip.Addr.IsUnspecified()` 规范化 `::0` 等非标准通配地址（同步修复 `inbounds.go`）。
  - `internal/manager/configuration.go`：新建档案回滚时 `cache.Raw == nil` 删除对应缓存文件，避免残留 `{}`。
  - `internal/manager/app_update.go`：`appPackageVersion` 解压前先 `os.RemoveAll` 清理旧 `recovery` 目录。
  - `internal/platform/openwrt/openwrt.go`：`Require()` 改为逐行解析 `/etc/os-release`。
  - `cmd/cli/main.go` & `internal/manager/updates.go`：`setup` 补调 `CheckMaintenance()`；`RunUpdate` 获锁后立即 `break` 且未获锁时不改写 `update-<target>.json`。
  - `internal/manager/core_update.go`：`UninstallCore` 成功后清理 `core-current.<ext>` 并重置 `update-core.json` 为 `idle`，同时避免 WebUI `removeCore` 被 80s 同步超时截断。
  - `cmd/cli/menu.go` & `cmd/cli/initialize.go` & `internal/platform/`：`kernelMenu` 查询真实系统自启状态；`init --webui=false --bind` 保留显式传入的 `bind`；`platform.Logs` 截断后对齐换行边界且空日志返回 `nil`。

### 3. 共享前端与 WebUI 宿主
- **Toast 自动消失后后续通知失效**（`ui/src/ui/ServiceShell.tsx`）：`ServiceNotification` 始终绑定 `onStatusChange`（不再以 `timeout !== undefined` 为前提），在 `dismissed` 时清理 `id.current` 并调用 `onDismiss`。
- **弹窗退场动画与焦点回归**（`ui/src/ui/ServiceHostWindow.tsx`、`ui/src/ui/LoopbackSettings.tsx`）：`confirmClose`、`confirmRemoveCore`、`LoopbackDialog` 改为常驻挂载并切换 `open` 属性，确保退场动效与焦点返回触发器生效。
- **日志清空与复制状态**（`ui/src/ui/ServiceHostWindow.tsx`、`ui/src/ui/ApplicationLogs.tsx`）：清空日志改为按索引/高水位标记并同步清除 `lastError`；`copiedLogs` 在 2 秒后或日志更新时自动复位。
- **其余前端缺陷**：
  - `ui/src/ui/LoopbackSettings.tsx`：保存失败时不调用 `reload()` 清空未保存勾选；`reload()` 清除 `saveFailed`。
  - `ui/src/ui/ServiceHostWindow.tsx`：`InboundOverrideSettings` 补全 `disabled={busy || installing}`；打开只读/未修改配置弹窗时允许窗口关闭按钮正常关闭或触发放弃确认。
  - `ui/src/ui/ConfigurationContent.tsx`：本地文件预览增加与 `ProfileConfiguration.tsx` 一致的 4 MiB 大小限制。
  - `cmd/cli/frontend/src/main.tsx`：`refreshIdentity` 增加并发请求取消/序号保护，输入密码时清除错误，连接失败时展示说明文案，提交期间禁用输入框并显示加载态。
  - `ui/src/ui/useAppearance.ts`：首读失败时允许重试或回退默认值保存，不永久锁定外观设置。

---

## 三、性能优化（P2）

### 后端与系统层
- **Dashboard 代理复用与验证成本**（`internal/dashboard/dashboard.go`、`internal/manager/dashboard.go`、`cmd/gui/dashboard_windows.go`）。完成 P0 后测量请求延迟、子进程和监听归属查询次数。连接池按已核验的内核会话和端点复用，切换或停机时关闭旧连接。只有实测需要且能保证归属校验时才引入缓存。验收重启、端口重绑、进程或配置切换后的行为。
- **Debian 状态读取合并**（`internal/platform/platform.go`）：将 `platform.Read` 中 4 次重复 `systemctl show --property=LoadState` 与相关属性查询合并为单次调用。
- **Windows `Snapshot()` 降锁减算**（`cmd/gui/backend_windows.go`）：在档案加载/保存时缓存配置覆盖能力标志，避免每次快照和 1% 下载进度回调都在 `b.mu` 锁内执行 5 遍 JSON 解析与注册表读取；将磁盘 `fsync` 与注册表写移出 `b.mu`。
- **资源与轮询收敛**：
  - `internal/configuration/ports.go`：限制 `portBranchCount` 递归深度或单次解码规则树，消除大配置 $O(D \cdot N)$ 解析开销。
  - `internal/apprelease/release.go`：下载过程用 `io.MultiWriter` 边写边算 SHA-256，消除 64 MiB 二次读盘。
  - `internal/manager/core_update.go`：`backupExecutable` 与 `nativeRollbackPackage` 改用 `io.Copy` 流式拷贝，避免 OpenWrt 小内存 OOM。
  - `cmd/gui/dashboard_windows.go` & `internal/dashboard/dashboard.go`：Dashboard 就绪后将 2s 探活降频（如 15–30s），且 `Probe` 关闭响应前 drain body 以复用连接。
  - `cmd/gui/platform_windows.go`：`monitorWindow` 使用 `stopEvent` + `INFINITE` 替代 500ms 轮询。
  - `internal/manager/manager.go` / `configuration.go` / `profiles.go`：将只读网络拉取移出全局非阻塞 `Lock()`，提交阶段再持锁复核。

### 前端层
- **消除 Windows 窗口唤醒双倍 IPC 读取**（`cmd/gui/frontend/src/main.tsx`）：移除 `subscribe` 中重复注册的 `visibilitychange` 监听（`useHost.ts` 已统一处理）。
- **隔离 30 秒相对时间定时器**（`ui/src/ui/ProfileConfiguration.tsx`、`ui/src/ui/ServiceHostWindow.tsx`）：将 `setInterval` 下沉到 `ProfileUpdateButton` 内部并在 `document.hidden` 时暂停，避免整棵 `ServiceHostWindow` 树每 30 秒重渲染。
- **日志与列表渲染优化**：`logLines`/`logText` 使用 `useMemo`；`LoopbackSettings` 列表排序使用 `useMemo`；`ServiceShell` 的 `ResizeObserver` 通过 ref 保持单一实例；`LanguageProvider` 与 `useAppearance` memo 化回调与 Context 值。

---

## 四、交互与 UI 设计优化（P3）

### 1. 网页补齐品牌 Logo Favicon（新增重点）
- **现状问题**：
  - `cmd/cli/frontend/index.html:8` 的 `<link rel="icon" type="image/svg+xml" href="../../ui/src/assets/sing-man.svg">` 路径层级错误（缺少一级 `../`，实际指向不存在的 `cmd/ui/...`），构建产物中无有效 Favicon，浏览器标签页无图标。
  - `cmd/gui/frontend/index.html` 未声明 `<link rel="icon">`。
- **方案要求**：
  - 统一复用仓库品牌 SVG 原稿 `ui/src/assets/sing-man.svg`（遵守原稿不删改规则），确保 Vite 构建时将其正确打包/内联至 `cmd/cli/assets/dist` 与 `cmd/gui` 产物中。
  - 同步检查 `ui/index.html`、`cmd/cli/frontend/index.html`、`cmd/gui/frontend/index.html`。预览页保留现有有效引用，三宿主都验证最终 HTML 和资源。文件引用须可加载，内联资源须可解码。

### 2. 更新状态统一由右侧按钮呈现，移除左侧重复副标题（新增重点）
- **现状问题**：
  - `ui/src/ui/UpdateAction.tsx` 的 `VersionRow` 在左侧 `.version-details` 下方保留了状态文本 `<span>`，在部分状态（如更新完成 `success`、检查结果/异常提示或 `version-announcement` 样式未完全隔离的场景）会作为左侧标题下的副标题显示，与右侧按钮状态产生视觉重复。
- **方案要求**：
  - **视觉展示单一来源**：内核与程序本体的所有更新状态（检查中、已是最新、发现新版本、下载/安装进度、已更新、检查失败/更新失败重试）统一通过**右侧按钮 / 进度控件**表达，左侧区域仅保留「标签 + 当前版本号」，不再渲染更新状态的可见副标题。
  - 保留必要的无障碍屏幕阅读器状态播报（确保 `.version-details` 具备 `position: relative` 且 `.version-announcement` 始终仅对读屏器可见，不占用视觉布局）；无更新能力时的 `unavailableReason`（如缺少发布公钥）按需保留说明。
  - 同步更新 `docs/UI_DESIGN.md` 与前端单测，覆盖 `idle` / `checking` / `latest` / `available` / `updating` / `success` / `checkError` / `installError` 全状态展示断言。

### 3. 对照 `docs/UI_DESIGN.md` 的一致性与易用性优化
- **破坏性弹窗规范**（`ui/src/ui/ServiceHostWindow.tsx`、`ui/src/ui/ProfileConfiguration.tsx`）：抽离共享危险色按钮样式用于“删除档案”和“卸载 sing-box”；破坏性确认弹窗打开时默认聚焦“取消”按钮。
- **顶栏图标按钮提示统一**（`ui/src/ui/ServiceShell.tsx`）：将“控制面板”“设置”“更多操作”按钮从原生 `title` 统一为共享 `IconButton` / Fluent `<Tooltip>`。
- **弹窗底部按钮顺序统一**（`LoopbackSettings.tsx`、`UpdateAction.tsx`、`ServiceHostWindow.tsx`、`ProfileConfiguration.tsx`）：全站统一 `ProductDialog` 底部主次按钮排布顺序。
- **Dashboard 加载失败兜底**（`ui/src/ui/ServiceShell.tsx`）。基于宿主探活与加载超时提供重试，浏览器入口沿用宿主声明的能力。浏览器可能在错误页也触发 iframe `load`，需验证代理失败、超时和重新打开。
- **UWP 回环列表搜索与批量操作**（`ui/src/ui/LoopbackSettings.tsx`）：利用已有 `translations.ts` 文案（`Selected`/`All`/`None`），增加搜索过滤框与全选/全不选操作。
- **表单校验、无障碍与窄屏适配**：
  - `ProfileConfiguration.tsx` 将校验错误绑定到对应 `<Field validationState="error" validationMessage={...}>` 并聚焦首个错误字段。
  - `UpdateAction.tsx` 为 `.update-release-notes` 补充 `role="region"` 与 `aria-label`。
  - `ui/src/styles.css` 将 `.full-log-content` 固定 `400px` 改为 `clamp(160px, calc(100dvh - 240px), 640px)` 或 flex 自适应。

---

## 五、WebUI 鉴权与登录体验改造（P4）

目标是在不降低 HTTP/LAN 场景安全基线的前提下，消除高熵随机密码带来的使用摩擦，使 WebUI 登录与 CLI 运维流程更顺手。

### 1. 首次登录设置账号与密码（取消后端自动生成高熵密码）
- **初始化状态模型**（`internal/server/auth.go`、`cmd/cli/main.go`、`cmd/cli/initialize.go`）：
  - CLI 启用 WebUI 初始化时，不再由后端自动生成和打印 24 字节高熵随机密码；`host.json` 写入监听配置与随机 `SessionKey`（≥32 字节），账号与密码哈希留空，标记为「待首次设置凭据」。
  - 未完成凭据设置期间，管理操作和面板代理均拒绝访问。浏览器可以加载静态页面、查询身份状态并提交首次设置。健康检查继续供服务管理使用。
- **首次设置接口与页面**（`internal/server/http.go`、`cmd/cli/frontend/src/main.tsx`、`client.ts`）：
  - 首次打开 WebUI 时，前端根据 `setupRequired: true` 直接展示「设置管理员账号与密码」界面（用户名 + 密码 + 确认密码 + 「记住此设备（30 天）」开关）。
  - 用户名需非空且做基本规范校验（如去首尾空白、合理长度与可见字符约束）；密码沿用现有最短 4 个 Unicode 码点规则，加盐 PBKDF2-HMAC-SHA256 存储。
  - 首次设置直接在浏览器完成，只需填写账号和密码。请求受 `Host`、`Origin`、请求体上限及限流约束，设备写锁内复核当前凭据状态并原子写入一次。成功后签发会话，后续设置请求返回 `409 Conflict`。初始化之前，能直连 WebUI 的客户端都可以提交首次设置，因此应从可信管理网络访问。
- **登录表单与密码管理器适配**（`cmd/cli/frontend/src/main.tsx`、`internal/server/auth.go`）：
  - 日常登录改为「账号 + 密码」双字段表单，标准配置 `autocomplete="username"`、`autocomplete="current-password"`（首次设置/改密为 `autocomplete="new-password"`），原生兼容浏览器及系统密码管理器自动填充。
  - 后端登录校验同时验证账号与密码，保持常量时间比较与统一失败响应，避免通过错误文案或耗时枚举用户名。

### 2. 「记住此设备（30 天）」与滑动续期
- **会话策略**（`internal/server/auth.go`、`internal/server/http.go`）：
  - 登录与首次设置页提供「记住此设备（30 天）」复选框（默认勾选）。
  - **勾选时**：签发 30 天有效期的持久化 `HttpOnly`、`SameSite=Strict` 会话 Cookie。距上次签发超过 24 小时后，成功的主动管理操作重新签发 30 天会话。读取接口和后台检查跳过续期。
  - **未勾选时**：签发短期会话（12 小时过期，不设置长久 `Max-Age` 或仅短期有效），不延长至 30 天。
  - 任何密码修改、凭据重置或恢复操作均轮换 `SessionKey`，使所有已签发的长期与短期会话立即失效。
- **WebUI 内账号安全**：在应用设置的会话项退出登录，清除当前浏览器 Cookie。通过设备 CLI 改密或重置凭据，立即让所有旧会话失效。

### 3. CLI 初始化、WebUI 管理菜单与重装
- **CLI 初始化优化**（`cmd/cli/initialize.go`、`cmd/cli/main.go`）：
  - 交互式 `sing-man init` 启用 WebUI 时，仅确认监听地址/端口并启动服务，直接输出访问 URL 及提示「请在首次打开 WebUI 时设置管理员账号与密码」，移除随机密码生成/打印与“使用随机密码 / 自行输入”分支。
  - 非交互自动化场景（CI、`smoke.sh` 等）保留显式凭据注入参数（如 `--username <user> --password-stdin`），支持无交互直接完成账号与密码初始化。
- **CLI「WebUI 管理」二级菜单优化**（`cmd/cli/menu.go`）：
  - 顶部状态区明确显示当前凭据状态（`已设置（用户名：xxx）` 或 `待首次登录设置`）。
  - 原「重置密码」升级为「修改账号与密码」与「重置凭据（恢复为首次登录设置）」：前者支持直接指定新用户名与新密码（默认沿用当前用户名），后者清空凭据并轮换 `SessionKey`，使旧会话失效并允许在浏览器重新初始化。
- **不做旧版鉴权兼容与迁移**：由于无存量旧用户，WebUI 新鉴权格式（账号 + 密码 + 30 天滑动会话）**不得编写针对 Alpha 8 旧版 `host.json`（无用户名）的兼容或迁移代码**，只实现当前规范。测试环境若已安装旧版本，直接完全卸载后重新安装验收。
- **文档同步**：同步更新 `docs/DEVELOPMENT.md`、`docs/SERVER.md`、`cmd/cli/tests/integration/smoke.sh` 与相关单测。

### 4. 页面切换动效（遵循 WinUI 3 / Fluent 2 规范）
- **主页 Dashboard ↔ 设置页**（`ui/src/ui/motion.ts`、`ServiceShell.tsx`、`service-shell.css`）：将 `.app-content` 改为单格 Grid 叠层保活 `iframe`，`SettingsWorkspace` 使用 `createPresenceComponent`（`unmountOnExit`）实现 `250ms` 上浮淡入（`translateY(16px → 0)`）与 `167ms` 微降淡出（`translateY(0 → 8px)`），离场期间加 `inert` 防误触。
- **设置页签切换**（`ServiceShell.tsx`、`service-shell.css`）：按 `profiles → app → logs` 顺序判断方向，新页签施加 `200ms` 轻量水平微移淡入（`translateX(±12px → 0)`，不双挂载旧页签），配置/应用设置页切入复位滚动位置，日志页保留滚动位置。
- **Dashboard 就绪 & 登录进入**（`ServiceShell.tsx`、`cmd/cli/frontend/src/main.tsx`）：`iframe` 就绪 `150ms` 淡入；CLI 登录/首次设密完成 `250ms` 上浮淡入进入主界面。
- **细节与无障碍**：仅动画 `transform` 与 `opacity`，完整遵循 `prefers-reduced-motion: reduce` 降级瞬切；顺手修复 `ui/src/ui/motion.ts:18` 中 `BottomSheetMotion.exit` 误用 `entrance` 缓动的问题。 [页面切换动效规范](UI_DESIGN.md#页面切换动效)

---

## 六、二轮代码复审增量修复清单

以下为 Alpha 9 首批修复落地后经全面复审确认的残余问题与新引入回归，需在发版前闭环：

### 高优先级（发版前必修）
1. **CLI / GUI 生产构建 Favicon**（`cmd/cli/frontend/index.html`、`cmd/gui/frontend/index.html`）：检查 Vite 是否将共享 SVG 复制到构建产物并改写链接。三个宿主的产物均须返回 SVG 和 HTTP 200，按复现结果处理。
2. **`ServiceNotification` 每次父渲染重置 Toast 倒计时**（`ui/src/ui/ServiceShell.tsx:69-95`、`ui/src/ui/ServiceHostWindow.tsx:305`）：内联 `onDismiss` 触发 `useEffect` 在每 3 秒轮询时反复 `updateToast`。在 `ServiceNotification` 内改用 `useEventCallback(onDismiss)` 并移出依赖数组。
3. **Linux `RecoverApp` TOCTOU 竞态与多余拉起**（`internal/manager/app_update.go:230-245`、`cmd/cli/main.go:560-578`）：`RecoverApp` 加锁前检查 `app.pending`，竞态下可将成功升级误写为 `installError`；且 `worker()` 在 `manager.Recover()` 返回 `errBusy` 时仍拉起 `recover-app`。改为加锁后复核 `app.pending`（仅实际恢复时写 `installError`），且 `errBusy` 时跳过拉起。
4. **Windows `ownsWindowsListener` 缺少双栈查询**（`cmd/gui/platform_windows.go:250-279`）：省略 `listen` 或配置 `:port` 时 `sing-box` 绑定双栈 `AF_INET6` `[::]:port`，而 `ownsWindowsListener` 仍传 `includeDualStack = false`，导致 `enableProxy` 超时及 Dashboard 探测失败。改为传入 `includeDualStack = true`（或 `AF_INET` 无归属时回退查 `AF_INET6` 通配）。

### 中优先级（安全与核心交互）
5. **`[安全]` Linux `GET /api/v1/dashboard` 的 `Sec-Fetch-Site` 防护在纯 HTTP LAN/WAN 失效**（`internal/server/http.go:101-123`、`cmd/cli/frontend/src/client.ts`）：浏览器仅对安全上下文（HTTPS / localhost）发送 `Sec-Fetch-Site`，纯 HTTP 局域网访问时该头为空，隔离面板源可借同主机 Cookie 无限续签面板会话或打满 128 连接槽位。改为 `POST /api/v1/dashboard` 返回 JSON `{"url": "..."}`，统一经由 `Origin`（含端口校验）与 `Content-Type: application/json` 防护。
6. **`[安全]` Windows 提权 `runUWPHelper` 路径校验、TOCTOU 与无界读盘**（`cmd/gui/uwp_windows.go:146-155`、`cmd/gui/backend_windows.go:135-141`）：校验入参为应用数据目录下直接子文件 `uwp-*.json`，打开文件后检查 `IsRegular()` 并用 `io.LimitReader(f, (1<<20)+1)` 读取；`newBackend` 启动时清理残留 `uwp-*.json` 与 `check-*.json`。
7. **`sing-man setup` 持全局设备锁等待密码输入**（`cmd/cli/main.go:276-295`）：改为先执行 `readPassword()`，再获取 `manager.Lock()` 与 `CheckMaintenance()`。
8. **Windows `Execute` 对更新命令跨协程持锁并返回旧快照**（`cmd/gui/backend_windows.go:457-491`、`cmd/gui/update_windows.go:50-99`）：在 `Execute` 内同步写入 `CoreDirect`/`CorePreview` 并释放 `b.action` 后再启动后台协程并返回 `b.Snapshot()`。
9. **前端 4 处交互边界缺陷**：
   - `ui/src/ui/ProfileConfiguration.tsx:391-405`：选择有效本地 JSON 文件时同步调用 `setFieldError(undefined)`。
   - `ui/src/ui/ServiceHostWindow.tsx:239-242`：`DashboardFrame` 外部打开透传保留的 `url`，避免 CLI 在保留态误调不支持的 `execute({ kind: 'dashboard' })`。
   - `ui/src/ui/ServiceHostWindow.tsx:317-325`：`confirmRemoveCore` 补齐 `busy={removingCore}`、禁用取消按钮及确认按钮 `<Spinner size="tiny" />`。
   - `ui/src/ui/ServiceHostWindow.tsx:172-175`：后端重启日志序号回退（`lastSequence < clearedSequence`）时自动重置清空水位。

### 低优先级（加固与打磨）
10. **后端与脚本**：`ScrubResponse` 校验全部 `Location` 头并剥离上游 `Referrer-Policy`（`internal/dashboard/dashboard.go:228-239`）；`validPath("//")` 显式返回 `false`；`PanelHandler` 超 32 KiB 返回 `413` 而非 `502`（`internal/server/http.go:134-172`）；`apprelease.Fetch` 复用列表响应中的 `body` 省去二次 GitHub API 请求；`sing-man uninstall-core` 默认读取已保存的 `core.Direct`；`shell/installer/main.sh` 移出缓存包后立即释放 `$tmp`。
11. **Windows GUI & NSIS**：`installer.nsi` `/UPDATE` 校验补齐 `GetFullPathName` 错误/空串判断与注册表尾部 `\` 规整，WebView2 PowerShell 下载显式启用 TLS 1.2；`trayError` 改为一次性消费；`removeProfile`/`removeCore` 时取消 `startAtLogin`；`activateCore` 重命名增加短暂重试应对杀软占用。
12. **前端与 UI 细节**：`ProductDialog` 进场动画结束仅在焦点仍在默认位置时设置初始焦点；`VersionRow` `restartOnSuccess: true` 时保持 `.update-check-button` 定宽；`LoopbackDialog` 同组「全选 / 取消全选」文字按钮等宽；`ProfileConfiguration.tsx:148` 与 `ServiceShell.tsx:368-370` 统一改用 `<IconButton>`；`cmd/gui/frontend/index.html` 补 `<meta name="color-scheme" content="light dark" />`，`cmd/cli/frontend/index.html` 补 `interactive-widget=resizes-content`。

---

## 七、卸载清理加固、OpenWrt 接管自启修复与三轮复审收口（P5）

### 1. OpenWrt 接管系统既有 `sing-box` 无法开启开机自启与延迟启动
- **根因定位**（`internal/platform/openwrt/openwrt.go`、`internal/manager/manager.go`）：
  - 当 OpenWrt 上已存在 `/etc/init.d/sing-box`（例如 SagerNet 官方 `.apk`、第三方软件源或自定义脚本安装的 `sing-box`）时，`fallbackService()` 返回 `false`。
  - `openwrt.Read()` 中的 `ConfigPaths()` 容忍了 `uci get sing-box.main.conffile` 返回 `Entry not found`，因此 Sing Man 能正常接管并识别已有内核；但随后 `Read()` 仍强依赖 `allowsStart()` 读取 `sing-box.main.enabled`，在缺少 `/etc/config/sing-box` 或节名不是 `sing-box.main`（如匿名节 `config sing-box`）时恒返回 `core.Boot = false`。
  - 开启「开机自启」时，`SetBoot()` → `Action("enable")` 无条件执行 `/sbin/uci -q export sing-box` 与 `/sbin/uci set sing-box.main.enabled=1`，在无 UCI 配置文件或无 `sing-box.main` 节时直接失败；由于前端仅在自启开启时展开「延迟启动」，导致两个开关均无法打开。同时 `manager.go:621` 吞掉了 `SetBoot` 底层错误且未记日志，导致故障难以排查。
- **修复方案**：
  - 在 `internal/platform/openwrt/openwrt.go` 中区分「存在 UCI `sing-box.main` 节」与「仅存在原生 `/etc/init.d/sing-box` 脚本」：先用 `uci -q get sing-box.main` 探测节是否存在，仅在存在该节时才检查/写入 `sing-box.main.enabled=1` 并提交；否则跳过 UCI 操作，直接通过 `/etc/init.d/sing-box enable|disable` 控制自启，并在 `Read()` 中仅对存在 `sing-box.main` 节的场景叠加 `allowsStart()` 判定。
  - 在 `internal/manager/manager.go` 的 `setCoreBoot`/`saveSettings` 分支记录 `platform.SetBoot` 失败的真实错误日志（含命令输出），自启开启时以实际服务状态显示延迟启动，关闭自启时保留已保存的延迟偏好。

### 2. 全平台卸载阻塞与附属文件残留修复
- **Linux（Debian / OpenWrt）卸载阻塞与残留**：
  - **[严重] 中断事务锁死卸载**（`internal/manager/updates.go:386-394`）：`PrepareUninstall` 已持有排他 `Lock()`，不应因残留的 `*.pending` 或陈旧 `"state": "updating"` JSON 调用 `CheckMaintenance()` 报错阻断卸载；持锁后应直接执行尽力停服、禁自启与恢复。
  - **[高] `PrepareUninstall` 遇错早退 & 非 systemd 自启软链残留**（`internal/manager/updates.go:395-401`、`internal/platform/panel.go:119-134`、`cmd/cli/packaging/debian/postrm`）：改用 `errors.Join` 聚合错误，保证始终停禁全部 `sing-man*` 服务；Debian `postrm` 清理各 Sing Man 服务的已知启动链接，在 systemd 可用时尝试复位失败状态。
  - **[高] Debian `postrm` / `prerm` 健壮性**（`cmd/cli/packaging/debian/prerm`、`postrm`）：`deluser`/`delgroup` 加 `command -v ... && ... || true` 防 `set -e` 中断；`prerm` 在 `deconfigure` 仅停服、不执行破坏性 `prepare-uninstall`。
  - **[高] OpenWrt `post-deinstall.sh` 删用户被 `rmdir` 阻断及 `/etc/rc.d/` 兜底**（`cmd/cli/packaging/openwrt/post-deinstall.sh`）：将 `rmdir /usr/lib/sing-man` 改为 `rmdir /usr/lib/sing-man 2>/dev/null || true` 避免阻断后续 `/etc/passwd`/`shadow`/`group`/`gshadow` 清理，只清理已知 Sing Man 服务的 `/etc/rc.d/` 启停链接。
  - **[中] 临时与运行时残留**：
    - `internal/manager/configuration.go:243-247`：校验候选临时文件 `.sing-man-candidate-*` 改为创建在 `StateDir` 或 `RunDir`，避免崩溃后永久残留在 `/etc/sing-box/`。
    - `cmd/cli/menu.go:263`：交互菜单执行 `Uninstall Sing Man` 成功后立即退出进程，防止后续操作重建 `/var/lock/sm-manager.lock`。
    - `internal/platform/openwrt/openwrt.go:41`：将 `dpkg --purge` 加入 4 分钟超时白名单（避免 35 秒超时）；评估 `UninstallCore` 清理 Debian `sing-box` 的 `rc` 态与 `/var/lib/sing-box`。
  - **[低]** `restoreNativeCore` 在 `core.Version == ""` 时若 `core-origin.json` 标记为 Sing Man 新建且内容仍为 `defaultCoreConfig`，则一并清理；`sing-man uninstall` 补 root 校验，`install-sing-man.sh uninstall` 处理 `/usr/bin/sing-man` 已缺失时的兜底清理。
- **Windows（NSIS / GUI）卸载竞态与残留**：
  - **[高] WebView2 退出文件锁竞态**（`cmd/gui/installer.nsi:241-246`）：为 `RMDir /r "$LOCALAPPDATA\${REGISTRATION_NAME}"` 增加有界重试循环（如 20×250ms），避免静默卸载（`/S`）因 `msedgewebview2.exe` 尚未释放 `webview\EBWebView` 而中止并留下大量残留。
  - **[高] 损坏 `proxy.json` 阻断卸载**（`cmd/gui/main_windows.go:110-119`）：`--prepare-uninstall` 将解析失败报告给 NSIS，安装器提示代理恢复无法确认后继续清理应用目录。
  - **[高] 缺失 `sing-man.exe` 遗留系统代理**（`cmd/gui/installer.nsi:235-246`）：若 `$INSTDIR\sing-man.exe` 不存在但 `$INSTDIR\sing-man.exe.old` 存在，先调用 `sing-man.exe.old --prepare-uninstall` 恢复系统代理再执行目录清理。
  - **[中] 运行期/内核卸载残留**（`cmd/gui/backend_windows.go:135-143`、`cmd/gui/update_windows.go:361-375`）：`newBackend` 启动清理补齐 `removed-core-*` 与空的 `core-rollback-*` 目录；`removeCore` 同步清理 `running.json` 并使用 `renameCore` 重试。
  - **[低]** NSIS `Section "Uninstall"` 同步删除 `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run\${REGISTRATION_NAME}`。

### 3. 三轮复审前端动效、设密 UI 与文档微调
- **[高] 修复设置页叠层背景反转并遮挡 Windows 11 原生 Mica**（`ui/src/ui/service-shell.css:53`）：`.service-settings-layer` 改为 `background: var(--window-surface)`；在 `[data-native-mica="windows"]` 下保持 `background: transparent`，并在设置页激活稳定后隐藏底层 `.service-dashboard[aria-hidden='true']`（`visibility: hidden`）以防保活 `iframe` 透底。
- **[中] 移除顶栏重启按钮双重 `<Tooltip>`**（`ui/src/ui/ServiceShell.tsx:376-378`）：去掉 `<IconButton>` 外层多余的 `<Tooltip>` 包裹。
- **[中] 优化首次设密失败与 `409` 切换体验**（`cmd/cli/frontend/src/main.tsx:59-85`）：校验或限流失败保留表单与焦点。仅在 `409` 时读取当前身份，切至登录时清空密码与确认密码。确认密码框 `onChange` 同步清 `error`。
- **[低]** `.service-settings-content` 改为 `overflow-x: clip; overflow-y: auto` 消除窄屏切页签横向滚动条闪烁；`.server-signed-in` 改用裁剪容器消除 CLI 登录入场纵向滚动条闪烁；设密页 `submit()` 补 `canSubmit` 守卫与少于 4 字符提示；补齐 `sing-man init -h` 的 `--username NAME`、`validUsername` 的 `utf8.ValidString`、`passwd` 的 `FlagSet.SetOutput(io.Discard)`、`startAtLogin` `"always"` 分支二次校验、`installer.nsi` 语言初始化顺序、`DEVELOPMENT.md:107` 与 `SERVER.md:3` 文档同步。

### 4. 四轮复审最终收口项
- **[高] Windows 11 原生 Mica 下退出设置页 167ms 透底重影**（`ui/src/ui/service-shell.css:54-55`）：设置层在退场动画期间仍挂载且背景透明，而 `.service-dashboard` 在 `onTab(null)` 当帧即移除 `aria-hidden` 恢复可见。增加 `[data-native-mica='windows'] .app-content:has(> .service-settings-layer) > .service-dashboard { visibility: hidden; }`，保持设置层完全卸载前底层 Dashboard 隐藏。
- **[中] Debian `prerm` 缺失二进制 / `deconfigure` 分支 `systemctl stop` 未检加载状态**（`cmd/cli/packaging/debian/prerm:10-14`）：在 `set -e` 下直接对 4 个 unit 执行 `systemctl stop`，半安装/残损态缺失任一 unit 会返回退出码 5 阻断 `dpkg --purge`。改为逐个判断 `systemctl show --property=LoadState --value "$unit"` 为 `loaded` 后再停服。
- **[低] 边缘细节打磨**：
  - `cmd/cli/frontend/src/client.ts:11`：`409 Conflict` 自动刷新身份同时覆盖 `path === 'login'`（CLI 重置凭据后浏览器登录页可直接切回首次设密页）。
  - `cmd/gui/installer.nsi:271-283`：`remove_binary` 重试循环改为删除 `$1`（同时覆盖 `sing-man.exe` 与 `sing-man.exe.old` 回退路径）。
  - `cmd/cli/main.go:318`：`passwd` 通过 `options.Visit` 检查 `--username` 是否显式传入，拦截 `--reset --username=""`。
  - `internal/manager/manager.go:614-617` & `cmd/cli/menu.go:278-294`：`setCoreBoot`/`saveSettings` 默认值与 `kernelMenu` 展示与 `snapshot()` 的有效 `startupDelay` 逻辑（`delay || (!core.Boot && state.Delayed)`）保持一致。
  - `shell/installer/main.sh:74`：缺失二进制卸载兜底可选增检 `sing-man-core-boot` 启用态，避免无 `core-origin.json` 时丢失原生自启恢复提示。

### 5. 全平台下载进度同步（性能优先方案）
- **现状问题**：前端 WebUI 已在 `state === 'updating'` 时以 `1.5s` 轮询 `/api/v1/snapshot` 并按 `progress`（`0–99%` 下载、`100` 显示「安装中…」）渲染，但 Linux 后端 `internal/manager/core_update.go:144`（`client.Download`）与 `internal/manager/app_update.go:58`（`record.Download`）均传入 `progress = nil`，导致 OpenWrt 与 Debian 下载期间进度全程停留在 `0%` 直至结束。Windows 侧（`cmd/gui/update_windows.go`）已接入进度回调但按每 1% 无时间节流通知前端。
- **性能优先设计原则**：
  - **Linux 零闪存磨损（`tmpfs` + 双节流）**（`internal/manager/updates.go`、`core_update.go`、`app_update.go`）：
    - 在 `internal/manager/` 实现轻量 `downloadProgress` `io.Writer`，热路径仅做字节累加与整数百分比计算（上限钳位 `99`）。
    - **按时间与变化双节流**：仅当 `percent > last && (percent == 99 || time.Since(lastWrite) >= 1*time.Second)`（匹配前端 `1.5s` 轮询）时，将极简 JSON `{"id":"<jobID>","progress":<0-99>}` 写入内存盘 **`RunDir`**（`/var/run/sing-man/progress-<target>.json`，同目录临时文件 + 原子 `os.Rename`，**禁止 `fsync`**），彻底避免 OpenWrt SPI Flash 写放大。
    - `fetchCore` 与 `installApp` 统一传入该 `progress` `io.Writer`。下载与校验完成、进入解压/包安装（`apk add` / `dpkg`）前将 `update-<target>.json` 写入 `progress = 100`（前端自动切为「安装中…」不确定进度条）；首次安装内核解析出 `job.Version` 后顺带落盘目标版本。
    - `readUpdate(target)` 仅在 `State == "updating"` 且 `Progress < 100` 时尝试合并 `RunDir/progress-<target>.json`（须校验 `id == update.ID` 且 `progress > update.Progress && progress < 100`，读取失败静默回退）。
    - `RunUpdate` 结束（无论 `success`/`latest`/`installError`）及 `PrepareUninstall` 清理 `RunDir/progress-<target>.json`，确保无残留。
  - **Windows IPC 节流**（`cmd/gui/update_windows.go`）：为 `downloadProgress` 增加时间节流（例如每 ≥150–250ms 且百分比递增时才调用 `b.setUpdate` / 触发 Wails 事件，末尾完成点立即上报），避免高速网络下 1 秒内触发 100 次 Wails IPC 与 `Snapshot()` 序列化。

---

## 验收与回归门槛

| 范围 | 必验项 |
| --- | --- |
| **自动化测试** | 沿用 CI 的 Windows 和 Linux 构建矩阵，在对应宿主构建前端嵌入资源后执行 Go 测试。Linux 跑 `go test ./...`、`go vet ./...`，在支持 race detector 的 Linux runner 跑 `go test -race ./...`。Windows 含原生 GUI 测试和 NSIS 安装脚本。共享 UI 跑 `pnpm test` 与浏览器测试，Shell 运行 `bash shell/tests/installer.sh "$usign"`。回归测试随任务覆盖可信下载、Dashboard `POST` 连接与请求边界、首次设密与 30 天滑动续期、订阅、限流、连续 Toast 定时、双栈监听归属、`RecoverApp` 并发安全、`RunDir` 下载进度节流/合并/清理与更新状态。 |
| **前端与视觉** | 验证 CLI/GUI 构建产物与预览页浏览器标签均正确加载品牌 Favicon（无 404）；验证首次登录创建账号密码（含错误不闪表单与 `409` 切换）、密码管理器自动填充属性与 30 天记住设备勾选；验证 Dashboard ↔ 设置页（含 Windows 11 原生 Mica 透出与卡片层级）、设置三页签（无横向滚动条闪现）、Dashboard 就绪与登录进入的页面动效、`iframe` 保活及 `prefers-reduced-motion` 瞬切；验证重启按钮无重叠 Tooltip、内核与程序本体右侧单一状态展示、破坏性弹窗危险色、焦点回归与同组按钮等宽。 |
| **Windows 物理机** | 管理员（TUN/Mixed）运行时验证普通权限快捷方式唤起、升级和卸载交接，以及取消 UAC 后的行为。验证普通安装目录、当前版本自更新使用已登记的自定义目录、`:port`/空 `listen` 双栈代理与面板归属、托盘启停同步、超长日志、停止超时恢复系统代理，以及 UWP 搜索与批量保存。重点验收**静默与交互卸载**：WebView2 退出占用重试、损坏 `proxy.json` 不阻塞卸载、`sing-man.exe.old` 兜底恢复代理、`%LOCALAPPDATA%\Sing Man` 与 `StartupApproved\Run` 零残留。 |
| **Debian / OpenWrt** | 验证初始化输出 WebUI 地址、浏览器首次设密只成功一次、记住设备与主动续期、CLI 改密和重置让旧会话失效。卸载 Alpha 8 后检查并清理旧配置与状态，再安装 Alpha 9。验证 **OpenWrt 接管系统既有 `sing-box`（含无 UCI `sing-box.main` 场景）可正常开启开机自启与延迟启动**。重点验收**卸载清理**：存在残留 `*.pending`/`updating` 时可正常卸载、卸载后无 `/etc/sing-man` / `/usr/lib/sing-man` / `/var/lib/sing-man` / `/var/lock/sm-manager.lock` / `/etc/rc.d/*sing-man*` / `multi-user.target.wants/sing-man*.service` / `sing-man` 系统用户组 / `/etc/sing-box/.sing-man-candidate-*` 残留。验证无内核时启用和停用 WebUI 及 `override` 正常、安装器遇 `*.pending` 中止、服务重启、HTTP 局域网的 Dashboard `POST` 隔离与低内存设备内核更新。 |
| **发版** | Alpha 9 的旧版验收路径为完整卸载后重新安装。三个平台验证干净首装、旧版卸载后重装、拒绝未验证安装包及失败恢复。Linux 验证重装后首次设密。发版前核对版本、变更日志、签名及可编辑 Release 草稿中的附件。 [发布流程](DEVELOPMENT.md#发布) |
