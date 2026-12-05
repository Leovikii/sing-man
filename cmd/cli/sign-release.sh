#!/usr/bin/env bash
set -euo pipefail

if [[ $# < 4 ]]; then
    echo 'Usage: bash cmd/cli/sign-release.sh <output-dir> <usign> <private-key> <public-key> [manifest ...]' >&2
    exit 2
fi

output=$1
usign=$2
private_key=$3
public_key=$4
shift 4
if [[ $# == 0 ]]; then
    set -- sing-man-openwrt-x86_64.apk.manifest sing-man-debian-amd64.deb.manifest sing-man-linux-x64.tar.gz.manifest
fi
for name in "$@"; do
    manifest="$output/$name"
    signature="$manifest.sig"
    "$usign" -S -s "$private_key" -m "$manifest" -x "$signature"
    "$usign" -V -q -p "$public_key" -m "$manifest" -x "$signature"
done
