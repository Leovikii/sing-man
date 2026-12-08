#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
usign=$1
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
bash "$root/shell/build.sh" "$work"
installer="$work/install-sing-man.sh"
[[ "$(sh "$installer" --version)" == "$(<"$root/shell/installer/VERSION")" ]]
if command -v shellcheck >/dev/null; then shellcheck -S warning "$installer"; fi

fixture="$work/version-test"
mkdir -p "$fixture/shell/"{common,installer}
cp "$root/shell/build.sh" "$fixture/shell/"
cp "$root/shell/common/release.sh" "$fixture/shell/common/"
for invalid in 00.1.0 0.01.0 0.1.00 0.1.0-beta.01 $'0.1.0\ninvalid'; do
    printf '%s\n' "$invalid" > "$fixture/shell/installer/VERSION"
    if bash "$fixture/shell/build.sh" "$fixture/output" || [[ -e "$fixture/output" ]]; then
        printf 'Build accepted invalid version %q\n' "$invalid" >&2
        exit 1
    fi
done

endpoint=$(sed -n "s/^DEFAULT_MIRROR='\([^']*\)'$/\1/p" "$installer")
[[ -n "$endpoint" ]]
grep -F "const AccelerationEndpoint = \"$endpoint\"" "$root/internal/corefetch/release.go" >/dev/null
if grep -Eq -- '(^[[:space:]]*--mirror|openwrt_expand|--connection|(^|[[:space:]])sm[.]sh)' "$installer"; then
    echo 'The installer contains an obsolete installation path.' >&2
    exit 1
fi

(
    mkdir "$work/bin"
    REAL_SED=$(command -v sed)
    export REAL_SED INSTALLER="$installer" REQUESTS="$work/requests" RELEASES="$work/releases.json"
    export PATH="$work/bin:$PATH"
    printf '#!/bin/sh\necho 0\n' > "$work/bin/id"
    cat > "$work/bin/sed" <<'EOF'
#!/bin/sh
if [ "${3:-}" = /etc/os-release ]; then
    printf 'openwrt\n'
else
    exec "$REAL_SED" "$@"
fi
EOF
    cat > "$work/bin/apk" <<'EOF'
#!/bin/sh
[ "$*" = --print-arch ] || exit 1
echo x86_64
EOF
    printf '#!/bin/sh\nexit 1\n' > "$work/bin/usign"
    cat > "$work/bin/curl" <<'EOF'
#!/bin/sh
while [ "$#" -gt 1 ]; do
    if [ "$1" = -o ]; then shift; target=$1; fi
    shift
done
printf '%s\n' "$1" >> "$REQUESTS"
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
    check_failure sh "$INSTALLER" install
    [[ $(cat "$REQUESTS") == "$api/latest" ]]
    grep -F 'No eligible stable release found.' "$log"
    check_no_acceleration_hint

    check_failure sh "$INSTALLER" install --accelerate
    [[ $(cat "$REQUESTS") == "$endpoint/$api/latest" ]]
    check_no_acceleration_hint

    export FIXTURE_HTTP=403
    check_failure sh "$INSTALLER" install --accelerate
    grep -F 'Disable download acceleration' "$log"
    check_failure sh "$INSTALLER" install --accelerate --direct
    [[ $(cat "$REQUESTS") == "$api/latest" ]]
    check_no_acceleration_hint
    unset FIXTURE_HTTP

    check_failure sh "$INSTALLER" install --preview
    [[ $(head -n 1 "$REQUESTS") == "$api?per_page=20" ]]
    grep -F '/releases/v0.1.0/sing-man-openwrt-x86_64.apk.manifest' "$REQUESTS"
    sed -i 's/0\.1\.0-beta\.2/0.1.1-beta.2/g' "$RELEASES"
    check_failure sh "$INSTALLER" install --preview --accelerate
    [[ $(head -n 1 "$REQUESTS") == "$endpoint/$api?per_page=20" ]]
    grep -F "$endpoint/https://raw.githubusercontent.com/Leovikii/sing-man/release-metadata/releases/v0.1.1-beta.2/sing-man-openwrt-x86_64.apk.manifest" "$REQUESTS"

    : > "$REQUESTS"
    if printf '1\n\n' | script -qefc 'sh "$INSTALLER"' /dev/null > "$log" 2>&1; then
        echo 'Mocked interactive download unexpectedly completed installation.' >&2
        exit 1
    fi
    grep -F '2. Install preview' "$log"
    grep -F '3. Uninstall' "$log"
    grep -F 'Enable download acceleration? [y/N]' "$log"
    [[ $(cat "$REQUESTS") == "$api/latest" ]]
)

"$usign" -G -p "$work/review.pub" -s "$work/review.sec"
bash "$root/shell/sign.sh" "$work" "$usign" "$work/review.sec" "$work/review.pub"
cp "$installer.manifest" "$work/altered.manifest"
printf x >> "$work/altered.manifest"
if "$usign" -V -q -p "$work/review.pub" -m "$work/altered.manifest" -x "$installer.manifest.sig"; then
    echo 'Tampered installer manifest verified unexpectedly.' >&2
    exit 1
fi
