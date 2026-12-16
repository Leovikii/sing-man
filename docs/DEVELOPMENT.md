# 开发规范

`ui/` 维护共享界面及契约。`cmd/gui` 承载 Windows GUI，`cmd/cli` 承载 Debian 和 OpenWrt 的 CLI、TUI 与 WebUI。宿主共用根 Go 模块中的业务规则，平台适配器负责差异。[前端设计](UI_DESIGN.md)

**当前计划**　[0.1.0-rc.2 开发方案](RC_2_PLAN.md) · [RC 2 验收台账](RC_2_PROGRESS.md) · [Windows 试用反馈](RC_2_PLAN.md#windows-试用反馈) · [界面文案审计](RC_2_PLAN.md#界面文案审计) · [配置流程与新增文案](RC_2_PLAN.md#配置流程与新增文案审计) · [预览删减审计](RC_2_PLAN.md#预览代码删减审计) · [试用反馈实施范围](RC_2_PLAN.md#试用反馈实施范围) · [全仓审计修复](RC_2_PLAN.md#rc2-a1-全仓代码与性能审计修复) · [TUI 对齐优化](RC_2_PLAN.md#rc2-t1-tui-布局与控件对齐优化)

**0.1.0 原发行记录（已撤回）**　[开发方案](https://github.com/Leovikii/sing-man/blob/c3060593c44375447e500c0d32150a22e8abb76f/docs/V0_1_0_PLAN.md) · [验收台账](https://github.com/Leovikii/sing-man/blob/c3060593c44375447e500c0d32150a22e8abb76f/docs/V0_1_0_PROGRESS.md)

**版本记录**　[变更日志](CHANGELOG.md) · [RC 1 结项台账](https://github.com/Leovikii/sing-man/blob/4355e2dc413a6c73b31136bf1e2a7ff913509c6d/docs/RC_1_PROGRESS.md) · [Beta 2 结项台账](https://github.com/Leovikii/sing-man/blob/302e8aaf84b01cf2c09117377c5fa7a2036d52f4/docs/BETA_2_PROGRESS.md)

## 前端宿主接入

浏览器经 `FrontendApp` 注入 `FrontendHost`，Windows Wails 将 Go 数据、事件和原生动作接到 `ServiceWindow`。新能力同步更新共享类型、默认值、宿主适配器和测试。[共享入口](../ui/src/frontend.tsx) · [契约](../ui/src/ui/host.ts) · [默认值](../ui/preferences.defaults.json)

- `read`、`execute` 返回宿主确认的快照；操作串行，异步结果以设备任务为准。`subscribe` 通知重读，无订阅时轮询，隐藏暂停、恢复刷新。OpenWrt 与 Debian 共用 HTTP 适配器，关键写入由服务端复核。
- 能力字段控制入口可见性（`false` 关闭，缺省不提供）。应用与内核分别报告更新状态；日志为纯文本，主题和语言默认跟随系统。
- Windows 由安装器注册按需服务，GUI 随启动令牌运行并通过服务管理连接；服务不可用时提示修复。UWP 环回豁免有实际变更时才写入，普通 GUI 使用同用户提权助手，已提权的 GUI 直接保存并回读确认。

共享界面的文本选择遵循[前端设计](UI_DESIGN.md)。标题、菜单和控件说明默认不可选，编辑和可复制的内容区单独开放。更新说明仅用于可用版本，日志只从检查失败和安装失败状态读取错误。

### Windows Mica

DWM 可用时启用 Mica，否则回退共享中性背景。首帧可读缓存，偏好以宿主回读为准。`sing-man-frontend.html` 仅用于离线评审，Mica、权限和原生服务须在实际宿主验收。

### Dashboard 接入

优先使用已有原生 `/dashboard/`，其次 Clash `/ui/`。GUI 默认自动补齐官方 Dashboard（仅写入运行副本，绑定 `127.0.0.1` 随机端口与随机密钥，不改原始配置，无需单独开关）；运行候选经 `sing-box check` 后交给内核。[上游配置](https://sing-box.sagernet.org/configuration/service/api/#dashboard)

- Windows 服务拒绝配置指定的 `services[].dashboard.download_url` 和 `experimental.clash_api.external_ui_download_url`。下载状态变更时立即唤醒探测，下载失败清空目标并显示失败原因。
- 确认监听套接字归属当前内核后再探测页面与 API；设置切换保留 iframe，内核会话变化时重载。
- Windows 用户回环面板可直连，其余使用独立回环代理端口；Debian/OpenWrt 使用管理监听地址上的独立端口，管理入口以一次性链接换取独立面板 Cookie，代理校验归属后向内核注入认证，不转发管理凭据。Linux 面板上游须显式监听 `127.0.0.1`。

### 不限端口覆盖

Debian 与 OpenWrt 共用端口范围和日志级别覆盖（WebUI 启用且覆盖总开关开启时生效）；Windows GUI 可选覆盖由总开关控制，官方 Dashboard 补齐独立生效。所有覆盖仅写入运行副本，档案独立保存开关（默认关闭）。

Go 按档案原文判定可用项，剔除逻辑规则中针对 `direct` / Windows `bridge` 的取反目的端口旁路分支，其余规则、DNS 与分流保持原样。候选经校验且运行时就绪后才提交，失败回退；模板不兼容时保留已应用版本并提示关闭覆盖后更新。

## 构建与验收

`main` 的 PR 由 `Main branch gate` 汇总检查，共享 UI、根锁文件或发布流程变更跑完整矩阵。PR 使用未签名 Windows 评审件和临时签名密钥。[CI](../.github/workflows/ci.yml)

两端统一使用 Go 1.27.5、Node.js 26.15.0 LTS、pnpm 12.29.0 和 TypeScript 7.0.2。CI 从 go.mod 和 package.json 读取 Go 与 pnpm 版本。更新依赖后同步锁文件，在 Windows 和 Linux 验证冻结安装。

发行脚本在 Vite 构建后用 [compress.mjs](../ui/compress.mjs) 压缩内嵌 JS 和 CSS。[共享资源处理](../ui/assets.go) 对支持 gzip 的请求直接返回压缩内容，其他请求按需解压。单独运行前端构建仍生成常规静态文件。[性能与体积记录](RC_2_PROGRESS.md#依赖与性能复核清单)

### Windows

Windows 使用 [Wails v3.1.0 正式版](https://github.com/wailsapp/wails/releases/tag/v3.1.0)。真实内核测试需在隔离安装中先经 GUI 下载官方内核，关闭 GUI 后设置 `SING_MAN_TEST_INSTALLED_SERVICE=1` 运行。涉及服务生命周期的改动须在物理机验证系统代理恢复与睡眠唤醒；稳态服务私有工作集目标 ≤ 10 MB、空闲 CPU 接近 0%、无周期性定时器唤醒。

GUI 日志页记录 Sing Man 事件，sing-box 日志由 Dashboard 提供。启用自动连接时，服务在内核运行期间按需监听物理默认路由与电源事件。停核后由 GUI 监听恢复条件，`smart` 还监听连通性变化，智能待机保留事件监听，换网或唤醒时重新检测。启动成功、手动停止或关闭自动连接后释放 GUI 监听。手动停止取消本次恢复，直到下一次手动启动或重启成功后才重新启用策略。

```powershell
pnpm install --frozen-lockfile
./cmd/gui/build.ps1
go test ./ui ./cmd/gui ./cmd/winservice ./internal/apprelease ./internal/configuration ./internal/corefetch ./internal/dashboard ./internal/downloadprogress ./internal/winservice
pnpm test
$version = (Get-Content -Raw VERSION).Trim()
./.github/scripts/check-windows-install.ps1 "output/windows/sing-man-windows-x64-$version-setup.exe"
```

#### 安装包

- 安装包以管理员权限运行（`RequestExecutionLevel admin`），固定安装至 `%ProgramFiles%\Sing Man`，通过原生 Win32 API 注册按需服务 `sing-man-service` 并初始化受保护目录 `%ProgramData%\Sing Man\`（严禁经 `powershell.exe`/`cmd.exe`/`sc.exe` 注册服务）。[NSIS 安装流程](../cmd/gui/installer.nsi)
- 交互安装与 `/UPDATE` 原位升级校验完成后，以当前桌面用户身份启动 GUI 并自动关闭窗口。普通 UAC 桌面使用 Explorer 的中完整性令牌。已提权桌面仅允许同一用户的高完整性令牌回退启动。启动失败提供重试，普通静默安装不拉起 GUI。`/UPDATE` 保留设置与内核数据并同步服务版本。
- 不得捆绑 WebView2 运行库或引导程序；缺失时从 Microsoft 下载、验签并安装，失败允许重试。引导程序在受保护的 `%ProgramData%\Sing Man\webview-*` 临时目录中运行，正常完成后清除。缺失路径仅做代码核查，安装验收在已装 WebView2 的环境进行（覆盖断网安装）。
- 快捷方式、卸载键和卸载程序均纳入安装事务。注册完成后替换暂存的卸载程序，成功时检查无 `.old` 和 `.new`。桌面清理助手超时 30 秒后终止。内核更新提交后的备份清理遇占用重试，仍失败则记录并在后续启动重试。
- 卸载前先退出程序清理内核与代理，再注销服务并清除程序、服务及用户数据。安装器、卸载器、服务及主程序共用品牌 ICO 与 PE 版本元数据；更新上游 NSIS 模板须保留 MIT / Apache-2.0 许可头。[上游](https://github.com/tauri-apps/tauri/blob/tauri-bundler-v2.9.4/crates/tauri-bundler/src/bundle/windows/nsis/installer.nsi)

### Linux 打包与测试

使用匹配目标固件的 OpenWrt SDK。`cmd/cli/build.sh` 嵌入前端与共享默认值，APK 和 DEB 共用同一 ELF。

```sh
pnpm install --frozen-lockfile
bash cmd/cli/build.sh output/packages /path/to/sdk
go test ./...
go vet ./...
```

容器检查包和 CLI，虚拟机或实机验证原生服务、卸载重装、管理网访问及固件升级。用标准输入传密码执行 `cmd/cli/tests/integration/smoke.sh <http-origin> <expected-version> [OpenWrt|Debian] [username]` 做冒烟验证，并用独立测试密钥验证签名与篡改拒绝。[签名](#签名)

## 服务端

OpenWrt 经 procd、UCI、ubus 适配，Debian 经 systemd、journalctl 适配；两者共用 `cmd/cli`、`internal/server`、`internal/manager`、`internal/platform`。

### 独立脚本边界

CLI 安装脚本仅负责 Sing Man 的安装与卸载，内核运维、WebUI 与密码管理全部由 Go 后端承担。[脚本开发](#脚本开发)

RC 2 按 `app`、`core`、`webui`、`config`、`override` 整理公开命令，同步调整安装器对 Go 后端的调用。现行命令见[服务端指南](SERVER.md)。[命令对照表](RC_2_PLAN.md#rc2-d3-cli-命令体系重构) · [安装脚本方案](RC_2_PLAN.md#rc2-d4-安装脚本与职责收束) · [验收清单](RC_2_PROGRESS.md#cli-验收清单)

### 权限与访问

- 无特权 `serve` 经受限 Unix socket 调用特权 `worker`，校验对端身份与固定消息类型；SSH 与 WebUI 写入共用操作及设备锁。
- 登录限速并限制请求体；UI/API 校验 Host，会话 Cookie 使用 `HttpOnly`、`SameSite` 及主机专属范围，写入校验来源与 CSRF。会话存于有界内存表（重启失效），登出同时撤销 Dashboard 链接、Cookie 及活动代理连接。[HTTP 路由](../internal/server)
- 远程配置和远程节点共用普通 URL 字段。后端管理接口返回完整 `address`，包括路径和查询参数。GUI、WebUI、TUI 直接展示，CLI 交互输入正常回显。日志和错误信息仍不输出完整链接。
- 订阅仅接受无内嵌凭据的 HTTPS，使用 `User-Agent: sing-box`，逐跳校验重定向、地址与大小，拒绝私网和回环地址，日志与错误不得泄露凭据。[用户指南](SERVER.md)
- [RC 2 计划](RC_2_PLAN.md#rc2-n2-共享节点转换器)移除 Linux 订阅主机白名单和额外 CA 文件支持，三端统一使用公网 HTTPS 和系统信任库。

### 配置与设备状态

- [RC 2 目录方案](RC_2_PLAN.md#rc2-d1-配置原文与应用数据)统一三端的 `settings.json` 和 `profiles/`，宿主状态与内核工作目录分开管理。[目录验收清单](RC_2_PROGRESS.md#目录验收清单)
- [RC 2 共享后端重构](RC_2_PLAN.md#rc2-d2-共享后端重构)将配置管理和订阅处理收束到共享 Go 实现，平台适配器负责权限、服务控制和配置交付。[共享后端验收清单](RC_2_PROGRESS.md#共享后端验收清单)
- `/etc/sing-man/` 存配置与档案原文，事务及回退包存于 OpenWrt `/usr/lib/sing-man/state/` 或 Debian `/var/lib/sing-man/`；写入校验归属并用临时文件 + `fsync` + 原子改名。
- 首次进入 TUI 自动初始化并打开内核页，WebUI 页只保留一个功能开关。OpenWrt 默认启用 WebUI、Debian 默认禁用，默认监听 `[::]:9091`；改密或重置会失效旧会话，修改监听经健康检查提交，失败恢复。[SSH 用法](SERVER.md#webui-management)
- 自动识别既有 sing-box 包、二进制与原生服务；自启与运行状态分离，原生自启链接与延迟任务互斥，卸载时恢复原生自启。配置变更经 `sing-box check`、持锁复核摘要与运行就绪确认后提交，失败回退；删除当前生效档案前须停机。

### 安装、更新与卸载

- 应用包安装前用清单验签（绑定产品、版本、平台、架构、文件名、大小、SHA-256），拒绝降级，稳定通道拒绝预发行；更新仅走无内嵌凭据 HTTPS 且默认拒绝内网地址（私有源限于其配置主机与端口）。[签名](#签名) · [内核下载与更新](#内核下载与更新)
- 检查更新及下载订阅前短暂持锁复核忙状态，网络请求期间释放锁，提交时再次持锁校验。只允许持锁方判定排队更新超时。发现未完成事务时先自动回退，worker 通过独立 unit 或 session 处理可能重启自身的应用回退。关闭 WebUI 时遇到外部修改的运行配置，保留文件并继续关闭。
- 独立进程持锁更新，变更前临时准备当前版本的已验证包，确认就绪后清理工作目录，失败自动回退。CLI、TUI 和图形界面不提供恢复入口。私有源根目录提供目标版本，`v<当前版本>/` 提供当前版本的清单、签名和安装包。缺包时预检停止。
- OpenWrt 固件保留清单覆盖配置与凭据（刷机前用 `sysupgrade -l` 核查）；Debian/OpenWrt 卸载清理 Sing Man 自身数据，保留独立管理的系统 sing-box。[设备维护](SERVER.md#update-and-uninstall)

## 内核下载与更新

- Windows、Debian、OpenWrt 共用同一组件从 SagerNet 官方 GitHub Release 发现、选择、下载并校验 sing-box（默认最新稳定版，开启内核预览纳入预发行），校验文件名、大小及 GitHub SHA-256 后交给平台安装；禁止固定首装版本或调用上游脚本。
- 验收覆盖稳定/预览、直连/代理、代理失败、错误架构与摘要不符。

### Alpha 8 下载加速

内核首装和更新默认通过固定 gh-proxy 端点下载，关闭加速时直连 GitHub。CLI 安装脚本默认直连，可在交互提示开启同一端点，或在命令中指定 `--accelerate`。同一次操作内的查询、下载与摘要复验使用同一路径。安装脚本仅在加速请求遇到非 404 错误时提示改用直连。

## 脚本开发

安装脚本自身输出的菜单、帮助、确认、进度、结果、错误和重试提示统一使用简洁英文。菜单用动词短语，确认提示标明默认选项，错误先说明原因，有恢复办法时给出下一步。保留必要的版本、路径、错误码和数据清除范围。此要求不改变 TUI 和 WebUI 的语言设置。

在线安装和本地包安装共用验签及版本检查。包校验通过后取得设备锁，在调用包管理器前读取已装版本，允许同版重装，拒绝降级。发布流程按元数据提交 SHA 回读并逐字节核验。

CLI 安装器优先使用系统工具（OpenWrt 使用 `jsonfilter` 与 `sort`，联网使用 `curl` 约束 HTTPS 与超时），仅补齐缺失的下载/验签/并发锁依赖，预检磁盘空间后安装并交由 `sing-man` 初始化。[安装说明](SERVER.md#install) · [安装器](../shell/installer/main.sh)

### 构建与验签

```sh
bash shell/build.sh output/shell
bash shell/tests/installer.sh
go test ./cmd/sign ./internal/apprelease
```

脚本版本独立维护于 `shell/installer/VERSION`。修改后运行 `bash shell/build.sh` 并将 `output/shell/install-sing-man.sh` 同步至 `shell/downloads/`，CI 校验一致性并随 `shell-downloads` 产物交付签名版。

## 发布

`VERSION` 对应标签 `v<version>`，合入 `main` 后由 CD 从同一提交构建、签名、验收草稿并发布（Alpha/Beta/RC 标为预发行）。所有新发行使用可编辑 GitHub Release（关闭 Release immutability），工作流默认只读、仅发布任务授予 `contents: write`。续跑草稿或同版本重发时从 `main` 手动触发并指定标签、源提交 SHA（重发另填 `replace_release_id`）。[发布工作流](../.github/workflows/release.yml)

公开附件仅含以下带版本号安装包，更新索引与签名清单存放在 `release-metadata` 分支 `releases/v<version>/`：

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

- **内核下载独立可信 Release 元数据**：不依赖单点 API 的独立元数据信任链方案暂缓。[历史方案](https://github.com/Leovikii/sing-man/blob/v0.1.0-alpha.9/docs/ALPHA_9_PLAN.md#1-内核下载信任链与安装包校验)

## 资源来源

共享图标来自 WinBox；所有 SVG 原稿均保留在仓库中不得删除，迁移目录时同步更新引用。Windows 托盘 SVG 原稿位于 `cmd/gui/assets/source/`，ICO/PNG 从原稿派生；分发保留适用许可。[共享图标](../ui/src/assets/sing-man.svg) · [托盘原稿](../cmd/gui/assets/source/) · [WinBox 原始素材](https://github.com/Leovikii/WinBox/tree/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/frontend/src/assets/icon-builder/src)
