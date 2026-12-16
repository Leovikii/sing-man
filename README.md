# Sing Man

Manage sing-box on Windows, Debian and OpenWrt.

## Windows

Download and run the x64 installer. Starting with Alpha 10, installation and application updates require administrator approval. The desktop app runs with standard permissions and uses an on-demand service for all connection modes. [GitHub Releases](https://github.com/Leovikii/sing-man/releases)

## CLI and WebUI

For Debian 13 amd64 and OpenWrt 25.12.6 x86_64. Run as root over SSH.

```sh
wget -O install-sing-man.sh https://raw.githubusercontent.com/Leovikii/sing-man/main/shell/downloads/install-sing-man.sh && sh install-sing-man.sh
```

If GitHub is slow, download the script from the CDN.

```sh
wget -O install-sing-man.sh https://cdn.jsdelivr.net/gh/Leovikii/sing-man@main/shell/downloads/install-sing-man.sh && sh install-sing-man.sh
```

Choose **Install** for the latest stable release or **Install preview** for the newest eligible stable or preview version. Downloads connect directly to GitHub by default. In scripts, use `install --preview` to include preview versions and `--accelerate` to enable acceleration.

Run `sing-man` to open the terminal UI. Use `sing-man -h` for the new `app`, `core`, `webui`, `config` and `override` commands.

[Installation and setup](docs/SERVER.md)
