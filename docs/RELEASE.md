# 发布

`VERSION` 是产品版本，对应唯一的 `v<version>` 标签。Alpha、Beta 和 RC 标为预发行。更新各平台版本、`README.md` 的下载链接和安装命令，并在 [变更日志](CHANGELOG.md) 添加 `## <version>` 和用户可见的单行项目。发布脚本用该段正文生成 GitHub Release 和应用读取的 `release-notes.txt`。安装脚本行为或接口变化时递增 `INSTALLER_VERSION`，并更新 README 里的脚本 SHA-256。 [检查脚本](../.github/scripts/check-versions.sh)

合并到 `main` 后，CD 在版本递增时从同一合并 SHA 构建。先验证签名及草稿资产，再公开 Release。失败时重跑同一 SHA，复用已绑定的草稿。已公开的不可变 Release 由后续版本替代。 [发布工作流](../.github/workflows/release.yml)

## 签名

- Windows 使用 Tauri Updater 签名。运行 `node desktop/frontend/node_modules/@tauri-apps/cli/tauri.js signer generate -w <private-key>` 生成密钥，把公钥写入 Tauri `plugins.updater.pubkey`。保留生产私钥和密码的离线备份，已部署客户端依赖原公钥验签。Windows 发布者证书独立于该签名。 [Tauri 设置](../desktop/src-tauri/tauri.conf.json)
- Debian 和 OpenWrt 共用 `usign` 密钥。运行 `usign -G -s /secure/release.sec -p /secure/release.pub`，或使用 OpenWrt SDK 的 `staging_dir/host/bin/usign`。同步 `server/packaging/release.pub` 与安装脚本内置公钥。发布签署三份应用清单及一份 OpenWrt 首装内核清单。更新固定内核时核对上游版本、架构、文件名、大小及 SHA-256。 [签名脚本](../server/sign-release.sh) · [内核清单](../server/packaging/sing-box-openwrt-x86_64.manifest)

## GitHub 设置

- 保持 `main` 的 `Main branch gate` 和 PR 合并保护，开启 Release immutability。工作流默认只读，发布任务单独使用 `contents: write`。
- `release` 环境仅允许 `main`，配置 `TAURI_SIGNING_PRIVATE_KEY`、`TAURI_SIGNING_PRIVATE_KEY_PASSWORD` 和 `SERVER_USIGN_PRIVATE_KEY`。私钥 secret 保存文件原文。代码只提交公钥，PR 验签使用测试密钥。 [仓库设置](https://github.com/Leovikii/sing-man/settings)
