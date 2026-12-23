# 0.1.0 正式版开发方案

[验收台账](V0_1_0_PROGRESS.md) | [开发规范](DEVELOPMENT.md#发行基础验收) | [验收结论](V0_1_0_PROGRESS.md#验收结论)

基于 [0.1.0-rc.4](https://github.com/Leovikii/sing-man/commit/4c17a17352d60c0c30286a43a945afb6b8913c35)（`4c17a17`）。[Windows 托盘性能审计](V0_1_0_PROGRESS.md#windows-托盘性能)已关闭，不开展专项优化。0.1.0 撤回后的修复已通过验收，[审计发现与整改](V0_1_0_PROGRESS.md#审计发现与整改)按审核结果逐项记录。

## 正式发行起点

首个保留的公开发行版为 `0.1.0`。正式版以全新安装、同版重装及卸载为验收起点，不要求从 RC 升级，不为 RC 增加兼容逻辑。后续版本从已发布的正式版验证升级和回滚。RC 的历史测试记录仅供追溯，最终公开发行列表不保留 RC 预发行版。

## V010-E 手动安装后程序无法查更

`39a16d1` 发布后在 Debian WSL 用 dpkg 全新安装，WebUI 显示“应用更新需要发布公钥”。直接安装 APK 同样缺少脚本写入的 `/etc/sing-man/release.pub`。旧版依赖该文件显示更新操作、发起后台检查和提交安装请求，读取后又要求与程序内嵌公钥一致。原验收验证了程序安装，却遗漏了无公钥文件时的程序查更。

- Debian、OpenWrt 的手动和后台检查、升级与回滚共用程序内嵌 Ed25519 公钥。安装脚本只在临时目录使用内嵌公钥。忽略旧文件，不覆盖、不删除。
- 保留签名、平台、版本、大小及摘要校验。直接安装的首包仍需单独验证。Windows 验签逻辑不变。
- 复验无旧文件和遗留错误文件两种环境，检查程序更新入口、有效签名和无效签名。撤回期间稳定渠道可能没有可用发行版。结果见[台账](V0_1_0_PROGRESS.md#手动安装后的程序更新)。

## 修复顺序与取舍

[V010-A](#v010-a-tui-弹窗关闭) 已完成复验，[V010-B](#v010-b-已撤回) 已撤回，Windows 启动诊断已通过本机服务联调。[终轮审计清单](#正式版前终轮审计清单) 的整改与开发回归已完成。以下保留审计分级和实施顺序。

1. 优先修复必须修复项（C5–C13），消除升级磁盘残留、白屏无重试入口、卸载维护竞态与路径/配置边界缺陷。
2. 随后处理建议修复项（C14–C20），统一交互细节、清理无用代码与冗余产物，并退出不再需要的兼容迁移逻辑。
3. 可选优化项（C21）按发版节奏收口。每项完成后补齐对应回归并在[验收台账](V0_1_0_PROGRESS.md#审计发现与整改)记录复验依据，无需改动的事项注明依据后关闭。

## V010-D 版本与发行一致性

开发目标为 `0.1.0`。基线 `a9c8d4e` 与已发布 RC.4 版本相同，版本检查通过但发布计划返回 `publish=false`。以下按影响修复，结果见[台账](V0_1_0_PROGRESS.md#版本与发行一致性)。

| 编号 | 问题 | 处理与验收 |
| --- | --- | --- |
| D1 | 产品及三个前端包停在 RC.4 | 同步到正式版，核对开发目标、版本文件和打包结果。 |
| D2 | 变更日志仅有已撤回的同名版本 | 保留撤回记录，新增正式版首节，检查发布说明只取当前节。 |
| D3 | 产品改动同版合入会跳过发布 | 比较合入基线，拒绝产品同版改动，允许纯文档和测试维护。用模拟远端验证发布计划。 |
| D4 | 测试安装包与公开包同名但内容不同 | 评审件独立命名和存放，记录摘要，生产资产名不变。 |
| D5 | 同版时跨版本测试跳过 | 版本前进后从主分支基线验收升级，核对目标版本，拒绝降级或错误目标。 |
| D6 | Windows 安装器和程序的数字版本及预发行标志不一致 | 复用 PE 资源生成逻辑，核对正式版和预发行样例。 |
| D7 | 安装脚本内容变化却沿用旧版本 | 独立更新脚本版本并重新生成，检查脚本版本与基线。 |
| D8 | Go、Shell 及 CI 接受不同的产品版本格式 | 统一合法格式和边界，覆盖错误输入及版本排序，内核按上游规则独立校验。 |
| D9 | APK 内部名称、架构和版本未验 | 读取包元数据并与预期比较，错误包必须失败。 |
| D10 | 部分 Windows 诊断证据缺失 | 逐个核对本机日志，区分可回查记录与历史描述。 |

## V010-A TUI 弹窗关闭

- 现象。进入「目录路径」或「配置预览」后，界面提示 Esc 或 q 可关闭，实际只有 q 有效，也没有可用鼠标点击的关闭按钮。
- 需求。两个弹窗都提供与 GUI 弹窗位置和样式一致的关闭控件，支持鼠标点击。Esc、q 和点击关闭的行为一致。
- 验收。在 Debian、OpenWrt 的终端中分别打开两个弹窗，逐一验证三种关闭方式。每次只关闭当前弹窗，返回原界面，保留原选中项，TUI 继续运行。

## V010-B 已撤回

撤回 Windows 主窗口按 Esc 收起到托盘的需求，不再列入发行验收。标题栏关闭偏好和弹窗、菜单、TUI 的 Esc 操作保持不变。

## V010-C 全面审计与整改

- 范围。覆盖共享前后端、GUI、WebUI、TUI、CLI、平台服务、安装与更新脚本、构建发布流程及相关测试和文档。
- 清理。移除残留的旧版兼容与迁移逻辑、无用代码和失效引用。核对各平台入口和调用方，保留 Sing Man 自身升级、回滚及外部配置保护，不触碰旧项目数据，保留 SVG 原稿。
- 复查。逐项核实[上版遗留问题与验收缺口](V0_1_0_PROGRESS.md#上版遗留问题与验收缺口)，记录复现条件和结论。
- 缺陷。排查异常输入、并发与取消、状态同步、权限、失败恢复和资源释放等路径。对确认的问题补充复现步骤和回归验证，修复根因。
- 交互。对照[界面规范](UI_DESIGN.md)，检查同类控件、布局、文案、键鼠操作、焦点和错误反馈，统一各宿主的同类行为。
- 性能。检查空闲与高频操作下的 CPU、内存、磁盘读写和响应时间。在相同环境与负载下比较优化前后结果。
- 验收。逐项记录审计范围、发现、整改和复验依据。完成确认可行的清理、修复与优化，回归所有受影响宿主，未解决项单列。

### Windows 内核启动错误丢失

**P2，已修复并通过[本机服务联调](V0_1_0_PROGRESS.md#windows-本机验收)。** [隔离复查](V0_1_0_PROGRESS.md#上版遗留问题与验收缺口)发现，原服务在内核运行 450 ms 后清空启动诊断，此时 GUI 可能还要等待代理监听最多 8 秒。模拟内核延迟 1 秒报告规则集下载 EOF 并退出，服务只留下通用退出错误，用户无法区分下载失败与端口故障。见[修复验证](V0_1_0_PROGRESS.md#已列入方案的修复)。

**修复方案**

1. [服务端](../internal/winservice/engine_windows.go)将进程存活判定与诊断结束分开。从启动到 GUI 完成交接，按本次内核实例保留最近一条经脱敏、限长的错误。保留现有超时和取消机制，成功交接或更换实例时清理诊断。
2. 内核提前退出时，在发送 `coreExited` 前保存失败原因。[GUI](../cmd/gui/platform_windows.go)等待监听失败时，在停核或回滚前取得本次启动的错误。优先展示可公开的具体原因，无有效诊断时保留原有退出或监听超时提示。复用服务快照和错误通知，若需扩展字段，同步更新契约、两端处理和测试。
3. 仅修复错误传递。规则集下载 EOF 的网络原因尚未确认，保持下载线路、代理恢复和回滚策略不变。

**验收**。自动测试覆盖立即退出、延迟 1 秒报错退出、无诊断的监听超时、取消、重试成功和重启失败回滚。确认错误不会跨实例串用，界面和日志不泄露凭据或订阅地址。在隔离 Windows 安装版中用真实内核复验，核对内核错误、服务快照和 GUI 提示一致，失败后系统代理正确恢复。

### 正式版前终轮审计清单

2026-12-23 对全仓库做正式版前静态审计，覆盖共享前端与宿主、Windows GUI/服务/安装器、Linux CLI/TUI/WebUI/打包脚本、共享 Go 核心、Shell 安装器及 CI/发布脚本。认证/CSRF/Unix socket 校验、订阅 SSRF/重定向/脱敏、Ed25519 验签与降级保护、Windows 命名管道 SDDL/代理恢复/UWP 逻辑未发现 P0 缺陷。以下承接 C1–C4 编号，按优先级分三档记录原始问题与修复方案。实际处理及验证范围见[验收台账](V0_1_0_PROGRESS.md#审计发现与整改)。

#### 一、必须修复（C5–C13）

- **C5 · Windows 应用升级残留暂存目录（P1）** — [update_windows.go](../cmd/gui/update_windows.go)、[backend_windows.go](../cmd/gui/backend_windows.go)
  - **问题**：`update()` 在 `%LOCALAPPDATA%\Sing Man\` 创建 `update-<数字>` 并依赖 `defer os.RemoveAll(work)` 清理；但 `/UPDATE` 会经 `--desktop-quit` 直接退出旧进程，`defer` 不执行，重启后 `newBackend()` 也未清理，每次升级永久残留约 15 MB 安装包与元数据。
  - **方案**：在 `newBackend()` 启动清理阶段校验非重解析点后，删除纯数字后缀的 `update-<digits>` 目录，保留非数字目录（如 `update-user`）以满足“启动时只清理任务自身暂存”。
  - **验收**：单测验证启动清理删除 `update-<digits>` 且保留 `update-user` 与符号链接目标；Windows 升级后核对用户目录无残留。

- **C6 · Windows 初始或托盘恢复 `Snapshot()` 失败导致主区域空白（P1）** — [useHost.ts](../ui/src/ui/useHost.ts)、[ServiceHostWindow.tsx](../ui/src/ui/ServiceHostWindow.tsx)
  - **问题**：Windows 端 `dashboardReady` 初始或隐藏/休眠时为 `false`，仅在 `accept()` 成功时置 `true`。`refresh()` 抛错仅置 `unavailable = true`，`<ServiceDashboard>` 仍被 `dashboardReady` 阻断，主区域完全白屏且无重试按钮。
  - **方案**：在 `useHost.ts` 的 `refresh()` `catch` 分支中，满足 `client.windowControls && !document.hidden && !sleeping.current` 时同样调用 `setDashboardReady(true)`。
  - **验收**：前端单测覆盖初始读取失败与隐藏恢复读取失败，确认渲染错误态与重试按钮。

- **C7 · Linux 卸载前未校验活跃维护任务（P1）** — [updates.go](../internal/manager/updates.go)
  - **问题**：`PrepareUninstall` 取得 `Lock()` 后未调用 `CheckMaintenance()`。在异步更新已写入 `updating` 并释放锁、等待 `apply-update` 接管的窗口内执行卸载，会与排队中的更新进程竞争，违背[运维约束](SERVER.md#update-and-uninstall)。
  - **方案**：在 `PrepareUninstall` 的 `defer lock.Close()` 后立即调用 `if err := CheckMaintenance(); err != nil { return err }`。
  - **验收**：单测模拟排队中更新状态，验证 `PrepareUninstall` 拒绝执行并返回维护中错误。

- **C8 · TUI 内核页对独立二进制误显示「卸载」（P2）** — [tui_pages.go](../cmd/cli/tui_pages.go)
  - **问题**：`kernelRows()` 判断卸载按钮时仅检查 `installed && s.state.coreUpdate.State != "updating"`，漏掉 `s.state.core.Package`，与 WebUI 及[设计规范](UI_DESIGN.md#服务状态与更新)“按宿主能力显示卸载”不一致；独立 `/usr/bin/sing-box` 确认卸载必败。
  - **方案**：条件补齐 `s.state.core.Package`。
  - **验收**：单测或 TUI 渲染校验 `Package=false` 时不显示卸载按钮、`Package=true` 时正常显示。

- **C9 · `replaceProfileCache` 写事务前未确保 `StateDir` 存在（P2）** — [profiles.go](../internal/manager/profiles.go)
  - **问题**：直接 `store.WriteJSON(configTransaction, undo)` 而未调用 `os.MkdirAll(StateDir, 0o750)`，在 `StateDir` 尚未创建时管理非活动档案报 `ENOENT`。
  - **方案**：在 `store.WriteJSON` 前增加 `if err := os.MkdirAll(StateDir, 0o750); err != nil { return err }`。
  - **验收**：单测在 `StateDir` 不存在时更新非活动档案，确认自动建目录并提交成功。

- **C10 · Windows 托盘隐藏/休眠时面板探测保留空闲 TCP 连接（P2）** — [dashboard_windows.go](../cmd/gui/dashboard_windows.go)
  - **问题**：`watchDashboard` 使用默认 `&http.Transport{}`（无空闲超时），隐藏或休眠进入 `!b.dashboardActive()` 等待循环时未关闭空闲连接，持续占用指向内核 API 的 keep-alive 套接字。
  - **方案**：进入 `!b.dashboardActive()` 等待前调用 `transport.CloseIdleConnections()`，或直接设 `DisableKeepAlives: true`。
  - **验收**：单测验证隐藏后空闲连接归零；Windows 托盘复验无残留探测连接。

- **C11 · Windows 内核更新 `adoptCore` 共享 5 分钟下载总超时（P2）** — [backend_windows.go](../cmd/gui/backend_windows.go)、[update_windows.go](../cmd/gui/update_windows.go)
  - **问题**：下载、安装与 `adoptCore` 共用同一个 5 分钟 `ctx`。慢速网络下载接近 5 分钟完成后，`adoptCore` 等待监听或同步代理可能超时并反手停掉已提交的新内核。
  - **方案**：`client.Download` 完成且 `ctx.Err() == nil` 后，从 `b.context` 派生独立安装与接管超时（如 2 分钟）用于 `InstallCore` 和 `adoptCore`。
  - **验收**：单测模拟下载临近超时后接管，确认不受下载阶段剩余时间截断。

- **C12 · `EmptyDirectory` 存在路径 TOCTOU（P2）** — [cleanup.go](../internal/configuration/cleanup.go)
  - **问题**：已通过 `os.OpenRoot(dir)` 固定目录句柄，但随后仍按字符串路径调用 `os.ReadDir(dir)`。
  - **方案**：改为通过 `root.Open(".")` 后的文件句柄执行 `ReadDir(-1)`。
  - **验收**：`internal/configuration` 现有清理测试及 `go test -race` 通过。

- **C13 · `desktopIPv6Available` 允许删光唯一 TUN 地址（P2）** — [inbounds.go](../internal/configuration/inbounds.go)
  - **问题**：仅检查 TUN `address` 是否含 `fdfe:dcba:9876::1/126`，未检查移除后是否仍有其他地址；纯 IPv6 TUN 自定义配置开启禁用 IPv6 会写出 `"address": []` 导致校验失败。
  - **方案**：`desktopIPv6Available` 要求同时存在至少一个不等于 `desktopIPv6` 的地址。
  - **验收**：单测覆盖仅含 `desktopIPv6` 与含双栈地址两种 TUN 配置。

#### 二、建议修复（C14–C20）

- **C14 · 前端交互与状态细节（P2–P3）** — [styles.css](../ui/src/styles.css)、[ServiceHostWindow.tsx](../ui/src/ui/ServiceHostWindow.tsx)、[ProfileConfiguration.tsx](../ui/src/ui/ProfileConfiguration.tsx)
  - 纯文本降级更新说明位于 `.update-release-notes` 下但未纳入 `user-select: text`，违背[文本选择规范](UI_DESIGN.md#控件与交互)；在 `styles.css` 选择器中补入 `.update-release-notes`。
  - 外部（CLI/TUI）切换档案后未清空 `rejected`，可能导致界面回跳显示旧失败项；在 `ServiceHostWindow.tsx` 增加 `useEffect(() => { setRejected(undefined) }, [profileId])`。
  - 编辑不可读本地配置并切换至预览页签时，空串仍触发 `previewDraft` 产生双错误；在 `ProfileConfiguration.tsx` 预览 effect 中对 `source === 'local' && local === undefined && error` 直接返回。

- **C15 · TUI 交互与文案规范偏差（P2–P3）** — [tui.go](../cmd/cli/tui.go)、[tui_terminal.go](../cmd/cli/tui_terminal.go)、[tui_pages.go](../cmd/cli/tui_pages.go)
  - `log.SetOutput(screen.logs)` 将带时间戳的 Go 原始日志直接写入底部反馈行，违背[文案规范](UI_DESIGN.md#文案规范)；TUI 期间改为 `log.SetOutput(io.Discard)` 并移除 `tuiLog` 管道。
  - 清理工作目录确认弹窗将路径拼在单行末尾，窄终端（约 < 65 列）会被截断；改为换行展示路径或路径前置。

- **C16 · WebUI 监听配置边界（P3）** — [auth.go](../internal/server/auth.go)、[main.go](../cmd/cli/main.go)
  - 无公网地址时从 `[::]:9091` 切到 `0.0.0.0:9091` 且未传 `--names`，`managementNames` 保留了 IPv6 字面量 `::1`，导致 IPv4 监听器宣告 `http://[::1]:9091/`；当 `address.Is4()` 时跳过非 IPv4 字面量。
  - `host.json` 尚未创建时 `sing-man webui listen --bind ... --names ...` 会静默丢弃 `--names`；改为报错提示或持久化 `Names`。

- **C17 · 中断下载后 `StateDir/cancel-*` 套接字残留（P3）** — [configuration.go](../internal/manager/configuration.go)
  - `apply-update` 在下载中被强杀或断电后，`cancel-<id>` Unix 套接字不会由 `cleanUpdateFiles` 清理；在无活跃更新时清理非目录的 `cancel-*` 文件。

- **C18 · Windows 卸载互斥锁窗口与安装器失败路径（P3）** — [main_windows.go](../cmd/gui/main_windows.go)、[installer.nsi](../cmd/gui/installer.nsi)
  - `--prepare-uninstall` 在 `requestQuit` 返回后即释放单实例互斥锁，随后执行 `restoreProxy` 与 `removeUserData` 存在并发启动竞态；保持持锁直至清理结束。
  - `installer.nsi` 全新安装进入 `failed:` 时补 `RMDir "$INSTDIR"` 避免空目录残留；`/UPDATE` 首次 `--desktop-quit` 失败后跳过 `failed:` 中的二次 15 秒等待。

- **C19 · 无用代码与冗余构建产物清理（P3）**
  - 删除 `Manager.Defaults`、worker 启动读取 `preferences.defaults.json` 及 `cmd/cli/build.sh` 对应拷贝（[manager.go](../internal/manager/manager.go)、[main.go](../cmd/cli/main.go)、[build.sh](../cmd/cli/build.sh)），同时消除直接 `go build ./cmd/cli` 启动 worker 失败的问题。
  - 移除未发布的 `sing-man-linux-x64.tar.gz` 产物构建，[check-server-packages.sh](../.github/scripts/check-server-packages.sh) 改为直接对比 `.deb` 与 `.apk` 内的二进制。
  - 清理前端死代码与无用键：`WindowTitleBar.tsx` 未用的 `maximize` prop 及图标导入、`ui/management.zh-Hans.json` 未用的 `"Preview profile"`、`ui/src/ui/text.ts` 未用的 `sourceSaved`/`operationTimedOut`、`ui/src/frontend.tsx` 未在外部引用的导出。
  - 清理 Go/Shell 死代码：`internal/manager/manager.go` 重复标准库的 `oneOf`（改用 `slices.Contains`）、`internal/apprelease/release.go` 恒为 `nil` 的 `progress` 参数、`shell/common/version.sh` 无调用方的 `version::gt`、`shell/installer/main.sh` 中已由参数校验覆盖的 `--file` 与 `--version` 互斥检查（同步重新生成 `shell/downloads/install-sing-man.sh`）、`.github/scripts/release.sh` 生成后即弃用的 `SHA256SUMS`。

- **C20 · 兼容与迁移残留代码退出（P3）**
  - 移除不再生成的旧版 `core-current.*` / `app-current.*` 清理逻辑与对应测试夹具（[core_update.go](../internal/manager/core_update.go)、[configuration.go](../internal/manager/configuration.go)、[manager_test.go](../internal/manager/manager_test.go)、[shell/installer/main.sh](../shell/installer/main.sh)）。
  - 退出前端已废弃字段与模式：`HostProfile` 上不再展示的 `nodeCount`/`skippedCount`/`used`/`total`/`expire`（[host.ts](../ui/src/ui/host.ts)，同步精简 `profile-copy.cjs`）、无读取方的 `HostSnapshot.updatedAt`（核对后端契约后移除），以及废弃的 `'common'` 端口模式（[types.ts](../ui/src/ui/types.ts)、[text.ts](../ui/src/ui/text.ts)、[model.ts](../ui/src/preview/model.ts)）。
  - **已处理**。按本轮确认的范围，仅核对 Sing Man 自身更新渠道。[发布脚本](../.github/scripts/release.sh) 停止生成 `latest.json`，保留三平台签名清单及其签名。历史发布未改动。

#### 三、可选优化与备忘（C21）

- **C21 · CI、文档与仓库杂项（P3）**
  - [.github/workflows/ci.yml](../.github/workflows/ci.yml) 的 `shellcheck` 补齐 `.github/scripts/{check-versions,check-server-packages,release,test-release-draft}.sh`。
  - 清理过时引用：[DEVELOPMENT.md](DEVELOPMENT.md) 移除已不存在的 `sing-man-frontend.html` 及 Tauri NSIS 模板许可头说明；[.gitignore](../.gitignore) 移除 `/js/*.user.js` 与 `target/`。
  - **暂不单列的小项**：快速连续修改外观设置时首错可能被后续成功静默覆盖（`useAppearance.ts`）、Windows Mica 切主题瞬闪（`AppearanceProvider.tsx`），以及 `internal/winservice` / `internal/configuration` / `internal/apprelease` / `internal/dashboard` 中仅包内使用的过度导出符号；按需随手收口。
  - **工作区已清理**。已移除未跟踪的旧 `desktop/` 和空 `server/` 目录，保留当前宿主依赖及 SVG 原稿。
