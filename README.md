<p align="center">
  <img src="ui/src/assets/sing-man.svg" width="96" height="96" alt="">
</p>
<h1 align="center">Sing Man</h1>
<p align="center"><strong>English</strong> · <a href="README.zh-CN.md">简体中文</a></p>
<p align="center">Manage sing-box on Windows desktops, Debian servers and OpenWrt routers.</p>
<p align="center">
  <a href="https://github.com/Leovikii/sing-man/releases/latest"><img src="https://img.shields.io/github/v/release/Leovikii/sing-man?label=stable&amp;color=3E5A6D" alt="Latest stable release"></a>
</p>
<p align="center">
  <a href="#gui">GUI</a> · <a href="#cli-tui-and-webui">CLI, TUI and WebUI</a> · <a href="#quick-start">Quick start</a> · <a href="docs/SERVER.md">Server guide</a> · <a href="docs/CHANGELOG.md">Changelog</a>
</p>

## Features

- **Desktop and browser.** The Windows GUI and Linux WebUI share the same controls for profiles, settings and logs.
- **Terminal and scripts.** Run `sing-man` over SSH for the interactive TUI, or use CLI commands such as `sing-man core status` in scripts.
- **Flexible profiles.** Import a local file, download a complete sing-box configuration, or use a node-only subscription. Sing Man combines the nodes with a template for your platform.
- **Independent updates.** Install and update sing-box separately from Sing Man.

## Screenshots

| Windows GUI · App settings | OpenWrt WebUI · Profile settings |
| :---: | :---: |
| ![Windows app and sing-box versions in light mode](docs/desktop.png) | ![OpenWrt profile, port override and log level in dark mode](docs/web.png) |

| Debian TUI · Kernel controls |
| :---: |
| ![Terminal showing sing-box status, updates, startup options and keyboard shortcuts](docs/tui.png) |

*All three previews use sample data.*

## GUI

[Download the Windows x64 installer](https://github.com/Leovikii/sing-man/releases/latest) and run it. Installation and application updates require administrator approval. The desktop app runs with standard permissions and uses an on-demand service for Proxy, TUN and Dual modes. If an older updater cannot fetch the signed manifest, run the same or a newer official installer in place.

## CLI, TUI and WebUI

For Debian 13 amd64, OpenWrt 25.12.6 x86_64 and [compatible derivatives](docs/SERVER.md#install). Run as root over SSH.

```sh
wget -O install-sing-man.sh https://raw.githubusercontent.com/Leovikii/sing-man/main/shell/downloads/install-sing-man.sh && sh install-sing-man.sh
```

If GitHub is slow, download the script from the CDN.

```sh
wget -O install-sing-man.sh https://cdn.jsdelivr.net/gh/Leovikii/sing-man@main/shell/downloads/install-sing-man.sh && sh install-sing-man.sh
```

Choose **Install** for stable releases or **Install preview** to include prereleases.

- **CLI** — Run `sing-man -h` to list commands.
- **TUI** — Run `sing-man` over SSH. The first session opens on **Kernel**.
- **WebUI** — Off by default. On a trusted network, enable it on tab `3` in the TUI or run `sing-man webui enable`. Open the management URL and immediately [create the administrator account](docs/SERVER.md#webui-management).

## Quick start

Choose one interface below. Skip the first step if sing-box is already installed.

| Step | GUI and WebUI | TUI | CLI |
| --- | --- | --- | --- |
| 1. Install sing-box | **Download sing-box** | `1` Kernel → **Download kernel** | `sing-man core install` |
| 2. Add a profile | **Configuration → Add profile** | `2` Configuration → **New profile** | `sing-man config import FILE` for a local file |
| 3. Start | Save and select the profile, then turn on sing-box | Select the saved profile with `↑` / `↓`, press `Enter` to activate it, then `s` to start | `sing-man core start` |
| 4. Check logs | **Logs** | `5` Logs | `sing-man core logs` |

**Profile source.** Choose **Local configuration** for a file. For an HTTPS subscription, choose **Remote configuration** for a complete sing-box config or **Remote nodes** for nodes only. See the [server guide](docs/SERVER.md#configurations) for CLI subscription commands.

**TUI controls.** Press `1`–`5` to switch tabs. In the profile list, press `→` to reach actions such as **New profile**. In the form, use `←` / `→` to choose the source, `Tab` to move between fields and `Enter` on **Save**. On the main screen, press `s` to start or stop, `r` to restart and `q` to quit.
