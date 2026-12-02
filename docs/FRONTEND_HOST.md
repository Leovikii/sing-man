# 前端宿主接入

`ServiceWindow` 管理共享顶栏、浮层、Dashboard 和设置。浏览器通过 `FrontendApp` 注入 `FrontendHost`。Windows 把 Tauri 数据、事件和原生动作接到同一组件。新能力同步更新共享类型、适配器与测试。 [共享入口](../ui/src/frontend.tsx) · [设计规范](UI_DESIGN.md)

## 当前共享契约

- `read` 和 `execute` 返回宿主确认的快照。查不到服务状态时报告查询失败，确认停止后才报告 `stopped`。能回读状态的操作错误可随快照返回。操作串行提交，过期读取可取消，已经交给设备执行的写入由宿主收尾。
- `subscribe` 通知前端重读。无订阅时按间隔轮询，隐藏标签页暂停，恢复可见或上线时刷新。读取中的新通知合并为一次后续刷新。暂时断线保留已有配置和日志。
- 能力字段决定入口是否展示。布尔值 `false` 表示关闭，省略字段表示宿主不提供。模式、入站编辑与端口覆盖独立声明。应用和内核分别报告更新状态，异步结果以设备任务为准。 [类型与命令](../ui/src/ui/host.ts) · [端口覆盖](DEVELOPMENT.md#不限端口覆盖)
- 配置预览按档案 ID 读取最近一次成功取得的原文，单来源用当前来源。日志以纯文本显示。主题和语言使用共享偏好契约，默认跟随系统。 [共享默认值](../ui/preferences.defaults.json)

## 统一界面的宿主接入

- Windows 在注册事件后读取初始化快照，并逐项合并期间收到的事件。普通停机事件保留检测结果与失败原因。待授权状态独立于弹窗。TUN 入站或 Bridge 出站通过同一管理员授权流程启动。 [Tauri 命令](../desktop/src-tauri/src/commands.rs)
- OpenWrt 和 Debian 共用 HTTP 适配器。登录返回实际平台，快照声明能力，关键写入在服务端再次校验。 [服务端规范](SERVER_DEVELOPMENT.md)

### Windows Mica

桌面外观通过 Tauri `set_window_theme` 应用，DWM 确认可用时启用 Mica，回退使用共享中性背景。首帧可读缓存，偏好以宿主回读为准。

### Dashboard 接入

优先使用生效配置的原生 `/dashboard/`，其次使用 Clash `/ui/`。均缺少且未显式禁用时，运行配置补充带随机端口与密钥的原生回环 API，资源由 sing-box 下载。订阅原文保持原样。

宿主确认端口属于当前核心，分别探测页面和 API。共享界面反馈等待、下载、失败与就绪状态，就绪后自动接入。设置切换保留 iframe，内核会话变化时重新加载。Windows 只向受管面板发往当前核心的同源 API 请求注入认证，服务器用已登录的 HTTPS 会话代理。外部面板及有嵌入限制的页面提供浏览器入口。 [上游配置](https://sing-box.sagernet.org/configuration/service/api/#dashboard)

离线评审入口为 `sing-man-frontend.html`，用实际宿主验收 Mica、权限和原生服务。 [构建与测试](DEVELOPMENT.md)
