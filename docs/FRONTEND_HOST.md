# 前端宿主接入

`ServiceWindow` 提供共用顶栏、浮层、Dashboard 和设置分页。`ApplicationSettings` 与 `ApplicationLogs` 提供公共设置模块。浏览器宿主可通过 `FrontendApp` 接入 `FrontendHost`，Windows 原生适配器向同一套组件提供 Tauri 能力。 [共享入口](../ui/src/frontend.tsx) · [前端设计规范](UI_DESIGN.md)

```tsx
import { FrontendApp } from 'sing-ui'

root.render(<FrontendApp client={client} />)
```

## 当前共享契约

| 方法 | 约定 |
| --- | --- |
| `read(signal)` | 返回当前的 `HostSnapshot`。只有已经确认停止的服务才报告 `stopped`。底层查询失败通过拒绝 Promise 表达，界面显示状态不可用 |
| `preferences.read()`、`preferences.save(value)` | 主题、配色和语言读写接口。Windows 通过 IPC 持久化，HTTP 和预览宿主实现同一契约。 [共享默认值](../ui/preferences.defaults.json) |
| `execute(command, signal)` | 执行单条命令并返回操作结束时的快照。已知操作失败且能读取实际状态时，可以返回带 `error` 通知的快照。异常可使用 `HostError` 携带文案键 |
| `readConfiguration(profileId, signal)` | WinBox 按配置档案 ID 读取最后一次成功下载的原始文件。OpenWrt 接收 `null`，读取当前远程来源最后一次成功下载的原始副本。没有文件时返回 `null`，读取失败时拒绝 Promise。返回值只包含文件名和文本 |
| `subscribe(invalidate)` | 可选。宿主状态有变化时通知前端重读，返回取消订阅函数。前端在无订阅时每 15 秒查询，隐藏标签页暂停轮询，恢复可见或上线时刷新 |
| `windowControls` | 可选。桌面宿主提供最小化和关闭行为 |
| `modeControl` | 可选。宿主提供标题和可选值，前端用同一分段控件显示。省略该字段或提供空列表时隐藏切换控件。仅用于生成入站的模式声明 `requiresInboundOverride` |
| `HostSnapshot.inboundOverride` | `enabled` 为已保存值，`editable` 决定是否显示开关。默认值由宿主解析。固定关闭返回 `{ enabled: false, editable: false }`。运行中的待生效变更由 `restartRequired` 表达 |
| `openInboundEditor()` | 可选。宿主提供入站编辑入口，前端仅在覆盖开启时展示 |
| `HostSnapshot.settings` | 仅提供支持的设置。省略 `autostart` 或 `startupDelay` 时隐藏对应控件，布尔值 `false` 表示已关闭 |
| `HostSnapshot.source` | 提供地址时显示单来源配置。多档案宿主通过 `profiles`、`activeProfileId` 和 `canManageProfiles` 提供列表及操作 |
| `HostSnapshot.portOverride` | 支持「代理所有端口」时提供已确认的布尔值，浮窗与配置页共用开关和交互。使用 `mode` 提交 `all` 或 `config` |

前端串行提交修改，取消过期读取，保留传输失败前的配置和日志供查看。读取期间收到的新通知合并成一次后续刷新，已完成的有效快照继续更新界面。后端适配器负责传输超时与真正的服务就绪检查。收到中止信号后，丢弃已经失效的返回值，已交给宿主执行的动作仍由宿主负责收尾。日志可返回原文或界面文案键，前端以纯文本显示。

| 页面操作 | 命令 |
| --- | --- |
| 启动、停止、重启、状态或恢复重试 | `start`、`stop`、`restart`、`retry` |
| 切换连接模式或端口范围 | `mode`，值来自宿主的 `modeControl.options` |
| 保存入站覆盖 | `setInboundOverride`，宿主回传确认状态。启动、停机和重启由服务命令独立执行 |
| 保存远程地址、更新 | `saveSource`、`update` |
| 选择、新建、编辑或删除桌面档案 | `selectProfile`、`saveProfile`、`removeProfile`。`saveProfile` 的 `id` 为 `null` 时新建，编辑时保持原 ID。`canManageProfiles` 控制修改入口 |
| 保存开机启动等宿主设置 | `saveSettings`。外观和语言使用 `preferences.save` |
| 打开 Dashboard | `dashboard`。类型化 `DashboardStatus` 表达加载中、内嵌就绪、已关闭、在浏览器中打开或不可用 |
| 接管原生核心 | `adoptCore`。服务端按 `canAdoptCore` 提供入口。确认使用外部修改后的设备配置也走此命令 |
| 检查、安装应用或核心 | `checkUpdate` 和 `installUpdate`，`target` 为 `app` 或 `core`。快照按能力提供版本行状态，异步安装以任务 ID 和实际状态为准 |

## Windows 桌面宿主

桌面入口保留 WinBox 的运行态、Tauri 事件与 `frontend_ready` 握手。[DesktopDashboard](../desktop/frontend/src/components/DesktopDashboard.tsx) 将原状态映射到共享仪表盘。系统设置的数据和动作通过共享设置布局传入。Windows 构建直接消费 `sing-ui` 工作区包。

- 进程操作复用 WinBox 原来的状态机、提权、代理恢复及关闭路径。
- 档案预览通过后端按 ID 读取已下载副本。档案错误、权限要求和恢复失败可以反映到共享界面。
- 核心和应用更新、自启、UWP、入站和日志管理由桌面入口提供的附加设置承接。
- 构建及测试见 [Windows 开发与评审](../desktop/README.md)。

### 服务状态与更新

共享 `ServiceStatus` 分别表达服务状态、当前操作和原因。宿主将状态映射给顶栏、主页占位和设置消息条。Dashboard 地址及可用性单独更新，设置分页切换保留已挂载的 iframe。宿主仅提供其支持的恢复和更新操作。

Windows 注册事件后读取 `InitDataDto`。`startupStatus` 保存智能检测结果，`permissionPending` 保存待授权状态，`serviceFailure` 保存启动失败和内核意外退出。`startup-status`、`permission-required`、`service-failure`、`proxy-recovery-error` 与进程事件增量更新同一份界面状态。快照逐项与事件合并，普通停机事件保留检测结果和停机原因。日志事件用于日志内容。授权弹窗是否打开独立于宿主的待授权状态。

宿主声明更新能力，应用与内核分别追踪检查和安装结果。 [展示规范](UI_DESIGN.md#服务状态与更新)

### Windows Mica

Windows 通过共享外观提供器调用 Tauri `set_window_theme`，DWM 确认后绘制 Mica。Windows 的 Mica 回退与浏览器共用中性背景。首帧可使用主题缓存，加载后的偏好以宿主读回为准。 [Windows Mica](https://learn.microsoft.com/en-us/windows/apps/design/style/mica)

## 统一界面的宿主接入

- OpenWrt 和 Debian 通过同一浏览器 HTTP 适配器消费 `FrontendHost`。登录接口报告实际宿主，服务端目录、API、能力声明、更新任务和验收以服务端开发规范为准。 [服务端开发规范](SERVER_DEVELOPMENT.md)
- 桌面和浏览器直接使用 `ui/` 的共享控件和页面模块。宿主通过组件属性传入数据、能力和动作，专属界面也由共享控件组合。通用尺寸、文案、状态及交互在共享层维护。单来源地址与多档案选择使用同一字段组件及尺寸。 [组件复用规范](UI_DESIGN.md#组件复用)
- 服务控件通过快照和订阅更新，操作结束后回读实际状态。Windows 和 OpenWrt 使用共享的档案命令及配置弹窗，按 ID 读取原文。删除当前档案时复核内核状态，成功后清空选中 ID。单来源宿主使用 `saveSource`。
- 连接模式、端口覆盖和入站编辑各自声明能力。端口覆盖按当前配置判断，后端校验并提交。入站编辑通过配置页的宿主模块接入。 [端口覆盖](../DEVELOPMENT_PLAN.md#不限端口覆盖)
- Windows 前端通过初始化快照读取 `inboundOverride`，通过 `set_inbound_override` 保存。`set_service_running` 处理启停，连接模式和原始入站共用核心运行流程。
- 宿主提供 Dashboard 地址和可用状态。OpenWrt 管理服务托管外壳，接入时验证 HTTPS、同源加载、鉴权和核心停机后的恢复。 [Dashboard 接入](#dashboard-接入)
- Windows 提供系统显示语言，浏览器读取设备的语言首选列表。语言切换同步更新文档语言与界面文案。 [实现规范](UI_DESIGN.md#实现规范)

### Dashboard 接入

Windows 优先使用已配置的原生 `/dashboard/`，其次使用 Clash API 的 `/ui/`。两者缺少且未显式禁用官方面板时，运行配置补一个使用随机端口和密钥的 `127.0.0.1` 原生 API。资源在 `core/sing-man-dashboard` 缓存，由 sing-box 后台下载。用户原有服务和订阅文件保持原样。

宿主核对回环端口属于当前核心并检查页面可用性，符合条件时自动打开内嵌面板。共享界面根据宿主状态显示等待资源、下载中、下载失败或 API 不可用。下载期间自动重新探测。资源准备好后，宿主为受管面板检查当前核心 API。内核会话变化时重新加载面板。

Windows 每次启动内核时为受管面板生成地址和密钥。WebView2 只为该面板发往当前核心的同源原生 API 请求附加认证。外部浏览器仍可使用复制密钥的方式连接。非回环地址或有嵌入限制的页面提供浏览器入口。服务器使用现有的 HTTPS 会话和同源代理。 [官方面板配置](https://sing-box.sagernet.org/configuration/service/api/#dashboard)

## 前端预览

离线评审只提供 `sing-man-frontend.html`。调整浏览器尺寸验收宽窗、窄屏和短窗。预览使用模拟宿主展示当前完整界面。自动化分别验证原生适配器和浏览器宿主的能力组合。Mica、系统权限和 OpenWrt 服务按实际宿主验收。
