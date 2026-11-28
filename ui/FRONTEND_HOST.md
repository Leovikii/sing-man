# 前端宿主接入

[`src/frontend.tsx`](src/frontend.tsx) 是单宿主产品入口，导出 `FrontendApp`、`FrontendHost` 和相关类型。Sing Man 的桌面入口和 WebUI 入口各自提供稳定的 `FrontendHost` 实例。Windows 已接入，OpenWrt 计划见[迁移计划](../DEVELOPMENT_PLAN.md)。

```tsx
import { FrontendApp } from './src/frontend'

root.render(<FrontendApp client={client} />)
```

## 共享契约

| 方法 | 约定 |
| --- | --- |
| `read(signal)` | 返回当前的 `HostSnapshot`。只有已经确认停止的服务才报告 `stopped`。底层查询失败通过拒绝 Promise 表达，界面显示状态不可用 |
| `execute(command, signal)` | 执行单条命令并返回操作结束时的快照。已知操作失败且能读取实际状态时，可以返回带 `error` 通知的快照。异常可使用 `HostError` 携带文案键 |
| `readConfiguration(profileId, signal)` | WinBox 按配置档案 ID 读取最后一次成功下载的原始文件。OpenWrt 接收 `null`，读取当前远程来源最后一次成功下载的原始副本。没有文件时返回 `null`，读取失败时拒绝 Promise。返回值只包含文件名和文本 |
| `subscribe(invalidate)` | 可选。宿主状态有变化时通知前端重读，返回取消订阅函数。前端在无订阅时每 15 秒查询，隐藏标签页暂停轮询，恢复可见或上线时刷新 |
| `windowControls` | 可选。桌面宿主提供最小化和关闭行为 |

前端串行提交修改，取消过期读取，保留传输失败前的配置和日志供查看。读取期间收到的新通知合并成一次后续刷新，已完成的有效快照继续更新界面。后端适配器负责传输超时与真正的服务就绪检查。收到中止信号后，丢弃已经失效的返回值，已交给宿主执行的动作仍由宿主负责收尾。日志可返回原文或界面文案键，前端以纯文本显示。

| 页面操作 | 命令 |
| --- | --- |
| 启动、停止、重启、状态或恢复重试 | `start`、`stop`、`restart`、`retry` |
| 切换连接模式或端口范围 | `mode`，桌面值为 `proxy`、`tun`、`mixed`，Web 值为 `config`、`common`、`all` |
| 保存远程地址、更新、恢复上一版 | `saveSource`、`update`、`restore`。`canRestoreConfiguration` 为真时显示恢复入口 |
| 选择、新建、编辑或删除桌面档案 | `selectProfile`、`saveProfile`、`removeProfile`。`saveProfile` 的 `id` 为 `null` 时新建，编辑时保持原 ID。`canManageProfiles` 控制修改入口 |
| 保存开机启动等宿主设置 | `saveSettings`。主题、配色和语言由前端保存 |
| 打开 sing-box Dashboard | `dashboard`。`canOpenDashboard` 为真时启用，由宿主打开已配置的面板 |

## Windows 桌面宿主

桌面入口保留 WinBox 的运行态、Tauri 事件与 `frontend_ready` 握手。[DesktopDashboard](../desktop/frontend/src/components/DesktopDashboard.tsx) 将原状态映射到共享仪表盘。系统设置的数据和动作通过共享设置布局传入。Windows 构建直接消费 `sing-ui` 工作区包。

- 进程操作复用 WinBox 原来的状态机、提权、代理恢复及关闭路径。
- 档案预览通过后端按 ID 读取已下载副本。档案错误、权限要求和恢复失败可以反映到共享界面。
- 核心和应用更新、自启、UWP、入站和日志管理由桌面入口提供的附加设置承接。
- 构建及测试见 [Windows 开发与评审](../desktop/README.md)。

### WinUI 3 设计与验收

Windows 客户端遵循微软 WinUI 3 的设计与无障碍规范。实现顺序为 Windows 指南、Fluent UI React v9 官方组件和公开 slot、WinBox 已验收的交互，再补实际需要的布局样式。共享控件在 `ui/` 修复。布局规则与 Fluent 默认尺寸冲突时，检查生产 bundle 的 CSS 优先级和最终计算尺寸。 [Microsoft WinUI 3](https://learn.microsoft.com/en-us/windows/apps/winui) · [WinBox 前端基线](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/docs/frontend.md)

验收包括空数据和长文案、外部切换服务状态、使用键盘打开和关闭弹窗、浅色和深色、Mica 失败回退、高对比度和 Windows 100%、125%、150% 显示缩放。用正常和窄窗口检查可见控件边界。区分浏览器缩放测试和实际 Windows 缩放结果。

### Windows Mica

Windows 通过 Tauri `set_window_theme` 调用 DWM 并检查结果。成功后原生窗口绘制 Mica，前端卡片采用 WinUI `LayerFillColorDefaultBrush` 对应的中性色。主题切换重新确认材质，配色影响强调色。不支持原生材质时使用当前主题的实色背景。 [Windows Mica](https://learn.microsoft.com/en-us/windows/apps/design/style/mica)

## 通用界面与样式

通用功能在 `ui/` 加入一次，构建时进入所有宿主的前端。`desktop` 和 `webui` 是样式选项。Web 浏览器入口可以通过 `FrontendApp` 的 `variant` 指定样式，宿主能力继续由 `FrontendHost` 提供。Windows 入口选用 `desktop`，并给同一组件传入 WinBox 操作。更新通用界面需要同时构建并验证两种样式。 [开发规范](../DEVELOPMENT_PLAN.md#共享前端开发规范)

## 浏览器验收入口

- `?view=compare` 在同一页试用两端和异常场景。
- `?product=web` 与 `?product=desktop` 使用 `FrontendApp` 单宿主入口和同一份模拟适配器。

预览使用模拟宿主。Windows 测试使用桌面产物与真实 Tauri 后端。OpenWrt HTTP 及设备验证随 WebUI 接入。
