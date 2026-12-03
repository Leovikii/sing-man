# Sing Man

Manage sing-box profiles, services and updates from a desktop app, server WebUI or Bash toolkit.

## Desktop

Download the Windows installer from [GitHub Releases](https://github.com/Leovikii/sing-man/releases).

## Server

Run the commands as root over SSH.

### WebUI installer

For Debian 13 amd64 and OpenWrt 25.12.6 x86_64.

**Direct**

```sh
wget -O install-sing-man.sh https://raw.githubusercontent.com/Leovikii/sing-man/main/shell/downloads/install-sing-man.sh && sh install-sing-man.sh
```

**CDN**

```sh
wget -O install-sing-man.sh https://cdn.jsdelivr.net/gh/Leovikii/sing-man@main/shell/downloads/install-sing-man.sh && sh install-sing-man.sh
```

[Installation and setup](docs/SERVER.md)

### Bash toolkit

For Debian and OpenWrt 25+ (APK). The toolkit runs independently and manages sing-box configuration and services. Debian also supports UFW and TCP tuning.

The toolkit prepares its own dependencies. Choose **更新脚本** in the toolkit to update it.

**Direct**

```sh
wget -O sm.sh https://raw.githubusercontent.com/Leovikii/sing-man/main/shell/downloads/sm.sh && sh sm.sh
```

**CDN**

```sh
wget -O sm.sh https://cdn.jsdelivr.net/gh/Leovikii/sing-man@main/shell/downloads/sm.sh && sh sm.sh
```
