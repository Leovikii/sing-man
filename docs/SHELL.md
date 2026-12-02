# Standalone Bash toolkit

`sm.sh` manages sing-box, configuration updates and service startup on Debian, Ubuntu and OpenWrt 25+ with APK. Debian and Ubuntu also offer system upgrades, UFW and TCP tuning.

Build from a checked-out release or commit.

```sh
bash shell/build.sh
```

Copy `shell/sm.sh` to the target and run `bash sm.sh` as root. On OpenWrt, first run `apk update && apk add bash curl ca-bundle`.

To update, rebuild, exit the running script and replace it as root with `install -m 0755 sm.sh /usr/local/bin/sm.sh` on Debian or Ubuntu, or `install -m 0755 sm.sh /usr/bin/sm.sh` on OpenWrt.
