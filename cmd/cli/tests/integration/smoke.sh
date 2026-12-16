#!/usr/bin/env bash
set -euo pipefail

if [[ $# -lt 2 || $# -gt 4 ]]; then
    echo 'Usage: smoke.sh <http-origin> <expected-version> [OpenWrt|Debian] [username] < password' >&2
    exit 2
fi
origin="$1"
version="$2"
platform="${3:-OpenWrt}"
username="${4:-admin}"
umask 077
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT

http() {
    curl -fsS --max-time 20 -b "$scratch/session" \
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
identity=$(http "$origin/api/v1/identity")
jq -e --arg platform "$platform" '.platform == $platform and .authenticated == false' <<< "$identity"
anonymous=$(curl -sS --max-time 10 -o /dev/null -w '%{http_code}' "$origin/api/v1/snapshot")
[[ "$anonymous" == 401 ]]
anonymous=$(curl -sS --max-time 10 -o /dev/null -w '%{http_code}' "$origin/api/v1/configuration")
[[ "$anonymous" == 401 ]]
action=$(jq -r 'if .setupRequired then "setup" else "login" end' <<< "$identity")
jq -Rs --arg username "$username" '{username: $username, password: rtrimstr("\n")}' | http -c "$scratch/session" --data-binary @- "$origin/api/v1/$action" |
    jq -e '.authenticated == true'
http "$origin/api/v1/snapshot" |
    jq -e --arg version "$version" '.appVersion == $version and .inboundOverride == {enabled: false, editable: false}
        and .canManageProfiles and (.profiles | type == "array") and (has("source") or has("canRestoreConfiguration") | not)'
http "$origin/api/v1/configuration?profileId=../host" | jq -e '. == null'
http "$origin/api/v1/preferences" | jq -e 'has("themeMode") and has("language")'

foreign=$(curl -sS --max-time 10 -b "$scratch/session" -o /dev/null -w '%{http_code}' \
    -H 'Origin: https://other.invalid' -H 'Content-Type: application/json' \
    --data '{"kind":"retry"}' "$origin/api/v1/commands")
[[ "$foreign" == 403 ]]
