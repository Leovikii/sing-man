# Sing Man CLI and WebUI

The CLI targets Debian 13 amd64 and OpenWrt 25.12.6 x86_64. Run administrative commands as root over SSH.

## Install

Run `sh install-sing-man.sh install` for stable releases. Add `--preview` to include prereleases or `--direct` to bypass gh-proxy. Without arguments the script opens a menu. [Installer and packages](../README.md#cli-and-webui)

To install a downloaded package, place the matching `.manifest` and `.manifest.ed25519` files beside it and run `sh install-sing-man.sh install --file PACKAGE`. [Packages](https://github.com/Leovikii/sing-man/releases) · [Signed metadata](https://github.com/Leovikii/sing-man/tree/release-metadata/releases)

The script requires OpenSSL 3. Both the script and updater verify the manifest with the embedded Ed25519 key and check package size and SHA-256. Manual DEB and APK installs need no separate update key. Verify the initial package before installing it manually.

The installer allows reinstalling the same version and rejects older versions, including signed local packages. Sing Man automatically rolls back interrupted transactions when it next acquires the device lock. Disabling the WebUI preserves externally modified sing-box configuration files.

The installation script invokes `sing-man` in an interactive terminal and `sing-man init` otherwise. After installing a package manually, run `sing-man` to initialize it. The WebUI is off by default on both platforms. Enable it in the TUI or run `sing-man webui enable`. The TUI opens on **Kernel**. The WebUI switch takes effect immediately.

### Upgrading a withdrawn build

If the installed release is unavailable, the updater cannot prepare its rollback package. Back up `/etc/sing-man` and the active sing-box configuration. Run `sh install-sing-man.sh install --direct` to install the current stable release in place. For offline use, pass `--file`, `--manifest` and `--signature` instead. Check `sing-man version` and `sing-man core status` before discarding the backup.

## WebUI management

The WebUI serves HTTP on `[::]:9091` by default. Sing Man prints the management URL when it enables the WebUI. Open the URL on a trusted management network and create the administrator username and password. Until setup succeeds, any client that can reach the WebUI directly can submit the initial credentials. To choose a specific address, run `sing-man init --webui=true --bind 192.168.1.1:9091`.

The TUI **WebUI** tab shows the bind address, port and management URL. Use `sing-man webui passwd --username NAME` to change the account and password, or `sing-man webui reset` to restore browser setup. Both invalidate existing sessions. Automation can initialize credentials with `sing-man init --webui=true --username NAME --password-stdin`. A failed active listener change restores the previous bind.

The WebUI keeps you signed in for 90 days across restarts. With fewer than 30 days left, opening the WebUI or completing a foreground write renews the cookie for another 90 days. Background traffic does not renew it. Signing out clears cookies in this browser and closes its active Dashboard connections. A copied cookie can still be used and renewed. Change the password or reset credentials to invalidate all copies. Use HTTP only on a trusted management network.

The Dashboard uses a separate fixed port on the same address. By default it uses the management port plus one (`9092` for the default `9091`), or `65534` when management uses `65535`. If the port is unavailable, the management interface remains accessible and the service log reports the conflict. Set `panelPort` in `/etc/sing-man/host.json` to a free unprivileged port and restart the WebUI. Allow access to that port from the management network.

Run `sing-man` in an interactive terminal to open the TUI. Use the **Kernel**, **Configuration**, **WebUI**, **App** and **Logs** tabs to manage the device. In **App**, choose **Language** to follow the terminal locale or select Chinese or English. The WebUI reads the saved language preference on its next load. Run `sing-man -h` for the commands available to scripts and SSH sessions.

Use 1–5 or Tab to change tabs. In **Configuration**, move with the arrow keys and press Enter or click a profile to activate it. Choose **New profile** and select the source with the left and right arrow keys. Press Right to manage the focused profile without activating it. Press Esc to return to the list. In a modified form, Esc focuses Discard. Confirm to discard the draft. Outside a dialog, press `s` to start or stop sing-box and `r` to restart it.

To close the directory paths or profile preview, press Esc or `q`, or click ×. Some terminals require Shift while dragging to select text in the preview.

Use `sing-man webui enable` or `disable` to change availability. Use `sing-man webui start`, `stop` or `restart` for the current process and `sing-man webui autostart enable` or `disable` for startup at boot. Check readiness with `sing-man webui status --wait --url`. Change the listener with `sing-man webui listen --bind IP:PORT [--names NAMES]`. Initialize the WebUI before using `--names`.

## Manage sing-box

Use `sing-man core install` to install the current eligible sing-box package. Add `--preview` to include preview builds or `--direct` to download directly. Initialization leaves sing-box installation and updates to you. Apply a profile before starting the kernel. Use `sing-man config import FILE` to apply a local configuration. With the WebUI enabled, manage HTTPS subscriptions in **Configuration**. [Official sing-box releases](https://github.com/SagerNet/sing-box/releases)

Use `sing-man core update` to update or `sing-man core uninstall` to remove a managed core and retain its configuration.

A newly installed managed kernel defaults to a 30-second boot delay. Until you apply a valid profile, the TUI and WebUI show the saved preference. After applying it, check `sing-man core status`. With delayed startup, `sing-man-core-boot` is enabled and native sing-box autostart stays disabled. Check `/etc/init.d/sing-man-core-boot enabled && echo enabled` on OpenWrt or `systemctl is-enabled sing-man-core-boot` on Debian. The TUI **Kernel** tab and WebUI let you disable the delay separately. OpenWrt also supports init scripts without a `sing-box.main` UCI section.

| Command | Action |
| --- | --- |
| `sing-man core start`, `stop` or `restart` | Control sing-box |
| `sing-man core logs` | Read sing-box logs |
| `sing-man core enable` or `disable` | Control sing-box startup at boot |
| `sing-man status` | Show WebUI, worker and startup status |
| `sing-man override enable` or `disable` | Toggle configuration overrides while the WebUI is enabled |
| `sing-man override ports all` or `config` | Switch the port range for a supported configuration |
| `sing-man override log LEVEL` | Set the sing-box log level, or use `default` to retain the configured level |

## Configurations

Install sing-box first. Saving checks the candidate with the installed kernel. Only the first profile is selected automatically. A failed download or validation leaves the previous file in place.

- Use `sing-man config import FILE` for a local JSON file.
- Use `sing-man config add --type subscription --name NAME` for a full sing-box configuration or `--type nodes` to combine proxy nodes with the Linux template. Enter the HTTPS URL at the prompt or supply it on standard input. Only public addresses and system-trusted certificates are supported.
- Run `sing-man config list` to find an ID. Use `config show ID` to print sensitive JSON, `config check ID` to validate it, `config use ID` to switch, and `config update ID` to refresh a subscription.
- Rename offline with `sing-man config edit ID --name NAME`. Replace content with `--file FILE` or change the subscription with `--url-stdin`. Use `config remove ID` to delete a profile. Stop sing-box before deleting the current profile.

Back up the entire `/etc/sing-man/profiles/` directory, including `index.json` and each `<ID>.json`. Protect it like a password. Preferences are in `/etc/sing-man/settings.json`. Keep host credentials and device recovery records on their original device.

## Update and uninstall

To change routes during a download, cancel the program or kernel download, change **Download acceleration**, then retry. Other operations stay locked during downloads. Cancellation ends when installation begins.

- Update the application and kernel in the WebUI or from the TUI **App** and **Kernel** tabs. Turn on each product's preview setting to include its prereleases. To install a specific newer signed application release over SSH, run `sing-man app update --version VERSION` and check `sing-man app update-status`.
- An application update downloads both the installed and target releases before changing the system. Both must be available and signed. Temporary packages are removed after installation.
- Run `sh install-sing-man.sh uninstall` or `sing-man app uninstall` to remove Sing Man and clear its settings, WebUI credentials and caches. An active maintenance operation must release its lock before uninstall can proceed. The system sing-box package has its own removal command.
- Before an OpenWrt firmware upgrade, use `sysupgrade -l` to check the saved paths. Reinstall Sing Man after reboot and verify the sing-box package and configuration before starting it.
