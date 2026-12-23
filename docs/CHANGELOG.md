# Changelog

## 0.1.0

- Enable program updates after direct DEB and APK installation using the embedded release public key.
- Show the sing-box startup error on Windows and offer a retry when the dashboard cannot load after launch or tray restore.
- Clean up interrupted Windows updates and give kernel installation its own timeout after download.
- Preserve recovery data across OpenWrt firmware upgrades and restore private directory permissions on reinstall.
- Prevent uninstall during queued updates on Linux and only offer kernel removal for managed packages.
- Add close buttons to read-only terminal dialogs and fix profile selection and preview errors.

## 0.1.0-rc.4

- Cancel application and kernel downloads before installation. Accelerate public package downloads by default.
- Leave Linux kernel installation and updates to the user.
- Require a configured kernel before starting, protect external files and retry delayed startup during updates.
- Use the sing-box default TUN MTU in new and regenerated node profiles on Windows and Linux. Local Windows tests saw intermittent upload resets with the default MTU. The cause is unconfirmed.
- Preserve built-in JSON formatting when importing remote nodes and reject ambiguous profile sources.

## 0.1.0-rc.3

- Restore Windows appearance settings and protect profile edits and local files.
- Reuse the Windows tray window and pause dashboard updates while hidden.
- Check for updates directly and use optional acceleration only for package downloads.
- Keep the WebUI off on first install on both OpenWrt and Debian.
- Use the signed installer to upgrade a withdrawn Linux build.

## 0.1.0-rc.2

- Keep WebUI sign-ins across restarts with a 90-day cookie that renews on active use in the final 30 days.
- Store profiles as separate JSON files and manage inactive profiles without switching.
- Import a local configuration, subscribe to a complete configuration or build one from subscription nodes.
- Use public HTTPS subscription endpoints trusted by your system. Private host exceptions and subscription CA files are no longer supported.
- Update SSH scripts to use the app, core, webui, config and override command groups. Run `sing-man --help` for options.

## 0.1.0 (withdrawn)

- Improve Windows smart startup and resume network monitoring after a connection change or wake.
- Fix control panel dismissal on startup and Escape, and restore access to profile dialogs.
- Report connection loss and failed operations more accurately.
- Recheck failed application updates and confirm changed versions before installation.
- Keep a successful Windows upgrade when backup cleanup is delayed.
- Retry busy startup operations on Debian and OpenWrt and restore startup settings if a change fails.
- Reduce repeated configuration processing, idle desktop refreshes and initial interface download size.

## 0.1.0-rc.1

- Update the Windows desktop host to Wails 3.1.0 and prevent accidental pinch zoom and overscroll.
- Keep interface labels and menus unselectable while preserving text selection in logs, configuration previews and release notes.
- Improve Windows installation rollback, remove temporary backups and clean up Start menu records on uninstall.
- Show Dashboard download failures promptly and keep release notes out of error logs.
- Recover interrupted updates automatically on Debian and OpenWrt. Remove manual recovery commands and prevent installer downgrades.
- Verify updates with Ed25519 signatures. Beta clients can use this release to switch to the new signing key.

## 0.1.0-beta.2

- Pause the Windows kernel during sleep or sustained network loss and reconnect when the network returns.
- Allow elevated Windows desktop launches and save UWP loopback changes directly from an elevated GUI.
- Download CLI packages directly by default and select the newest eligible version in preview mode.

## 0.1.0-beta.1

- Recover Windows automatic connections after startup without a network and after sleep.
- Reduce Windows background activity and show only Sing Man events in the app log. View sing-box logs in the Dashboard.
- Support more configuration layouts for inbound port overrides.
- Revoke Dashboard access on WebUI sign-out and improve the sign-in and initial password screens.
- Verify Windows update packages in the kernel service and improve kernel configuration rollback on Linux.
- Restore Dashboard loading on Windows and fix Chinese installer and uninstaller text.
- Reduce Dashboard proxy and polling overhead on Debian and OpenWrt.

## 0.1.0-alpha.10

- Run the Windows GUI as the desktop user and all sing-box modes in one demand-start kernel service.
- Install the Windows application and service under Program Files with one administrator authorization.
- Restore system proxy settings on session end, GUI failure, or the next application start.
- Add a keyboard- and mouse-friendly terminal UI for Debian and OpenWrt.
- Enable startup delay by default when turning on sing-box autostart on Linux.
- Keep the Linux WebUI dashboard origin stable across service restarts.
- Default to inbound and IPv6 overrides for new compatible Windows profiles.

## 0.1.0-alpha.9

- Create the WebUI administrator account on the first visit and optionally remember the device for 30 days.
- Refresh the WebUI sign-in form after credentials are reset over SSH.
- Isolate the dashboard from the WebUI and use one-time links for proxied panels.
- Harden session validation, login throttling, and subscription address checks.
- Protect Linux upgrades and run kernel removal as a background task.
- Fix Windows elevation handoff, installer upgrades, tray state, and proxy recovery.
- Improve update status, settings dialogs, and UWP loopback management.
- Show live kernel and application download progress, and remove the duplicate kernel download button.
- Clean up interrupted uninstall state and support OpenWrt startup without a named UCI section.

## 0.1.0-alpha.8

- Share the Go backend across the CLI and WebUI.
- Add the Wails Windows app with the shared UI, core management and signed installer updates.
- Initialize the WebUI from the CLI and generate its initial password.
- Simplify installation and enable GitHub download acceleration by default.
- Separate the control panel and settings in the shared toolbar.
- Wait for the dashboard to load or download after sing-box starts.
- Show current values in the CLI menus and let administrators reset the WebUI password.
- Use the shared notification for update failures and keep details in the logs.
- Keep the Windows mode selector steady while applying changes.
- Install to the default Windows directory and launch Sing Man automatically.
- Automatically manage an existing sing-box installation on Debian and OpenWrt.
- Clean up Sing Man data and services on uninstall.

## 0.1.0-alpha.7

- Add menu-driven OpenWrt root expansion and resume kernel installation after a reboot.
- Unify sing-box downloads and proxy selection across Windows, Debian and OpenWrt, with verified packages and rollback.
- Keep the Windows installer small by downloading WebView2 only when needed. Prepare script dependencies on demand.
- Default the WebUI to the IPv6 wildcard listener and offer loopback-only setup.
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
