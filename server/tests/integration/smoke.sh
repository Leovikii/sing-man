#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 3 && $# != 4 ]]; then
    echo 'Usage: smoke.sh <https-origin> <trusted-certificate> <expected-version> [OpenWrt|Debian] < password' >&2
    exit 2
fi
origin="$1"
certificate="$2"
version="$3"
platform="${4:-OpenWrt}"
umask 077
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT

http() {
    curl -fsS --max-time 20 --cacert "$certificate" -b "$scratch/session" \
        -H "Origin: $origin" -H 'Content-Type: application/json' "$@"
}

for ((attempt = 1; attempt <= 10; attempt++)); do
    if http "$origin/api/v1/health" 2>/dev/null | jq -e --arg version "$version" '.version == $version'; then
        break
    fi
    sleep 1
done
((attempt <= 10))
http "$origin/" | grep -q '<title>Sing Man</title>'
http "$origin/api/v1/identity" | jq -e --arg platform "$platform" '.platform == $platform and .authenticated == false'
anonymous=$(curl -sS --max-time 10 --cacert "$certificate" -o /dev/null -w '%{http_code}' "$origin/api/v1/snapshot")
[[ "$anonymous" == 401 ]]
jq -Rs '{password: rtrimstr("\n")}' | http -c "$scratch/session" --data-binary @- "$origin/api/v1/login" |
    jq -e '.authenticated == true'
http "$origin/api/v1/snapshot" |
    jq -e --arg version "$version" '.appVersion == $version and .inboundOverride == {enabled: false, editable: false}
        and .canManageProfiles and (.profiles | type == "array") and (has("source") or has("canRestoreConfiguration") | not)'
http "$origin/api/v1/preferences" | jq -e 'has("themeMode") and has("language")'

foreign=$(curl -sS --max-time 10 --cacert "$certificate" -b "$scratch/session" -o /dev/null -w '%{http_code}' \
    -H 'Origin: https://other.invalid' -H 'Content-Type: application/json' \
    --data '{"kind":"retry"}' "$origin/api/v1/commands")
[[ "$foreign" == 403 ]]
