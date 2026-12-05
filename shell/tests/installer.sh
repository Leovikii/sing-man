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
