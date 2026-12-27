#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
bash "$root/shell/build.sh" "$work"
installer="$work/install-sing-man.sh"
installer_version=$(<"$root/shell/installer/VERSION")
[[ "$(sh "$installer" --version)" == "$installer_version" ]]
banner="Sing Man Installer $installer_version"
[[ "$(sh "$installer" --help)" == "$banner"$'\n'* ]]
if grep -Fq '/etc/sing-man/release.pub' "$installer"; then
    echo 'Installer still depends on a persistent release key' >&2
    exit 1
fi
if command -v shellcheck >/dev/null; then shellcheck -S warning "$installer"; fi

source "$root/shell/common/release.sh"
source "$root/shell/installer/releases.sh"
allow_install_version 0.1.0-rc.1 0.1.0-rc.1
allow_install_version 0.1.0-rc.1 0.1.0-beta.12
for older in 0.1.0-beta.12 0.1.0-rc.9 0.0.99; do
    if allow_install_version "$older" 0.1.0-rc.10; then exit 1; fi
done
if allow_install_version 0.1.0-rc.10 0.1.0; then exit 1; fi

fixture="$work/version-test"
mkdir -p "$fixture/shell/"{common,installer}
cp "$root/shell/build.sh" "$fixture/shell/"
cp "$root/shell/common/release.sh" "$fixture/shell/common/"
for invalid in 00.1.0 0.01.0 0.1.00 0.1.0-beta.01 1.0.0-test.1 1.2.3+build 65536.0.0 0.1.0-rc.65536 $'0.1.0\ninvalid'; do
    if valid_version "$invalid"; then exit 1; fi
    printf '%s\n' "$invalid" > "$fixture/shell/installer/VERSION"
    if bash "$fixture/shell/build.sh" "$fixture/output" || [[ -e "$fixture/output" ]]; then
        printf 'Build accepted invalid version %q\n' "$invalid" >&2
        exit 1
    fi
done

endpoint=$(sed -n "s/^DEFAULT_MIRROR='\([^']*\)'$/\1/p" "$installer")
[[ -n "$endpoint" ]]
grep -F "const relay = \"$endpoint/\"" "$root/internal/configuration/settings.go" >/dev/null
if grep -Eq -- '(^[[:space:]]*--mirror|openwrt_expand|--connection|(^|[[:space:]])sm[.]sh)' "$installer"; then
    echo 'The installer contains an obsolete installation path.' >&2
    exit 1
fi

openssl genpkey -algorithm ED25519 -out "$work/review.pem"
openssl pkey -in "$work/review.pem" -pubout -out "$work/release.pub"
(
    mkdir "$work/bin"
    export INSTALLER="$work/test.sh" REQUESTS="$work/requests" RELEASES="$work/releases.json"
    sed -e "s|/etc/os-release|$work/os-release|g" -e "s|/etc/openwrt_release|$work/openwrt_release|g" \
        -e "s|/usr/bin/apk /bin/ubus /sbin/uci /sbin/procd|$work/bin/apk $work/bin/ubus $work/bin/uci $work/bin/procd|" "$installer" > "$INSTALLER"
    export PATH="$work/bin:$PATH"
    printf '#!/bin/sh\necho 0\n' > "$work/bin/id"
    touch "$work/bin/"{ubus,uci,procd}
    echo ID=openwrt > "$work/os-release"
    cat > "$work/bin/apk" <<'EOF'
#!/bin/sh
[ "$*" = --print-arch ] || exit 1
echo "${FIXTURE_ARCH:-x86_64}"
EOF
    cat > "$work/bin/curl" <<'EOF'
#!/bin/sh
while [ "$#" -gt 1 ]; do
    if [ "$1" = -o ]; then shift; target=$1; fi
    shift
done
printf '%s\n' "$1" >> "$REQUESTS"
if [ -n "${SIGNED_DIR:-}" ] && [ -f "$SIGNED_DIR/${1##*/}" ]; then
    cp "$SIGNED_DIR/${1##*/}" "$target"
    printf 200
    exit 0
fi
case "$1" in
    *'/releases?per_page=20') cp "$RELEASES" "$target"; printf 200 ;;
    *) printf '%s' "${FIXTURE_HTTP:-404}"; exit 22 ;;
esac
EOF
    chmod +x "$work/bin/"*
    cat > "$RELEASES" <<'EOF'
[
    {"draft":false,"prerelease":true,"tag_name":"v0.1.0-beta.2","assets":[{"name":"sing-man-openwrt-x86_64-0.1.0-beta.2.apk"}]},
    {"draft":false,"prerelease":false,"tag_name":"v0.1.0","assets":[{"name":"sing-man-openwrt-x86_64-0.1.0.apk"}]}
]
EOF
    log="$work/installer.log"
    check_failure() {
        : > "$REQUESTS"
        if "$@" > "$log" 2>&1; then
            echo 'Mocked download unexpectedly completed installation.' >&2
            exit 1
        fi
    }
    check_no_acceleration_hint() {
        if grep -F 'Disable download acceleration' "$log"; then exit 1; fi
    }
    api='https://api.github.com/repos/Leovikii/sing-man/releases'
    check_failure sh "$INSTALLER" </dev/null
    grep -F 'Specify install or uninstall.' "$log"
    printf '0\n' | script -qefc 'sh "$INSTALLER"' /dev/null > "$log"
    grep -Fq "$banner" "$log"
    [[ ! -s "$REQUESTS" ]]
    check_failure sh "$INSTALLER" install --version 0.1.0-rc.2 --direct
    grep -Fxq "$banner" "$log"
    grep -F '/releases/v0.1.0-rc.2/sing-man-openwrt-x86_64.apk.manifest' "$REQUESTS"
    check_failure sh "$INSTALLER" install
    [[ $(cat "$REQUESTS") == "$api/latest" ]]
    grep -F 'No eligible stable release found.' "$log"
    check_no_acceleration_hint

    check_failure sh "$INSTALLER" install --accelerate
    [[ $(cat "$REQUESTS") == "$api/latest" ]]
    check_no_acceleration_hint

    export FIXTURE_HTTP=403
    check_failure sh "$INSTALLER" install --accelerate
    check_no_acceleration_hint
    (
        export SIGNED_DIR="$work"
        manifest=sing-man-openwrt-x86_64.apk.manifest
        name=sing-man-openwrt-x86_64-0.1.0.apk
        printf '0.1.0 x86_64 %s %064d 1\n' "$name" 0 > "$work/$manifest"
        openssl pkeyutl -sign -inkey "$work/review.pem" -rawin -in "$work/$manifest" -out "$work/$manifest.ed25519"
        sed "/BEGIN PUBLIC KEY/{n;s|.*|$(sed -n '2p' "$work/release.pub")|;}" "$INSTALLER" > "$work/signed.sh"
        metadata="https://raw.githubusercontent.com/Leovikii/sing-man/release-metadata/releases/v0.1.0/$manifest"
        package="https://github.com/Leovikii/sing-man/releases/download/v0.1.0/$name"
        check_failure sh "$work/signed.sh" install --version 0.1.0
        diff -u <(printf '%s\n' "$endpoint/$metadata" "$endpoint/$metadata.ed25519" "$endpoint/$package") "$REQUESTS"
        grep -F 'Disable download acceleration' "$log"
        check_failure sh "$work/signed.sh" install --version 0.1.0 --direct
        diff -u <(printf '%s\n' "$metadata" "$metadata.ed25519" "$package") "$REQUESTS"
        check_no_acceleration_hint
    )
    check_failure sh "$INSTALLER" install --accelerate --direct
    [[ ! -s "$REQUESTS" ]]
    grep -F 'Choose either' "$log"
    for opts in 'install --preview --version 0.1.0' 'install --file local.apk --direct' 'uninstall --preview' 'install --manifest missing' 'install --file --preview'; do
        read -r -a args <<< "$opts"
        check_failure sh "$INSTALLER" "${args[@]}"
        [[ ! -s "$REQUESTS" ]]
    done
    check_no_acceleration_hint
    unset FIXTURE_HTTP

    check_failure sh "$INSTALLER" install --preview
    [[ $(head -n 1 "$REQUESTS") == "$api?per_page=20" ]]
    grep -F '/releases/v0.1.0/sing-man-openwrt-x86_64.apk.manifest' "$REQUESTS"
    sed -i 's/0\.1\.0-beta\.2/0.1.1-beta.2/g' "$RELEASES"
    check_failure sh "$INSTALLER" install --preview --accelerate
    [[ $(head -n 1 "$REQUESTS") == "$api?per_page=20" ]]
    grep -Fx "$endpoint/https://raw.githubusercontent.com/Leovikii/sing-man/release-metadata/releases/v0.1.1-beta.2/sing-man-openwrt-x86_64.apk.manifest" "$REQUESTS"

    : > "$REQUESTS"
    if printf '1\n\n' | script -qefc 'sh "$INSTALLER"' /dev/null > "$log" 2>&1; then
        echo 'Mocked interactive download unexpectedly completed installation.' >&2
        exit 1
    fi
    grep -F '2. Install preview' "$log"
    grep -F '3. Uninstall' "$log"
    grep -F '0. Exit' "$log"
    grep -F 'Enable download acceleration? [Y/n]' "$log"
    [[ $(cat "$REQUESTS") == "$api/latest" ]]

    echo ID=immortalwrt > "$work/os-release"
    touch "$work/openwrt_release"
    check_failure sh "$INSTALLER" install --version 0.1.0
    grep -Fq 'sing-man-openwrt-x86_64.apk.manifest' "$REQUESTS"
    rm "$work/openwrt_release"
    echo 'ID_LIKE="openwrt"' >> "$work/os-release"
    check_failure sh "$INSTALLER" install --version 0.1.0
    grep -Fq 'sing-man-openwrt-x86_64.apk.manifest' "$REQUESTS"
    chmod -x "$work/bin/apk"
    check_failure sh "$INSTALLER" install
    grep -Fq 'Required OpenWrt command unavailable' "$log"
    chmod +x "$work/bin/apk"
    FIXTURE_ARCH=aarch64 check_failure sh "$INSTALLER" install
    grep -Fq 'No Sing Man package for openwrt (aarch64)' "$log"
    printf 'ID=alpine\nID_LIKE=notdebian\n' > "$work/os-release"
    check_failure sh "$INSTALLER" install
    grep -Fq 'requires an OpenWrt or Debian' "$log"
    (
        echo ID=debian > "$work/os-release"
        printf '#!/bin/sh\n[ "$*" = --print-architecture ] || exit 1\necho amd64\n' > "$work/bin/dpkg"
        chmod +x "$work/bin/dpkg"
        sed "s|/run/systemd/system|$work/no-systemd|g" "$INSTALLER" > "$work/debian.sh"
        check_failure sh "$work/debian.sh" install
        grep -Fq 'requires a running systemd' "$log"
        sed "s|/run/systemd/system|$work|g" "$INSTALLER" > "$work/debian.sh"
        sed -i 's/openwrt-x86_64/debian-amd64/g;s/\.apk"/.deb"/g' "$RELEASES"
        check_failure sh "$work/debian.sh" install --direct
        [[ $(cat "$REQUESTS") == "$api/latest" ]]
        check_failure sh "$work/debian.sh" install --version 0.1.0-rc.2
        grep -F '/releases/v0.1.0-rc.2/sing-man-debian-amd64.deb.manifest' "$REQUESTS"
        check_failure sh "$work/debian.sh" install --preview --accelerate
        grep -Fx "$endpoint/https://raw.githubusercontent.com/Leovikii/sing-man/release-metadata/releases/v0.1.1-beta.2/sing-man-debian-amd64.deb.manifest" "$REQUESTS"
        for distro in ID=ubuntu $'ID=linuxmint\nID_LIKE="ubuntu debian"'; do
            printf '%s\n' "$distro" > "$work/os-release"
            check_failure sh "$work/debian.sh" install --version 0.1.0
            grep -Fq 'sing-man-debian-amd64.deb.manifest' "$REQUESTS"
        done
    )
    echo ID=openwrt > "$work/os-release"

    printf '#!/bin/sh\necho header\necho disk 20 19 1\n' > "$work/bin/df"
    chmod +x "$work/bin/df"
    check_failure sh "$INSTALLER" install
    grep -F '1 KiB available.' "$log"
    [[ ! -s "$REQUESTS" ]]

    # Redirect the fallback checks to an isolated device tree.
    mkdir "$work/state"
    sed -e "s|/usr/bin/sing-man|$work/bin/sing-man|g" -e "s|/usr/lib/sing-man/state|$work/state|g" \
        -e "s|/etc/init.d/|$work/|g" -e "s|/etc/sing-man|$work/etc|g" -e "s|/var/run/sing-man|$work/run|g" \
        -e "s|/var/lock/sm-manager.lock|$work/lock|g" "$INSTALLER" > "$work/isolate.sh"
    printf '#!/bin/sh\necho "$@"\nexit 17\n' > "$work/bin/sing-man"
    chmod +x "$work/bin/sing-man"
    result=0
    sh "$work/isolate.sh" uninstall </dev/null > "$log" 2>&1 || result=$?
    [[ $result == 17 ]]
    grep -Fx 'app uninstall' "$log"
    rm "$work/bin/sing-man"
    touch "$work/state/core-origin.json"
    check_failure sh "$work/isolate.sh" uninstall </dev/null
    grep -F 'restore the original sing-box configuration' "$log"
    rm "$work/state/core-origin.json"
    rmdir "$work/state"
    sh "$work/isolate.sh" uninstall </dev/null

    # Exercise the signed offline repair path without touching the host package database.
    mkdir "$work/state"
    rm "$work/bin/df"
    sed -i -e "s|mkdir -p /var/lock|mkdir -p $work/state|" \
        -e "/BEGIN PUBLIC KEY/{n;s|.*|$(sed -n '2p' "$work/release.pub")|;}" "$work/isolate.sh"
    cat > "$work/bin/apk" <<'EOF'
#!/bin/sh
case "$*" in
    --print-arch) echo x86_64 ;;
    "--no-network list --installed --manifest sing-man") echo "sing-man $INSTALLED" ;;
    "info --exists ca-bundle") exit 1 ;;
    "add --allow-untrusted --force-reinstall "*) cp "$FIXED" "$BROKEN" ;;
    *) exit 1 ;;
esac
EOF
    export FIXED="$work/fixed" BROKEN="$work/bin/sing-man" INSTALLED=0.1.1-r0
    printf '#!/bin/sh\nexit 1\n' > "$BROKEN"
    printf '#!/bin/sh\necho "Sing Man 0.1.1"\n' > "$FIXED"
    chmod +x "$BROKEN"
    file="$work/sing-man-openwrt-x86_64-0.1.1.apk"
    printf package > "$file"
    printf '0.1.1 x86_64 %s %s 7\n' "${file##*/}" "$(sha256sum "$file" | cut -d' ' -f1)" > "$file.manifest"
    openssl pkeyutl -sign -inkey "$work/review.pem" -rawin -in "$file.manifest" -out "$file.manifest.ed25519"
    repair=(sh "$work/isolate.sh" install --file "$file")
    INSTALLED=0.1.2-r0 check_failure "${repair[@]}"
    grep -Fq 'attempted downgrade' "$log"
    touch "$work/state/core.pending"
    check_failure "${repair[@]}"
    grep -Fq 'operation is unfinished' "$log"
    rm "$work/state/core.pending"
    job="$work/state/update-app.json"
    printf '{"state":"updating","queuedAt":%s}\n' "$(date +%s)" > "$job"
    check_failure "${repair[@]}"
    grep -Fq 'still in progress' "$log"
    echo '{"state":"updating","queuedAt":1}' > "$job"
    "${repair[@]}" </dev/null
    [[ ! -e "$job" ]]
    cmp "$FIXED" "$BROKEN"
)

# Exercise the same detached signature contract used by both first-install hosts.
cd "$root"
RELEASE_SIGNING_PRIVATE_KEY="$(cat "$work/review.pem")" \
    go run ./cmd/sign -review-public-key "$work/release.pub" "$installer.manifest"
# shellcheck source=/dev/null
source shell/common/release.sh
verify_manifest "$installer.manifest" "$installer.manifest.ed25519" "$work/release.pub"
cp "$installer.manifest" "$work/altered.manifest"
printf x >> "$work/altered.manifest"
if verify_manifest "$work/altered.manifest" "$installer.manifest.ed25519" "$work/release.pub" 2>/dev/null; then
    echo 'Tampered installer manifest verified unexpectedly.' >&2
    exit 1
fi
