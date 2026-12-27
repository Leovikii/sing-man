<p align="center">
  <img src="ui/src/assets/sing-man.svg" width="96" height="96" alt="">
</p>
<h1 align="center">Sing Man</h1>
<p align="center"><a href="README.md">English</a> · <strong>简体中文</strong></p>
<p align="center">在 Windows 桌面、Debian 服务器和 OpenWrt 路由器上管理 sing-box。</p>
<p align="center">
  <a href="https://github.com/Leovikii/sing-man/releases/latest"><img src="https://img.shields.io/github/v/release/Leovikii/sing-man?label=stable&amp;color=3E5A6D" alt="最新稳定版"></a>
</p>
<p align="center">
  <a href="#gui">GUI</a> · <a href="#clitui-与-webui">CLI、TUI 与 WebUI</a> · <a href="#快速上手">快速上手</a> · <a href="docs/SERVER.md">服务端指南（英文）</a> · <a href="docs/CHANGELOG.md">更新日志（英文）</a>
</p>

## 特色

- **桌面与浏览器**　Windows 桌面端（GUI）和 Linux 网页端（WebUI）共用一套界面，管理配置、调整设置和查看日志的操作一致。
- **终端与脚本**　通过 SSH 运行 `sing-man` 即可进入交互式终端界面（TUI），也可在脚本中使用 `sing-man core status` 等命令。
- **多种配置来源**　可导入本地文件、下载完整的远程 sing-box 配置，也可使用仅包含节点的订阅。Sing Man 会将节点与当前平台的模板合成为完整配置。
- **独立更新**　sing-box 内核可以单独安装和更新，无需同时升级 Sing Man。

## 界面截图

| Windows GUI · 应用设置 | OpenWrt WebUI · 配置管理 |
| :---: | :---: |
| ![浅色模式下的 Windows 应用和内核版本](docs/desktop.png) | ![深色模式下的 OpenWrt 配置、端口覆盖和日志级别](docs/web.png) |

| Debian TUI · 内核管理 |
| :---: |
| ![终端中的内核状态、更新、启动选项和快捷键](docs/tui.png) |

*三张截图均使用示例数据。*

## GUI

[下载 Windows x64 安装包](https://github.com/Leovikii/sing-man/releases/latest)并运行。安装和更新应用时需要管理员授权。桌面端以普通用户权限运行，系统代理、TUN 和双模式均由按需启动的服务管理。

## CLI、TUI 与 WebUI

适用于 Debian 13 amd64、OpenWrt 25.12.6 x86_64 及[兼容的衍生发行版](docs/SERVER.md#install)。通过 SSH 登录后，以 root 身份运行以下命令。

```sh
wget -O install-sing-man.sh https://raw.githubusercontent.com/Leovikii/sing-man/main/shell/downloads/install-sing-man.sh && sh install-sing-man.sh
```

如果访问 GitHub 较慢，可改用 CDN 下载安装脚本。

```sh
wget -O install-sing-man.sh https://cdn.jsdelivr.net/gh/Leovikii/sing-man@main/shell/downloads/install-sing-man.sh && sh install-sing-man.sh
```

在安装菜单中选择 **Install** 安装稳定版，或选择 **Install preview** 将预发行版纳入候选。

- **CLI**　运行 `sing-man -h` 查看命令列表。
- **TUI**　通过 SSH 运行 `sing-man`，首次进入时默认打开「内核」页。
- **WebUI**　默认关闭。请在可信网络中使用，在 TUI 中按 `3` 进入 WebUI 页启用，或运行 `sing-man webui enable`。打开显示的管理地址，立即[创建管理员账号](docs/SERVER.md#webui-management)。

## 快速上手

选择下表中对应的界面，按列操作。已安装 sing-box 时可跳过第一步。

| 步骤 | GUI 与 WebUI | TUI | CLI |
| --- | --- | --- | --- |
| 1. 安装内核 | 「下载内核」 | 按 `1` 进入「内核」→「下载内核」 | `sing-man core install` |
| 2. 添加配置 | 「配置」→「新建配置」 | 按 `2` 进入「配置」→「新建配置」 | 用 `sing-man config import FILE` 导入本地文件 |
| 3. 启动 | 保存并选中配置，打开内核开关 | 用 `↑` / `↓` 选中已保存的配置，按 `Enter` 启用，再按 `s` 启动 | `sing-man core start` |
| 4. 查看日志 | 「日志」 | 按 `5` 进入「日志」 | `sing-man core logs` |

**配置来源**　导入文件选「本地配置」。使用 HTTPS 订阅地址时，完整的 sing-box 配置选「远程配置」，仅含节点的订阅选「远程节点」。CLI 订阅命令见[服务端指南（英文）](docs/SERVER.md#configurations)。

**TUI 操作**　按 `1`–`5` 切换页面。在配置列表中按 `→` 进入「新建配置」等操作。填表时用 `←` / `→` 切换来源，按 `Tab` 移动到下一项，选中「保存」后按 `Enter`。在主界面按 `s` 启停内核，按 `r` 重启内核，按 `q` 退出。
