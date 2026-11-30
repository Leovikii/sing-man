#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 3 && $# != 5 ]]; then
    echo 'Usage: bash server/build.sh <output-dir> <OpenWrt-x86_64-SDK> [<app-version> <apk-version>] <usign-secret>' >&2
    exit 2
fi
root=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p "$1"
output=$(realpath "$1")
sdk=$(realpath "$2")
if [[ $# == 5 ]]; then
    version="$3"
    apk_version="$4"
    key=$(realpath "$5")
else
    version=$(cat "$root/server/VERSION")
    apk_version="${version/-alpha./_alpha}-r0"
    key=$(realpath "$3")
fi
deb_version="$version"
if [[ "$version" == *-* ]]; then deb_version="${version%%-*}~${version#*-}"; fi
apk="$sdk/staging_dir/host/bin/apk"
usign="$sdk/staging_dir/host/bin/usign"
fakeroot="$sdk/staging_dir/host/bin/fakeroot"
[[ -x "$apk" && -x "$usign" && -x "$fakeroot" && -f "$key" ]]
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]
[[ "$apk_version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(_alpha[0-9]+)?-r[0-9]+$ ]]

staging=$(mktemp -d)
trap 'rm -rf "$staging"' EXIT
cd "$root"
pnpm --filter sing-man-server build
cp ui/preferences.defaults.json server/assets/dist/
go -C server test ./...
GOOS=linux GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0 go -C server build \
    -trimpath -ldflags="-s -w -X main.version=$version" -o "$staging/sing-man" ./cmd/sing-man
bash shell/build.sh

pack="$root/server/packaging/openwrt"
install -D -m 0755 "$staging/sing-man" "$staging/apk/usr/bin/sing-man"
install -D -m 0755 "$root/shell/sm.sh" "$staging/apk/usr/libexec/sing-man/sm.sh"
for service in sing-man sing-man-worker sing-man-core-boot; do
    install -D -m 0755 "$pack/$service.init" "$staging/apk/etc/init.d/$service"
done
install -D -m 0644 "$pack/keep.conf" "$staging/apk/lib/upgrade/keep.d/sing-man"
install -D -m 0644 LICENSE "$staging/apk/usr/share/licenses/sing-man/LICENSE"
mkdir -p "$staging/apk/lib/apk/packages"
printf '%s\n' 'sing-man:sing-man' > "$staging/apk/lib/apk/packages/sing-man.rusers"
asset=sing-man-openwrt-x86_64.apk
"$fakeroot" -l "$sdk/staging_dir/host/lib/libfakeroot.so" -f "$sdk/staging_dir/host/bin/faked" -- \
    sh -c 'chown -R 0:0 "$1" && shift && exec "$@"' sh "$staging/apk" \
    "$apk" mkpkg --info "name:sing-man" --info "version:$apk_version" --info "arch:x86_64" \
    --info "description:Sing Man management server" --info "license:GPL-3.0-or-later" \
    --info "url:https://github.com/Leovikii/sing-man" --info "depends:bash curl ca-bundle jq flock coreutils-timeout" \
    --script "post-install:$pack/post-install.sh" --script "post-upgrade:$pack/post-install.sh" \
    --files "$staging/apk" --output "$output/$asset"
install -m 0755 "$root/server/packaging/install-sing-man.sh" "$output/install-sing-man.sh"
pack="$root/server/packaging/debian"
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
Depends: adduser, ca-certificates, systemd, gpg
Section: net
Priority: optional
Description: Sing Man management server
 HTTPS WebUI for managing sing-box.
EOF
dpkg-deb --root-owner-group --build "$staging/deb" "$output/sing-man-debian-amd64.deb"
install -m 0644 LICENSE "$staging/LICENSE"
printf '%s\n' "$version" > "$staging/VERSION"
tar -czf "$output/sing-man-linux-x64.tar.gz" -C "$staging" sing-man LICENSE VERSION
for asset in sing-man-openwrt-x86_64.apk sing-man-debian-amd64.deb sing-man-linux-x64.tar.gz; do
    arch=x86_64
    [[ "$asset" == *.deb ]] && arch=amd64
    [[ "$asset" == *.tar.gz ]] && arch=x64
    digest=$(sha256sum "$output/$asset")
    printf '%s %s %s %s %s\n' "$version" "$arch" "$asset" "${digest%% *}" \
        "$(stat -c %s "$output/$asset")" > "$output/$asset.manifest"
    "$usign" -S -s "$key" -m "$output/$asset.manifest" -x "$output/$asset.manifest.sig"
done
