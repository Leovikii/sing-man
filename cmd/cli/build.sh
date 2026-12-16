#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 2 ]]; then
    echo 'Usage: bash cmd/cli/build.sh <output-dir> <OpenWrt-x86_64-SDK>' >&2
    exit 2
fi
root=$(cd "$(dirname "$0")/../.." && pwd)
mkdir -p "$1"
output=$(realpath "$1")
sdk=$(realpath "$2")
version=$(cat "$root/VERSION")
if [[ ! "$version" =~ ^([0-9]+\.[0-9]+\.[0-9]+)(-(alpha|beta|rc)\.([0-9]+))?$ ]]; then
    echo "Invalid package version: $version" >&2
    exit 1
fi
apk_version="${BASH_REMATCH[1]}-r0"
if [[ "$version" == *-* ]]; then
    apk_version="${BASH_REMATCH[1]}_${BASH_REMATCH[3]}${BASH_REMATCH[4]}-r0"
fi
deb_version="$version"
if [[ "$version" == *-* ]]; then deb_version="${version%%-*}~${version#*-}"; fi
apk="$sdk/staging_dir/host/bin/apk"
fakeroot="$sdk/staging_dir/host/bin/fakeroot"
[[ -x "$apk" && -x "$fakeroot" ]]

staging=$(mktemp -d)
trap 'rm -rf "$staging"' EXIT
cd "$root"
pnpm --filter sing-man-server build
node ui/compress.mjs cmd/cli/assets/dist/assets
cp ui/preferences.defaults.json cmd/cli/assets/dist/
GOOS=linux GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0 go build \
    -trimpath -ldflags="-s -w -X main.version=$version" -o "$staging/sing-man" ./cmd/cli

pack="$root/cmd/cli/packaging/openwrt"
install -D -m 0755 "$staging/sing-man" "$staging/apk/usr/bin/sing-man"
for service in sing-man sing-man-worker sing-man-core-boot sing-man-core; do
    install -D -m 0755 "$pack/$service.init" "$staging/apk/etc/init.d/$service"
done
install -D -m 0644 "$pack/keep.conf" "$staging/apk/lib/upgrade/keep.d/sing-man"
install -D -m 0644 LICENSE "$staging/apk/usr/share/licenses/sing-man/LICENSE"
mkdir -p "$staging/apk/lib/apk/packages"
printf '%s\n' 'sing-man:sing-man' > "$staging/apk/lib/apk/packages/sing-man.rusers"
asset="sing-man-openwrt-x86_64-$version.apk"
"$fakeroot" -l "$sdk/staging_dir/host/lib/libfakeroot.so" -f "$sdk/staging_dir/host/bin/faked" -- \
    sh -c 'chown -R 0:0 "$1" && shift && exec "$@"' sh "$staging/apk" \
    "$apk" mkpkg --info "name:sing-man" --info "version:$apk_version" --info "arch:x86_64" \
    --info "description:Sing Man management server" --info "license:GPL-3.0-or-later" \
    --info "url:https://github.com/Leovikii/sing-man" --info "depends:ca-bundle" \
    --script "post-install:$pack/post-install.sh" --script "post-upgrade:$pack/post-install.sh" \
    --script "pre-deinstall:$pack/pre-deinstall.sh" --script "post-deinstall:$pack/post-deinstall.sh" \
    --files "$staging/apk" --output "$output/$asset"
pack="$root/cmd/cli/packaging/debian"
install -D -m 0755 "$staging/sing-man" "$staging/deb/usr/bin/sing-man"
for unit in "$pack/"*.service; do
    install -D -m 0644 "$unit" "$staging/deb/usr/lib/systemd/system/$(basename "$unit")"
done
install -D -m 0644 LICENSE "$staging/deb/usr/share/doc/sing-man/copyright"
mkdir -p "$staging/deb/DEBIAN"
for script in postinst prerm postrm; do
    install -m 0755 "$pack/$script" "$staging/deb/DEBIAN/$script"
done
cat > "$staging/deb/DEBIAN/control" <<EOF
Package: sing-man
Version: $deb_version
Architecture: amd64
Maintainer: Sing Man contributors <sing-man@users.noreply.github.com>
Depends: adduser, ca-certificates, systemd
Section: net
Priority: optional
Description: Sing Man management server
 HTTP WebUI for managing sing-box.
EOF
dpkg-deb --root-owner-group --build "$staging/deb" "$output/sing-man-debian-amd64-$version.deb"
install -m 0644 LICENSE "$staging/LICENSE"
printf '%s\n' "$version" > "$staging/VERSION"
tar -czf "$output/sing-man-linux-x64.tar.gz" -C "$staging" sing-man LICENSE VERSION
for name in sing-man-openwrt-x86_64.apk sing-man-debian-amd64.deb sing-man-linux-x64.tar.gz; do
    case "$name" in
        *.apk) arch=x86_64; asset="${name%.apk}-$version.apk" ;;
        *.deb) arch=amd64; asset="${name%.deb}-$version.deb" ;;
        *) arch=x64; asset=$name ;;
    esac
    digest=$(sha256sum "$output/$asset")
    printf '%s %s %s %s %s\n' "$version" "$arch" "$asset" "${digest%% *}" \
        "$(stat -c %s "$output/$asset")" > "$output/$name.manifest"
done
