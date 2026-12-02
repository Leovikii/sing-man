# Sing Man

Sing Man manages sing-box on Windows, OpenWrt and Debian. The Windows desktop app and server WebUI share the same interface. The repository also contains a standalone Bash toolkit for Debian, Ubuntu and OpenWrt 25+ (APK).

See the [Windows desktop guide](desktop/README.md), the [OpenWrt and Debian server installer](server/README.md), and the [release plan](DEVELOPMENT_PLAN.md#ci发布与回退).

For servers, the SSH guide has copyable commands for [direct or accelerated installation](server/README.md#install-over-ssh) and instructions for [manual APK or DEB installation](server/README.md#install-packages-manually).

## Build and install `sm.sh`

The standalone script is distributed as repository source. Clone the repository and run the build in a Bash environment. For a specific version, check out its reviewed commit or product tag before building.

```sh
git clone https://github.com/Leovikii/sing-man.git
cd sing-man
bash shell/build.sh
```

Copy `shell/sm.sh` to your target and run `bash sm.sh` as root. First run installs it to `/usr/local/bin/sm.sh` on Debian/Ubuntu or `/usr/bin/sm.sh` on OpenWrt. On OpenWrt, install the runtime first with `apk update && apk add bash curl ca-bundle`.

To update a standalone installation, rebuild from the desired commit or tag, exit the running script, and replace the installed file with the new build. Run `install -m 0755 sm.sh /usr/local/bin/sm.sh` on Debian/Ubuntu or `install -m 0755 sm.sh /usr/bin/sm.sh` on OpenWrt as root from the directory holding the copied file. The standalone Release channel is retired under the Alpha.1 plan. Existing installations use this manual update path. [Script development and release plan](DEVELOPMENT_PLAN.md#ci发布与回退)

## Features

- **Sing-box** — Debian/Ubuntu uses the official apt repo and systemd; OpenWrt installs the latest stable OpenWrt APK from official SagerNet GitHub Releases, verifies its SHA-256 digest, and uses the package's native procd/UCI service and logread
- **Autostart management (3.3.1)** — main/service menus show boot status separately from runtime status; enable or disable boot startup through native systemd or OpenWrt procd/UCI, without starting or stopping the service
- **Config sync** — pull and validate a JSON config, hot-reload the service, and remember the default URL
- **System full-upgrade** — patch kernel CVEs with safe defaults (`force-confold`) and a reboot prompt
- **UFW firewall** — install with sane defaults (22/80/443), add or delete rules with automatic IPv4/IPv6 dual-stack handling
- **TCP tuning** — one-tap BBR / network optimization
- **Safer operations** — single-instance locking, HTTPS-only downloads, pinned repository key fingerprint, configuration rollback
- **Safe uninstall** — asks before removing Sing-box, UFW, the management script, and cached state

## Boot startup (3.3.1)

Service menu options 6 and 7 enable or disable boot startup without changing the current running state. Manual start, stop and restart preserve the boot startup choice. First installation enables startup by default; core updates and OpenWrt APK rollback preserve the existing choice. A stopped service stays stopped after a core update.

On Debian/Ubuntu, status comes from `systemctl is-enabled`. Masked, temporary, static, missing and unavailable services are shown separately; the script never automatically unmasks a service. Query failures are shown as unknown, not disabled.

On OpenWrt, disabling startup removes the native rc.d startup links and leaves the UCI service permission available for manual start. Enabling startup also enables `sing-box.main.enabled`. If startup links exist but UCI blocks the service, the menu reports that startup cannot take effect. Manually starting this blocked service enables its UCI permission and disables boot startup, keeping effective startup off. Native true values (`1`, `on`, `true`, `yes`, `enabled`) are respected.

## OpenWrt support (3.3.0)

Only OpenWrt 25 and newer with `apk` is supported. Older `opkg` releases and unversioned SNAPSHOT builds are rejected. The script requires Bash; it does not run under BusyBox ash.

| Feature | Debian / Ubuntu | OpenWrt 25+ (APK) |
| --- | --- | --- |
| Sing-box install, update, uninstall | Official APT repository | Official GitHub stable OpenWrt APK |
| Service and live logs | systemd / journalctl | procd / ubus / logread |
| Boot startup status and enable/disable | systemd | procd rc.d + UCI |
| Config download, validation and rollback | Yes | Yes |
| System full-upgrade, UFW, TCP/BBR tuning | Yes | Unavailable |

OpenWrt hides menu options 4–6 and blocks their execution. The script does not configure firewall rules, routing, DNS, network interfaces, TUN devices or kernel parameters. Configure any networking required by your Sing-box configuration yourself. APK resolves the official package's dependencies, including `firewall4`, `kmod-tun`, `kmod-inet-diag` and `kmod-nft-queue`; their installation is part of the upstream package requirements.

The core follows the official **stable** Release channel. The asset must exactly match `sing-box_<version>_openwrt_<apk --print-arch>.apk` and provide a valid GitHub Release SHA-256 digest. Unsupported architectures or failed verification stop installation. The verified local APK is installed with `apk add --allow-untrusted` because upstream APKs are not signed by the device's repository keys; the system trust store is unchanged. No global `apk upgrade` is run.

Existing APK-managed Sing-box installations can be managed directly. The script refuses to overwrite non-APK installations or conflicting binaries in PATH. Existing configuration is preserved and checked with the new core before an update; a custom absolute UCI `sing-box.main.conffile` path is respected. A running service is restarted after updating; a stopped service stays stopped. If an update fails to start, the script attempts to download, verify and reinstall the previous official stable APK. Recovery requires that release's matching APK and network access; failures are reported for manual recovery. A fresh installation replaces the package's public-listening example with a minimal configuration with no listening ports.

OpenWrt paths:

- Script: `/usr/bin/sm.sh`
- Persistent script settings (saved config URL and last config update): `/etc/sm/`
- Core: `/usr/bin/sing-box`; configuration: `/etc/sing-box/config.json`
- Native service: `/etc/init.d/sing-box`; UCI: `/etc/config/sing-box`; working directory follows UCI `sing-box.main.workdir` (upstream default: `/usr/share/sing-box`)

Native commands remain available:

```sh
/etc/init.d/sing-box start
/etc/init.d/sing-box stop
/etc/init.d/sing-box restart
/etc/init.d/sing-box enable
/etc/init.d/sing-box disable
logread -e sing-box
```

Uninstalling the core uses `apk del sing-box`, retaining its shared dependencies. JSON and UCI configuration are preserved unless you explicitly choose to delete them. Firewall/network settings are not removed. After a firmware sysupgrade, check installed packages and reinstall the APK and script if necessary; automatic restoration is outside this release's scope.

## Architecture

`shell/sm.sh` is generated. Source lives in `shell/src/` and is split into atomic modules (`lib/`, `modules/`, `menu/`). Rebuild with:

```sh
bash shell/build.sh
bash shell/tests/regression.sh
bash shell/tests/openwrt.sh
bash shell/tests/autostart.sh
# On a systemd host:
sudo bash shell/tests/autostart.sh --systemd
```

PRs to `main` run the required checks and publish short-lived test artifacts when the script is built. The script's `SCRIPT_VERSION` matches the product version in `VERSION`, starting at `0.1.0-alpha.1`. [CI and release plan](DEVELOPMENT_PLAN.md#ci发布与回退)

## Requirements

- Debian or Ubuntu (or a Debian-derived distro), or OpenWrt 25+ using APK
- root (`sudo -i`)
- Bash; sufficient free RAM in `/tmp` for the downloaded APK and extracted core, and writable storage for package installation
