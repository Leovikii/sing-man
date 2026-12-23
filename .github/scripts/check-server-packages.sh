#!/usr/bin/env bash
set -euo pipefail

output=$(realpath "$1")
sdk=$2
version=$(cat VERSION)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/apk" "$work/deb"
tar -xzf "$output/sing-man-linux-x64.tar.gz" -C "$work" sing-man VERSION
[[ "$(cat "$work/VERSION")" == "$version" ]]
[[ "$("$work/sing-man" version)" == "Sing Man $version" ]]
deb_version="$version"
if [[ "$version" == *-* ]]; then deb_version="${version%%-*}~${version#*-}"; fi
deb="sing-man-debian-amd64-$version.deb"
apk="sing-man-openwrt-x86_64-$version.apk"
[[ "$(dpkg-deb -f "$output/$deb" Package)" == sing-man ]]
[[ "$(dpkg-deb -f "$output/$deb" Architecture)" == amd64 ]]
[[ "$(dpkg-deb -f "$output/$deb" Version)" == "$deb_version" ]]
dpkg-deb -x "$output/$deb" "$work/deb"
"$sdk/staging_dir/host/bin/apk" extract --allow-untrusted --no-chown --destination "$work/apk" \
    "$output/$apk"
cmp "$work/sing-man" "$work/deb/usr/bin/sing-man"
cmp "$work/sing-man" "$work/apk/usr/bin/sing-man"
[[ -x "$work/apk/etc/init.d/sing-man-core" ]]
keep="$work/apk/lib/upgrade/keep.d/sing-man"
grep -Fxq /usr/lib/sing-man/state/device.json "$keep"
grep -Fxq /usr/lib/sing-man/state/core-origin.json "$keep"
[[ $(grep -c '^/usr/lib/sing-man/' "$keep") == 2 ]]
[[ -f "$work/deb/usr/lib/systemd/system/sing-man-core.service" ]]
[[ ! -e "$work/apk/usr/libexec/sing-man/openwrt-core-worker" ]]
[[ ! -e "$work/apk/usr/libexec/sing-man/sm.sh" ]]
for manifest in sing-man-openwrt-x86_64.apk sing-man-debian-amd64.deb sing-man-linux-x64.tar.gz; do
    read -r manifest_version arch name digest size extra < "$output/$manifest.manifest"
    case "$manifest" in
        *.apk) expected_arch=x86_64; asset=$apk ;;
        *.deb) expected_arch=amd64; asset=$deb ;;
        *) expected_arch=x64; asset=$manifest ;;
    esac
    [[ "$manifest_version" == "$version" && "$arch" == "$expected_arch" && "$name" == "$asset" && -z "$extra" ]]
    [[ "$size" == "$(stat -c %s "$output/$asset")" ]]
    printf '%s  %s\n' "$digest" "$output/$asset" | sha256sum -c
done
