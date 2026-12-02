#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 4 ]]; then
    echo 'Usage: bash server/sign-release.sh <output-dir> <usign> <private-key> <public-key>' >&2
    exit 2
fi

output=$1
usign=$2
private_key=$3
public_key=$4
for name in sing-man-openwrt-x86_64.apk.manifest sing-man-debian-amd64.deb.manifest sing-man-linux-x64.tar.gz.manifest sing-box-openwrt-x86_64.manifest install-sing-man.sh.manifest sm.sh.manifest; do
    manifest="$output/$name"
    signature="$manifest.sig"
    "$usign" -S -s "$private_key" -m "$manifest" -x "$signature"
    "$usign" -V -q -p "$public_key" -m "$manifest" -x "$signature"
done
