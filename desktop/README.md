# Sing Man · 桌面宿主

Windows x64 评审版沿用 WinBox `v3.0.0` 的 Tauri 后端及运行流程。工作区包 `sing-ui` 提供响应式顶栏、服务浮层、官方面板容器、配置预览和设置分页。原生 IPC、窗口、托盘和专有设置由 `desktop/` 承接。共享品牌 SVG 位于 [ui/src/assets/sing-man.svg](../ui/src/assets/sing-man.svg)。四个 WinBox 托盘 SVG 原稿保存在 [frontend/icon/source](frontend/icon/source/)。 [WinBox 来源提交](https://github.com/Leovikii/WinBox/tree/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf)

Windows 宿主使用 DWM 应用 Mica，并将操作结果返回给前端。收到成功确认后，前端让原生材质透过窗口底层。DWM 调用失败时使用当前主题的实色背景。设置通过共享纵向布局让卡片按内容撑开，由窗口内的滚动容器处理空间不足。 [DWM 窗口属性](https://learn.microsoft.com/en-us/windows/win32/api/dwmapi/ne-dwmapi-dwmwindowattribute)

Windows 首次以 1040×720 CSS px 居中打开，退出时保存普通窗口的尺寸、位置和最大化状态。下次启动在首次显示前恢复窗口，原位置已移出屏幕时由 Windows 移回可见区域。可缩窄窗口试用底部浮层，在设置里切换配置、日志和应用分页。支持端口覆盖的配置会在浮层和「配置覆盖」同步显示「代理所有端口」。主页优先加载已配置的官方面板，其次加载可内嵌的 Clash 面板。自动补齐的官方面板提供 API 地址和复制密钥入口。 [Dashboard 接入](../docs/FRONTEND_HOST.md#dashboard-接入) · [端口覆盖](../DEVELOPMENT_PLAN.md#不限端口覆盖)

## 构建单程序评审版

需要 Node.js、pnpm、Rust 1.97+ 的 Windows MSVC 工具链、Microsoft C++ Build Tools、Windows SDK 和 WebView2。在仓库根目录运行。

```powershell
pnpm install --frozen-lockfile
pnpm test
pnpm build:desktop
cargo test --manifest-path desktop/src-tauri/Cargo.toml --locked
pnpm build:review
```

当前构建目标输出 `desktop/src-tauri/target/x86_64-pc-windows-msvc/release/sing-man.exe`。窗口、托盘和安装器显示 `Sing Man`，「关于」的系统平台显示 `Windows`。单程序评审件命名为 `sing-man-windows-x64.exe`，预览发行的 NSIS 安装器命名为 `sing-man-windows-x64-setup.exe`。 [命名规范](../DEVELOPMENT_PLAN.md#品牌与发布标识)

运行需要系统 WebView2。前端资源内置，sing-box 可从首页或设置页下载到评审版数据目录。下载后添加 HTTPS 配置档案并选择模式。评审版使用 `%LOCALAPPDATA%\com.leovikii.sing-man.review` 和单独的启动项，核心下载和更新可用。Sing Man 自更新由安装版提供，单文件评审版关闭自更新。使用 TUN/Mixed、系统代理或 UWP 选项时仍按实际 Windows 权限和系统行为执行。关闭窗口遵循设置，结束评审时可以从托盘退出。

交付给用户的测试程序须使用 `tauri.review.conf.json` 的应用标识，才能继续读取同一份评审数据。带 `uiqa` 标识的程序使用独立目录，仅用于自动化验证。

## 实测范围

智能连接并行检查直接访问和基础网络，最多重试一次，检测总时限为 4 秒。检测期间可手动启动。应用日志记录探测结果、耗时、内核退出状态及更新阶段，通过原有轮转保留跨次启动的记录。`core/box.log` 仍按应用会话重置。

共享 UI 和桌面单元测试由 `pnpm test` 执行。构建两个前端后，可用 Playwright 和 Edge 运行生产前端与模拟 IPC 的回归。用例覆盖 1040×720、400×480 和 320×350 CSS 像素布局、浮层键盘与焦点、设置分页、面板状态保留、Mica 回退及平台名称。模拟 IPC 验证忙碌锁定、模式切换失败、不限端口及档案替换重试。

```powershell
pnpm build:desktop
pnpm --filter sing-ui build
node desktop/frontend/tests/desktop-ui.mjs 'C:/path/to/playwright'
```

后端实际核心回归可用 `WINBOX_TEST_CORE` 指向官方 sing-box 1.14+ 的 `sing-box.exe`，然后分别运行如下测试。

```powershell
cargo test --manifest-path desktop/src-tauri/Cargo.toml --locked real_core_start_stop_restart_without_system_proxy -- --ignored --nocapture
cargo test --manifest-path desktop/src-tauri/Cargo.toml --locked real_native_api_panels -- --ignored --nocapture
cargo test --manifest-path desktop/src-tauri/Cargo.toml --locked real_core_profile_deletion_protects_only_the_live_selection -- --ignored
```

正式验收覆盖 Sing Man 全新安装、通知协议注册、Sing Man 版本间升级、更新包验签和配置保留。PR 提供未签名的 NSIS 评审件，首发流程沿用 WinBox 的 Tauri Updater 签名方式。旧 WinBox 安装与数据迁移由 WinBox 仓库负责。 [Windows 签名设置](../docs/RELEASE.md) · [WinBox 过渡发布](../DEVELOPMENT_PLAN.md#winbox-过渡发布)

### WinBox 迁移核查

对照 WinBox `v3.0.0` 的前端和后端规范，核查了共享布局与 Fluent 控件、Tauri 命令和事件、档案读写、核心状态和退出清理、原生窗口材质、权限交接及更新入口。 [WinBox 前端规范](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/docs/frontend.md) · [WinBox 后端契约](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/docs/backend.md)

| 核查项 | 处理结果 |
| --- | --- |
| 档案卡片裁切 | Fluent 下拉框的默认最小宽度覆盖了共享层的约束。共享档案卡片现可收缩并省略长名称，低窗口保留卡片内容高度并可滚动。空档案沿用 WinBox 的添加入口 |
| 窗口内弹窗 | 共用 ProductDialog，按可用尺寸排版，统一忙碌关闭和焦点恢复 |
| 运行中操作 | 按后端忙碌状态锁定档案和模式操作。模式切换或档案操作失败时显示错误；后端拒绝删除正在运行的活动档案 |
| 档案替换与预览 | 先完成新增和编辑，再切换活动档案并删除旧档案。新档案下载失败时保留旧档案。预览在阻塞任务池读取已下载的原文 |

WinBox 原有存储按文件原子替换。档案状态、列表和配置文件涉及多次写入，进程中断或某一步磁盘写入失败时可能保留部分变更。本次验证了订阅下载失败的重试，跨文件中断恢复仍待验证。 [存储实现](src-tauri/src/storage.rs#L111)

### 评审版验证记录

`0.1.0-alpha.1` 与 OpenWrt、Debian 使用同一产品版本及预览发布标签。Windows x64 单文件和本地 NSIS 安装器构建通过。Windows 原生验证了安装、`sing-man-notification` 注册和卸载。使用一次性测试签名和本地更新源演练了从 Alpha.1 升级到临时 Alpha.2。Tauri 拒绝篡改后的安装器，验过签名的安装器完成升级及重启，并保留外观设置、配置档案和通知协议注册。常规 Rust 测试、真实 sing-box 和 UWP 用例通过，Edge 回归覆盖了系统深浅切换及页面的 Dark Reader 声明。正式发行签名和 GitHub 更新元数据在审查后生成。

配置操作定稿后重新构建 Windows 单文件和本地 NSIS 安装器。完整 Edge 回归通过，包括图标按钮尺寸与对齐、更新时间、触控溢出菜单、删除确认和焦点恢复。65 项常规 Rust 测试、1 项更新验签测试和 4 项原生集成测试通过。使用独立应用标识重测 NSIS 安装、通知协议注册、启动及卸载。`cargo fmt --check` 仍报告 `dev` 基线已有的 Windows Rust 格式差异。

`3.0.1-test.22` 将检查中和已是最新版的状态放到同宽按钮内。Windows x64 单文件构建、12 项前端测试和 Edge 回归通过。Edge 使用模拟 IPC 验证了检查中的焦点、按钮宽度和再次检查。

`3.0.1-test.21` 为浮窗模式滑块使用中性底色、轻阴影与底部选中标记。Windows 评审程序、OpenWrt 前端生产构建、12 项前端测试和 Edge 回归通过。Edge 核对了保存中的选中状态、方向键、减少动态效果及系统高对比度。

`3.0.1-test.20` 调整版本行对齐、检查状态、目标版本和次要按钮样式。Windows x64 单文件构建、12 项前端测试和 Edge 生产前端回归通过。Edge 模拟 IPC 验证了检查中的焦点、重复提交保护和更新重试。

`3.0.1-test.19` 在初始化时读取应用版本，并将设置页签调整为「配置」「应用设置」「日志」。两个前端生产构建、12 项前端测试和 Edge 回归通过。

`3.0.1-test.19` Windows x64 单文件 SHA-256 为 `0d328d652feab60776844b8793bcde8f0856ca44ee218f86f06e7c1ddaa32538`。

`3.0.1-test.18` 统一设置和配置下拉框的选中竖条，配置覆盖的日志级别保留英文原值。两个前端生产构建、12 项前端测试和 Edge 回归通过。 [前端设计规范](../docs/UI_DESIGN.md)

`3.0.1-test.18` Windows x64 单文件 SHA-256 为 `400769c562c942f92ce1cdc547c267c16a0fe3b22c347bc09f620ec265b65759`。

`3.0.1-test.17` 按主输入方式选择控件尺寸，沿用 `3.0.1-test.16` 的评审应用标识。已验证原评审目录的档案、选中项及缓存可读。Windows 前端构建、Edge 回归、12 项前端测试和 66 项 Rust 测试通过。

`3.0.1-test.17` Windows x64 单文件 SHA-256 为 `e45cb018b17589aa32b4b824542166db6194962e8fb0ee73f876152f93411a7f`。

`3.0.1-test.16` 统一主题、配色和语言的宿主偏好契约，接通 Windows 入站覆盖。两个前端生产构建、12 项前端测试、Edge 界面回归、66 项 Rust 测试及 3 项真实内核集成测试通过。同源码的隔离 WebView2 副本验证了偏好跨 WebView 数据目录重开、入站覆盖生效、保留原始入站，以及启停和重启。

`3.0.1-test.16` Windows x64 单文件 SHA-256 为 `493427090a1498b907b92b0c0a20a8e48ad870fe6c017ff5b49391ff2f1da329`。

`3.0.1-test.15` 调整配置浮窗按钮和删除入口。桌面与 WebUI 构建、Edge 回归及 Windows WebView2 实测通过。真实内核回归验证运行中保护当前配置、允许删除其他配置，停机后删除当前配置会清空选择。

`3.0.1-test.14` 使用共享下拉框与配置弹窗。桌面和 WebUI 生产构建、12 项前端测试和 64 项 Rust 测试通过。Edge 回归覆盖长列表、切换失败回退、320×350 短窗和模拟软键盘。Windows WebView2 实测预览、编辑、添加下载、当前配置删除保护及关闭后的焦点恢复。

`3.0.1-test.13` 在实际 Windows 窗口验证了重启恢复尺寸和位置、从最小化恢复最大化及原普通窗口、托盘启动、屏幕外坐标恢复和损坏记录回退。桌面生产构建及 Edge 界面回归通过。

`3.0.1-test.12` 在 iframe 加载完成前保留面板占位。通过桌面和 WebUI 生产构建、Edge 慢加载回归，并在实际 WebView2 逐帧确认官方面板登录前的蓝灰色闪帧已消失。

`3.0.1-test.11` 通过桌面和 WebUI 生产构建、Edge 界面回归、12 项前端测试、64 项 Rust 测试和 2 项真实核心集成测试。Windows WebView2 验证了官方面板空缓存下载和登录、MetaCubeXD 内嵌及显式关闭面板后内核继续运行。真实核心集成测试覆盖面板资源下载失败。

`3.0.1-test.10` 使用 `color_scheme` 保存配色。桌面和 WebUI 构建、前端和 Rust 回归通过。Windows WebView2 实测保存紫色后重开应用，配色正确加载。

`3.0.1-test.9` 通过桌面和 WebUI 生产构建、13 项前端测试及 Edge 界面回归。六套主题验证文字、按下、选中和焦点对比度。Windows 150% 缩放下验证跟随系统、Mica、配色保存、窄窗焦点和官方 Dashboard。

`3.0.1-test.8` 通过桌面和 WebUI 生产构建、Edge 界面回归、12 项前端测试、63 项常规 Rust 测试及 2 项真实核心集成测试。用本地探测服务验证了跳转、异常正文、重试和截止时间。Windows 实测智能检测在 861 毫秒后进入待机，重启后可在日志页查看上一会话记录。

`3.0.1-test.7` 通过桌面和 WebUI 生产构建、12 项前端测试、61 项常规 Rust 测试及 2 项真实核心集成测试。Edge 回归覆盖宽窗、窄屏和短窗，验证智能检测结果、延迟快照、授权取消、初始化重试、应用更新自动弹出及内核页内更新。应用更新流程使用模拟 IPC。独立 Windows QA 实例实测 WebView2 窗口、键盘焦点、主题、Mica 及官方 Dashboard。

`3.0.1-test.6` 通过桌面和 WebUI 生产构建、Edge 界面回归、12 项前端测试、61 项常规 Rust 测试及 2 项真实核心集成测试。覆盖端口切换时配置卡片无 DOM 更新、键盘焦点、重复操作拦截、切换失败和共用界面的并排预览。

同源码隔离副本在 Windows 150% 缩放的 WebView2 验证了宽窄窗、运行中端口覆盖、官方 Dashboard 保持挂载，以及真实核心启停重启。Windows x64 单文件 SHA-256 为 `614da41ddc62399260d4d542418c3635a7db765b01bba45c205beffa63cddf49`。

`3.0.1-test.5` 通过桌面和 WebUI 生产构建、Edge 界面回归、12 项前端测试、63 项 Rust 测试和 2 项真实核心集成测试。Edge 回归覆盖浮层进出方向、焦点归还、上端口下模式、两处端口开关同步和重复切换拦截。模式切换时配置卡片无 DOM 变动，运行中的模式失败路径保留仪表盘 iframe。Edge 绘制记录验证滑块轨道的绘制范围收窄。

同源码隔离副本在 Windows 150% 缩放的 WebView2 验证了约 306×342 CSS px 窄窗、停机模式切换、浮层端口覆盖、运行中恢复端口范围及真实核心启停重启。运行中的 TUN 提权路径由模拟宿主覆盖。

`3.0.1-test.5` Windows x64 单文件 SHA-256 为 `d896cb6305c5831ff374594b37f17c0a886aada8bbed1ca8d7081e42ca094ccb`。

`3.0.1-test.4` 通过 Windows 和 WebUI 生产构建、Edge 界面回归、12 项前端测试、63 项常规 Rust 测试和 2 项真实核心集成测试。Edge 覆盖宽窄切换、键盘焦点、触控尺寸、模式滑块、切换失败和入站重置。

同源码的隔离副本在 Windows 150% 显示缩放下通过实际 WebView2 默认宽窗、约 306×342 CSS px 窄窗、标题栏最大化与还原、浮层焦点、界面语言、官方面板连接、真实核心启停及重启。100% 和 125% 的系统缩放、标题栏系统菜单及讲述人留待实机验收。

`3.0.1-test.4` Windows x64 单文件 SHA-256 为 `6916c8ce261418e3925f7626d44c7afb241d1625e967a8ed72f858fdf5ea01c6`。

`3.0.1-test.3` 通过 Windows 前端、浏览器入口、Edge 界面回归和 66 项 Rust 测试。同源码的隔离 WebView2 副本通过系统语言、即时切换、重开保留语言、320 CSS px 浮窗及真实核心启停和重启验证。单文件 SHA-256 为 `d3579a7c2fe6eea5a8130a5b37807d50b71997b74250d3702e0fdf51379d45ac`。

`3.0.1-test.2` 的共享前端、Windows 前端与模拟浏览器回归通过。使用同源码、独立应用标识和数据目录的评审副本，在实际 WebView2 验证默认宽窗、320 CSS px 布局、浅深色 Mica、带密钥的官方面板连接、真实 sing-box 1.14.3 启停及重启。用已知规则样本验证停机设置不限端口、运行中恢复按配置和原文保留。核心使用回环监听，Windows 系统代理和 TUN 接管由实机验收继续覆盖。

`3.0.1-test.2` 单文件评审版的 SHA-256 为 `32fb698db3a9261031e3556520a31422442822e8869f2e9a5d272959758d8f0c`。

2026-11-28，用户确认 Windows x64 单 EXE 的界面和交互正常。直接复用的 WinBox 后端功能按原版基线接受，迁移新增及改动按下方的实际回归结果记录。

`3.0.1-test.1` 已构建为 Windows AMD64 单 EXE。两个生产前端、`pnpm test`、Edge 的六组界面用例、61 项常规 Rust 测试和两项官方 sing-box 1.14.3 内核集成测试均通过。Rust 用例包括拒绝无效更新签名。

为保留现有评审数据，WebView2 实测使用同源码、独立应用标识的副本。首次启动、「关于」、档案卡片边界和配置原文、浅深色 DWM Mica、评审副本禁止应用更新、真实核心启动/重启/停止及退出均通过。真实核心使用回环监听。Windows 完整 DPI 矩阵、系统代理写入、TUN 接管与 UAC 交接、UWP 修改、登录自启及正式安装升级仍待验收。

评审 EXE 的 SHA-256 为 `ab79551c11664c51a41f998ae11dbad65a9636843a8c81869be6bcfe67337169`。
