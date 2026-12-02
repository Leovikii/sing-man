# Sing Man server

The preview targets OpenWrt 25.12.6 x86_64 and Debian 13 amd64. Sing Man serves its WebUI over HTTPS and runs separately from sing-box.

## Install

### Install over SSH

Start the [installer](../README.md#webui-installer) and choose **Install or repair**. The menu also updates or uninstalls Sing Man and updates the installer itself. It starts in the stable channel. Choose **Change update channel** to include previews. When no stable release is available, the installer asks before installing a preview.

Choose direct or accelerated GitHub downloads in the installer. You can enter a custom HTTPS relay that accepts the full GitHub URL as its path. Debian installs sing-box from a signed APT source. OpenWrt verifies the upstream APK against the signed Sing Man release manifest and uses its own package feeds for dependencies.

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

The OpenWrt flag applies to this local file because the release signature is carried in a separate manifest. To verify the signature before installing, put the package and its `.manifest` and `.manifest.sig` in one directory, then run `sh install-sing-man.sh install --file PACKAGE`, replacing `PACKAGE` with the local filename. This also records the verified package for WebUI rollback. For a package installed directly, run `sh install-sing-man.sh setup` and enable startup using the commands below. The panel can run without `release.pub`. To enable WebUI application updates, use the verified installer to register both the release key and the current rollback package.

Install or adopt sing-box in the WebUI after manual package installation. If Debian has no sing-box candidate, configure the signed SagerNet APT source first. [SagerNet package instructions](https://sing-box.sagernet.org/installation/package-manager/)

Manage the panel over SSH. Run `sh install-sing-man.sh passwd` to reset the administrator password and revoke old sessions. Run `sh install-sing-man.sh listen --bind 192.168.1.1:9443` to change the address or port. For a new IP or hostname, prepare a certificate that covers it before relocating the listener.

Install sing-box from **Settings → Application → Kernel version**, or choose **Manage existing sing-box** to take over an installed package. Use **Add profile** in the service flyout or **Configuration** to save a named HTTPS subscription. The first profile added after core setup is applied automatically. If you added a profile before core setup, refresh it from the service flyout before starting the core. The generated runtime configuration preserves the original inbounds. The Dashboard connects automatically when ready.

For a private HTTPS subscription, add the explicitly authorized hostname to `/etc/sing-man/subscription-hosts`. Add its CA to `/etc/sing-man/subscription-ca.crt` when it uses a private CA. These files are writable by root and are backed up with the management settings.

## Manage the panel service

Run these commands over SSH on Debian or OpenWrt. Service changes require root.

| Command | Action |
| --- | --- |
| `sing-man status` | Show WebUI, worker and startup status |
| `sing-man start` | Start the WebUI and worker |
| `sing-man stop` | Stop the WebUI and worker |
| `sing-man restart` | Restart the WebUI and worker |
| `sing-man enable` | Enable startup at boot |
| `sing-man disable` | Disable startup at boot |

Run `sing-man -h` or `sing-man <command> -h` for usage. Manage sing-box from the WebUI or `sm.sh`.

## Update, recover and uninstall

- **Application and kernel updates** are available in **Settings → Application**. An application update can briefly disconnect the browser. The status resumes after the service restarts. Test builds require a release source signed by the public key used at installation.
- **SSH recovery** uses `sh install-sing-man.sh update --file <package>` together with that package's signed manifest and the installed release key. The package can be a known-good older version. After an interrupted operation, `sing-man recover-app` checks the application recovery record.
- **Uninstall** with `sh install-sing-man.sh uninstall`. This keeps the core and saved configuration and restores native startup control. Append `--purge` to delete Sing Man's settings and recovery files.
- **OpenWrt firmware upgrades** need separate handling. Keep settings and check `sysupgrade -l` before flashing. Remove the external `sing-man` and, if applicable, SagerNet `sing-box` from the LuCI image-build list. Reinstall Sing Man after reboot, then restore the expected sing-box source. Add any custom core configuration path outside `/etc/sing-box/` to `/etc/sysupgrade.conf`.
