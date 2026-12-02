# Sing Man 首发准备

本手册用于准备 Sing Man 发行。先准备密钥和 GitHub 仓库设置，再用候选包演练。正式合并由 `main` 的发布流程按 `VERSION` 创建 tag。 [发布设计](../DEVELOPMENT_PLAN.md#ci发布与回退)

## 1. Windows 更新密钥

先确认能否恢复 `desktop/src-tauri/tauri.conf.json` 现有公钥对应的生产私钥。已有生产密钥时，用一次签名和验签确认配对后继续使用。 [当前 Tauri 配置](../desktop/src-tauri/tauri.conf.json) · [Tauri 更新签名](https://v2.tauri.app/plugin/updater/)

首次建立生产密钥时，先在将要使用的 PowerShell 窗口运行 `node --version`。如果系统找不到 `node`，可用以下命令安装 Node.js LTS。安装后关闭并重新打开 PowerShell，再确认 `node --version` 能显示版本。 [Node.js Windows 下载](https://nodejs.org/en/download)

```powershell
winget install --id OpenJS.NodeJS.LTS --exact --source winget
```

切换到包含 `desktop/` 的 Sing Man 仓库根目录。如果 `desktop/frontend/node_modules/@tauri-apps/cli/tauri.js` 尚未生成，先在该目录运行 `pnpm install --frozen-lockfile`。然后在同一个目录执行以下命令。

```powershell
$keyDir = Join-Path $env:USERPROFILE '.tauri'
New-Item -ItemType Directory -Force $keyDir | Out-Null
$keyPath = Join-Path $keyDir 'sing-man-updater.key'
node desktop/frontend/node_modules/@tauri-apps/cli/tauri.js signer generate -w $keyPath
```

按提示设置强密码。在密码管理器中保存密码，在安全位置离线备份私钥。把 `sing-man-updater.key.pub` 的内容写入 `plugins.updater.pubkey` 并随发布 PR 提交。私钥文件内容和密码通过第 3 节的环境机密提供给 CD。安装版将用内置公钥验证后续 NSIS 更新。遗失原私钥会影响已安装版本的更新。 [Tauri 更新签名](https://v2.tauri.app/plugin/updater/)

## 2. Debian 和 OpenWrt 的发布清单密钥

两个宿主共用一套 `usign` 密钥。Go 编译和包生成可在无私钥的环境完成。签名步骤用私钥签署三份 Sing Man 清单和一份 OpenWrt 首次安装用的 sing-box 清单。更新固定内核版本前，从 SagerNet 正式 Release 核对 APK 名称、架构、大小和 SHA-256，并完成该固件版本的安装验证。 [清单生成](../server/build.sh) · [固定内核清单](../server/packaging/sing-box-openwrt-x86_64.manifest)

在 WSL 或其他 Linux 环境运行以下命令。Debian 报 `usign: command not found` 时，可以直接用 OpenWrt SDK 自带的 `usign`。下面的备用路径对应本项目的 SDK 缓存目录。SDK 装在其他位置时，将 `usign_bin` 指向其 `staging_dir/host/bin/usign`。 [OpenWrt SDK 下载目录](https://downloads.openwrt.org/releases/25.12.6/targets/x86/64/) · [usign](https://github.com/openwrt/usign)

```sh
usign_bin=$(command -v usign || true)
if [ -z "$usign_bin" ]; then
    sdk=openwrt-sdk-25.12.6-x86-64_gcc-14.3.0_musl.Linux-x86_64
    usign_bin="$HOME/.cache/sing-man-sdk/$sdk/staging_dir/host/bin/usign"
fi

umask 077
if [ -x "$usign_bin" ] && key_dir=$(mktemp -d "$HOME/.sing-man-release.XXXXXXXX"); then
    "$usign_bin" -G -s "$key_dir/release.sec" -p "$key_dir/release.pub" && printf '%s\n' "$key_dir"
else
    printf '%s\n' 'Check the usign path and home directory permissions.' >&2
fi
```

离线备份 `release.sec`。把 `release.pub` 复制到 `server/packaging/release.pub`，同步安装脚本内置公钥。已有安装使用首次部署时保存的公钥。每次更新安装脚本或产品版本，刷新服务器 README 安装命令中的版本和脚本 SHA-256。CI 核对这两处，CD 将同一组命令写入发行说明。 [SSH 安装入口](../server/packaging/install-sing-man.sh) · [安装命令](../server/README.md#install-over-ssh)

## 3. GitHub 仓库设置

1. 在 `Settings → Environments` 创建 `release`，将 `Deployment branches and tags` 设为 `Selected branches and tags`，仅添加分支 `main`。在 `Environment secrets` 添加下表三项。此环境供合并后的签名任务使用。 [GitHub 部署环境](https://docs.github.com/en/actions/how-tos/deploy/configure-and-manage-deployments/manage-environments)
2. 在 `Settings → Rules → Rulesets` 检查现有 `Main Branch Protection (Single Dev)`。该规则要求通过 PR 合并、禁止强推，并要求以最新 `main` 通过 `Main branch gate`。新的 `ci.yml` 沿用这个检查名。首发 PR 必须通过该检查才能合并。 [GitHub 分支规则](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/creating-rulesets-for-a-repository)
3. 在 `Settings → Actions → General` 确认 Actions 策略允许发布设计中用到的组件。默认工作流权限使用只读，发布任务通过工作流局部声明 `contents: write`。 [GitHub Actions 仓库设置](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/enabling-features-for-your-repository/managing-github-actions-settings-for-a-repository)
4. 在 `Settings → General → Releases` 打开 `Enable release immutability`。设置应用到后续发行。公开前完成草稿资产校验，并让 CD 从审核过的合并 SHA 创建产品 tag。 [GitHub 不可变发行设置](https://docs.github.com/en/code-security/how-tos/secure-your-supply-chain/establish-provenance-and-integrity/prevent-release-changes)

| Environment secret | 值 |
| --- | --- |
| `TAURI_SIGNING_PRIVATE_KEY` | `sing-man-updater.key` 的原始文件内容 |
| `TAURI_SIGNING_PRIVATE_KEY_PASSWORD` | 创建 Tauri 私钥时设置的密码 |
| `SERVER_USIGN_PRIVATE_KEY` | `release.sec` 的原始文件内容 |

私钥和密码通过 GitHub Secrets 页面录入。代码评审只需看到两份公钥。 [仓库设置](https://github.com/Leovikii/sing-man/settings)

## 4. Windows 发布者签名

Alpha.1 沿用 WinBox 的 Tauri Updater 签名流程。Windows 会独立判断发布者身份，系统可能显示未知发布者。后续接入 Authenticode 时，再确认可通过验证的个人或组织主体及服务费用。Microsoft Azure Artifact Signing 的 Public Trust 个人申请限美国和加拿大，组织资格按 Azure 当前清单核对。其他身份可向支持自动化签名的商业 CA 确认资格。 [WinBox 发布流程](https://github.com/Leovikii/WinBox/blob/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/.github/workflows/build-and-release.yml) · [Azure 申请资格与流程](https://learn.microsoft.com/en-us/azure/artifact-signing/quickstart)

采用 Azure 时，完成身份验证并创建 `Public Trust` 证书配置。为专用 Entra 应用设置 GitHub OIDC 联邦凭据，授予 `Artifact Signing Certificate Profile Signer`。仓库曾改名，联邦凭据以实际签发的 OIDC `sub` 为准。把租户、客户端、订阅、签名端点、账户和证书配置标识交给工作流配置。Windows 签名任务通过 Tauri `signCommand` 完成应用、卸载器及安装包签名，再生成并验证 Tauri `.sig`。 [Azure 签名集成](https://learn.microsoft.com/en-us/azure/artifact-signing/how-to-signing-integrations) · [GitHub Azure OIDC](https://docs.github.com/en/actions/how-tos/secure-your-work/security-harden-deployments/oidc-in-azure) · [Tauri Windows 签名](https://v2.tauri.app/distribute/sign/windows/)

## 5. 合并首发 PR 前复核

- 核对两份已提交公钥及对应密钥。用测试环境演练 Windows 和服务器的合法包验签、篡改拒绝及安装升级。
- 在候选 PR 上确认 `Main branch gate`、短期开发构建产物和 `main` 合并保护。演练远端 tag 已存在时跳过，以及同一合并 SHA 因上传失败重跑后能继续发布草稿。
- 核对发行资产与版本。Release 说明提供同一 tag 下的直连与加速安装命令，以及发布公钥和源码链接。仓库 README 记录 `sm.sh` 的手动构建与替换方法。 [Alpha.2 资产清单](../DEVELOPMENT_PLAN.md#010-alpha2-预览发行) · [sm.sh 手动更新](../README.md#build-and-install-smsh)
