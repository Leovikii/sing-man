# Sing Man 开发规则

- 所有平台共用 `ui/` 中的一套界面。前端变更必须遵守统一的设计、尺寸、文案和合并验收规范。 [前端设计规范](docs/UI_DESIGN.md)
- 共用前后端契约、默认值和业务规则，平台差异由宿主适配器承接。新增后端能力时，同步更新共享契约、适配器和测试。 [宿主接入](docs/FRONTEND_HOST.md)
- 界面品牌统一为 `Sing Man`。应用命令、包名和可执行文件基础名统一为 `sing-man`，Windows 可执行文件为 `sing-man.exe`。Release 资产名标明平台与架构。 [命名规范](DEVELOPMENT_PLAN.md#品牌与发布标识)
- 旧 WinBox 的迁移代码和测试归 WinBox 仓库的最后一个过渡版本。该版本的更新地址直接指向本仓库的 Windows 更新渠道。本仓库验收 Sing Man 的安装及自身版本升级。 [迁移职责](DEVELOPMENT_PLAN.md#winbox-过渡发布)
- 新设计、界面和配置只实现当前规范。旧版设计兼容与旧配置迁移归旧项目处理。
- Commit 消息、PR 标题和正文一律使用极简英文。标题用简短动词短语，例如 `Add Windows client`。正文只保留审阅所需的变更和验证结果。

[迁移计划](DEVELOPMENT_PLAN.md)
