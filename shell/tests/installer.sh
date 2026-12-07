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

"$usign" -G -p "$work/review.pub" -s "$work/review.sec"
bash "$root/shell/sign.sh" "$work" "$usign" "$work/review.sec" "$work/review.pub"
cp "$installer.manifest" "$work/altered.manifest"
printf x >> "$work/altered.manifest"
if "$usign" -V -q -p "$work/review.pub" -m "$work/altered.manifest" -x "$installer.manifest.sig"; then
    echo 'Tampered installer manifest verified unexpectedly.' >&2
    exit 1
fi
