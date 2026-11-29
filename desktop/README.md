# Sing Man · 桌面宿主

Windows x64 评审版沿用 WinBox `v3.0.0` 的 Tauri 后端及运行流程。工作区包 `sing-ui` 提供响应式顶栏、服务浮层、官方面板容器、配置预览和设置分页。原生 IPC、窗口、托盘和专有设置由 `desktop/` 承接。共享品牌 SVG 位于 [ui/src/assets/sing-man.svg](../ui/src/assets/sing-man.svg)。四个 WinBox 托盘 SVG 原稿保存在 [frontend/icon/source](frontend/icon/source/)。 [WinBox 来源提交](https://github.com/Leovikii/WinBox/tree/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf)

Windows 宿主使用 DWM 应用 Mica，并将操作结果返回给前端。收到成功确认后，前端让原生材质透过窗口底层。DWM 调用失败时使用当前主题的实色背景。设置通过共享纵向布局让卡片按内容撑开，由窗口内的滚动容器处理空间不足。 [DWM 窗口属性](https://learn.microsoft.com/en-us/windows/win32/api/dwmapi/ne-dwmapi-dwmwindowattribute)

统一界面在 Windows 上默认以 1040×720 CSS px 打开。可缩窄窗口试用底部浮层，在设置里切换配置、日志和应用分页。支持端口覆盖的配置会在浮层和「配置覆盖」同步显示「代理所有端口」。运行配置启用官方 sing-box API 面板时，主区域加载当次本机面板。首次连接时在官方表单填写当前配置中的 API 地址和密钥，URL 留空时可从齿轮打开配置预览核对监听地址和端口。 [统一界面与官方面板](../DEVELOPMENT_PLAN.md#统一界面与官方面板) · [端口覆盖](../DEVELOPMENT_PLAN.md#不限端口覆盖)

## 构建单程序评审版

需要 Node.js、pnpm、Rust 1.97+ 的 Windows MSVC 工具链、Microsoft C++ Build Tools、Windows SDK 和 WebView2。在仓库根目录运行。

```powershell
pnpm install --frozen-lockfile
pnpm test
pnpm build:desktop
cargo test --manifest-path desktop/src-tauri/Cargo.toml --locked
pnpm build:review
```

当前构建目标输出 `desktop/src-tauri/target/x86_64-pc-windows-msvc/release/sing-man.exe`。窗口、托盘和安装器显示 `Sing Man`，「关于」的系统平台显示 `Windows`。Windows x64 单程序 Release 资产命名为 `sing-man-windows-x64.exe`。 [命名规范](../DEVELOPMENT_PLAN.md#品牌与发布标识)

运行需要系统 WebView2。前端资源内置，sing-box 通过设置页的核心下载入口安装到评审版数据目录。先下载核心，再添加 HTTPS 配置档案并选择模式。需要直接查看界面时可先打开设置。评审版使用 `%LOCALAPPDATA%\com.leovikii.sing-man.review` 和单独的启动项，应用更新关闭，核心下载和更新可用。使用 TUN/Mixed、系统代理或 UWP 选项时仍按实际 Windows 权限和系统行为执行。关闭窗口遵循设置，结束评审时可以从托盘退出。

## 实测范围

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
```

正式验收覆盖 Sing Man 的全新安装、已安装通知协议、同产品升级和 updater 签名。旧 WinBox 的兼容代码和迁移测试归原仓库的最后一个过渡版本，该版本的更新地址直接指向本仓库的 Windows 更新渠道。 [WinBox 过渡发布](../DEVELOPMENT_PLAN.md#winbox-过渡发布)

### WinBox 迁移核查

对照 WinBox `v3.0.0` 的前端和后端规范，核查了共享布局与 Fluent 控件、Tauri 命令和事件、档案读写、核心状态和退出清理、原生窗口材质、权限交接及更新入口。 [WinBox 前端规范](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/docs/frontend.md) · [WinBox 后端契约](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/docs/backend.md)

| 核查项 | 处理结果 |
| --- | --- |
| 档案卡片裁切 | Fluent 下拉框的默认最小宽度覆盖了共享层的约束。共享档案卡片现可收缩并省略长名称，低窗口保留卡片内容高度并可滚动。空档案沿用 WinBox 的添加入口 |
| 窗口内弹窗 | Windows 与 WebUI 共用 ProductDialog，按各自样式排版，统一忙碌关闭和焦点恢复 |
| 运行中操作 | 按后端忙碌状态锁定档案和模式操作。模式切换或档案操作失败时显示错误；后端拒绝删除正在运行的活动档案 |
| 档案替换与预览 | 先完成新增和编辑，再切换活动档案并删除旧档案。新档案下载失败时保留旧档案。预览在阻塞任务池读取已下载的原文 |

WinBox 原有存储按文件原子替换。档案状态、列表和配置文件涉及多次写入，进程中断或某一步磁盘写入失败时可能保留部分变更。本次验证了订阅下载失败的重试，跨文件中断恢复仍待验证。 [存储实现](src-tauri/src/storage.rs#L111)

### 评审版验证记录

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
