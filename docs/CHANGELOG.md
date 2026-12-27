# Changelog

## 0.1.2

- Track update failures when GitHub release metadata or packages are unreachable.
- Plan port conflict diagnostics for Windows, Debian and OpenWrt. Users manage conflicting processes themselves.

## 0.1.1

- Download only the target Linux application package. Allow in-place reinstallation after interrupted updates.
- Recognize compatible OpenWrt and Debian derivatives in the installer and CLI.
- Default new TUI profiles to remote configuration.
- Show the installer version at startup.

## 0.1.0

- Enable program updates after direct DEB and APK installation using the embedded release public key.
- Show the sing-box startup error on Windows and offer a retry when the dashboard cannot load after launch or tray restore.
- Clean up interrupted Windows updates and give kernel installation its own timeout after download.
- Preserve recovery data across OpenWrt firmware upgrades and restore private directory permissions on reinstall.
- Prevent uninstall during queued updates on Linux and only offer kernel removal for managed packages.
- Add close buttons to read-only terminal dialogs and fix profile selection and preview errors.
