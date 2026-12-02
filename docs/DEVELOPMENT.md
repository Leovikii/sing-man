# 开发与测试

- `ui/` 维护共享界面、主题、偏好与宿主契约。 [设计规范](UI_DESIGN.md) · [宿主接入](FRONTEND_HOST.md)
- `desktop/` 提供 Windows Tauri 宿主。`server/` 提供 Debian 和 OpenWrt 的 Go 服务及浏览器宿主。`shell/` 提供独立脚本及 APK 内的运维入口。 [服务端边界](SERVER_DEVELOPMENT.md) · [脚本用法](SHELL.md)
- 指向 `main` 的 PR 由 `Main branch gate` 汇总检查。共享 UI、根依赖锁或发布流程变更跑完整矩阵。PR 使用未签名 Windows 评审件和临时服务器签名密钥。 [CI](../.github/workflows/ci.yml) · [发布](RELEASE.md)

## Windows

从仓库根目录运行。浏览器回归需要 Edge 和 `playwright-core`，版本见 CI。`pnpm build:review` 生成 Windows x64 单程序评审件。正式安装包验证全新安装、通知协议、升级验签、配置保留及卸载。 [NSIS 模板](../desktop/src-tauri/nsis/README.md)

```powershell
pnpm install --frozen-lockfile
pnpm test
pnpm build:desktop
pnpm --filter sing-ui build
node desktop/frontend/tests/desktop-ui.mjs <playwright-core-path>
cargo test --manifest-path desktop/src-tauri/Cargo.toml --locked
```

## 服务端

在 Linux 使用与目标固件匹配的 OpenWrt SDK。包从同一 ELF 打包为 APK、DEB 和诊断归档。`server/build.sh` 嵌入已构建的浏览器界面及共享默认值。 [测试与打包](../.github/workflows/ci.yml)

```sh
pnpm install --frozen-lockfile
bash server/build.sh output/packages /path/to/sdk
go -C server test ./...
go -C server vet ./...
bash server/tests/integration/smoke.sh <https-origin> <certificate> <version> <OpenWrt-or-Debian> < password-file
```

用容器检查包和 CLI，用虚拟机或设备验证原生服务、升级回滚、管理网访问与固件升级。验签用独立测试密钥覆盖合法包和篡改拒绝。 [签名](RELEASE.md)

## Shell

`shell/src/` 是 `sm.sh` 源码，`shell/installer/` 是 WebUI 安装器源码，`shell/common/` 保存两者共用的发布逻辑。修改后运行 `bash shell/build.sh`，并提交生成的 `shell/sm.sh` 和 `server/packaging/install-sing-man.sh`。运行 `shell/tests/` 下的 `regression.sh`、`openwrt.sh` 和 `autostart.sh`。在 systemd 主机上用 `sudo bash shell/tests/autostart.sh --systemd` 验证原生自启。

## 不限端口覆盖

配置档案独立保存覆盖开关，默认关闭。宿主识别模板的 TCP、UDP 分支后才提供能力。Windows 桥接模板同时覆盖 `BR` 和 `DR`。保留原分流动作、规则顺序、DNS 和私网规则。以订阅原文生成候选并校验，运行中用就绪结果提交，失败恢复上一份配置。模板结构变化时保留已应用版本，并提示关闭覆盖后再更新。

## 资源来源

共享图标来自 WinBox，桌面保留托盘 SVG 原稿和对应 ICO。分发时保留仓库、上游模板与依赖的适用许可。 [共享图标](../ui/src/assets/sing-man.svg) · [托盘原稿](../desktop/frontend/icon/source/) · [WinBox 原始素材](https://github.com/Leovikii/WinBox/tree/3af7d1e9f33b5a9a6e63416bb2cac9a830891ccf/frontend/src/assets/icon-builder/src)
