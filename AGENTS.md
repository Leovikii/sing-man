# Sing Man 开发规则

- 各宿主和页面复用 `ui/` 的界面和同类控件，通用变体改共享实现。按统一尺寸、文案和验收规范，同组同级文字按钮等宽等高，图标按钮用共享方形规格。 [组件复用](docs/UI_DESIGN.md#组件复用) · [按钮与排布](docs/UI_DESIGN.md#按钮尺寸与排布)
- 共用前后端契约、默认值和业务规则，平台差异由宿主适配器承接。新增后端能力同步更新共享契约、适配器和测试。 [宿主接入](docs/DEVELOPMENT.md#前端宿主接入)
- 界面品牌统一为 `Sing Man`。应用命令、包名和可执行文件基础名使用 `sing-man`，Windows 可执行文件为 `sing-man.exe`。Release 资产名标明平台、架构和版本。
- 新发行一律使用可编辑的 GitHub Release，公开附件只含各平台的程序安装包。签名清单、索引、脚本和校验文件在仓库或 CI 交付。发版前验证安装与更新。 [发布规范](docs/DEVELOPMENT.md#发布)
- Windows 安装包不得捆绑 WebView2 运行库或引导程序。缺少 WebView2 时由安装器从 Microsoft 下载并安装，失败时在安装器内提供重试。 [Windows 安装包](docs/DEVELOPMENT.md#安装包)
- `sm.sh` 独立运行。应用及安装包不得捆绑、调用、下载或依赖 `sm.sh`、其源码、产物或安装状态。OpenWrt 内核运维由 Go 服务端负责。 [服务端边界](docs/DEVELOPMENT.md#独立脚本边界)
- Windows、Debian 和 OpenWrt 后端共用 Sing Man 实现的 sing-box 下载与更新组件。首装、重装和更新从 SagerNet 官方 Release 选择安装包，默认最新稳定版，开启内核预览后纳入预发行。支持直连及用户指定的下载代理。不得调用上游安装脚本、固定首装版本或维护第二套下载链路。 [内核更新规范](docs/DEVELOPMENT.md#内核下载与更新)
- 旧 WinBox 迁移归 WinBox 仓库最后一个过渡版本，其更新地址直接指向本仓库的 Windows 更新渠道。本仓库验收 Sing Man 的全新安装及自身升级。
- 新设计、界面和配置只实现当前规范。旧版设计兼容与旧配置迁移归旧项目处理。
- Commit 消息、PR 标题和正文一律使用极简英文。标题用简短动词短语，例如 `Add Windows client`。正文只保留审阅所需的变更和验证结果。

[开发与测试](docs/DEVELOPMENT.md)
