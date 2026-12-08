# 开发规范

`ui/` 维护共享界面及契约。`cmd/gui` 承载 Windows GUI，`cmd/cli` 承载 Debian 和 OpenWrt 的 CLI、TUI 与 WebUI。宿主共用根 Go 模块中的业务规则，平台适配器负责差异。[前端设计](UI_DESIGN.md)

**当前计划**　[Beta 2 开发方案](BETA_2_PLAN.md) · [Beta 2 验收台账](BETA_2_PROGRESS.md)

**版本记录**　[变更日志](CHANGELOG.md) · [Beta 1 结项台账](https://github.com/Leovikii/sing-man/blob/0f16288febbe829ff243d7877fb75f0e0a95fb46/docs/BETA_1_PROGRESS.md)

## 前端宿主接入

浏览器经 `FrontendApp` 注入 `FrontendHost`，Windows Wails 将 Go 数据、事件和原生动作接到 `ServiceWindow`。新能力同步更新共享类型、默认值、宿主适配器和测试。[共享入口](../ui/src/frontend.tsx) · [契约](../ui/src/ui/host.ts) · [默认值](../ui/preferences.defaults.json)

- `read`、`execute` 返回宿主确认的快照；操作串行，异步结果以设备任务为准。`subscribe` 通知重读，无订阅时轮询，隐藏暂停、恢复刷新。OpenWrt 与 Debian 共用 HTTP 适配器，关键写入由服务端复核。
- 能力字段控制入口可见性（`false` 关闭，缺省不提供）。应用与内核分别报告更新状态；日志为纯文本，主题和语言默认跟随系统。
- Windows 由安装器注册按需服务，GUI 以桌面用户权限管理所有连接模式；服务不可用时提示修复，UWP 环回豁免独立按需提权。

### Windows Mica

DWM 可用时启用 Mica，否则回退共享中性背景。首帧可读缓存，偏好以宿主回读为准。`sing-man-frontend.html` 仅用于离线评审，Mica、权限和原生服务须在实际宿主验收。

### Dashboard 接入

优先使用已有原生 `/dashboard/`，其次 Clash `/ui/`。GUI 默认自动补齐官方 Dashboard（仅写入运行副本，绑定 `127.0.0.1` 随机端口与随机密钥，不改原始配置，无需单独开关）；运行候选经 `sing-box check` 后交给内核。[上游配置](https://sing-box.sagernet.org/configuration/service/api/#dashboard)

- 确认监听套接字归属当前内核后再探测页面与 API；设置切换保留 iframe，内核会话变化时重载。
- Windows 用户回环面板可直连，其余使用独立回环代理端口；Debian/OpenWrt 使用管理监听地址上的独立端口，管理入口以一次性链接换取独立面板 Cookie，代理校验归属后向内核注入认证，不转发管理凭据。Linux 面板上游须显式监听 `127.0.0.1`。

### 不限端口覆盖

Debian 与 OpenWrt 共用端口范围和日志级别覆盖（WebUI 启用且覆盖总开关开启时生效）；Windows GUI 可选覆盖由总开关控制，官方 Dashboard 补齐独立生效。所有覆盖仅写入运行副本，档案独立保存开关（默认关闭）。

Go 按档案原文判定可用项，剔除逻辑规则中针对 `direct` / Windows `bridge` 的取反目的端口旁路分支，其余规则、DNS 与分流保持原样。候选经校验且运行时就绪后才提交，失败回退；模板不兼容时保留已应用版本并提示关闭覆盖后更新。

## 构建与验收

`main` 的 PR 由 `Main branch gate` 汇总检查，共享 UI、根锁文件或发布流程变更跑完整矩阵。PR 使用未签名 Windows 评审件和临时签名密钥。[CI](../.github/workflows/ci.yml)

### Windows

Windows 使用 Wails 宿主。真实内核测试需在隔离安装中先经 GUI 下载官方内核，关闭 GUI 后设置 `SING_MAN_TEST_INSTALLED_SERVICE=1` 运行。涉及服务生命周期的改动须在物理机验证系统代理恢复与睡眠唤醒；稳态服务私有工作集目标 ≤ 10 MB、空闲 CPU 接近 0%、无周期性定时器唤醒。

GUI 日志页记录 Sing Man 事件，sing-box 日志由 Dashboard 提供。自动连接按需监听默认路由变化，手动停止在本次 GUI 会话内禁止自动启动。

```powershell
pnpm install --frozen-lockfile
./cmd/gui/build.ps1
go test ./cmd/gui ./cmd/winservice ./internal/apprelease ./internal/configuration ./internal/corefetch ./internal/dashboard ./internal/winservice
pnpm test
$version = (Get-Content -Raw VERSION).Trim()
./.github/scripts/check-windows-install.ps1 "output/windows/sing-man-windows-x64-$version-setup.exe"
```

#### 安装包

- 安装包以管理员权限运行（`RequestExecutionLevel admin`），固定安装至 `%ProgramFiles%\Sing Man`，通过原生 Win32 API 注册按需服务 `sing-man-service` 并初始化受保护目录 `%ProgramData%\Sing Man\`（严禁经 `powershell.exe`/`cmd.exe`/`sc.exe` 注册服务）。[NSIS 安装流程](../cmd/gui/installer.nsi)
- 交互安装与 `/UPDATE` 原位升级校验完成后降权以当前桌面用户身份启动 GUI 并自动关闭窗口，启动失败提供重试；普通静默安装不拉起 GUI。`/UPDATE` 保留设置与内核数据并同步服务版本。
- 不得捆绑 WebView2 运行库或引导程序；缺失时从 Microsoft 下载、验签并安装，失败允许重试。缺失路径仅做代码核查，安装验收在已装 WebView2 的环境进行（覆盖断网安装）。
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

### 权限与访问

- 无特权 `serve` 经受限 Unix socket 调用特权 `worker`，校验对端身份与固定消息类型；SSH 与 WebUI 写入共用操作及设备锁。
- 登录限速并限制请求体；UI/API 校验 Host，会话 Cookie 使用 `HttpOnly`、`SameSite` 及主机专属范围，写入校验来源与 CSRF。会话存于有界内存表（重启失效），登出同时撤销 Dashboard 链接、Cookie 及活动代理连接。[HTTP 路由](../internal/server)
- 订阅仅接受无内嵌凭据的 HTTPS，使用 `User-Agent: sing-box`，逐跳校验重定向、地址与大小，默认拒绝私网/回环地址（私有订阅须管理员逐主机授权），日志与错误不得泄露凭据。[用户指南](SERVER.md)

### 配置与设备状态

- `/etc/sing-man/` 存配置与档案原文，事务及回退包存于 OpenWrt `/usr/lib/sing-man/state/` 或 Debian `/var/lib/sing-man/`；写入校验归属并用临时文件 + `fsync` + 原子改名。
- 首次初始化 OpenWrt 默认启用 WebUI、Debian 默认禁用，默认监听 `[::]:9091`；改密或重置会失效旧会话，修改监听经健康检查提交，失败恢复。[SSH 用法](SERVER.md#webui-management)
- 自动识别既有 sing-box 包、二进制与原生服务；自启与运行状态分离，原生自启链接与延迟任务互斥，卸载时恢复原生自启。配置变更经 `sing-box check`、持锁复核摘要与运行就绪确认后提交，失败回退；删除当前生效档案前须停机。

### 安装、更新与恢复

- 应用包安装前用清单验签（绑定产品、版本、平台、架构、文件名、大小、SHA-256），拒绝降级，稳定通道拒绝预发行；更新仅走无内嵌凭据 HTTPS 且默认拒绝内网地址（私有源限于其配置主机与端口）。[签名](#签名) · [内核下载与更新](#内核下载与更新)
- 独立进程持锁更新并记录事务，预检通过后才变更设备，确认就绪后提交，失败从本地包与配置回退。
- OpenWrt 固件保留清单覆盖配置与凭据（刷机前用 `sysupgrade -l` 核查）；Debian/OpenWrt 卸载清理 Sing Man 自身数据，保留独立管理的系统 sing-box。[设备维护](SERVER.md#update-recover-and-uninstall)

## 内核下载与更新

- Windows、Debian、OpenWrt 共用同一组件从 SagerNet 官方 GitHub Release 发现、选择、下载并校验 sing-box（默认最新稳定版，开启内核预览纳入预发行），校验文件名、大小及 GitHub SHA-256 后交给平台安装；禁止固定首装版本或调用上游脚本。
- 验收覆盖稳定/预览、直连/代理、代理失败、错误架构与摘要不符。

### Alpha 8 下载加速

内核首装/更新与 CLI 安装脚本共用同一规则：单个下载加速开关，默认使用固定 gh-proxy 端点，关闭直连 GitHub；同一次操作内的查询、下载与摘要复验保持一致，失败报告阶段并允许关闭加速重试。

## 脚本开发

CLI 安装器优先使用系统工具（OpenWrt 使用 `jsonfilter` 与 `sort`，联网使用 `curl` 约束 HTTPS 与超时），仅补齐缺失的下载/验签/并发锁依赖，预检磁盘空间后安装并交由 `sing-man` 初始化。[安装说明](SERVER.md#install) · [安装器](../shell/installer/main.sh)

### 构建与验签

```sh
bash shell/build.sh output/shell
bash shell/sign.sh output/shell /path/to/usign /path/to/review.sec /path/to/review.pub
bash shell/tests/installer.sh /path/to/usign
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

- Windows 可选配置 `WINDOWS_SIGNING_PFX` 与 `WINDOWS_SIGNING_PASSWORD` 加 Authenticode 签名，无论是否配置均基于最终安装包 SHA-256 生成 `usign` 清单。
- 三平台共用 `usign` 发布密钥与 Go 验签；正式私钥存于仅允许 `main` 的 `release` 环境 `SERVER_USIGN_PRIVATE_KEY`，仓库仅提交公钥 `release.pub`。[签名脚本](../cmd/cli/sign-release.sh)

## 无限期暂缓

- **Windows 提权桌面启动 GUI**：当桌面本身处于高权限（如内置 `Administrator` 且关闭 UAC / 未启用 `FilterAdministratorToken`）时，`cmd/winservice/desktop_windows.go` 的 `checkMediumToken` 拒绝 `--desktop-launch`，`cmd/gui/main_windows.go` 的 `IsElevated()` 也会使手动启动静默退出（退出码 1，`-H windowsgui` 无提示）。后续若需兼容，保留正常 UAC 桌面的降权启动，仅在 `explorer.exe` 为同用户提权态时放行 `desktop_windows.go` 的 `--desktop-launch` / `--desktop-update-failed` 回退启动，并放宽 `main_windows.go` 的 `IsElevated()` 硬拦截（或至少补弹窗提示）；服务管道、单实例 IPC、UWP 豁免与应用自更新均无需改动。
- **内核下载独立可信 Release 元数据**：不依赖单点 API 的独立元数据信任链方案暂缓。[历史方案](https://github.com/Leovikii/sing-man/blob/v0.1.0-alpha.9/docs/ALPHA_9_PLAN.md#1-内核下载信任链与安装包校验)

## 资源来源

共享图标来自 WinBox；所有 SVG 原稿均保留在仓库中不得删除，迁移目录时同步更新引用。Windows 托盘 SVG 原稿位于 `cmd/gui/assets/source/`，ICO/PNG 从原稿派生；分发保留适用许可。[共享图标](../ui/src/assets/sing-man.svg) · [托盘原稿](../cmd/gui/assets/source/) · [WinBox 原始素材](https://github.com/Leovikii/WinBox/tree/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/frontend/src/assets/icon-builder/src)
