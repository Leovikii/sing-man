# Changelog

## 0.1.0

- Enable program updates after direct DEB and APK installation using the embedded release public key.
- Show the sing-box startup error on Windows and offer a retry when the dashboard cannot load after launch or tray restore.
- Clean up interrupted Windows updates and give kernel installation its own timeout after download.
- Preserve recovery data across OpenWrt firmware upgrades and restore private directory permissions on reinstall.
- Prevent uninstall during queued updates on Linux and only offer kernel removal for managed packages.
- Add close buttons to read-only terminal dialogs and fix profile selection and preview errors.
