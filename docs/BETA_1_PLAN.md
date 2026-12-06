# Beta 1 开发方案

目标版本拟定为 `0.1.0-beta.1`。以 `0.1.0-alpha.10` 为基线，首批工作聚焦 Windows 配置模板兼容性与三平台升级验收。[Alpha 10 结项台账](https://github.com/Leovikii/sing-man/blob/31b5c963e24fa24d84bc5cc2778cbaf8c718cacb/docs/ALPHA_10_PROGRESS.md) · [开发规范](DEVELOPMENT.md)

## 开发任务

| 优先级 | 编号 | 任务 | 状态 |
| --- | --- | --- | --- |
| P0 | B1-W1 | Windows 内核服务兼容 Dashboard 模板目录写法 | 待开发 |
| P1 | B1-R1 | 三平台安装、原位升级与发布验收 | 待验收 |

### B1-W1 Windows Dashboard 模板兼容性

- **复现条件**　在 Alpha 10 Windows GUI 中新建或更新订阅档案。订阅返回的 sing-box 配置含 API 服务，`services[0].dashboard.path` 为 `./dashboard`。下载完成后，服务在应用配置前报 `kernel configuration field path must use a filename in the service working directory`。
- **版本差异**　Alpha 9 直接调用 `sing-box check`。Alpha 10 的 Windows 内核服务先检查配置中的文件路径，当前检查拒绝包含目录分隔符的值。`./dashboard` 与 `dashboard` 都指向工作目录下的同一个 Dashboard 目录。[路径校验](../internal/winservice/config_windows.go) · [sing-box API 服务文档](https://sing-box.sagernet.org/configuration/service/api/)
- **拟议处理**　在 Windows 服务校验中为 API 服务的 `dashboard.path` 识别 `./<单个目录名>`，再按既有目录名规则校验。兼容处理应用于运行副本。订阅原文与本地导入原文用于预览和后续操作。
- **验收**　用脱敏模板验证新建订阅、更新订阅和本地导入。`./dashboard` 和 `dashboard` 均应通过服务校验，内核启动后 Dashboard 可打开。回归覆盖绝对路径、上级目录和嵌套目录仍被拒绝，以及传输层 `path` 仍按原有规则处理。

### B1-R1 发布验收

- Windows 物理机使用已安装 WebView2 的环境验证全新安装和从 Alpha 10 原位升级，检查档案、内核服务及 Dashboard。WebView2 缺失时的下载与重试仅做代码核查。
- Debian WSL 和 OpenWrt 验证正式包的安装和原位升级，检查既有配置和管理入口。
- 发布前同步版本与变更日志，核对三个正式安装包的签名清单、大小和 SHA-256，通过发布流程产出可编辑的 GitHub 预发行版。[发布规范](DEVELOPMENT.md#发布)
