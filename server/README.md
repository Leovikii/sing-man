# Sing Man for OpenWrt

The x86_64 test build targets OpenWrt 25.12.6. Sing Man serves the shared browser UI over HTTPS. Its management process and sing-box have independent lifecycle controls.

## Install

Copy the installer, APK, its `.manifest` and `.manifest.sig`, and the trusted release public key to the router. Run these commands over SSH as root.

```sh
sh install-openwrt.sh install --key release.pub
stty -echo
sing-man setup --bind 192.168.1.1:8443
# Enter a new password, press Enter, then press Ctrl-D.
stty echo
/etc/init.d/sing-man start
```

Use the router's management IP in the bind argument. Open the same address on port 8443 in a browser. Verify the generated certificate from `/etc/sing-man/https.crt` or provision a certificate and key for the chosen management name. For a forwarded lab port, add the browser hostname or IP with `--names` during initial setup.

Install sing-box from **Settings → Application → Kernel version**, or choose **Manage existing sing-box** to take over an installed package. Use **Add profile** in the service flyout or **Configuration** to save a named HTTPS subscription. The first profile added after core setup is applied automatically. If you added a profile before core setup, refresh it from the service flyout before starting the core. The generated runtime configuration preserves the original inbounds. The shared Dashboard uses the verified local API and its **Connect** button.

For a private HTTPS subscription, add the explicitly authorized hostname to `/etc/sing-man/subscription-hosts`. Add its CA to `/etc/sing-man/subscription-ca.crt` when it uses a private CA. These files are writable by root and are backed up with the management settings.

## Update, recover and uninstall

- **Application and kernel updates** are available in **Settings → Application**. An application update can briefly disconnect the browser. The status resumes after the service restarts. Test builds require a release source signed by the public key used at installation.
- **SSH recovery** uses `sh install-openwrt.sh update --file ./sing-man-openwrt-x86_64.apk` together with that package's signed manifest and the installed release key. The package can be a known-good older version. After an interrupted operation, `sing-man recover-app` checks the application recovery record.
- **Uninstall** with `sh install-openwrt.sh uninstall`. This keeps the core and the saved configuration and restores native startup control. Append `--purge` to delete Sing Man's settings and recovery files.
- **OpenWrt firmware upgrades** need separate handling. Keep settings and check `sysupgrade -l` before flashing. Remove the external `sing-man` and, if applicable, SagerNet `sing-box` from the LuCI image-build list. Reinstall Sing Man after reboot, then restore the expected sing-box source. Add any custom core configuration path outside `/etc/sing-box/` to `/etc/sysupgrade.conf`.

## Build and verify

From the repository root, install the pinned pnpm workspace dependencies on Linux. Use the SDK matching the target OpenWrt firmware and a private usign key kept outside the repository.

```sh
pnpm install --frozen-lockfile
bash server/build.sh output/openwrt-test /path/to/sdk 0.1.0-test.11 0.1.0-r11 /path/to/release.sec
go -C server vet ./...
```

The build creates the OpenWrt APK and Linux x64 archive from the same executable. The Linux archive provides the build and binary smoke-test path for future Debian support. To verify a running VM, use `server/tests/integration/smoke.sh` with the HTTPS origin, certificate, expected version, and password on standard input. [Service design](../docs/SERVER_DEVELOPMENT.md) · [Shared UI rules](../docs/UI_DESIGN.md)
