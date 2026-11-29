# Sing Man 开发规则

- 通用前端只在 `ui/` 实现。各图形宿主从 pnpm 工作区消费同一套响应式界面。布局按可用空间适配，功能由宿主通过类型化接口声明和提供。
- 共用顶栏、服务浮层、分页设置、主题、动效和品牌资源。主内容区嵌入官方 sing-box Dashboard，平台专有组件承接各自的操作和数据。 [统一界面方案](DEVELOPMENT_PLAN.md#统一界面与官方面板)
- 通用 UI 改动随各宿主重新构建生效。涉及新后端能力时在同一变更中更新共享契约、适配器和测试，由宿主声明支持情况。
- 拟合并的共享 UI 改动须通过桌面前端和 WebUI 入口的构建及界面回归，覆盖宽窗、窄屏和短窗。
- 界面品牌统一为 `Sing Man`。应用命令、包名和可执行文件基础名统一为 `sing-man`，Windows 可执行文件为 `sing-man.exe`。Release 资产名标明平台与架构。 [命名规范](DEVELOPMENT_PLAN.md#品牌与发布标识)
- 旧 WinBox 的迁移代码和测试归 WinBox 仓库的最后一个过渡版本。该版本的更新地址直接指向本仓库的 Windows 更新渠道。本仓库验收 Sing Man 的安装及自身版本升级。 [迁移职责](DEVELOPMENT_PLAN.md#winbox-过渡发布)
- Windows 客户端须遵守微软 WinUI 3 与 Windows 无障碍指南，以及项目的组件、布局、焦点和合并验收规则。用 Fluent UI React v9 的公开组件、主题令牌和 slot 实现交互，沿用已验证的 WinBox 行为，并在实际窗口或 WebView2 验证裁切、焦点、主题和 Mica。 [Windows 界面设计规范](ui/WINDOWS_DESIGN.md#实现规范)
- Commit 消息、PR 标题和正文一律使用极简英文。标题用简短动词短语，例如 `Add Windows client`。正文只保留审阅所需的变更和验证结果。

[迁移计划](DEVELOPMENT_PLAN.md#共享前端开发规范) · [前端接入说明](ui/FRONTEND_HOST.md)
