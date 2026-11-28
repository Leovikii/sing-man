# Sing Man · 桌面宿主

Windows x64 评审版迁入 WinBox `v3.0.0` 的 Tauri 后端与原有前端状态和功能流程。工作区包 `sing-ui` 提供标题栏、仪表盘、配置预览和设置布局，Windows 选择 `desktop` 样式。原生 IPC、窗口、托盘和专有设置由 `desktop/` 承接。共享品牌 SVG 位于 [ui/src/assets/sing-man.svg](../ui/src/assets/sing-man.svg)。四个 WinBox 托盘 SVG 原稿保存在 [frontend/icon/source](frontend/icon/source/)。 [WinBox 来源提交](https://github.com/Leovikii/WinBox/tree/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf)

Windows 宿主使用 DWM 应用 Mica，并将操作结果返回给前端。收到成功确认后，前端让原生材质透过窗口底层。DWM 调用失败时使用当前主题的实色背景。设置通过共享纵向布局让卡片按内容撑开，由窗口内的滚动容器处理空间不足。 [DWM 窗口属性](https://learn.microsoft.com/en-us/windows/win32/api/dwmapi/ne-dwmapi-dwmwindowattribute)

## 构建单程序评审版

需要 Node.js、pnpm、Rust 1.97+ 的 Windows MSVC 工具链、Microsoft C++ Build Tools、Windows SDK 和 WebView2。在仓库根目录运行。

```powershell
pnpm install --frozen-lockfile
pnpm test
pnpm build:desktop
cargo test --manifest-path desktop/src-tauri/Cargo.toml --locked
pnpm build:review
```

产物位于 `desktop/src-tauri/target/x86_64-pc-windows-msvc/release/SingMan.exe`。运行需要系统 WebView2。前端资源内置，sing-box 通过设置页的核心下载入口安装到评审版数据目录。先下载核心，再添加 HTTPS 配置档案并选择模式。需要直接查看界面时可先打开设置。评审版使用 `%LOCALAPPDATA%\com.leovikii.sing-man.review` 和单独的启动项，应用更新关闭，核心下载和更新可用。使用 TUN/Mixed、系统代理或 UWP 选项时仍按实际 Windows 权限和系统行为执行。关闭窗口遵循设置，结束评审时可以从托盘退出。

## 实测范围

共享 UI 和桌面单元测试由 `pnpm test` 执行。构建两个前端后，可用现有的 Playwright 和 Edge 运行生产前端与模拟 IPC 的回归。用例覆盖 400×720、400×480 和 320×540 CSS 像素窗口下的档案控件、收起态居中、键盘与焦点、设置卡片、Mica 回退及平台名称。模拟 IPC 验证忙碌锁定、模式切换失败和档案替换重试。

```powershell
pnpm build:desktop
pnpm --filter sing-ui build
node desktop/frontend/tests/desktop-ui.mjs 'C:/path/to/playwright'
```

后端实际核心回归可用 `WINBOX_TEST_CORE` 指向官方 sing-box 1.14+ 的 `sing-box.exe`，然后分别运行如下测试。

```powershell
cargo test --manifest-path desktop/src-tauri/Cargo.toml --locked real_core_start_stop_restart_without_system_proxy -- --ignored --nocapture
cargo test --manifest-path desktop/src-tauri/Cargo.toml --locked real_native_api_panels_and_traffic -- --ignored --nocapture
```

正式安装、已安装通知协议、原 WinBox 升级和 updater 签名验收在评审后执行。客户端显示 `Sing Man`，「关于」显示 `Windows`。下载项标题使用 `Sing Man · Windows`，Release 资产标注 x64。

### WinBox 迁移核查

对照 WinBox `v3.0.0` 的前端和后端规范，核查了共享布局与 Fluent 控件、Tauri 命令和事件、档案读写、核心状态和退出清理、原生窗口材质、权限交接及更新入口。 [WinBox 前端规范](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/docs/frontend.md) · [WinBox 后端契约](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/docs/backend.md)

| 核查项 | 处理结果 |
| --- | --- |
| 档案卡片裁切 | Fluent 下拉框的默认最小宽度覆盖了共享层的约束。共享档案卡片现可收缩并省略长名称，低窗口保留卡片内容高度并可滚动。空档案沿用 WinBox 的添加入口 |
| 窗口内弹窗 | Windows 与 WebUI 共用 ProductDialog，按各自样式排版，统一忙碌关闭和焦点恢复 |
| 运行中操作 | 按后端忙碌状态锁定档案和模式操作。模式切换或档案操作失败时显示错误；后端拒绝删除正在运行的活动档案 |
| 档案替换与预览 | 先完成新增和编辑，再切换活动档案并删除旧档案。新档案下载失败时保留旧档案。预览在阻塞任务池读取已下载的原文 |
| 正式升级识别 | [NSIS 模板](src-tauri/nsis/installer.nsi#L66) 用显示名生成卸载键和默认安装路径。保留旧应用 ID 仍需显式识别 WinBox 的原卸载键、安装路径和启动项，正式安装阶段验收 |

WinBox 原有存储按文件原子替换。档案状态、列表和配置文件涉及多次写入，进程中断或某一步磁盘写入失败时可能保留部分变更。本次验证了订阅下载失败的重试，跨文件中断恢复仍待验证。 [存储实现](src-tauri/src/storage.rs#L111)

### 评审版验证记录

2026-11-28，用户确认 Windows x64 单 EXE 的界面和交互正常。直接复用的 WinBox 后端功能按原版基线接受，迁移新增及改动按下方的实际回归结果记录。

`3.0.1-test.1` 已构建为 Windows AMD64 单 EXE。两个生产前端、`pnpm test`、Edge 的六组界面用例、61 项常规 Rust 测试和两项官方 sing-box 1.14.3 内核集成测试均通过。Rust 用例包括拒绝无效更新签名。

为保留现有评审数据，WebView2 实测使用同源码、独立应用标识的副本。首次启动、「关于」、档案卡片边界和配置原文、浅深色 DWM Mica、评审副本禁止应用更新、真实核心启动/重启/停止及退出均通过。真实核心使用回环监听。Windows 完整 DPI 矩阵、系统代理写入、TUN 接管与 UAC 交接、UWP 修改、登录自启及正式安装升级仍待验收。

评审 EXE 的 SHA-256 为 `ab79551c11664c51a41f998ae11dbad65a9636843a8c81869be6bcfe67337169`。
