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
for asset in sing-man-openwrt-x86_64.apk sing-man-debian-amd64.deb sing-man-linux-x64.tar.gz; do
    manifest="$output/$asset.manifest"
    signature="$manifest.sig"
    "$usign" -S -s "$private_key" -m "$manifest" -x "$signature"
    "$usign" -V -q -p "$public_key" -m "$manifest" -x "$signature"
done
