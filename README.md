# Sing Man

Manage sing-box profiles, services, updates and dashboards from a Windows app or a shared WebUI on Debian and OpenWrt.

## Windows

Download and run the [Windows x64 installer](https://github.com/Leovikii/sing-man/releases/download/v0.1.0-alpha.3/sing-man-windows-x64-setup.exe). Open Sing Man, download sing-box if prompted, add a subscription under **Configuration**, then start the service.

## Install the server

Run either command as root over SSH on Debian 13 amd64 or OpenWrt 25.12.6 x86_64. The installer sets up HTTPS and installs sing-box if needed.

**Direct**

```sh
wget -O install-sing-man.sh https://raw.githubusercontent.com/Leovikii/sing-man/v0.1.0-alpha.3/server/packaging/install-sing-man.sh &&
  sh install-sing-man.sh install --version 0.1.0-alpha.3
```

**GitHub acceleration**

```sh
wget -O install-sing-man.sh https://gh-proxy.org/https://raw.githubusercontent.com/Leovikii/sing-man/v0.1.0-alpha.3/server/packaging/install-sing-man.sh &&
  echo 'c2f43a1e08b75808b675e718f0d8eb79bba6faef70d084e8beae0c82e72822c4  install-sing-man.sh' | sha256sum -c - &&
  sh install-sing-man.sh install --version 0.1.0-alpha.3 --mirror https://gh-proxy.org
```

Open the printed HTTPS address, add an HTTPS subscription, then start sing-box. [Manual installation and SSH commands](docs/SERVER.md)

[Standalone Bash toolkit](docs/SHELL.md)
