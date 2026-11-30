# Sing Man server

The `0.1.0-alpha.1` preview targets OpenWrt 25.12.6 x86_64 and Debian 13 amd64. Sing Man serves the shared browser UI over HTTPS. Its management process and sing-box have independent lifecycle controls.

## Install

Once the preview is published, use the `install-sing-man.sh` and `release.pub` source links in the matching GitHub Release. Both files come from that product tag under `server/packaging/`. Check the public key against the fingerprint in the release notes. Copy both files to the server. Then run the installer over SSH as root. Debian requires `openssl` for verification. [Sing Man Releases](https://github.com/Leovikii/sing-man/releases)

For a version-pinned network install, the installer downloads the matching package and signed manifest.

```sh
sh install-sing-man.sh install --version 0.1.0-alpha.1 --key release.pub
```

For offline package delivery, copy the APK or DEB for your host and its `.manifest` and `.manifest.sig` from the same Release to the directory holding the script and key. Run the installer there.

```sh
sh install-sing-man.sh install --key release.pub
```

Confirm the management IP, choose the HTTPS port, and enter the password twice. The default port is `8443`. For unattended setup, use `--bind 192.168.1.1:9443 --password-stdin` and pass the password on standard input. If installation ran without setup, run `sh install-sing-man.sh setup` over SSH. Open the printed HTTPS URL and sign in. Verify the generated certificate from `/etc/sing-man/https.crt` or provision a certificate and key for the chosen management name. Add extra access names with `--names` during setup.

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
bash server/build.sh output/0.1.0-alpha.1 /path/to/sdk
go -C server test ./...
go -C server vet ./...
bash server/sign-release.sh output/0.1.0-alpha.1 /path/to/sdk/staging_dir/host/bin/usign /path/to/test.sec /path/to/test.pub
```

The build uses the root `VERSION` and creates the OpenWrt APK, Debian DEB and Linux x64 diagnostic archive from the same executable. To verify a running host, pass the HTTPS origin, certificate, expected version and platform (`OpenWrt` or `Debian`) to `server/tests/integration/smoke.sh`, with the password on standard input. [Service design](../docs/SERVER_DEVELOPMENT.md) · [Shared UI rules](../docs/UI_DESIGN.md)
