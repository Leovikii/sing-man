# Shell downloads

Download the generated [WebUI installer](https://raw.githubusercontent.com/Leovikii/sing-man/main/shell/downloads/install-sing-man.sh) or [Bash toolkit](https://raw.githubusercontent.com/Leovikii/sing-man/main/shell/downloads/sm.sh). Run them as root.

## WebUI installer

Run `sh install-sing-man.sh` to open the menu. **Change update channel** selects stable or preview application packages. Use `sh install-sing-man.sh self-update` to update the installer itself. [Installation and recovery](../docs/SERVER.md#install)

For accelerated downloads, use an HTTPS relay that accepts the full GitHub URL as its path.

For unattended setup, pass `--bind 192.168.1.1:9443 --password-stdin` and provide the administrator password on standard input. For SSH administration and recovery, see the [server guide](../docs/SERVER.md).

## Bash toolkit

`sm.sh` manages sing-box, configuration updates and service startup on Debian and OpenWrt 25+ with APK. Debian also supports UFW and TCP tuning.

The toolkit runs independently. Sing Man application builds, packages and runtime operations must have no dependency on the toolkit or its sources. [Server boundary](../docs/SERVER_DEVELOPMENT.md#独立脚本边界)

On OpenWrt, first run `apk update && apk add bash curl ca-bundle`. Run `bash sm.sh` and choose **更新脚本** to update the toolkit.

Both scripts display their version with `--version` and verify the signed repository manifest before updating.

## Build and verify

```sh
bash shell/build.sh
bash shell/build.sh --check
bash shell/sign.sh /path/to/usign /path/to/release.sec
bash shell/sign.sh /path/to/usign --check
bash shell/tests/installer.sh /path/to/usign
bash shell/tests/regression.sh
bash shell/tests/openwrt.sh
bash shell/tests/autostart.sh
```

Update the relevant `src/VERSION` or `installer/VERSION` for a new script version. Commit the generated scripts, manifests and signatures in `shell/downloads/` in the same PR. The PR workflow reconstructs the files, checks the committed signatures, runs compatibility tests and uploads the files as the `shell-downloads` review artifact. Merging into `main` updates the download links and the self-update source.

`common/` contains the download, signature and replacement logic shared by the two standalone scripts. On a systemd host, run `sudo bash shell/tests/autostart.sh --systemd` to verify native startup.
