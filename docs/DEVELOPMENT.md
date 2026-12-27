# 开发规范

`ui/` 维护共享界面及契约。`cmd/gui` 承载 Windows GUI，`cmd/cli` 承载 Debian 和 OpenWrt 的 CLI、TUI 与 WebUI。宿主共用根 Go 模块中的业务规则，平台适配器负责差异。[前端设计](UI_DESIGN.md)

**0.1.2 开发中**　[开发台账](V0_1_2.md) · [更新修复方案](V0_1_2.md#01-开启下载加速后仍无法更新) · [端口诊断方案](V0_1_2.md#03-内核监听端口诊断) · [简化与交互优化](V0_1_2.md#04-代码简化与交互优化) · [发行验收](V0_1_2.md#发行验收) · [变更日志](CHANGELOG.md) · [0.1.1 归档](https://github.com/Leovikii/sing-man/tree/v0.1.1/docs)

[构建](#构建与验收) · [服务端](#服务端) · [下载](#内核下载与更新) · [脚本](#脚本开发) · [发行基础验收](#发行基础验收) · [发布](#发布)

## 前端宿主接入

浏览器经 `FrontendApp` 注入 `FrontendHost`，Windows Wails 将 Go 数据、事件和原生动作接到 `ServiceWindow`。新能力同步更新共享类型、默认值、宿主适配器和测试。[共享入口](../ui/src/frontend.tsx) · [契约](../ui/src/ui/host.ts) · [默认值](../ui/preferences.defaults.json)

- `read`、`execute` 返回宿主确认的快照；操作串行，异步结果以设备任务为准。`subscribe` 通知重读，无订阅时轮询，隐藏暂停、恢复刷新。OpenWrt 与 Debian 共用 HTTP 适配器，关键写入由服务端复核。
- 能力字段控制入口可见性（`false` 关闭，缺省不提供）。应用与内核分别报告更新状态；日志为纯文本，主题和语言默认跟随系统。
- Windows 由安装器注册按需服务，GUI 随启动令牌运行并通过服务管理连接；服务不可用时提示修复。UWP 环回豁免有实际变更时才写入，普通 GUI 使用同用户提权助手，已提权的 GUI 直接保存并回读确认。

[useHost](../ui/src/ui/useHost.ts) 合并 Wails 与 SSE 通知，按可见性和快照序号校准。日志与进度不刷新托盘。Linux 提交后调用 `change.Notify(change.State)` 更新受限目录中的 8 字节计数，快照前采样，SSE 发送 `state:<序号>`。锁冲突立即通知全量校准，无可信序号时补读。
共享界面的文本选择遵循[前端设计](UI_DESIGN.md)。标题、菜单和控件说明默认不可选，编辑和可复制的内容区单独开放。更新说明仅用于可用版本，日志只从检查失败和安装失败状态读取错误。

### Windows Mica

DWM 可用时启用 Mica，否则回退共享中性背景。首帧可读缓存，偏好以宿主回读为准。Mica、权限和原生服务须在实际宿主验收。

### Dashboard 接入

优先使用已有原生 `/dashboard/`，其次 Clash `/ui/`。GUI 默认自动补齐官方 Dashboard（仅写入运行副本，绑定 `127.0.0.1` 随机端口与随机密钥，不改原始配置，无需单独开关）；运行候选经 `sing-box check` 后交给内核。[上游配置](https://sing-box.sagernet.org/configuration/service/api/#dashboard)

- Windows 服务拒绝配置指定的 `services[].dashboard.download_url` 和 `experimental.clash_api.external_ui_download_url`。下载状态变更时立即唤醒探测，下载失败清空目标并显示失败原因。
- 确认监听套接字归属当前内核后再探测页面与 API；设置切换保留 iframe，内核会话变化时重载。
- Windows 用户回环面板可直连，其余使用独立回环代理端口；Debian/OpenWrt 使用管理监听地址上的独立端口，管理入口以一次性链接换取独立面板 Cookie，代理校验归属后向内核注入认证，不转发管理凭据。Linux 面板上游须显式监听 `127.0.0.1`。

### 不限端口覆盖

Debian 与 OpenWrt 共用端口范围和日志级别覆盖（WebUI 启用且覆盖总开关开启时生效）；Windows GUI 可选覆盖由总开关控制，官方 Dashboard 补齐独立生效。所有覆盖仅写入运行副本，档案独立保存开关（默认关闭）。

Go 按档案原文判定可用项，剔除逻辑规则中针对 `direct` / Windows `bridge` 的取反目的端口旁路分支，其余规则、DNS 与分流保持原样。候选经校验且运行时就绪后才提交，失败回退；模板不兼容时保留已应用版本并提示关闭覆盖后更新。

## 构建与验收

两端统一使用 Go 1.27.5、Node.js 26.15.0 LTS、pnpm 12.29.0 和 TypeScript 7.0.2。CI 从 go.mod 和 package.json 读取 Go 与 pnpm 版本。更新依赖后同步锁文件，在 Windows 和 Linux 验证冻结安装。

发行脚本在 Vite 构建后用 [compress.mjs](../ui/compress.mjs) 压缩内嵌 JS 和 CSS。[共享资源处理](../ui/assets.go) 对支持 gzip 的请求直接返回压缩内容，其他请求按需解压。单独运行前端构建仍生成常规静态文件。

在仓库根目录运行 `pnpm install --frozen-lockfile`。Playwright Core 随锁文件安装，使用系统浏览器。按阶段选择检查，命令输出各阶段耗时。

| 阶段 | 入口 | 范围 |
| --- | --- | --- |
| 日常 | `pnpm test:quick` | 默认对比 HEAD，包含未跟踪文件。检查分支可追加基线提交。按[变更路径](../.github/scripts/checks.mjs)选择本机测试，干净工作区默认只检查差异 |
| 合并前 | Windows、Linux 各跑 `pnpm test:full` | 两端前端单测与类型检查。Windows 跑 Edge、GUI 构建、Go 测试和 WebView2。Linux 跑 WebUI 构建、Go 普通与竞态测试、vet 和安装脚本 |
| 发行候选 | [CI](../.github/workflows/ci.yml) 与[发行基础验收](#发行基础验收) | 另验安装升级、回退、签名、虚拟机和独立真机，记录提交、平台、缓存命中和总耗时 |

向 `main` 提交 PR 时，Windows 原生、Edge、Linux 和脚本任务按路径并行。共享 UI、根锁文件或工作流改动跑完整矩阵。`Main branch gate` 拒绝选中任务失败或跳过。PR 使用未签名 Windows 评审件和临时签名密钥。Go、pnpm 复用缓存，OpenWrt SDK 和镜像每次校验摘要，测试结果不复用。Windows 优先复用 NSIS 3.11。

### Windows

Windows 使用 [Wails v3.1.0 正式版](https://github.com/wailsapp/wails/releases/tag/v3.1.0)。真实内核测试需在隔离安装中先经 GUI 下载官方内核，关闭 GUI 后设置 `SING_MAN_TEST_INSTALLED_SERVICE=1` 运行。涉及服务生命周期的改动须在物理机验证系统代理恢复与睡眠唤醒；稳态服务私有工作集目标 ≤ 10 MB、空闲 CPU 接近 0%、无周期性定时器唤醒。

GUI 记录 Sing Man 事件，Dashboard 提供内核日志。开启自动连接后，运行时服务监听物理默认路由和电源，确认代理交接与策略后才暂停。停核后 GUI 等待恢复，智能模式同时监听连通性，换网或唤醒时重检。智能与始终互切保留等待。启动成功、手动停止或关闭自动连接后释放 GUI 监听。手动停止后须再次手动启动或重启成功才恢复策略。

首次登录自启默认进入托盘，自动连接默认「智能」，分别保存。托盘隐藏时保留草稿，暂停面板连接和后台刷新。退出保护等待前端 3 秒，无响应时使用默认拒绝的系统确认。更新助手超过 5 分钟提示结果待确认，进程退出前保留互斥与暂存，不强杀。

本地运行 `./cmd/gui/build.ps1` 默认生成 `output/windows-review/sing-man-windows-x64-<version>-review-setup.exe` 并输出 SHA-256。评审件保留目标版本号，同版正式包上线后需手动覆盖安装。CI 与发行构建加 `-Release`，使用公开附件名。

以下安装测试仅在可还原的独立 Windows 环境执行。

```powershell
./cmd/gui/build.ps1
$version = (Get-Content -Raw VERSION).Trim()
./.github/scripts/check-windows-install.ps1 "output/windows-review/sing-man-windows-x64-$version-review-setup.exe"
```

#### 笔记本节能验收

涉及托盘、后台刷新或电源管理的改动，结合代码审计、历史窗口复用及物理机采样验收长期节能机制。安装、预热、清理另计。电池供电，固定网络、亮度及电源策略。约 15 分钟依次测退出 3 分钟、托盘停核 2 分钟、托盘带核 4 分钟、合盖现代待机 5 分钟、恢复 1 分钟。合盖前停止采样并释放测试用电源请求。

- 排除启停瞬态，GUI、服务各自平均 CPU ≤ 0.1%（进程 CPU 时间除以经过时间及逻辑处理器数），服务私有工作集 ≤ 10 MB。分列 WebView2 与内核。核对托盘面板断连、无持续无效磁盘活动，审计低频任务、重试退出条件和定时器。
- 核对 SleepStudy、唤醒源及电源请求，确认程序未主动唤醒或持续阻止低功耗。恢复后验证代理可用、无持续重试，结合窗口复用记录判断资源释放。异常或证据缺失只补测对应项。
- 以上通过即可关闭机制验收。短时整机放电量仅作辅助，不推算应用增量、整夜耗电或续航。量化续航另做同条件长时对照，不作为常规发版门槛。

#### 安装包

- 安装包以管理员权限运行（`RequestExecutionLevel admin`），固定安装至 `%ProgramFiles%\Sing Man`，通过原生 Win32 API 注册按需服务 `sing-man-service` 并初始化受保护目录 `%ProgramData%\Sing Man\`（严禁经 `powershell.exe`/`cmd.exe`/`sc.exe` 注册服务）。[NSIS 安装流程](../cmd/gui/installer.nsi)
- 交互安装与 `/UPDATE` 原位升级校验完成后，以当前桌面用户身份启动 GUI 并自动关闭窗口。普通 UAC 桌面使用 Explorer 的中完整性令牌。已提权桌面仅允许同一用户的高完整性令牌回退启动。启动失败提供重试，普通静默安装不拉起 GUI。`/UPDATE` 保留设置与内核数据并同步服务版本。
- 不得捆绑 WebView2 运行库或引导程序；缺失时从 Microsoft 下载、验签并安装，失败允许重试。引导程序在受保护的 `%ProgramData%\Sing Man\webview-*` 临时目录中运行，正常完成后清除。缺失路径仅做代码核查，安装验收在已装 WebView2 的环境进行（覆盖断网安装）。
- 快捷方式、卸载键和卸载程序均纳入安装事务。注册完成后替换暂存的卸载程序，成功时检查无 `.old` 和 `.new`。桌面清理助手超时 30 秒后终止。内核更新提交后的备份清理遇占用重试，仍失败则记录并在后续启动重试。
- 卸载前先退出程序清理内核与代理，再注销服务并清除程序、服务及用户数据。安装器、卸载器、服务及主程序共用品牌 ICO 与 PE 版本元数据。

### Linux 打包与测试

使用匹配目标固件的 OpenWrt SDK。`cmd/cli/build.sh` 嵌入前端与共享默认值，APK 和 DEB 共用同一 ELF。

```sh
bash cmd/cli/build.sh output/packages /path/to/sdk
bash .github/scripts/check-server-packages.sh output/packages /path/to/sdk
```

容器检查包和 CLI，虚拟机或实机验证原生服务、卸载重装、管理网访问及固件升级。用标准输入传密码执行 `cmd/cli/tests/integration/smoke.sh <http-origin> <expected-version> [OpenWrt|Debian] [username]` 做冒烟验证，并用独立测试密钥验证签名与篡改拒绝。[签名](#签名)

## 服务端

OpenWrt 经 procd、UCI、ubus 适配，Debian 经 systemd、journalctl 适配；两者共用 `cmd/cli`、`internal/server`、`internal/manager`、`internal/platform`。

[安装器](../shell/installer/main.sh)与 [Go 入口](../internal/platform/platform.go)按 `/etc/openwrt_release` 或 `os-release` 中的 `ID`、`ID_LIKE` 识别平台家族，再检查所需命令和运行环境。兼容发行版复用 `openwrt` 或 `debian` 的安装包、清单和内核下载渠道。[系统要求](SERVER.md#install)

### 独立脚本边界

安装脚本只安装和卸载 Sing Man。Go 后端管理内核、WebUI 和凭据。公开命令分为 `app`、`core`、`webui`、`config`、`override`。[命令用法](SERVER.md) · [脚本开发](#脚本开发) · [CLI 验收](#linux-打包与测试)

### 权限与访问

- 无特权 `serve` 经受限 Unix socket 调用特权 `worker`，校验对端身份与固定消息类型；SSH 与 WebUI 写入共用操作及设备锁。
- 登录限速并限制请求体。UI/API 校验 Host，写入校验来源与 CSRF。主机专属 Cookie 使用 `HttpOnly` 和 `SameSite=Strict`，以持久密钥验签，有效期 90 天。剩余不足 30 天时，打开 WebUI 或成功的前台写操作续期。退出清除本地 Cookie 并撤销关联事件流和面板授权，改密或重置使所有副本失效。[HTTP 路由](../internal/server)
- 管理接口保留完整 `address`，各端明文展示，日志和错误脱敏。订阅仅用无内嵌凭据的公网 HTTPS 和系统信任库，无私网白名单或额外 CA。使用 `User-Agent: sing-box`，逐跳校验重定向、地址与大小。

### 配置与设备状态

三端共用 [Go 配置规则](../internal/configuration)。数据目录为 Windows `%LOCALAPPDATA%\Sing Man` 或 Linux `/etc/sing-man`。`settings.json` 保存偏好，备份档案须同时保留 `profiles/index.json` 和全部引用的 `profiles/<UUID>.json`。只按索引和合法 UUID 定位，单份上限 4 MiB。Linux 档案目录及文件权限分别为 `0700`、`0600`。原文和索引可能含凭据，验收材料须脱敏。

- 首份有效档案选中后保持停核，后续新增不自动切换。改名只写索引，保留更新时间。非活动档案不干扰内核。删除当前项先停核，不自动选下一项。
- 导入、更新、切换和启动均按宿主规则校验。覆盖和面板参数只作用于运行副本。提交前复核目标元数据、正文及生效摘要，拒绝过期写入。Windows 核对索引版本，Linux 合并到锁内最新索引。临时写入、同步并原子替换，运行中确认就绪后提交。失败恢复原文、索引和运行状态，回滚失败保留事务并阻止覆盖。单项损坏仍允许修复或删除。
- Windows 代理恢复前保留 `runtime/proxy.json`。Linux 按 systemd 或 UCI 确定生效路径，默认 `/etc/sing-box/config.json`。接管前备份、事务和回退包存于 Debian `/var/lib/sing-man` 或 OpenWrt `/usr/lib/sing-man/state`。
- OpenWrt [固件升级保留清单](../cmd/cli/packaging/openwrt/keep.conf)在状态目录中只备份 `device.json` 和 `core-origin.json`，排除缓存、回退包和未完成事务。
- 清理仅限停核且无未结事务时的内核工作目录，保留根目录和权限。Windows 限当前用户的服务工作目录，拒绝重解析点。Linux 限 `/var/lib/sing-box` 或 `/usr/share/sing-box`，拒绝链接、挂载点和含生效配置的目录。数据目录只读展示，启动时只清理任务自身暂存。

### 远程节点与预览

- 保存档案须显式指定 `source`。仅在 `windows` 和 `linux` 两种已知模板间重建。缺失或未知标识不得触发自动转换或覆盖原文。合成时仅填充 `proxy` 成员并追加节点，保留其余模板原文。两端 TUN MTU 跟随内核默认值。

- [节点转换](../internal/configuration/nodes.go)只重建可独立连接的有效节点，过滤分组、链式引用和上游路由，稳定去重标签并同步 `proxy` 成员。无有效节点则拒绝提交。使用[平台模板](../internal/configuration/templates)，Windows 保留 `bridge`，Linux 保留 `auto_redirect` 和 `bypass`。只保存合成后的完整 JSON。同平台升级、重启和切换沿用原文，订阅成功更新才使用新模板，跨平台按目标模板重建并校验。
- [预览](../internal/configuration/preview.go)不落盘。已保存且来源、地址未变时可离线查看。新远程结果仅在内存保留最近一份，最长 5 分钟。保存核对来源、地址和摘要，缓存失效后重取并比对，内容变化要求重新预览。正式提交仍执行内核校验，主动更新重新下载。

### Linux 启动与接管

- 无有效配置或外部配置来源未确认时禁止启动和重启，仍允许停止。接管外部配置须核对备份路径、原文及入站。删除选中档案时，生效摘要为空则只更新档案和索引，不改系统配置及自启。摘要冲突时拒绝删除。

- 首次进入 TUI 自动初始化并打开内核页。安装和初始化均不自动安装或升级内核。WebUI 默认关闭，启用后默认监听 `[::]:9091`，监听变更通过健康检查后提交。重复初始化保留选择。[SSH 用法](SERVER.md#webui-management)
- 首装内核默认开机自启并延迟 30 秒。无有效配置时只保存偏好，首次配置生效后按偏好启用。延迟任务遇到设备锁忙时通常等待 27 秒，程序或内核更新中最多等待约 12 分钟，拿锁后复查手动停机标志、启动偏好及配置。原生自启与延迟任务互斥，设置不改变当前运行状态，升级不覆盖用户选择。卸载时恢复原生设置。
- 识别已有包、二进制与服务。启动、更新和卸载共用 [checkCoreProcess](../internal/manager/core_update.go)，仅排除已确认的版本查询和配置校验。独立运行实例或身份不明时拒绝操作。

### 安装、更新与卸载

- 应用包安装前用清单验签（绑定产品、版本、平台、架构、文件名、大小、SHA-256），拒绝降级，稳定通道拒绝预发行；更新仅走无内嵌凭据 HTTPS 且默认拒绝内网地址（私有源限于其配置主机与端口）。[签名](#签名) · [内核下载与更新](#内核下载与更新)
- 检查更新及下载订阅前短暂持锁复核忙状态，网络请求期间释放锁，提交时再次持锁校验。只允许持锁方判定排队更新超时。内核和配置的未完成事务仍须先恢复。关闭 WebUI 时遇到外部修改的运行配置，保留文件并继续关闭。
- 下载期间保留操作锁，仅允许按目标与任务 ID 取消当前下载。Linux 更新进程通过专用 Unix 套接字接收请求，Windows 取消对应上下文。安装准备就绪后关闭取消入口，再进入安装。
- Linux 0.1.0 更新器持锁准备当前版本的已验证包，安装失败或中断时自动回退。私有源根目录提供目标版本，`v<当前版本>/` 提供当前版本的清单、签名和安装包。缺包时预检停止。
- 自 0.1.1 起，[Linux 更新器](../internal/manager/app_update.go)只取目标版本，保留空间检查、验签和设备锁，由 apt 或 apk 安装。安装后核对版本，已启用 WebUI 时检查服务就绪。失败时报告原因并提示[覆盖安装](SERVER.md#reinstall-in-place)。安装脚本持锁检查排队时间，允许超过 60 秒且已释放锁的程序更新任务进行覆盖安装，仍阻止未完成的内核和配置事务。Windows 安装器保留本地备份回滚。
- OpenWrt 固件保留清单覆盖配置与凭据（刷机前用 `sysupgrade -l` 核查）；Debian/OpenWrt 卸载清理 Sing Man 自身数据，保留独立管理的系统 sing-box。[设备维护](SERVER.md#update-and-uninstall)

## 内核下载与更新

- 手动安装 DEB、APK 与脚本安装后都必须能查更。程序和脚本各自使用内嵌公钥，忽略旧 `/etc/sing-man/release.pub`。验收覆盖无外部公钥、遗留错误公钥和签名篡改。
- Windows、Debian、OpenWrt 共用同一组件从 SagerNet 官方 GitHub Release 发现、选择、下载并校验 sing-box（默认最新稳定版，开启内核预览纳入预发行），校验文件名、大小及 GitHub SHA-256 后交给平台安装；禁止固定首装版本或调用上游脚本。
- 验收覆盖稳定/预览、直连/代理、代理失败、错误架构与摘要不符。

### 下载加速

[已知问题与复测范围](V0_1_2.md#01-开启下载加速后仍无法更新)

三平台共用 Go 下载逻辑，`updates.accelerate` 默认开启，保留已保存的关闭选择。查更 API、发行说明和内核校验文件始终直连。官方程序清单、清单签名及程序与内核安装包（含回退包）按下载任务开始时的设置使用 gh-proxy。私有源、订阅、面板和规则集不走该端点。保留验签和摘要校验，失败不自动切换线路。直连指不经 gh-proxy。官方更新遵循 Windows 当前用户手动系统代理或 Linux HTTPS_PROXY、NO_PROXY，不解析 PAC，不自动发现代理，不新增设置。代理仅用于允许的官方目标，逐跳校验。Debian 的临时更新单元按名称传递代理变量，不把值写入命令行。Windows 服务独立核验内核元数据，使用服务账户上下文。私有源与订阅维持原有边界。

CLI 安装脚本独立于应用设置，默认加速官方程序清单、签名和安装包。交互拒绝或传入 `--direct` 可直连。仅在加速请求遇到非 404 错误时提示改用直连。内核 CLI 的 `--direct` 仅覆盖本次下载。

## 脚本开发

安装脚本统一使用简洁英文。菜单用动词短语，确认标明默认选项，错误说明原因和可行的下一步。保留必要的版本、路径、错误码和清除范围。TUI 与 WebUI 共用语言偏好。跟随系统时分别读取终端和浏览器语言。

在线安装和本地包安装共用验签及版本检查。包校验通过后取得设备锁，在调用包管理器前读取已装版本，允许同版重装，拒绝降级。发布流程按元数据提交 SHA 回读并逐字节核验。

CLI 安装器优先使用系统工具（OpenWrt 使用 `jsonfilter` 与 `sort`，联网使用 `curl` 约束 HTTPS 与超时），仅补齐缺失的下载/验签/并发锁依赖，预检磁盘空间后安装并交由 `sing-man` 初始化。[安装说明](SERVER.md#install) · [安装器](../shell/installer/main.sh)

### 构建与验签

```sh
bash shell/build.sh output/shell
bash shell/tests/installer.sh
go test ./cmd/sign ./internal/apprelease
```

脚本版本独立维护于 `shell/installer/VERSION`。修改后运行 `bash shell/build.sh` 并将 `output/shell/install-sing-man.sh` 同步至 `shell/downloads/`，CI 校验一致性并随 `shell-downloads` 产物交付签名版。

## 发行基础验收

每次发行（含预发行、重发）按下表在[版本记录](V0_1_2.md#发行验收)中逐项验收。共享逻辑、组件或契约变更须回归全部受影响宿主。记录提交、产物、平台、步骤和证据。模拟与真实结果分列，历史结论不继承。未验证标待验，不适用注明原因。

| 项目 | 要求 |
| --- | --- |
| 契约 | 对照原生桥接与 HTTP 的类型、字段、空值和失败语义。适配器丢弃无业务含义的返回值。模拟按真实行为返回，未定义调用报错。 |
| 宿主 | GUI 使用生产前端、WebView2、Wails 和 Go 后端。WebUI 连接真实 HTTP 后端。TUI 在终端或伪终端运行实际程序。复用 Playwright 和隔离环境。 |
| 操作 | 每步等待完成，核对界面、后端和后续交互。捕获未处理异常、Promise 拒绝与空白根节点。验证失败恢复、重启持久化及退出清理。 |
| 发布门槛 | 单元测试、静态检查、契约、三端适用基础回归和安装卸载须通过，已知 P0、P1 故障清零。缺必验环境阻断发布。特殊硬件和长期能耗等扩展项列明后可在预发行后继续。 |

CI 和发布工作流复用[宿主测试](../.github/actions/host-tests/action.yml)。[Edge 回归](../.github/actions/browser-tests/action.yml)可用 `pnpm test:browser` 单跑。八组独立用例双并发，真实窗口操作串行。Windows 完整测试使用独立调试程序、临时数据目录和本机端口 19783，先退出其他实例。Linux 打包后运行 `CI=true bash .github/scripts/check-openwrt.sh output/packages/*.apk node cmd/cli/tests/toolbar.cjs`，使用 QEMU、Chrome 和本机端口 19784，[脚本](../.github/scripts/check-openwrt.sh)校验镜像摘要，在临时 OpenWrt 中安装本次 APK、运行 TUI、验证默认关闭、显式开启 WebUI、完成浏览器回归并卸载。仍须按表补齐未覆盖的操作和平台。

### 公开源验收

每个目标版本最多发起 **3 次真实程序查更 API 请求**，Windows、Debian、OpenWrt 各最多 1 次，只留给真实客户端自动选版。按平台在版本台账登记目标版本、基线、线路、时间、已用次数和结果。发起前先登记占用，超时、失败也计次。换机器、换线路、重建虚拟机、跨天或重跑均不重置。未测平台的额度不转用。此限制只用于验收，不改变用户操作和正常查更策略。

1. **离线回归**。开发、CI 和故障注入使用本地服务或模拟传输。覆盖稳定版、预发行、代理、两条下载线路、错误重试、篡改与超时。运行 `go test ./internal/apprelease` 和 `bash shell/tests/installer.sh`。不得用真实 API 做连通性预检、轮询、复现限流或探测剩余额度。
2. **一次自动选版**。从本次发行标签确定预期版本，复用已校验的旧版基线。每个平台只在一条线路上运行一次真实客户端查更并升级。Linux 使用 `sing-man app update`，Windows 将启动自动检查纳入计数，已有结果就直接使用。若旧客户端会重复请求，先用模拟源覆盖该流程，真实下载改用指定版本，未验证的自动选版单列。
3. **复用版本**。另一条线路、独立下载校验、覆盖安装及下载失败后的复测均传入同一版本（去掉标签前缀 `v`）。Linux 使用 `sing-man app update --version "$version"`，在线脚本使用 `sh install-sing-man.sh install --version "$version" --accelerate` 或 `--direct`。在独立旧版快照验证另一条升级线路。Windows 复用已选版本。仍须各自验证清单、签名和包摘要。内核测试另用模拟 Release 或复用已解析的官方资产，避免按平台、线路重复请求上游 API。
4. **本地验收**。用 `sing-man app update-status` 查看本地进度，用 `sing-man version`、Windows 已安装版本、服务状态与配置摘要确认结果。禁止升级后再次查更。遇到 403、429、503 或超时，保留失败阶段和已有响应头，停止真实查更，按需仅重试失败的下载步骤。自动选版失败与指定版本安装成功分列，不得互相替代。

## 发布

开发阶段切换时同时更新本页顶部目标、`VERSION`、三个前端包版本和变更日志首节。产品版本格式为 `X.Y.Z`，预发行追加 `-alpha.N`、`-beta.N` 或 `-rc.N`，各数字取 0–65535，不带前导零。按语义版本判断升级。Windows 的第四段记录预发行序号，正式版为 0，另用 PE 标志区分预发行。

合入前运行 `bash .github/scripts/check-versions.sh origin/main`。产品改动须高于主分支版本，纯文档和测试维护可同版。独立安装脚本单独计版，修改后更新 `shell/installer/VERSION`，运行 `bash shell/build.sh` 并将生成的 `output/shell/install-sing-man.sh` 同步到 `shell/downloads/`。

`VERSION` 对应标签 `v<version>`，合入 `main` 后由 CD 从同一提交并行执行 Windows、Linux 和 Edge 任务。全部通过后汇总产物，单独签署并验证 Ed25519 清单，再验收草稿并发布（Alpha/Beta/RC 标为预发行）。所有新发行使用可编辑 GitHub Release（关闭 Release immutability），工作流默认只读、仅发布任务授予 `contents: write`。续跑草稿或同版本重发时从 `main` 手动触发并指定标签、源提交 SHA（仅替换已有发行时另填 `replace_release_id`）。[发布工作流](../.github/workflows/release.yml)

自 `v0.1.0` 起保留各正式版的 Release、标签、安装包、清单和签名。从 Linux 0.1.0 内置升级时，执行升级的仍是 0.1.0 更新器，需要 0.1.0 的回滚包。

公开附件仅含以下带版本号安装包，签名清单存放在 `release-metadata` 分支 `releases/v<version>/`：

| 平台 | 附件 |
| --- | --- |
| Windows x64 | `sing-man-windows-x64-<version>-setup.exe` |
| Debian amd64 | `sing-man-debian-amd64-<version>.deb` |
| OpenWrt x86_64 | `sing-man-openwrt-x86_64-<version>.apk` |

### 签名

- Windows、Debian、OpenWrt 共用 [Ed25519 公钥](../internal/apprelease/release-public.pem)（SPKI PEM）。[Go 签名工具](../cmd/sign/main.go) 读取 PKCS#8 PEM 私钥，核对公钥后对清单原始字节签名并回验。`.manifest.ed25519` 为 64 字节二进制文件。保留原始换行，不做 Base64 转换。[验签](../internal/apprelease/manifest.go)
- GitHub 仓库 Settings → Environments → `release` → Environment secrets 中设置 `RELEASE_SIGNING_PRIVATE_KEY`，完整粘贴包含首尾标记的多行私钥，仅允许 `main`。不要配置为普通 Variable，不把私钥存入仓库、日志或附件。PR 使用独立临时密钥。私钥缺失、解析失败或公私钥不匹配会终止签名。
- Debian 与 OpenWrt 首装分别使用 `openssl` 和 `openssl-util` 提供的 OpenSSL 3 命令验签。Windows 当前无证书，若以后配置 Authenticode，先签安装包再计算清单摘要。独立清单不替代 APK 原生签名。

## 无限期暂缓

- 暂缓建立独立于单一 API 的内核发行元数据信任链。[历史方案](https://github.com/Leovikii/sing-man/blob/c9395437a02a8eabc71599a23c0e4ef91a3094fe/docs/ALPHA_9_PLAN.md#1-内核下载信任链与安装包校验)

## 资源来源

Sing Man 的[共享图标](../ui/src/assets/sing-man.svg)和 [Windows 托盘图标](../cmd/gui/assets/source/)均保留 SVG 原稿，ICO 和 PNG 从原稿派生。不得删除 SVG 原稿，迁移目录时同步更新引用。
