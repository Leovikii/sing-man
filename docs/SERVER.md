# Sing Man server

The preview targets OpenWrt 25.12.6 x86_64 and Debian 13 amd64. Sing Man serves its WebUI over HTTPS and runs separately from sing-box.

## Install

### Install over SSH

Download the current installer and run it as root via SSH. Choose **Install or repair** for a fresh install or **Update Sing Man** to update an existing installation. [Download commands](../README.md#webui-installer)

Choose whether to allow public WebUI access, confirm the HTTPS port (default `8443`), then enter the administrator password twice. The default listens on `127.0.0.1`. Choose **Yes** to listen on `::` across network interfaces. Reachability still follows the host firewall. For a loopback-only panel, run `ssh -L 8443:127.0.0.1:8443 USER@HOST` from your computer, then open `https://127.0.0.1:8443/`. Verify the site's certificate against `/etc/sing-man/https.crt`.

If sing-box installation fails, the installer still sets up the panel. Rerun the same command to retry. The installer keeps existing panel settings and existing sing-box installations. An installed core waits for a valid configuration before you start it.

Choose **Change update channel** for application previews or **Change kernel channel** for sing-box previews. Both default to stable. Choose **Update installer** to update the script. An HTTPS download relay must accept the full GitHub URL as its path. For unattended setup, pass `--bind 192.168.1.1:9443 --password-stdin` and provide the administrator password on standard input.

### Install packages manually

Download the versioned DEB or APK and its matching `.manifest` and `.manifest.sig` from that version’s metadata directory. The metadata filenames omit the version, for example `sing-man-openwrt-x86_64.apk.manifest`. Put all three files together and run `sh install-sing-man.sh install --file PACKAGE` as root. The installer verifies the package and saves a copy for rollback. [Packages](https://github.com/Leovikii/sing-man/releases) · [Signed metadata](https://github.com/Leovikii/sing-man/tree/release-metadata/releases)

Install or adopt sing-box in the WebUI after manual package installation. Sing Man fetches and verifies the official SagerNet package. In **Settings → Application**, enable kernel previews or enter an HTTPS relay before checking or downloading the kernel. [Official sing-box releases](https://github.com/SagerNet/sing-box/releases)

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
