# Shared release selection, download and verification.
DEFAULT_MIRROR='https://gh-proxy.org'

die() { printf '%s\n' "$*" >&2; exit 1; }
download() {
    http_status=$(curl -fsL --max-redirs 5 --proto '=https' --proto-redir '=https' --connect-timeout 8 \
        --max-time "$3" --max-filesize "$4" -w '%{http_code}' -o "$2" -- "$1")
}

valid_version() {
    printf '%s\n' "$1" | grep -Eq '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(alpha|beta|rc)\.(0|[1-9][0-9]*))?$'
}

version_order='
        def decimal:
            select(length > 0 and (. == "0" or (startswith("0") | not))
                and (explode | all(.[]; . >= 48 and . <= 57))) | tonumber;
        def order:
            split("-") as $parts | select($parts | length <= 2)
            | ($parts[0] | split(".")) as $core | select($core | length == 3)
            | [$core[] | decimal] as $base | select($base | length == 3)
            | if ($parts | length) == 1 then $base + [3, 0]
              else ($parts[1] | split(".")) as $pre | select($pre | length == 2)
                | {alpha: 0, beta: 1, rc: 2}[$pre[0]] as $stage | select($stage != null)
                | ($pre[1] | decimal) as $number | $base + [$stage, $number]
              end;'

verify_manifest() {
    if [ "$platform" = openwrt ]; then
        usign -V -p "$tmp/release.pub" -m "$1" -x "$2"
        return
    fi
    sed -n '2p' "$tmp/release.pub" | base64 -d > "$tmp/key.raw" || return 1
    sed -n '2p' "$2" | base64 -d > "$tmp/sig.raw" || return 1
    [ "$(wc -c < "$tmp/key.raw")" -eq 42 ] && [ "$(wc -c < "$tmp/sig.raw")" -eq 74 ] || return 1
    [ "$(head -c 2 "$tmp/key.raw")" = Ed ] && cmp -s -n 10 "$tmp/key.raw" "$tmp/sig.raw" || return 1
    # SubjectPublicKeyInfo prefix for a 32-byte Ed25519 key.
    { printf '\060\052\060\005\006\003\053\145\160\003\041\000'; tail -c 32 "$tmp/key.raw"; } > "$tmp/key.der" || return 1
    tail -c 64 "$tmp/sig.raw" > "$tmp/signature" || return 1
    openssl pkeyutl -verify -pubin -keyform DER -inkey "$tmp/key.der" -rawin -in "$1" -sigfile "$tmp/signature" >/dev/null
}

read_manifest() {
    [ "$(awk 'END { print NR }' "$1")" = 1 ] || return 1
    read -r release target name digest size extra < "$1" || return 1
    [ -z "$extra" ] && [ "$target" = "$2" ] || return 1
    [ -z "$version" ] || [ "$release" = "$version" ] || return 1
    case "$size" in 0*|*[!0-9]*|'') return 1 ;; esac
    case "$digest" in *[!a-f0-9]*|'') return 1 ;; esac
    [ "${#digest}" = 64 ]
}

download_manifest() {
    manifest="$tmp/$1.manifest"
    signature="$manifest.sig"
    github_download "${2:-$base}/$1.manifest" "$manifest" 12 4096 &&
        github_download "${2:-$base}/$1.manifest.sig" "$signature" 12 4096
}

verify_package() {
    [ "$(wc -c < "$1" | tr -d ' ')" = "$size" ] || return 1
    actual=$(sha256sum "$1") || return 1
    [ "${actual%% *}" = "$digest" ]
}
