# Sing Man

Manage sing-box on Windows, Debian and OpenWrt.

## Windows

Download and run the x64 installer. Installation and application updates require administrator approval. The desktop app runs with standard permissions and uses an on-demand service for all connection modes. [GitHub Releases](https://github.com/Leovikii/sing-man/releases)

## CLI and WebUI

For Debian 13 amd64, OpenWrt 25.12.6 x86_64 and [compatible derivatives](docs/SERVER.md#install). Run as root over SSH.

```sh
wget -O install-sing-man.sh https://raw.githubusercontent.com/Leovikii/sing-man/main/shell/downloads/install-sing-man.sh && sh install-sing-man.sh
```

If GitHub is slow, download the script from the CDN.

```sh
wget -O install-sing-man.sh https://cdn.jsdelivr.net/gh/Leovikii/sing-man@main/shell/downloads/install-sing-man.sh && sh install-sing-man.sh
```

Choose **Install** for stable releases or **Install preview** to include prereleases. Run `sing-man` for the TUI or `sing-man -h` for help. Install sing-box separately from the TUI, WebUI or `sing-man core install`.

[Installation and setup](docs/SERVER.md)
