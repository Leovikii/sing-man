# Sing Man CLI and WebUI

The CLI targets Debian 13 amd64 and OpenWrt 25.12.6 x86_64. Run administrative commands as root over SSH.

## Install

Run `sh install-sing-man.sh` and choose **Install** for the latest eligible stable release or **Install preview** to include Alpha, Beta and RC releases. The preview option selects the newest eligible version across both channels. Use `sh install-sing-man.sh install --preview` without a terminal. Downloads connect directly to GitHub by default. To enable acceleration, answer yes at the prompt or pass `--accelerate`. The installer checks disk space, verifies the package and then starts Sing Man. [Installer and packages](../README.md#cli-and-webui)

To install a downloaded package, place the matching `.manifest` and `.manifest.ed25519` files beside it and run `sh install-sing-man.sh install --file PACKAGE`. [Packages](https://github.com/Leovikii/sing-man/releases) · [Signed metadata](https://github.com/Leovikii/sing-man/tree/release-metadata/releases)

The RC 1 installer needs OpenSSL 3 and installs it if missing. Use a trusted copy of the new script when upgrading from Beta after RC 1 has been superseded. The new installer accepts only the new release signature. An unrelated local release key stops installation.

The installer allows reinstalling the same version and rejects older versions, including signed local packages. Sing Man automatically rolls back interrupted transactions when it next acquires the device lock. Disabling the WebUI preserves externally modified sing-box configuration files.

The installation script invokes `sing-man` in an interactive terminal and `sing-man init` otherwise. After installing a package manually, run `sing-man` to initialize it. The first-run default enables the WebUI on OpenWrt and disables it on Debian.

## WebUI management

The WebUI serves HTTP on `[::]:9091` by default. Sing Man prints the management URL when it enables the WebUI. Open the URL on a trusted management network and create the administrator username and password. Until setup succeeds, any client that can reach the WebUI directly can submit the initial credentials. To choose a specific address, run `sing-man init --webui=true --bind 192.168.1.1:9091`.

The TUI **WebUI** tab shows the bind address, port and management URL. Use `sing-man passwd --username NAME` to change the account and password, or `sing-man passwd --reset` to restore browser setup. Both invalidate existing sessions. Automation can initialize credentials with `sing-man init --webui=true --username NAME --password-stdin`. A failed active listener change restores the previous bind.

The Dashboard uses a separate fixed port on the same address. By default it uses the management port plus one (`9092` for the default `9091`), or `65534` when management uses `65535`. If the port is unavailable, the management interface remains accessible and the service log reports the conflict. Set `panelPort` in `/etc/sing-man/host.json` to a free unprivileged port and restart the WebUI. Allow access to that port from the management network.

Run `sing-man` in an interactive terminal to open the TUI. Use the **Kernel**, **Configuration**, **WebUI** and **System** tabs to manage the device. In **System**, choose **Language** to follow the terminal locale or select Chinese or English. The WebUI reads the saved language preference on its next load. Run `sing-man -h` for the commands available to scripts and SSH sessions.

## Manage sing-box

Use `sing-man install-core` to install the current eligible sing-box package. Add `--preview` to include preview builds or `--direct` to download directly. Sing Man automatically manages an existing sing-box installation on Debian and OpenWrt. First-time initialization checks for a newer official package and upgrades in place after preflight checks. Use `sing-man config import FILE` to apply a local configuration. With the WebUI enabled, manage HTTPS subscriptions in **Configuration**. [Official sing-box releases](https://github.com/SagerNet/sing-box/releases)

Use `sing-man install-core --upgrade` to update or `sing-man uninstall-core` to remove a managed core and retain its configuration.

On Debian and OpenWrt, turning on sing-box startup enables a delay by default. While startup is enabled, the TUI **Kernel** tab and the WebUI let you turn the delay off independently. OpenWrt supports this for existing sing-box init scripts, including installations without a `sing-box.main` UCI section.

| Command | Action |
| --- | --- |
| `sing-man core start`, `stop` or `restart` | Control sing-box |
| `sing-man core logs` | Read sing-box logs |
| `sing-man core enable` or `disable` | Control sing-box startup at boot |
| `sing-man status` | Show WebUI, worker and startup status |
| `sing-man override on` or `off` | Toggle configuration overrides while the WebUI is enabled |
| `sing-man override ports all` or `config` | Switch the port range for a supported configuration |
| `sing-man override log LEVEL` | Set the sing-box log level, or use `default` to retain the configured level |

For private HTTPS subscriptions, authorize the hostname in `/etc/sing-man/subscription-hosts` and add its CA to `/etc/sing-man/subscription-ca.crt` if needed.

## Update and uninstall

- Update the application and kernel in the WebUI or from the TUI **System** and **Kernel** tabs. Turn on each product's preview setting to include its prereleases. To install a specific newer signed application release over SSH, run `sing-man update app VERSION` and check `sing-man update-status app`.
- An application update downloads both the installed and target releases before changing the system. Both must be available and signed. Temporary packages are removed after installation.
- Run `sh install-sing-man.sh uninstall` or `sing-man uninstall` to remove Sing Man and clear its settings, WebUI credentials and caches. An active maintenance operation must release its lock before uninstall can proceed. The system sing-box package has its own removal command.
- Before an OpenWrt firmware upgrade, use `sysupgrade -l` to check the saved paths. Reinstall Sing Man after reboot and verify the sing-box package and configuration before starting it.
