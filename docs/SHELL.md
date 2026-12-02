# Standalone Bash toolkit

`sm.sh` manages sing-box, configuration updates and service startup on Debian and OpenWrt 25+ with APK. Debian also supports UFW and TCP tuning.

Run a [download command](../README.md#bash-toolkit) as root. On OpenWrt, first run `apk update && apk add bash curl ca-bundle`.

To build from source, check out a release or commit and run:

```sh
bash shell/build.sh
```

Run `sm.sh --version` to check the script version. Choose **更新脚本** in the menu to update. The default channel checks stable releases. Select the preview channel to include prereleases. The script verifies the release signature before replacing the installed copy. Run `sm.sh` again to start the updated version.
