# 发布

`VERSION` 对应 `v<version>` 标签。同步各平台版本并填写变更日志，CD 将该版本的条目写入 Release 正文。Alpha、Beta 和 RC 标为预发行。 [变更日志](CHANGELOG.md)

合并到 `main` 并递增版本后，CD 从同一提交构建、签名并验收草稿附件，再公开发行。续跑草稿或修复可编辑发行时，在 `main` 手动运行 Release，填写目标标签和源提交 SHA。工作流复用绑定到该提交的草稿。

## 发行设置

正式版和预发行均使用可编辑的 GitHub Release。仓库的 Release immutability 必须关闭。历史不可变发行的标签仍受 GitHub 锁定。 [GitHub 发行规则](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases)

## 公开附件

Release 上传以下三个安装包。

| 平台 | 附件 |
| --- | --- |
| Windows x64 | `sing-man-windows-x64-<version>-setup.exe` |
| Debian amd64 | `sing-man-debian-amd64-<version>.deb` |
| OpenWrt x86_64 | `sing-man-openwrt-x86_64-<version>.apk` |

更新索引、签名清单和 OpenWrt 首装内核清单存放在 `release-metadata` 分支的 `releases/v<version>/`。DEB 和 APK 的固定名称清单签署带版本号的包名。脚本和脚本签名由 `main` 的 `shell/downloads/` 提供。诊断归档留在 CI。 [脚本构建](../shell/README.md#build-and-verify)

## 签名

- Windows 使用 Tauri Updater 签名。运行 `node desktop/frontend/node_modules/@tauri-apps/cli/tauri.js signer generate -w <private-key>` 生成密钥，把公钥写入 Tauri `plugins.updater.pubkey`。保留生产私钥和密码的离线备份，已部署客户端依赖原公钥验签。Windows 发布者证书独立于该签名。 [Tauri 设置](../desktop/src-tauri/tauri.conf.json)
- Debian 和 OpenWrt 共用 `usign` 密钥。运行 `usign -G -s /secure/release.sec -p /secure/release.pub`，或使用 OpenWrt SDK 的 `staging_dir/host/bin/usign`。签署程序包及 OpenWrt 首装内核清单。更新固定内核时核对上游版本、架构、文件名、大小及 SHA-256。 [签名脚本](../server/sign-release.sh) · [内核清单](../server/packaging/sing-box-openwrt-x86_64.manifest)

## GitHub 设置

- 保持 `main` 的 `Main branch gate` 和 PR 合并保护。工作流默认只读，发布任务单独使用 `contents: write`。
- `release` 环境仅允许 `main`，配置 `TAURI_SIGNING_PRIVATE_KEY`、`TAURI_SIGNING_PRIVATE_KEY_PASSWORD` 和 `SERVER_USIGN_PRIVATE_KEY`。私钥 secret 保存文件原文。代码只提交公钥，PR 验签使用测试密钥。 [仓库设置](https://github.com/Leovikii/sing-man/settings)
