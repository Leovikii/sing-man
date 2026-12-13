# RC 1 开发方案与审计

基线 `0.1.0-beta.2`，目标 `0.1.0-rc.1`。2026-12-13 启动开发。仓库版本号和变更日志已同步至 RC 1，按预发行渠道交付。[验收台账](RC_1_PROGRESS.md) · [开发规范](DEVELOPMENT.md) · [Beta 2 台账](BETA_2_PROGRESS.md)

## RC1-W1 Windows 宿主与手势

Alpha 8 的 `ede2974` 引入 Wails v3 预览版，仓库历史没有记录继续锁定预览版的理由。GitHub 最新正式发行和 Go 模块代理均指向 [v3.1.0](https://github.com/wailsapp/wails/releases/tag/v3.1.0)。已从 `v3.0.0-alpha.95` 升级至该版本，[Go 模块](../go.mod) 最低版本随之升至 1.26，CI 从 go.mod 取版本。

[窗口样式](../cmd/gui/frontend/src/window.css) 只允许标题区拖窗。两版 Wails 都设置普通缩放控制，未直接暴露 WebView2 独立的捏合开关。[桌面宿主](../cmd/gui/main_windows.go) 已追加 `--disable-pinch`，桌面根页面禁止边界回弹，浏览器 WebUI 保留缩放。2026-12-13 用户确认笔记本触控板手势正常，符合预期。

## RC1-W4 界面文本选取

用户验收时发现标题、菜单和控件文字可像网页正文一样拖选复制。原因是共享页面沿用了浏览器默认选区行为。[共享样式](../ui/src/styles.css) 默认关闭文本选取，覆盖挂在 body 下的菜单和弹窗。输入框、编辑区、日志、配置原文和更新说明保留选取能力。不拦截复制快捷键或全局鼠标事件。[设计及验收](UI_DESIGN.md)

## RC1-W2 注册表残留

- **已复现**　卸载后存在 `HKCU\Software\Microsoft\Windows\CurrentVersion\Start\TileProperties\W~{6D809377-6AF0-444B-8957-A3773F02200E}\Sing Man\sing-man.exe`，值为 `Category=0`。这是开始菜单的桌面程序记录。原卸载流程只清理快捷方式、服务、卸载键和启动值，漏掉该项。
- **清理范围**　[用户清理](../cmd/gui/main_windows.go) 从实际可执行文件及 Windows 已知目录获取对应的 Program Files 标识，覆盖同一路径的通用、64 位和 32 位表示。仅清理当前桌面用户、安装目录匹配的程序叶键，父键无值且无子键时才删除。不扫描其他账户、不按产品名模糊删除，不清理系统兼容性历史。其他用户和未来 Windows 版本的存储格式不在本次实测范围。
- **测试痕迹**　[代理测试](../cmd/gui/backend_windows_test.go) 过去只删除 `HKCU\Software\SingManTests\<ID>` 的子键，可能留下空父键。改用独立临时叶键并检查删除结果。MuiCache 和兼容性助手 Store 也有带 test 的历史文件名，尚不能断定用户早先看到的 test 项属于哪一种。

## RC1-U1 Windows 更新清理

[安装器](../cmd/gui/installer.nsi) 将旧 GUI 和服务临时改名为 `.exe.old`。原成功路径只执行一次删除，未核验结果。现先完成注册及卸载信息写入，再检查两份备份，最多尝试 20 次、间隔 200 毫秒。持续占用时返回失败，避免报告成功或覆盖已提交的新程序。卸载同时检查卸载键删除结果。[安装验收](../.github/scripts/check-windows-install.ps1) 在安装和升级后立即断言两个程序均无 `.old`、`.new`，并在卸载后检查开始菜单项。

[Windows 内核](../internal/winservice/install_windows.go) 使用 `core.previous`，提交后清理遇短暂占用最多尝试 5 次，间隔 100 ms。持续占用只记录日志，启动时再次清理。存在 `core.pending` 时仍严格校验并恢复。安装器把卸载程序暂存到 `Uninstall.exe.new`，快捷方式及卸载键写入成功后才替换旧卸载程序。

## RC1-U2 安装与更新

[CLI](../cmd/cli/main.go) 已移除公开恢复命令，[TUI](../cmd/cli/tui_pages.go) 移除维护分组和两个恢复按钮，桌面与 WebUI 移除回滚专用通知及调用契约。系统代理、配置一致性和网络重连仍按各自职责处理。

1. [应用更新](../internal/manager/app_update.go) 在改动前验证目标包，并临时下载、验签当前版本作为离线回退包。成功后清除待办和工作目录。旧版长期保留的 `app-current` 不再生成。代价是每次更新额外下载当前版本，缺包时停止预检。私有源需按[安装规范](DEVELOPMENT.md#安装更新与卸载)提供当前版本。
2. [内核更新](../internal/manager/core_update.go) 不再保留 `core-current`。需要替换或移除已装内核时先查本机原生包，再按现有下载规则取得匹配版本并核对二进制。缺少可用本地包时可能需要联网。
3. 只对未完成事务自动回退。每次取得设备锁后检查待办，纯 CLI 直接回退。运行中的 worker 遇到应用待办先释放锁，派发独立更新进程重新持锁处理，避免自身被重启打断。成功后无手动恢复入口。后台启动时清理无待办的更新目录，保留仍在使用的文件。安装脚本只负责安装、卸载。
4. 在 Debian 和 OpenWrt 分别中断下载、替换和提交后清理，验证完整版本可启动、配置保留、重复启动不再回退、可继续更新及卸载。增加私有源缺包、预览切换稳定版和磁盘不足场景。

## RC1-S1 发布签名

[发布工作流](../.github/workflows/release.yml) 对最终安装包与脚本生成清单。[Go 签名工具](../cmd/sign/main.go) 使用 `crypto/x509` 解析 PKCS#8 PEM 私钥，用 `crypto/ed25519` 签原始清单，按内置公钥回验。私钥只在签名步骤通过环境变量传入。[配置说明](DEVELOPMENT.md#签名)

| 阶段 | 签名与信任 |
| --- | --- |
| Beta 2 → RC 1 | RC 1 对同一清单同时发布旧 `.sig` 和新 `.ed25519`。Beta 2 先用旧密钥验证过渡包。新公钥随过渡包交付。 |
| RC 1 及以后 | [Go 客户端](../internal/apprelease/manifest.go) 仅接受 PEM 公钥和 64 字节签名，Windows 服务在提权后复验。RC 2 起发布端停签旧格式。跨过 RC 1 的 Beta 客户端需手动选择 RC 1 安装包或使用可信的新安装脚本。 |
| Debian、OpenWrt | [安装脚本](../shell/common/release.sh) 共用 OpenSSL 验签。升级后首次检查更新或用新脚本安装时，仅将已知旧版 `/etc/sing-man/release.pub` 替换为内置 PEM 公钥。拒绝未知密钥。 |
| APK | [OpenWrt 官方构建](https://github.com/openwrt/openwrt/blob/main/package/Makefile) 使用 P-256 原生签名。Sing Man 在本地验签并核对包摘要后才调用 `apk add --allow-untrusted`，不改系统信任库。 |

发布前用独立测试密钥核验两种签名、错误公钥和篡改拒绝。模拟发布仅向 GitHub Release 放入三个安装包，签名与清单留在 `release-metadata`，脚本签名通过 CI 产物交付。实机需补测 Beta 2 → RC 1 → 下一版、全新安装及 OpenWrt 首装依赖。正式私钥与仓库公钥的匹配由受保护的签名步骤确认。

## RC1-A1 全仓库代码审计

2026-12-13 基于 RC 1 落地代码，对照[开发规范](DEVELOPMENT.md)与[前端设计](UI_DESIGN.md)完成全仓库静态审计（覆盖 Windows 服务与桌面宿主、NSIS 安装器、Linux 服务端与管理器、Shell 安装脚本、共享前端及 CI/CD；未现场运行测试）。共确认 18 项问题（7 项必修、8 项建议修复、3 项顺手改进）及 4 处微小清理。[审计台账](RC_1_PROGRESS.md#全仓库代码审计台账)

### 复核结论

以下表格保留静态审计发现和原方案，实际修复及验证以[台账](RC_1_PROGRESS.md#全仓库代码审计台账)为准。复核后采用以下细化方案。

- A2、A3 在查更和订阅下载前短暂取得设备锁，同时处理待办和过期排队状态。下载前释放锁，提交前重新校验。仍在等待启动的任务不会因 worker 重启立即被标记失败。
- A4 在校验包并取得设备锁后读取当前版本，覆盖在线、指定版本及本地包，避免并发升级使前置比较失效。同版重装保留。
- A6、A10 区分提交前回滚和提交后清理。安装器最后写版本号并替换卸载程序。A13 清扫仅匹配指定目录下由 Go 创建的数字后缀暂存目录，跳过重解析点。
- A14 确认应用更新的 mirror 参数没有调用方传值，删除透传，保留私有源和独立的内核加速路径。A16 日志级别保留原文 `Default`。A17 以提交 SHA 回读元数据。
- A18 服务先停核再还原代理，GUI 只有收到确认停机的响应才清空内核引用并处理代理。

### 必修（发版前关闭，P0）

| 编号 | 模块 | 位置 | 问题与触发条件 | 修复方案 |
| --- | --- | --- | --- | --- |
| A1 | Windows 服务 | [config_windows.go](../internal/winservice/config_windows.go#L54-L56) | `checkConfigPaths` 仅拦截 `experimental.clash_api.external_ui_download_url`，未拦截 `services[].dashboard.download_url`，普通用户可借 `LocalSystem` 权限的 `sing-box.exe` 下载并解压任意外部压缩包。 | 在 `checkConfigPaths` 中同步拒绝 `services` → `dashboard` 下的 `download_url`，并在 `config_windows_test.go` 补充回归测试。 |
| A2 | Linux 管理器 | [manager.go](../internal/manager/manager.go#L488-L497)、[updates.go](../internal/manager/updates.go#L116-L149) | `checkUpdate` 与 `prepareSubscription` 未持设备锁即调用 `CheckMaintenance()`，内部无锁执行 `reconcileQueuedUpdates()`；在线更新耗时超过 60 秒时会被误判超时并覆写为 `installError`，同时放行并发操作。 | 未持锁入口改用先加锁的 `refreshQueuedUpdates()` 配合只读忙状态检查，确保 `reconcileQueuedUpdates()` 仅在持锁时执行。 |
| A3 | Linux 事务恢复 | [main.go](../cmd/cli/main.go#L615-L634)、[manager.go](../internal/manager/manager.go#L508-L510) | RC1-U2 移除手动恢复入口后，仅 `worker()` 启动时执行恢复；Debian 默认关闭 WebUI（无 `worker`），或 `apply-update` 异常退出而 `worker` 存活时，残留 `*.pending` 会永久锁死所有后续操作。 | 获取设备锁 `Lock()` 后若检测到 `*.pending`，自动执行对应事务恢复（`worker` 内对 `app.pending` 仍走独立 unit/session 派发）。 |
| A4 | Shell 安装脚本 | [main.sh](../shell/installer/main.sh#L144)、[main.sh](../shell/installer/main.sh#L155-L198) | 未比对已安装版本，且 OpenWrt 传入 `--force-reinstall`；传入旧版 `--version`/`--file` 或加速端点回放旧版已签名包时可静默降级，违背防降级规范。 | `read_manifest` 后校验 `/usr/bin/sing-man` 当前版本，拒绝 `$release < $installed`（保留同版重装）；删除 `releases.sh` 失效的 `$2` 分支并重生成下载脚本。 |
| A5 | Windows Mica | [platform_windows.go](../cmd/gui/platform_windows.go#L203-L208) | Win10 与 Win11 21H2 不支持属性 `38`，API 返回 `0x80070057`，但代码忽略该错误并返回 `nil`，导致前端不回退中性底色而呈现透明异常。 | 改为 `if result != 0` 一律返回错误，触发前端共享中性背景回退。 |
| A6 | Windows 内核更新 | [install_windows.go](../internal/winservice/install_windows.go#L155-L156)、[install_windows.go](../internal/winservice/install_windows.go#L228-L230) | `installCore` 与 `recoverCore` 清理 `core.previous` 均无重试；文件短暂被占用会导致已提交更新误报失败，重启服务时甚至阻断 `sing-man-service` 启动。 | 为 `core.previous` 删除增加有界重试；无 `core.pending` 时 `recoverCore` 清理失败仅记日志不阻断服务启动。 |
| A7 | 共享前端文案 | [translations.ts](../ui/src/ui/translations.ts#L291) | `{ ...chinese, ...managementChinese }` 让 TUI 翻译覆盖前端键，导致主题与语言下拉显示「系统」而非规范要求的「跟随系统」（同时覆盖 `Loading…`、`Color scheme`）。 | 调换合并顺序为 `{ ...managementChinese, ...chinese }`。 |

### 建议修复（P1）

| 编号 | 模块 | 位置 | 问题与触发条件 | 修复方案 |
| --- | --- | --- | --- | --- |
| A8 | GUI 更新与日志 | [update_windows.go](../cmd/gui/update_windows.go#L22-L26)、[ServiceHostWindow.tsx](../ui/src/ui/ServiceHostWindow.tsx#L167-L168) | Windows 检查内核已是最新时仍把 `asset.Notes` 写入 `error` 字段，前端未按 `state` 过滤，导致整段 Release Notes 以 `[ERROR]` 写入应用日志。 | `status != "available"` 时不传 `asset.Notes`；前端仅在 `checkError`/`installError` 时收集 `update.error`。 |
| A9 | GUI Dashboard | [dashboard_windows.go](../cmd/gui/dashboard_windows.go#L181-L184)、[service_windows.go](../cmd/gui/service_windows.go#L83-L86) | 收到下载状态事件后未调用 `wakeDashboard()`，且 `watchDashboard` 忽略 `DownloadFailed`，导致面板拉取失败时卡在加载中直到 2 分钟超时。 | 状态变更时唤醒 `wakeDashboard()`；对非 `DownloadPending` 状态统一返回 `DownloadPreparation` 并在失败时清空 `selected`。 |
| A10 | NSIS 安装器 | [installer.nsi](../cmd/gui/installer.nsi#L190-L199) | 创建快捷方式或写卸载注册表失败时跳到 `failed` 而非 `rollback`，留下未清理服务、`.exe.old` 或版本不一致注册表。 | 改为 `IfErrors rollback`，全新安装回滚分支一并清理 `Uninstall.exe`、快捷方式和卸载键。 |
| A11 | Windows 桌面助手 | [desktop_windows.go](../cmd/winservice/desktop_windows.go#L112-L132)、[desktop_windows.go](../cmd/winservice/desktop_windows.go#L185-L208) | `desktopCommand` 30 秒超时后未终止卡死子进程；无桌面或提权回退的 `runDesktopMaintenance` 无超时，可能永久阻塞安装/卸载器。 | 超时后调用 `TerminateProcess`；`runDesktopMaintenance` 改用 30 秒 `exec.CommandContext`。 |
| A12 | Linux 配置覆盖 | [configuration.go](../internal/manager/configuration.go#L360-L362)、[initialize.go](../cmd/cli/initialize.go#L108-L111) | 外部手动修改 `/etc/sing-box/config.json` 后，关闭 WebUI（`sing-man init --webui=false`）因摘要不匹配被阻断。 | 当 `!savePreference && !enabled` 且检测到外部修改时直接返回 `nil`，保留外部配置。 |
| A13 | Windows 暂存目录 | [service_windows.go](../internal/winservice/service_windows.go#L395-L401)、[app_update_windows.go](../internal/winservice/app_update_windows.go#L37-L41) | 服务崩溃后 `core-update-*`、`core-remove-*`、`app-update-*` 未自动清扫，可能长期残留大体积目录。 | 扩展 `servePeer` 清扫非重解析点的 `core-update-*`/`core-remove-*`，并在持 `app-update.lock` 时清扫旧 `app-update-*`。 |
| A14 | CI 与死代码 | [ci.yml](../.github/workflows/ci.yml#L48)、[release.go](../internal/apprelease/release.go#L223-L230) | CI Windows 变更检测和测试命令漏掉 `internal/downloadprogress`；`apprelease`/`manager` 保留无人使用的 `mirror` 参数且 API 查询未走代理。 | CI 与开发文档补上 `internal/downloadprogress`；清理未使用的 `mirror` 参数与字段。 |
| A15 | 单元测试补齐 | [install_windows_test.go](../internal/winservice/install_windows_test.go)、[manager_test.go](../internal/manager/manager_test.go)、[platform.go](../internal/platform/platform.go#L161-L196) | 缺少 `core.previous` 文件锁、`RestoreProxy` 边界、`CheckMaintenance` 锁安全、事务回退及 `debianPaths` 解析单元测试。 | 为上述高风险路径补充聚焦单测。 |

### 顺手改进与微小清理（P2）

| 编号 | 模块 | 位置 | 问题与触发条件 | 修复方案 |
| --- | --- | --- | --- | --- |
| A16 | 共享前端细节 | [ProfileConfiguration.tsx](../ui/src/ui/ProfileConfiguration.tsx#L191)、[ServiceHostWindow.tsx](../ui/src/ui/ServiceHostWindow.tsx#L305)、[package.json](../ui/package.json#L7-L24) | 缺少 `"Choose a profile"` 中文翻译；日志级别 `Default` 翻译成「默认」与规范原文约定不符；`DashboardStatus.address` 未实现且 `ui/package.json` 存在 13 个未使用子路径导出。 | 补全翻译，统一 `Default` 的实现或规范，清理无用字段与多余导出。 |
| A17 | 发布校验脚本 | [release.sh](../.github/scripts/release.sh#L148-L155) | `verify_metadata` 通过分支名拉取 raw 文件，原地修复时可能命中 CDN 200 缓存导致 `cmp` 误判失败。 | 路径改用提交哈希 `$revision`，或对 `download_public \| cmp` 增加有界重试。 |
| A18 | Windows 卸载内核 | [update_windows.go](../cmd/gui/update_windows.go#L286-L292) | `removeCore` 在确认停机前即还原系统代理，且未校验 `ConfirmsStopped(err)` 就清空 `b.core`。 | 参照 `stopCore` 先调用 `RemoveCore`，确认停机后再清空进程引用并还原代理。 |

微小清理：`openwrt.go:21` 未使用的 `LockFile` 常量、`pause_windows.go:199` 缺少 `address != 0` 保护、`check-versions.sh:21` 未校验 `shell/installer/VERSION` 格式、`release.yml:49-53` 过时的 `build.ps1` 存在判断。
