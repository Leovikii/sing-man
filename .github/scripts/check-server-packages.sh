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
[[ "$(dpkg-deb -f "$output/sing-man-debian-amd64.deb" Package)" == sing-man ]]
[[ "$(dpkg-deb -f "$output/sing-man-debian-amd64.deb" Architecture)" == amd64 ]]
[[ "$(dpkg-deb -f "$output/sing-man-debian-amd64.deb" Version)" == "$deb_version" ]]
dpkg-deb -x "$output/sing-man-debian-amd64.deb" "$work/deb"
"$sdk/staging_dir/host/bin/apk" extract --allow-untrusted --no-chown --destination "$work/apk" \
    "$output/sing-man-openwrt-x86_64.apk"
cmp "$work/sing-man" "$work/deb/usr/bin/sing-man"
cmp "$work/sing-man" "$work/apk/usr/bin/sing-man"
bash -n "$work/apk/usr/libexec/sing-man/sm.sh"

[[ "$(sh "$output/install-sing-man.sh" --version)" == "$version" ]]
[[ "$(bash "$output/sm.sh" --version)" == "$version" ]]
cmp "$output/sm.sh" "$work/apk/usr/libexec/sing-man/sm.sh"
for asset in sing-man-openwrt-x86_64.apk sing-man-debian-amd64.deb sing-man-linux-x64.tar.gz install-sing-man.sh sm.sh; do
    read -r manifest_version arch name digest size extra < "$output/$asset.manifest"
    case "$asset" in
        *.apk) expected_arch=x86_64 ;;
        *.deb) expected_arch=amd64 ;;
        *.sh) expected_arch=any ;;
        *) expected_arch=x64 ;;
    esac
    [[ "$manifest_version" == "$version" && "$arch" == "$expected_arch" && "$name" == "$asset" && -z "$extra" ]]
    [[ "$size" == "$(stat -c %s "$output/$asset")" ]]
    printf '%s  %s\n' "$digest" "$output/$asset" | sha256sum -c
done
core_manifest=sing-box-openwrt-x86_64.manifest
read -r _ expected_core < "server/packaging/$core_manifest"
read -r core_release actual_core < "$output/$core_manifest"
[[ "$core_release" == "$version" && "$expected_core" == "$actual_core" ]]
