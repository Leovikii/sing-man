# Sing Man server

The `0.1.0-alpha.2` preview targets OpenWrt 25.12.6 x86_64 and Debian 13 amd64. Sing Man serves the shared browser UI over HTTPS. Its management process and sing-box have independent lifecycle controls.

## Install

Once Alpha.2 is published, paste either command into a root SSH session on the target. The installer verifies the release, installs Sing Man and a missing sing-box core, and walks you through HTTPS setup in the same session. [Sing Man Releases](https://github.com/Leovikii/sing-man/releases)

<!-- release-install-start -->
### Install over SSH

**Direct download**

```sh
(
  set -e
  work=$(mktemp -d)
  trap 'rm -rf -- "$work"' EXIT
  cd "$work"
  url=https://raw.githubusercontent.com/Leovikii/sing-man/v0.1.0-alpha.2/server/packaging/install-sing-man.sh
  if command -v curl >/dev/null; then curl -fsSL --proto '=https' --proto-redir '=https' "$url" -o install-sing-man.sh; else wget -O install-sing-man.sh "$url"; fi
  printf '%s  install-sing-man.sh\n' 'c2f43a1e08b75808b675e718f0d8eb79bba6faef70d084e8beae0c82e72822c4' | sha256sum -c -
  sh install-sing-man.sh install --version 0.1.0-alpha.2
)
```

**Accelerated download**

```sh
(
  set -e
  work=$(mktemp -d)
  trap 'rm -rf -- "$work"' EXIT
  cd "$work"
  mirror=https://gh-proxy.org
  url=$mirror/https://raw.githubusercontent.com/Leovikii/sing-man/v0.1.0-alpha.2/server/packaging/install-sing-man.sh
  if command -v curl >/dev/null; then curl -fsSL --proto '=https' --proto-redir '=https' "$url" -o install-sing-man.sh; else wget -O install-sing-man.sh "$url"; fi
  printf '%s  install-sing-man.sh\n' 'c2f43a1e08b75808b675e718f0d8eb79bba6faef70d084e8beae0c82e72822c4' | sha256sum -c -
  sh install-sing-man.sh install --version 0.1.0-alpha.2 --mirror "$mirror"
)
```
<!-- release-install-end -->

Both commands pin the script to the same release and verify its contents before running it. The acceleration address applies to GitHub downloads during that run. A custom HTTPS relay accepting the full GitHub URL as its path can be passed with `--mirror`. Debian installs sing-box from a signed APT source. OpenWrt downloads the upstream APK named in the signed Sing Man release manifest and uses its own package feeds for dependencies.

Confirm the management IP and HTTPS port (default `8443`), then enter the administrator password twice. Open the printed HTTPS URL and verify the generated certificate against `/etc/sing-man/https.crt`. For unattended setup, pass `--bind 192.168.1.1:9443 --password-stdin` and supply the password on standard input. If sing-box installation fails, the installer still sets up the panel. Rerun the same command to retry. The installer keeps existing panel settings and existing sing-box installations. An installed core waits for a valid configuration before you start it.

### Install packages manually

Download the appropriate package and `SHA256SUMS` from the official release. In the download directory, verify only the package you are installing and run its package manager command as root.

```sh
# Debian
grep '  sing-man-debian-amd64.deb$' SHA256SUMS | sha256sum -c - &&
  apt install ./sing-man-debian-amd64.deb

# OpenWrt
grep '  sing-man-openwrt-x86_64.apk$' SHA256SUMS | sha256sum -c - &&
  apk add --allow-untrusted ./sing-man-openwrt-x86_64.apk
```

The OpenWrt flag applies to this local file because the release signature is carried in a separate manifest. To verify the signature before installing, put the package, its `.manifest` and `.manifest.sig`, and the verified installer script in one directory, then run `sh install-sing-man.sh install`. This also records the verified package for WebUI rollback. For a package installed directly, run `sh install-sing-man.sh setup` and enable startup using the commands below. The panel can run without `release.pub`. To enable WebUI application updates, use the verified installer to register both the release key and the current rollback package.

Install or adopt sing-box in the WebUI after manual package installation. If Debian has no sing-box candidate, configure the signed SagerNet APT source first. [SagerNet package instructions](https://sing-box.sagernet.org/installation/package-manager/)

Manage the panel over SSH. Run `sh install-sing-man.sh passwd` to reset the administrator password and revoke old sessions. Run `sh install-sing-man.sh listen --bind 192.168.1.1:9443` to change the address or port. For a new IP or hostname, prepare a certificate that covers it before relocating the listener. [Panel setup and SSH administration](../docs/SERVER_DEVELOPMENT.md#面板初始化与-ssh-管理)

Install sing-box from **Settings → Application → Kernel version**, or choose **Manage existing sing-box** to take over an installed package. Use **Add profile** in the service flyout or **Configuration** to save a named HTTPS subscription. The first profile added after core setup is applied automatically. If you added a profile before core setup, refresh it from the service flyout before starting the core. The generated runtime configuration preserves the original inbounds. The shared Dashboard uses the verified local API and its **Connect** button.

For a private HTTPS subscription, add the explicitly authorized hostname to `/etc/sing-man/subscription-hosts`. Add its CA to `/etc/sing-man/subscription-ca.crt` when it uses a private CA. These files are writable by root and are backed up with the management settings.

## Manage the panel service

The installer enables panel startup on a fresh installation. After setup, use these commands over SSH as root to control Sing Man. Manage sing-box independently from the panel or through its native service.

| Action | OpenWrt | Debian |
| --- | --- | --- |
| Status | `/etc/init.d/sing-man status` | `systemctl status sing-man.service` |
| Start | `/etc/init.d/sing-man-worker start && /etc/init.d/sing-man start` | `systemctl start sing-man.service` |
| Stop | `/etc/init.d/sing-man stop && /etc/init.d/sing-man-worker stop` | `systemctl stop sing-man.service` |
| Restart the web panel | `/etc/init.d/sing-man restart` | `systemctl restart sing-man.service` |
| Enable at boot | `/etc/init.d/sing-man-worker enable && /etc/init.d/sing-man enable` | `systemctl enable sing-man.service` |
| Disable at boot | `/etc/init.d/sing-man disable && /etc/init.d/sing-man-worker disable` | `systemctl disable sing-man.service` |

On Debian, the panel unit starts the worker as a dependency. Enabling or disabling boot startup takes effect on the next boot. Use the start or stop commands to change the running state immediately.

## Update, recover and uninstall

- **Application and kernel updates** are available in **Settings → Application**. An application update can briefly disconnect the browser. The status resumes after the service restarts. Test builds require a release source signed by the public key used at installation.
- **SSH recovery** uses `sh install-sing-man.sh update --file <package>` together with that package's signed manifest and the installed release key. The package can be a known-good older version. After an interrupted operation, `sing-man recover-app` checks the application recovery record.
- **Uninstall** with `sh install-sing-man.sh uninstall`. This keeps the core and saved configuration and restores native startup control. Append `--purge` to delete Sing Man's settings and recovery files.
- **OpenWrt firmware upgrades** need separate handling. Keep settings and check `sysupgrade -l` before flashing. Remove the external `sing-man` and, if applicable, SagerNet `sing-box` from the LuCI image-build list. Reinstall Sing Man after reboot, then restore the expected sing-box source. Add any custom core configuration path outside `/etc/sing-box/` to `/etc/sysupgrade.conf`.

## Build and verify

From the repository root, install the pinned pnpm workspace dependencies on Linux. Use the SDK matching the target OpenWrt firmware. For local signing tests, use a dedicated test key kept outside the repository. [Release key setup](../docs/RELEASE.md#2-debian-和-openwrt-的发布清单密钥)

```sh
pnpm install --frozen-lockfile
bash server/build.sh output/0.1.0-alpha.2 /path/to/sdk
go -C server test ./...
go -C server vet ./...
bash server/sign-release.sh output/0.1.0-alpha.2 /path/to/sdk/staging_dir/host/bin/usign /path/to/test.sec /path/to/test.pub
```

The build uses the root `VERSION` and creates the OpenWrt APK, Debian DEB and Linux x64 diagnostic archive from the same executable. To verify a running host, pass the HTTPS origin, certificate, expected version and platform (`OpenWrt` or `Debian`) to `server/tests/integration/smoke.sh`, with the password on standard input. [Service design](../docs/SERVER_DEVELOPMENT.md) · [Shared UI rules](../docs/UI_DESIGN.md)
