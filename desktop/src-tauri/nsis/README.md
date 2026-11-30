# NSIS template

`installer.nsi` reuses the official Tauri bundler 2.9.4 template (MIT / Apache-2.0). Source: https://github.com/tauri-apps/tauri/blob/tauri-bundler-v2.9.4/crates/tauri-bundler/src/bundle/windows/nsis/installer.nsi

Installation defaults to the official passive flow with visible progress and launches the installed executable on success. The uninstaller remains interactive. Passive reinstalls bypass the maintenance radio controls and replace application files in place. The current-user default directory adds `Programs`, and the template checks the uninstall data checkbox by default. Uninstall requires a graceful exit so the core and proxy are cleaned up before data removal. Keep the upstream copyright and license headers when rebasing the template.

The upstream UpdateMode guard preserves data during updates. Interactive uninstall lets users uncheck data removal. Passive uninstall skips that checkbox and preserves app data. The template uses the configured product name for the Run entry and Windows Startup apps approval value it removes during uninstall. It leaves the shared WebView2 runtime and unrelated system settings in place.

Use `Sing Man` for the installer and shortcut display name and `sing-man.exe` for the executable. Test clean installs and updates between Sing Man releases here. The final WinBox transition release owns migration from WinBox and its tests. Its update URL points directly to the Windows update channel in this repository. [Migration plan](../../../DEVELOPMENT_PLAN.md#winbox-过渡发布)
