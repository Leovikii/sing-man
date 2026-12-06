# 开发规范

`ui/` 维护共享界面及契约。Alpha 10 在现有 Windows GUI、Linux CLI/WebUI 及发布流程基线上引入 Windows 按需特权内核服务与关机代理三层恢复机制。 [前端设计](UI_DESIGN.md)

**当前计划**　[Alpha 10 开发方案](ALPHA_10_PLAN.md) · [Alpha 10 开发进度台账](ALPHA_10_PROGRESS.md)

**版本记录**　[Alpha 9 开发方案](ALPHA_9_PLAN.md) · [Alpha 9 结项台账](ALPHA_9_PROGRESS.md)

Alpha 9 的发布验收覆盖干净首装和旧版本完整卸载后重装。Linux 卸载 Alpha 8 后检查并清理遗留的 Sing Man 配置和状态，再安装 Alpha 9 并在 WebUI 设置管理员账号和密码。 [服务端卸载](SERVER.md#update-recover-and-uninstall)

## Alpha 8 开发基线

- 根 Go 模块共用六个后端模块，包含应用软件管理与更新。`cmd/cli` 承载 Debian/OpenWrt 的 CLI 与 WebUI，`cmd/gui` 承载 Windows Wails。共享能力、默认值及动作的变更同步更新 `ui/` 契约、宿主适配器和测试。先完成后端和仓库重构，通过 Debian 与 OpenWrt 的 CLI 验收后再评估 Windows GUI 的具体实现。
- Debian/OpenWrt 的 CLI 和 WebUI 共用 Go 配置覆盖，只提供端口范围与日志级别，由 WebUI 持久启用状态与模块总开关共同控制。任一开关关闭时，Linux 内核直接读取用户原配置。Windows GUI 由配置覆盖总开关控制可选覆盖，官方 Dashboard 补齐独立生效。Go 依据平台与当前档案原文判定可用项，宿主据此展示，并同步契约和测试。所有自动变更只写入独立的运行配置。订阅请求及重定向使用 `User-Agent: sing-box`。 [配置覆盖方案](ALPHA_8_PLAN.md#配置覆盖)
- CLI 首次初始化默认在 OpenWrt 启用 WebUI、在 Debian 禁用。WebUI 仅提供 HTTP，启用时默认监听 `[::]:9091`，由程序生成随机密码。设置和重设密码共用最短 4 个字符的校验，保存加盐哈希，重设后使旧会话失效。 [实施进度](ALPHA_8_PROGRESS.md#已完成与验收证据)
- CLI 安装器仅提供安装和卸载。空间预检失败时报告所需及可用空间并退出。扩容功能随 Alpha 8 的脚本和仓库重构移除。依赖优先复用系统能力，额外依赖的分工及 GUI 应用更新方案按计划记录和验证。 [安装与依赖](ALPHA_8_PLAN.md#cli-安装初始化和使用) · [待定实现](ALPHA_8_PLAN.md#待定实现)
- 共享顶栏拆出独立的「控制面板」和「设置」，窄到放不下时将两者折叠进更多菜单，启停与重启始终可见。 [顶栏规范](UI_DESIGN.md#顶栏设置与对话框)

### Alpha 8 下载加速

- sing-box 首装和更新共用一个「下载加速」开关，默认开启。开启时使用项目固定的 gh-proxy 端点，关闭时直连 GitHub。版本查询和附件下载沿用同一次选择。删除前端输入框、后端参数和持久化数据中的自定义代理地址、协议和凭据，以及相应的 CLI 参数。保留内核预览等与加速无关的设置。
- CLI 安装脚本的安装流程使用同一个 gh-proxy 端点，默认开启，提供关闭后直连的二元选择。非交互安装也默认开启。脚本下载 Sing Man 安装包，Go 下载和管理 sing-box。加速失败说明失败步骤，允许关闭加速重试。
- 两条传输路径使用相同的附件选择与验证。内核使用 SagerNet 官方 Release，校验平台、架构、大小及 GitHub 公布的 SHA-256。CLI 安装包继续校验签名清单、大小及 SHA-256。验收固定端点可用性、开启和关闭、失败后直连重试及篡改拒绝。 [开发方案](ALPHA_8_PLAN.md#下载加速)

## Alpha 7 实现基线

旧桌面实现保存在 `v0.1.0-alpha.7` 标签，可作为 Wails 阶段的行为参考。Debian/OpenWrt 的 Go 入口位于 `cmd/cli`，共用代码位于根模块 `internal/`。 [Alpha 7 开发计划与验收进度](ALPHA_7_PLAN.md)

## 前端宿主接入

浏览器经 `FrontendApp` 注入 `FrontendHost`，Windows Wails 阶段将 Go 数据、事件和原生动作接到同一个 `ServiceWindow`。新能力同步更新共享类型、默认值、宿主适配器和测试。 [共享入口](../ui/src/frontend.tsx) · [契约](../ui/src/ui/host.ts) · [默认值](../ui/preferences.defaults.json)

- `read`、`execute` 返回宿主确认的快照。查询失败报告错误，确认停止后才报告 `stopped`。操作串行，过期读取可取消，设备已接收的写入由宿主收尾。异步结果以设备任务为准。
- `subscribe` 通知重读，无订阅时轮询。隐藏时暂停，恢复可见或上线时刷新。读取中的通知合并为一次后续刷新，断线保留已有配置和日志。Windows 先注册事件再读初始化快照，并合并期间收到的事件。OpenWrt 与 Debian 共用 HTTP 适配器，登录返回实际平台，关键写入由服务端复核。
- 能力字段控制入口是否可见。`false` 表示关闭，缺省表示宿主不提供。模式、入站编辑、端口覆盖各自声明。应用与内核分别报告更新状态，内核渠道、代理及确认后的进度走共享契约。配置预览按档案 ID 读取最近成功的原文，单来源用当前来源。日志显示纯文本，主题和语言默认跟随系统。
- Windows 由安装器注册按需服务，GUI 以桌面用户权限管理所有连接模式。服务不可用时，共享界面显示安装器修复提示。UWP 环回豁免独立按需提权。

### Windows Mica

Windows 宿主通过原生窗口应用桌面外观。DWM 确认可用时启用 Mica，回退用共享中性背景。首帧可读缓存，偏好以宿主回读为准。`sing-man-frontend.html` 用于离线评审，Mica、权限和原生服务要在实际宿主验收。

### Dashboard 接入

优先使用用户已配置的原生 `/dashboard/`，其次使用 Clash `/ui/`。GUI 默认启用官方 Dashboard 补齐，独立于 WebUI 状态与配置覆盖总开关，界面无需单独开关。原配置缺少两种面板且未显式禁用面板时，Go 只在 GUI 的运行配置中追加原生 `api` 服务，绑定 `127.0.0.1` 的可用随机端口并生成随机密钥，启用官方 `/dashboard/`，由 sing-box 下载面板资源。保留原有服务、TLS、配置文件和订阅原文。已有面板配置无法使用时，沿用面板错误状态。独立运行候选通过 `sing-box check` 后交给内核。 [Alpha 7 桌面实现](https://github.com/Leovikii/sing-man/blob/v0.1.0-alpha.7/desktop/src-tauri/src/native_api.rs) · [上游配置](https://sing-box.sagernet.org/configuration/service/api/#dashboard)

确认监听套接字属于当前核心，分别探测页面及 API，显示等待、下载、失败和就绪。设置切换保留 iframe，内核会话变化时重载。Windows 直连归属已核验的用户回环面板。其余 Windows 面板使用独立回环来源，代理端口跨应用启动保留，冲突时重选。Debian 和 OpenWrt 的 WebUI 为面板使用同一监听地址上的独立端口，允许在管理网络上访问该端口。管理入口以一次性链接换取独立面板 Cookie，代理在校验监听归属后向内核注入认证。管理 Cookie 和认证头不会转发给内核。Linux 面板上游仍须显式监听 `127.0.0.1`。代理限制资源路径、方法和实时连接。 [上游配置](https://sing-box.sagernet.org/configuration/service/api/#dashboard)

### 不限端口覆盖

配置档案独立保存覆盖开关，默认关闭。宿主确认模板含 TCP、UDP 分支后提供能力。Windows 桥接模板覆盖 `BR` 和 `DR`。保留分流动作、规则顺序、DNS 和私网规则。用订阅原文生成候选并校验，运行时确认就绪才提交，失败恢复原配置。模板结构变更时保留已应用版本，提示关闭覆盖后再更新。

## 构建与验收

`main` 的 PR 由 `Main branch gate` 汇总检查。共享 UI、根锁文件或发布流程变更跑完整矩阵。PR 使用未签名 Windows 评审件和临时服务器签名密钥。 [CI](../.github/workflows/ci.yml)

### Windows

Windows 使用 Wails 宿主。Go 测试覆盖本地管道身份、内核进程监管、系统代理恢复和 Dashboard。真实内核测试在隔离 Windows 安装中运行，先通过 GUI 下载官方内核，再关闭 GUI 并设置 `SING_MAN_TEST_INSTALLED_SERVICE=1`。安装脚本支持 `-ReinstallFrom` 传入 Alpha 9 安装包，验证旧的每用户版完整卸载后重装。Alpha 10 及后续同布局安装验证原位升级。

```powershell
pnpm install --frozen-lockfile
./cmd/gui/build.ps1
go test ./cmd/gui ./cmd/winservice ./internal/apprelease ./internal/configuration ./internal/corefetch ./internal/dashboard ./internal/winservice
pnpm test
$version = (Get-Content -Raw VERSION).Trim()
./.github/scripts/check-windows-install.ps1 "output/windows/sing-man-windows-x64-$version-setup.exe"
```

#### 安装包

Alpha 10 起 Windows 安装包以管理员权限运行（`RequestExecutionLevel admin`），默认安装至 `%ProgramFiles%\Sing Man`，并调用原生 Win32 API 自动注册按需启动的内核服务 `sing-man-service` 与初始化 `%ProgramData%\Sing Man\` 受保护目录（严禁经 `powershell.exe`/`cmd.exe`/`sc.exe` 注册服务）。安装及校验完成后，安装器降权以当前桌面用户身份启动普通权限的 Sing Man GUI 并自动关闭安装窗口。

Windows 安装包不得捆绑 WebView2 运行库或引导程序。NSIS 复用系统已有 WebView2，缺失时从 Microsoft 下载并验签，安装后复查注册。下载或安装失败时显示提示并允许重试。缺失路径仅做代码核查，禁止在没有 WebView2 的环境中测试。安装验收在已安装 WebView2 的环境中进行，覆盖断网安装。

卸载前等待程序退出以清理内核和代理，随后停止并注销 `sing-man-service`，交互与静默卸载均完整清除程序目录、受保护服务数据及用户应用数据。原位升级（`/UPDATE`）保持现有设置与内核数据并同步服务版本。更新上游 NSIS 模板时保留 MIT / Apache-2.0 许可与版权头。 [Alpha 10 方案](ALPHA_10_PLAN.md) · [上游](https://github.com/tauri-apps/tauri/blob/tauri-bundler-v2.9.4/crates/tauri-bundler/src/bundle/windows/nsis/installer.nsi)

安装器、卸载器、服务程序及主程序共用 Sing Man 品牌 ICO 并补齐 PE 版本元数据。交互卸载确认页明示清理范围。验收覆盖确认、取消和静默卸载，以及文件占用时的重试。

交互安装保留安装位置与进度页面。安装及校验成功后降权启动 Sing Man 并自动关闭安装窗口。启动失败时提示重试或从开始菜单打开。普通静默安装只安装程序与服务，`/UPDATE` 完成原位替换与服务同步后降权启动程序。 [NSIS 安装流程](../cmd/gui/installer.nsi)

### Linux 打包与测试

使用匹配目标固件的 OpenWrt SDK。`cmd/cli/build.sh` 嵌入浏览器界面与共享默认值，APK 和 DEB 共用同一 ELF。

```sh
pnpm install --frozen-lockfile
bash cmd/cli/build.sh output/packages /path/to/sdk
go test ./...
go vet ./...
```

容器检查包和 CLI，虚拟机或设备验证原生服务、卸载重装、管理网访问及固件升级。把测试密码经标准输入交给 `cmd/cli/tests/integration/smoke.sh <http-origin> <expected-version> [OpenWrt|Debian] [username]`，验证首次设密或登录、健康和管理 API。用独立测试密钥验证有效签名和篡改拒绝。 [签名](#签名)

## 服务端

OpenWrt 通过 procd、UCI 和 ubus 适配原生服务，Debian 使用 systemd 和 journalctl。两者共用 Go 程序、浏览器及 SSH 入口。`cmd/cli` 组装 CLI，`internal/server` 处理 HTTP、会话与代理，`internal/manager` 维护状态及任务，`internal/platform` 封装系统操作。

### 独立脚本边界

Go 服务端独立完成内核运维。Alpha 8 的脚本仅管理 Sing Man 的安装与卸载。验收从未预装 Sing Man 的设备开始，验证 WebUI 和 CLI 的内核维护。 [脚本开发](#脚本开发)

### 权限与访问

- 无特权 `serve` 经受限 Unix socket 调用特权 `worker`，校验权限、对端身份和固定消息类型。原生命令用固定程序、独立参数和超时，SSH 和 WebUI 写入共用操作及设备锁。
- 登录限速，限制请求体。UI 与 API 校验 Host，HTTP 会话 Cookie 采用主机专属范围并使用 `HttpOnly` 和 `SameSite`。写入校验 HTTP 请求来源和 CSRF，配置、日志、命令及任务结果要求认证。 [HTTP 路由](../internal/server)
- 订阅仅接受 HTTPS，拒绝内嵌凭据。逐跳检查重定向、地址及大小，默认拒绝回环、链路本地和内网地址。私有订阅由管理员逐主机授权，错误、响应和日志不得泄露令牌、密钥或请求头。 [用户指南](SERVER.md)

### 配置与设备状态

- `/etc/sing-man/` 保存管理配置和档案原文。事务及回退包存于 OpenWrt 的 `/usr/lib/sing-man/state/` 或 Debian 的 `/var/lib/sing-man/`，socket 与临时调度信息放运行目录。写入检查路径归属，用同文件系统临时文件、`fsync` 和原子改名。
- SSH 初始化可指定监听地址和端口，默认 HTTP 地址为 `[::]:9091`。首次打开 WebUI 时创建管理员账号和密码。CLI 菜单可修改账号密码或恢复首次设密，两个操作都会让旧会话失效。也可用 `--username NAME --password-stdin` 自动初始化。修改监听经健康检查后提交，失败时恢复旧设置。 [SSH 用法](SERVER.md#webui-management)
- OpenWrt 使用固件自带的 `jsonfilter` 选择稳定版和预发行，采用系统 `sort` 按版本号排序。联网安装仍用 `curl` 约束 HTTPS 跳转、连接超时和下载超时。仅在缺少验签、并发锁或下载工具时由安装器补齐对应依赖。 [安装器](../shell/installer/main.sh)
- Linux 自动识别现有 sing-box 软件包、标准路径下的二进制和原生服务。首次 CLI 初始化检查当前更新通道，复用 Go 更新组件原位覆盖安装严格更新的官方包。安装失败从已验证的原包或独立二进制备份回退。无原生服务的独立二进制使用 Sing Man 随包提供的服务。OpenWrt 沿用 UCI 的 `conffile` 和 `workdir`，由 `ubus` 确认状态，日志使用有限容量的 `logread`。查询失败报告状态不可用。
- 自启与运行状态分别读取，更改自启保留运行状态。OpenWrt 既有 init 脚本缺少 `sing-box.main` 时，由该脚本控制自启及启停。原生启动链接与延迟任务互斥，关掉自启可保留延迟偏好，卸载应用时恢复原生自启方式。
- 按档案原文生成候选，通过 `sing-box check` 后持锁复核配置摘要，再原子替换。运行时等新版就绪后提交，失败恢复配置和运行状态。删除当前已生效档案前须停机。

### 安装、更新与恢复

- 应用包安装前验签。清单绑定产品、版本、平台、架构、文件名、大小和 SHA-256。服务端用原生包管理器安装已校验的内核包及其依赖。 [签名](#签名) · [内核下载与更新](#内核下载与更新)
- 独立进程持锁更新。预检依赖、磁盘、版本、旧包和配置，写入事务记录后才变更设备。WebUI 刷新后按任务 ID 续读。确认目标版本和核心或管理进程就绪后提交，失败从本地包及配置回退。恢复受阻时保留材料及 SSH 入口。
- OpenWrt 固件保留清单覆盖配置及凭据。刷机前用 `sysupgrade -l` 检查，刷机后重装包并核对内核来源，确认配置有效后恢复运行。 [设备维护](SERVER.md#update-recover-and-uninstall)
- Debian 和 OpenWrt 共用 Go 卸载准备，平台包钩子在移除时清理 Sing Man 的配置、凭据、服务、恢复与运行数据。系统 sing-box 按独立的内核生命周期管理。Alpha 9 验收完全卸载后重装并重新设置 WebUI 凭据。 [服务端卸载](SERVER.md#update-recover-and-uninstall)

## 内核下载与更新

- Windows、Debian 和 OpenWrt 后端调用同一个组件完成 sing-box 的版本发现、附件选择、下载和校验。图形界面、CLI 和 WebUI 安装器的首装和更新都经宿主后端进入该组件。平台适配器负责软件包安装、服务控制和本地恢复。
- 使用 SagerNet 官方 GitHub Release。默认选择最新稳定版，用户开启内核预览后纳入预发行。按平台和架构匹配官方附件，检查文件名、大小及 GitHub 公布的 SHA-256，校验通过后才交给平台安装。禁止固定首装版本和执行上游安装脚本。
- Alpha 8 的实现使用默认开启的二元开关。Alpha 9 的信任链变更见 A9-S1，实施通过后同步更新本节的下载约定。 [Alpha 8 下载加速](#alpha-8-下载加速) · [Alpha 9 信任链方案](ALPHA_9_PLAN.md#1-内核下载信任链与安装包校验)
- 验收稳定与预览、直连与代理、代理失败、错误架构及摘要不符。Linux 用默认软件包的全新虚拟机验证首装和更新。

## 脚本开发

### 依赖与交互

CLI 安装器优先使用系统工具，只准备下载和验签所需的依赖。菜单提供安装和卸载。安装预检暂存和目标文件系统，空间不足时提示并退出。安装完成后交给 Go 程序初始化。内核生命周期、WebUI 和密码从 CLI 或 WebUI 管理。 [安装说明](SERVER.md#install)

### 构建与验签

```sh
bash shell/build.sh output/shell
bash shell/sign.sh output/shell /path/to/usign /path/to/review.sec /path/to/review.pub
bash shell/tests/installer.sh /path/to/usign
```

脚本使用 `shell/installer/VERSION`。修改脚本后运行 `bash shell/build.sh`，将生成的 `output/shell/install-sing-man.sh` 同步到 README 指向的 `shell/downloads/`。CI 比对两份脚本，签名版随 `shell-downloads` 产物交付。CI 使用临时密钥验证签名与篡改拒绝，在 Debian 和原版 OpenWrt 基础镜像验证 Shell 入口。安装功能在干净虚拟机验证。

## 发布

`VERSION` 对应标签 `v<version>`，同步各平台版本并填写变更日志。递增版本并合并到 `main` 后，CD 从同一提交构建、签名和验收草稿，再公开发行。Alpha、Beta 和 RC 标为预发行。续跑草稿或修复发行时，从 `main` 手动运行 Release 并指定标签与源提交 SHA，工作流复用该提交绑定的草稿。 [变更日志](CHANGELOG.md) · [发布工作流](../.github/workflows/release.yml)

### 发行设置

所有新发行使用可编辑的 GitHub Release，仓库关闭 Release immutability。历史不可变发行标签仍受 GitHub 锁定。保留 `main` 的 PR 合并保护和 `Main branch gate`。工作流默认只读，发布任务单独授予 `contents: write`。 [GitHub 发行规则](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases)

明确要求同版本重新发布时，从 `main` 手动运行 Release 并指定原标签、新源提交 SHA 和旧可编辑发行的 `replace_release_id`。签名与安装验证通过后，工作流删除指定旧发行及标签，并在新提交上用原版本号发布。若中断，可用相同参数续跑草稿。

### 公开附件

公开附件只包含以下带版本号的程序安装包。

| 平台 | 附件 |
| --- | --- |
| Windows x64 | `sing-man-windows-x64-<version>-setup.exe` |
| Debian amd64 | `sing-man-debian-amd64-<version>.deb` |
| OpenWrt x86_64 | `sing-man-openwrt-x86_64-<version>.apk` |

更新索引与签名清单存放在 `release-metadata` 分支的 `releases/v<version>/`。NSIS、DEB 和 APK 使用固定名称的清单，绑定带版本号的安装包。产品和脚本独立维护版本，脚本及签名由 CI 交付，诊断归档留在 CI。 [脚本构建](#构建与验签)

### 签名

- Windows 可选用 `WINDOWS_SIGNING_PFX` 和 `WINDOWS_SIGNING_PASSWORD` 为程序及 NSIS 安装包加上 Authenticode 签名。两项均未配置时，工作流仍构建并验证安装包。两种情况下都使用最终安装包的 SHA-256 生成 `usign` 签名清单。 [发布工作流](../.github/workflows/release.yml)
- Windows、Debian 与 OpenWrt 共用 `usign` 发布密钥和 Go 验签，Debian 与 OpenWrt 继续使用现有 `release.pub`。正式私钥由 release 环境的 `SERVER_USIGN_PRIVATE_KEY` 提供。测试密钥可用 OpenWrt SDK 的 `staging_dir/host/bin/usign` 生成。 [签名脚本](../cmd/cli/sign-release.sh)
- `release` 环境仅允许 `main`，配置 `SERVER_USIGN_PRIVATE_KEY`。私钥 secret 保存文件原文，代码仅提交公钥。 [仓库设置](https://github.com/Leovikii/sing-man/settings)

## 资源来源

共享图标来自 WinBox。所有 SVG 原稿都保留在仓库，运行时暂未使用的素材也要保留。重构时可以迁移素材目录，并同步更新引用。Windows 的基本、系统代理、TUN 和组合模式托盘 SVG 原稿位于 `cmd/gui/assets/source/`，ICO 和 PNG 从原稿派生。分发时保留仓库、上游模板与依赖的适用许可。 [共享图标](../ui/src/assets/sing-man.svg) · [托盘原稿](../cmd/gui/assets/source/) · [WinBox 原始素材](https://github.com/Leovikii/WinBox/tree/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/frontend/src/assets/icon-builder/src)
