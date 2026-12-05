# Sing Man CLI and WebUI

The Alpha 8 CLI targets Debian 13 amd64 and OpenWrt 25.12.6 x86_64. Run administrative commands as root over SSH.

## Install

Run `sh install-sing-man.sh` and choose **Install**. The installer checks disk space, downloads and verifies the application package, then starts Sing Man. Download acceleration is on by default. For direct access to GitHub, turn it off at the prompt or run `sh install-sing-man.sh install --direct`. Use `--preview` for Alpha, Beta or RC packages when installing without a terminal. [Installer and packages](../README.md#cli-and-webui)

To install a downloaded package, put its signed manifest and signature next to it and run `sh install-sing-man.sh install --file PACKAGE`. The installer keeps the verified package for recovery. [Packages](https://github.com/Leovikii/sing-man/releases) · [Signed metadata](https://github.com/Leovikii/sing-man/tree/release-metadata/releases)

The installation script invokes `sing-man` in an interactive terminal and `sing-man init` otherwise. After installing a package manually, run `sing-man` to initialize it. The first-run default enables the WebUI on OpenWrt and disables it on Debian.

## WebUI management

The WebUI serves HTTP on `[::]:9091` by default. When initialized with WebUI enabled, Sing Man prints the management URL and the initial random password. To choose a specific address from the start, run `sing-man init --webui=true --bind 192.168.1.1:9091`. [Implementation status](ALPHA_8_PROGRESS.md)

The CLI **WebUI management** menu shows the current status, bind address, port and URL. Use it to enable or disable the WebUI, change the address or port separately, or reset the password. A failed active listener change restores the previous bind. Scripted management uses `sing-man init --webui=true` or `--webui=false`, `sing-man listen --bind IP:PORT`, and `sing-man passwd`. Password reset over SSH prompts for a new password with echo disabled and invalidates older sessions. `sing-man passwd` accepts stdin for automation. Use `--password-stdin` to provide a password during initial setup.

Run `sing-man` to open the main menu. **Program management**, **Kernel management**, **Configuration management** and **WebUI management** open separate menus. Choose **Language** to follow the terminal locale or select Chinese or English. The WebUI reads the saved language preference on its next load.

## Manage sing-box

Use `sing-man install-core` to install the current eligible sing-box package. Add `--preview` to include preview builds or `--direct` to download directly. Sing Man automatically manages an existing sing-box installation on Debian and OpenWrt. First-time initialization checks for a newer official package and upgrades in place when rollback is available. Use `sing-man config import FILE` to apply a local configuration. With the WebUI enabled, manage HTTPS subscriptions in **Configuration**. [Official sing-box releases](https://github.com/SagerNet/sing-box/releases)

Use `sing-man install-core --upgrade` to update or `sing-man uninstall-core` to remove a managed core and retain its configuration. `sing-man recover-core` recovers an interrupted core or configuration operation.

| Command | Action |
| --- | --- |
| `sing-man core start`, `stop` or `restart` | Control sing-box |
| `sing-man core logs` | Read sing-box logs |
| `sing-man status` | Show WebUI, worker and startup status |
| `sing-man override on` or `off` | Toggle configuration overrides while the WebUI is enabled |
| `sing-man override ports all` or `config` | Switch the port range for a supported configuration |
| `sing-man override log LEVEL` | Set the sing-box log level, or use `default` to retain the configured level |

For private HTTPS subscriptions, authorize the hostname in `/etc/sing-man/subscription-hosts` and add its CA to `/etc/sing-man/subscription-ca.crt` if needed.

## Update, recover and uninstall

- Update the application and kernel in **Settings → Application** or in the corresponding CLI menus. Turn on each product's preview setting to include its prereleases. To install a specific newer signed application release over SSH, run `sing-man update app VERSION` and check `sing-man update-status app`.
- For SSH recovery, run `sing-man recover-app` to check an interrupted update. Reinstall a verified local package with `sh install-sing-man.sh install --file PACKAGE` if needed.
- Run `sh install-sing-man.sh uninstall` or `sing-man uninstall` to remove Sing Man and clear its settings, WebUI credentials, caches and recovery files. Use the separate kernel management command to remove the system sing-box package. Application updates preserve settings.
- Before an OpenWrt firmware upgrade, use `sysupgrade -l` to check the saved paths. Reinstall Sing Man after reboot and verify the sing-box package and configuration before starting it.
