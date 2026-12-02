# 发布与脚本边界实施计划

Alpha 5 实施范围包括 [发布规范](RELEASE.md) 和 [服务端独立脚本边界](SERVER_DEVELOPMENT.md#独立脚本边界)。

## 1. 改用可编辑发行

1. 关闭 GitHub 仓库的 Release immutability，回读确认设置。保留 `main` 合并门禁和发布环境的签名配置。
2. 保留 `main` 上版本递增后的自动发布。增加手动修复入口，明确指定目标标签和已通过合并门禁的源提交。对同版本重建，校验提交的 `VERSION` 与标签一致，记录源提交与替换清单，先构建和验签，再替换公开附件并复核下载结果。同一标签的发布串行执行。
3. 按确认的清理要求删除原有 Release 和标签。GitHub 仍禁止复用历史不可变标签名。Alpha 5 开始按新规则发布。

## 2. 去掉 OpenWrt 程序对独立脚本的依赖

1. 在服务端 Go 的 OpenWrt 适配器实现 sing-box 正式版发现与官方 APK 下载。校验上游标签、平台架构、规范的附件地址和 SHA-256，落实下载超时和大小限制。复用现有 Go 内核更新的设备锁、配置预检和回滚事务。
2. 把服务启动、停止、重启和自启控制接到 Go 中，由适配器调用原生 procd、UCI 和 ubus。保持运行状态与自启状态独立，覆盖 UCI 禁用和延迟启动场景。
3. 删除 Go 对外部 Shell worker 的调用、APK 中该 worker 的文件，以及从 `shell/` 构建该 worker 的入口。检查 APK 依赖清单，仅保留实际使用的工具。`sm.sh` 继续在 `shell/` 独立构建、签名和更新。

## 3. 公开附件收束到三个程序包

| 内容 | 交付位置与用途 |
| --- | --- |
| Windows EXE、Debian DEB、OpenWrt APK | GitHub Release 的三个上传附件 |
| Windows `latest.json` | 仓库的版本目录，记录安装包地址及 Tauri 更新签名 |
| Debian、OpenWrt 包清单和签名 | 仓库的版本目录，安装器和程序更新器按目标版本验签 |
| OpenWrt 首装内核清单和签名 | 仓库的版本目录，安装器据此校验官方内核 APK |
| `release-notes.txt` | 内容写入 Release 正文，服务端更新说明从正文读取 |
| 通用 Linux `.tar.gz`、Windows 独立 `.sig`、`SHA256SUMS` | CI 或构建阶段，用于诊断和校验 |
| `sm.sh`、`install-sing-man.sh` 及其签名材料 | `main` 上的 `shell/downloads/` |

建议用仓库的 `release-metadata` 分支存放构建后生成的元数据，路径为 `releases/v<version>/`。发布 Action 从同一次构建生成包、清单和签名，集中提交该版本目录并校验公开地址。新版本的 Release 等元数据就绪后再公开。程序先从 Release 选择版本，再按该版本读取仓库元数据。下载安装包仍使用 Release 地址。手动和离线安装从仓库取对应版本的签名清单，验签后使用本地包。

可编辑版本的附件和仓库元数据分属两个公开入口。修复前保存上一套附件与签名元数据，替换后校验公网下载，失败时恢复整套文件。发布切换期间如遇版本、签名或摘要不匹配，安装器和更新器中止安装。

**现有 Alpha 的升级衔接。** 已发 Windows 客户端依赖 Release 附件 `latest.json` 来发现版本。已发 Debian 和 OpenWrt 客户端也从 Release 下载清单与签名。首次切换为三个附件时，这些客户端需要按发行说明手动安装新版一次。Debian 和 OpenWrt 下载新版安装器后执行 `sh install-sing-man.sh install --version 0.1.0-alpha.5`，由安装器获取仓库中的对应签名清单。后续版本走新版自动更新链路。

## 验收

- GitHub 仓库设置显示不可变发布关闭。发布流程预演覆盖正常发行、同标签修复和失败恢复。删除后确认旧 Release 和标签清单为空。
- APK 文件清单及运行调用均无 `sm.sh` 或由它生成的 worker。OpenWrt 设备在未安装两份独立脚本的情况下，通过 WebUI 和 CLI 完成内核检查、更新、启停、自启切换及失败回滚。
- Release 附件清单精确等于三个程序包。验证 Windows 更新验签、Debian 和 OpenWrt 首装与升级、OpenWrt 首装内核验签、离线安装，以及签名或包内容被修改时拒绝安装。
- 从 README 和脚本文档下载两个独立脚本，验证自更新读取仓库里的签名产物，并确认脚本版本可独立于产品版本发布。
