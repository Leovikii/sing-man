# Changelog

## 0.1.0-alpha.7

- Add menu-driven OpenWrt root expansion and resume kernel installation after a reboot.
- Unify sing-box downloads and proxy selection across Windows, Debian and OpenWrt, with verified packages and rollback.
- Keep the Windows installer small by downloading WebView2 only when needed. Prepare script dependencies on demand.
- Make public WebUI access opt-in during setup and support the IPv6 wildcard listener.
- Reduce background polling and prevent stale requests from overwriting current state.

## 0.1.0-alpha.6

- Adds version numbers to the Windows, Debian and OpenWrt installer filenames.
- Upgrade from Alpha 5 by installing Alpha 6 once. On Debian and OpenWrt, download the latest WebUI installer and run `sh install-sing-man.sh install --version 0.1.0-alpha.6`.

## 0.1.0-alpha.5

- Publishes only the Windows, Debian and OpenWrt installers. Update metadata and standalone scripts are available from the repository.
- Runs OpenWrt kernel management directly in the server application.
- Upgrade from Alpha 4 by manually installing Alpha 5 once. On Debian and OpenWrt, download the current installer from the repository and run `sh install-sing-man.sh install --version 0.1.0-alpha.5`.

## 0.1.0-alpha.4

- Adds an interactive server installer with stable and preview channels and signed self-updates.
- Adds the same Sing Man service commands on Debian and OpenWrt, with command-line help.
- Simplifies the standalone Bash menu, removes system upgrades and restores signed self-updates.
- Speeds up Windows sing-box update checks, especially on the preview channel.

## 0.1.0-alpha.3

- Prompts for administrator approval before starting a Windows configuration that uses a Bridge outbound.
- Adds a shortcut to logs when sing-box fails to start or stops unexpectedly.

## 0.1.0-alpha.2

- Shows when the Dashboard is downloading and connects automatically when the panel is ready.
- Adds a signed one-command install for Debian and OpenWrt, with optional GitHub download acceleration and automatic installation of a missing sing-box core.
