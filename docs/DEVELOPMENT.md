# 开发规范

`ui/` 维护共享界面及契约，`desktop/` 提供 Windows Tauri 宿主，`server/` 提供 Debian 和 OpenWrt 的 Go 服务，`shell/` 维护独立脚本。 [前端设计](UI_DESIGN.md) · [脚本开发](#脚本开发)

**当前计划**　[Alpha 7 开发计划与验收进度](ALPHA_7_PLAN.md)

## 前端宿主接入

浏览器经 `FrontendApp` 注入 `FrontendHost`，Windows 将 Tauri 数据、事件和原生动作接到同一个 `ServiceWindow`。新能力同步更新共享类型、默认值、宿主适配器和测试。 [共享入口](../ui/src/frontend.tsx) · [契约](../ui/src/ui/host.ts) · [默认值](../ui/preferences.defaults.json)

- `read`、`execute` 返回宿主确认的快照。查询失败报告错误，确认停止后才报告 `stopped`。操作串行，过期读取可取消，设备已接收的写入由宿主收尾。异步结果以设备任务为准。
- `subscribe` 通知重读，无订阅时轮询。隐藏时暂停，恢复可见或上线时刷新。读取中的通知合并为一次后续刷新，断线保留已有配置和日志。Windows 先注册事件再读初始化快照，并合并期间收到的事件。OpenWrt 与 Debian 共用 HTTP 适配器，登录返回实际平台，关键写入由服务端复核。 [Tauri 命令](../desktop/src-tauri/src/commands.rs)
- 能力字段控制入口是否可见。`false` 表示关闭，缺省表示宿主不提供。模式、入站编辑、端口覆盖各自声明。应用与内核分别报告更新状态，内核渠道、代理及确认后的进度走共享契约。配置预览按档案 ID 读取最近成功的原文，单来源用当前来源。日志显示纯文本，主题和语言默认跟随系统。
- Windows 普通停机保留检测结果及失败原因。待授权状态独立于弹窗，TUN 入站或 Bridge 出站使用同一管理员授权流程。

### Windows Mica

Tauri `set_window_theme` 应用桌面外观。DWM 确认可用时启用 Mica，回退用共享中性背景。首帧可读缓存，偏好以宿主回读为准。`sing-man-frontend.html` 用于离线评审，Mica、权限和原生服务要在实际宿主验收。

### Dashboard 接入

依次使用生效配置的原生 `/dashboard/`、Clash `/ui/`。两者均缺少且未显式禁用时，运行配置补充带随机端口与密钥的原生回环 API，由 sing-box 下载资源，保留订阅原文。

确认端口属于当前核心，分别探测页面及 API，显示等待、下载、失败和就绪。设置切换保留 iframe，内核会话变化时重载。Windows 只向受管面板到当前核心的同源请求注入认证。服务器通过已登录的 HTTPS 会话代理，仅转发经过验证的回环端点、允许的资源路径、方法和实时连接，隔离管理与核心 API。核心停机时配置、日志和维护仍可用。外部面板或限制嵌入的页面可用浏览器打开。 [上游配置](https://sing-box.sagernet.org/configuration/service/api/#dashboard)

### 不限端口覆盖

配置档案独立保存覆盖开关，默认关闭。宿主确认模板含 TCP、UDP 分支后提供能力。Windows 桥接模板覆盖 `BR` 和 `DR`。保留分流动作、规则顺序、DNS 和私网规则。用订阅原文生成候选并校验，运行时确认就绪才提交，失败恢复原配置。模板结构变更时保留已应用版本，提示关闭覆盖后再更新。

## 构建与验收

`main` 的 PR 由 `Main branch gate` 汇总检查。共享 UI、根锁文件或发布流程变更跑完整矩阵。PR 使用未签名 Windows 评审件和临时服务器签名密钥。 [CI](../.github/workflows/ci.yml)

### Windows

从仓库根目录运行。浏览器回归使用 Edge 和 CI 配置的 `playwright-core`。`pnpm build:review` 生成 Windows x64 单程序评审件。正式包验收全新安装、通知协议、跨版本升级验签、配置保留和卸载。

```powershell
pnpm install --frozen-lockfile
go -C server build -trimpath -o ../desktop/src-tauri/binaries/sing-man-core-fetch-x86_64-pc-windows-msvc.exe ./cmd/sing-man-core-fetch
pnpm test
pnpm build:desktop
pnpm --filter sing-ui build
node desktop/frontend/tests/desktop-ui.mjs <playwright-core-path>
cargo test --manifest-path desktop/src-tauri/Cargo.toml --locked
```

#### 安装包

Windows 安装包不得捆绑 WebView2 运行库或引导程序。NSIS 复用系统已有 WebView2，缺失时从 Microsoft 下载安装并检查注册结果。下载或安装失败时显示联网要求并允许重试。验收已有运行库的断网安装，以及无运行库的联网首装。NSIS 随包交付 Go 下载器。卸载前等待程序退出以清理内核和代理，保留共享 WebView2。重装原位替换，升级及被动卸载保留数据，交互卸载可取消数据清理。更新上游 NSIS 模板时保留 MIT / Apache-2.0 许可与版权头。 [模板](../desktop/src-tauri/nsis/installer.nsi) · [上游](https://github.com/tauri-apps/tauri/blob/tauri-bundler-v2.9.4/crates/tauri-bundler/src/bundle/windows/nsis/installer.nsi)

### Linux 打包与测试

使用匹配目标固件的 OpenWrt SDK。`server/build.sh` 嵌入浏览器界面与共享默认值，APK 和 DEB 共用同一 ELF。

```sh
pnpm install --frozen-lockfile
bash server/build.sh output/packages /path/to/sdk
go -C server test ./...
go -C server vet ./...
bash server/tests/integration/smoke.sh <https-origin> <certificate> <version> <OpenWrt-or-Debian> < password-file
```

容器检查包和 CLI，虚拟机或设备验证原生服务、升级回滚、管理网访问及固件升级。用独立测试密钥验证有效签名和篡改拒绝。 [签名](#签名)

## 服务端

OpenWrt 通过 procd、UCI 和 ubus 适配原生服务，Debian 使用 systemd 和 journalctl。两者共用 Go 程序、浏览器及 SSH 入口。`cmd/sing-man` 组装 CLI，`internal/server` 处理 HTTPS、会话与代理，`internal/manager` 维护状态及任务，`internal/platform` 封装系统操作。

### 独立脚本边界

Go 服务端独立完成内核运维。应用的构建、包及运行均不得捆绑、调用、下载或依赖 `sm.sh`、其源码或产物。验收使用未安装两个独立下载脚本的设备，完成 WebUI 和 CLI 的内核维护。 [脚本开发](#脚本开发)

### 权限与访问

- 无特权 `serve` 经受限 Unix socket 调用特权 `worker`，校验权限、对端身份和固定消息类型。原生命令用固定程序、独立参数和超时，SSH 和 WebUI 写入共用操作及设备锁。
- 登录限速，限制请求体。UI 与 API 校验 Host，Cookie 使用 `Secure`、`HttpOnly`、`SameSite`，写入校验源和 CSRF。配置、日志、命令及任务结果要求认证。 [HTTP 路由](../server/internal/server)
- 订阅仅接受 HTTPS，拒绝内嵌凭据。逐跳检查重定向、地址及大小，默认拒绝回环、链路本地和内网地址。私有订阅由管理员逐主机授权，错误、响应和日志不得泄露令牌、密钥或请求头。 [用户指南](SERVER.md)

### 配置与设备状态

- `/etc/sing-man/` 保存管理配置和档案原文。事务及回退包存于 OpenWrt 的 `/usr/lib/sing-man/state/` 或 Debian 的 `/var/lib/sing-man/`，socket 与临时调度信息放运行目录。写入检查路径归属，用同文件系统临时文件、`fsync` 和原子改名。
- SSH 初始化绑定指定管理地址，默认 HTTPS 端口 `8443`。交互密码不回显，自动化从标准输入读取，保存加盐哈希。修改监听检查地址、端口和证书，健康后提交。密码重置使旧会话失效。 [SSH 用法](SERVER.md#install)
- 接管原生内核前确认包来源、配置路径、自启与运行状态。OpenWrt 沿用 UCI 的 `conffile` 和 `workdir`，由 `ubus` 确认状态，日志使用有限容量的 `logread`。查询失败报告状态不可用。
- 自启与运行状态分别读取，更改自启保留运行状态。OpenWrt 原生启动链接与延迟任务互斥，到期持锁复核，手动停止取消本次延迟任务。卸载应用时恢复原生自启方式。
- 按档案原文生成候选，通过 `sing-box check` 后持锁复核配置摘要，再原子替换。运行时等新版就绪后提交，失败恢复配置和运行状态。删除当前已生效档案前须停机。

### 安装、更新与恢复

- 应用包安装前验签。清单绑定产品、版本、平台、架构、文件名、大小和 SHA-256。服务端用原生包管理器安装已校验的内核包及其依赖。 [签名](#签名) · [内核下载与更新](#内核下载与更新)
- 独立进程持锁更新。预检依赖、磁盘、版本、旧包和配置，写入事务记录后才变更设备。WebUI 刷新后按任务 ID 续读。确认目标版本和核心或管理进程就绪后提交，失败从本地包及配置回退。恢复受阻时保留材料及 SSH 入口。
- OpenWrt 固件保留清单覆盖配置及凭据。刷机前用 `sysupgrade -l` 检查，刷机后重装包并核对内核来源，确认配置有效后恢复运行。 [设备维护](SERVER.md#update-recover-and-uninstall)

## 内核下载与更新

- Windows、Debian 和 OpenWrt 后端调用同一个组件完成 sing-box 的版本发现、附件选择、下载和校验。图形界面、CLI 和 WebUI 安装器的首装、重装及更新都经宿主后端进入该组件。平台适配器负责软件包安装、服务控制和本地恢复。
- 使用 SagerNet 官方 GitHub Release。默认选择最新稳定版，用户开启内核预览后纳入预发行。按平台和架构匹配官方附件，检查文件名、大小及 GitHub 公布的 SHA-256，校验通过后才交给平台安装。禁止固定首装版本和执行上游安装脚本。
- 默认直连，允许选择 HTTP CONNECT 或 SOCKS5 代理，也可指定 HTTPS 下载中转。版本查询与包下载使用同一选择，失败时报告原因并允许用户重选。各方式共用同一套校验，代理凭据不进入日志。
- 验收稳定与预览、直连与代理、代理失败、错误架构及摘要不符。Linux 用默认软件包的全新虚拟机验证首装和更新。

## 脚本开发

### 依赖与交互

- 优先使用 Shell 内建和系统已有工具。执行前检查该操作实际需要的命令，缺失时由脚本通过系统包管理器安装最小依赖并继续。包源或安装失败时报告缺失项和包管理器错误，交互场景提供菜单内重试。
- 首装、补做配置、密码重置等各入口分别准备自身依赖。OpenWrt 隐藏密码使用原版 BusyBox `ash` 的 `read -r -s`，从标准输入读取密码时跳过交互依赖。
- 最终用户通过菜单选择和必要输入完成安装与日常管理，依赖准备、校验和配置由脚本完成。安装器把内核渠道和下载代理传给服务端共享组件。 [内核下载与更新](#内核下载与更新)

### 构建与验签

`shell/common/` 共用下载、验签和替换逻辑。发布脚本新版本时更新相应的 `shell/src/VERSION` 或 `shell/installer/VERSION`，同一 PR 提交 `shell/downloads/` 下的生成脚本、清单和签名。CI 重建并比对产物、校验签名、运行兼容性测试，上传 `shell-downloads` 评审产物。合并到 `main` 后，下载和自更新读取仓库产物。

```sh
bash shell/build.sh
bash shell/build.sh --check
bash shell/sign.sh /path/to/usign /path/to/release.sec
bash shell/sign.sh /path/to/usign --check
bash shell/tests/installer.sh /path/to/usign
bash shell/tests/regression.sh
bash shell/tests/openwrt.sh
bash shell/tests/autostart.sh
```

在 systemd 宿主用 `sudo bash shell/tests/autostart.sh --systemd` 验证原生自启。安装器修改后，从默认软件包、存储充足的干净虚拟机开始，跟随用户交互逐项验证菜单功能，由脚本自行准备环境。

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

更新索引与签名清单存放在 `release-metadata` 分支的 `releases/v<version>/`，DEB/APK 使用固定名称清单签署带版本号的包。产品和脚本独立维护版本，脚本及签名由 `main` 的 `shell/downloads/` 交付，诊断归档留在 CI。 [脚本构建](#构建与验签)

### 签名

- Windows 用 `node desktop/frontend/node_modules/@tauri-apps/cli/tauri.js signer generate -w <private-key>` 生成密钥。将公钥写入 `plugins.updater.pubkey`，离线备份生产私钥和密码，已部署客户端依赖原公钥。发布者证书独立于更新签名。 [Tauri 设置](../desktop/src-tauri/tauri.conf.json)
- Debian 和 OpenWrt 程序包共用 `usign` 密钥。用 `usign -G -s /secure/release.sec -p /secure/release.pub` 生成，可使用 OpenWrt SDK 的 `staging_dir/host/bin/usign`。 [签名脚本](../server/sign-release.sh)
- `release` 环境仅允许 `main`，配置 `TAURI_SIGNING_PRIVATE_KEY`、`TAURI_SIGNING_PRIVATE_KEY_PASSWORD` 和 `SERVER_USIGN_PRIVATE_KEY`。私钥 secret 保存文件原文，代码仅提交公钥。 [仓库设置](https://github.com/Leovikii/sing-man/settings)

## 资源来源

共享图标来自 WinBox，桌面保留托盘 SVG 原稿和对应 ICO。分发时保留仓库、上游模板与依赖的适用许可。 [共享图标](../ui/src/assets/sing-man.svg) · [托盘原稿](../desktop/frontend/icon/source/) · [WinBox 原始素材](https://github.com/Leovikii/WinBox/tree/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/frontend/src/assets/icon-builder/src)
