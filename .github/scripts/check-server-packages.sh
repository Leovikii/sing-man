#!/usr/bin/env bash
set -euo pipefail

output=$(realpath "$1")
sdk=$2
version=$(cat VERSION)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/apk" "$work/deb"
deb_version="$version"
if [[ "$version" == *-* ]]; then deb_version="${version%%-*}~${version#*-}"; fi
deb="sing-man-debian-amd64-$version.deb"
apk="sing-man-openwrt-x86_64-$version.apk"
[[ "$(dpkg-deb -f "$output/$deb" Package)" == sing-man ]]
[[ "$(dpkg-deb -f "$output/$deb" Architecture)" == amd64 ]]
[[ "$(dpkg-deb -f "$output/$deb" Version)" == "$deb_version" ]]
dpkg-deb -x "$output/$deb" "$work/deb"
apk_tool="$sdk/staging_dir/host/bin/apk"
"$apk_tool" adbdump --allow-untrusted "$output/$apk" > "$work/metadata"
apk_version=$(printf '%s' "$version" | sed -E 's/-(alpha|beta|rc)\./_\1/')-r0
awk -v expected="$apk_version" '
    /^info:$/ { info=1; next }
    /^[^ ]/ { info=0 }
    info && /^  name: / { name=$2 }
    info && /^  arch: / { arch=$2 }
    info && /^  version: / { version=$2 }
    END { exit !(name=="sing-man" && arch=="x86_64" && version==expected) }
' "$work/metadata" || { echo "Unexpected APK metadata (expected sing-man $apk_version x86_64)" >&2; exit 1; }
"$apk_tool" extract --allow-untrusted --no-chown --destination "$work/apk" \
    "$output/$apk"
cmp "$work/deb/usr/bin/sing-man" "$work/apk/usr/bin/sing-man"
[[ "$("$work/deb/usr/bin/sing-man" version)" == "Sing Man $version" ]]
[[ -x "$work/apk/etc/init.d/sing-man-core" ]]
keep="$work/apk/lib/upgrade/keep.d/sing-man"
grep -Fxq /usr/lib/sing-man/state/device.json "$keep"
grep -Fxq /usr/lib/sing-man/state/core-origin.json "$keep"
[[ $(grep -c '^/usr/lib/sing-man/' "$keep") == 2 ]]
[[ -f "$work/deb/usr/lib/systemd/system/sing-man-core.service" ]]
[[ ! -e "$work/apk/usr/libexec/sing-man/openwrt-core-worker" ]]
[[ ! -e "$work/apk/usr/libexec/sing-man/sm.sh" ]]
for manifest in sing-man-openwrt-x86_64.apk sing-man-debian-amd64.deb; do
    read -r manifest_version arch name digest size extra < "$output/$manifest.manifest"
    case "$manifest" in
        *.apk) expected_arch=x86_64; asset=$apk ;;
        *.deb) expected_arch=amd64; asset=$deb ;;
    esac
    [[ "$manifest_version" == "$version" && "$arch" == "$expected_arch" && "$name" == "$asset" && -z "$extra" ]]
    [[ "$size" == "$(stat -c %s "$output/$asset")" ]]
    printf '%s  %s\n' "$digest" "$output/$asset" | sha256sum -c
done
