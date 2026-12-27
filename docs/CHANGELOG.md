# Changelog

## 0.1.2

- Accelerate signed application metadata and packages together. Respect manual Windows proxies and Linux proxy environment settings for official updates.
- Reuse the confirmed Windows release version and give the installer its own timeout. Share download verification and version ordering across updaters.
- Show the failed update stage, redact URLs and link to logs. Show repeated failures after clearing logs.
- Diagnose TCP listener conflicts on Windows, Debian and OpenWrt. Show process details when available.
- Keep profile drafts when switching sources, focus Discard on Escape and share the Windows connection mode selector across settings and controls. Keep Settings on Configuration after Later.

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
