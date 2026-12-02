# 发布

`VERSION` 是产品版本，对应唯一的 `v<version>` 标签。Alpha、Beta 和 RC 标为预发行。同步各程序平台版本，在变更日志记录用户可见的改动，并将该版本内容发布到 GitHub Release 正文。 [变更日志](CHANGELOG.md)

正常发布由 `main` 上的版本递增触发。各平台从同一提交构建，签名和草稿资产验收通过后公开。需要续跑未公开发行或修复可编辑发行时，在 `main` 手动运行 Release，填写目标标签和源提交 SHA。工作流使用当前 `main` 的发布逻辑构建指定提交，复用绑定到该提交的草稿，并重新验证程序包和签名元数据。 [实施计划](RELEASE_PLAN.md)

## 发行设置

正式版和预发行均使用可编辑的 GitHub Release。仓库设置中的 Release immutability 必须关闭。程序和安装脚本继续使用各自的签名验证。

历史不可变发行仍受 GitHub 原有锁定约束。关闭设置只影响后续发行。删除历史不可变发行后，原标签名也无法重用。 [GitHub 发行规则](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases)

## 公开附件

Release 上传以下三个安装包。

| 平台 | 附件 |
| --- | --- |
| Windows x64 | `sing-man-windows-x64-<version>-setup.exe` |
| Debian amd64 | `sing-man-debian-amd64-<version>.deb` |
| OpenWrt x86_64 | `sing-man-openwrt-x86_64-<version>.apk` |

供安装器和更新器读取的签名元数据放在仓库的版本化路径。DEB 和 APK 的清单使用固定名称，签名内容绑定带版本号的安装包文件名。更新说明使用 Release 正文。诊断归档和构建校验表留在 CI。Shell 脚本和它们的签名材料由 `shell/downloads/` 提供。GitHub 自动生成的源码归档由平台提供。 [脚本构建](../shell/README.md#build-and-verify)

## 签名

- Windows 使用 Tauri Updater 签名。运行 `node desktop/frontend/node_modules/@tauri-apps/cli/tauri.js signer generate -w <private-key>` 生成密钥，把公钥写入 Tauri `plugins.updater.pubkey`。保留生产私钥和密码的离线备份，已部署客户端依赖原公钥验签。Windows 发布者证书独立于该签名。 [Tauri 设置](../desktop/src-tauri/tauri.conf.json)
- Debian 和 OpenWrt 共用 `usign` 密钥。运行 `usign -G -s /secure/release.sec -p /secure/release.pub`，或使用 OpenWrt SDK 的 `staging_dir/host/bin/usign`。签署程序包及 OpenWrt 首装内核清单。更新固定内核时核对上游版本、架构、文件名、大小及 SHA-256。 [签名脚本](../server/sign-release.sh) · [内核清单](../server/packaging/sing-box-openwrt-x86_64.manifest)

## GitHub 设置

- 保持 `main` 的 `Main branch gate` 和 PR 合并保护。工作流默认只读，发布任务单独使用 `contents: write`。
- `release` 环境仅允许 `main`，配置 `TAURI_SIGNING_PRIVATE_KEY`、`TAURI_SIGNING_PRIVATE_KEY_PASSWORD` 和 `SERVER_USIGN_PRIVATE_KEY`。私钥 secret 保存文件原文。代码只提交公钥，PR 验签使用测试密钥。 [仓库设置](https://github.com/Leovikii/sing-man/settings)
