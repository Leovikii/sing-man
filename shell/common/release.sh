# Shared release selection, download and verification.
DEFAULT_MIRROR='https://gh-proxy.org'
RELEASE_REPO='https://github.com/Leovikii/sing-man/releases/download'
RELEASE_API='https://api.github.com/repos/Leovikii/sing-man/releases'

die() { printf '%s\n' "$*" >&2; exit 1; }
download() {
    http_status=$(curl -fsL --proto '=https' --proto-redir '=https' --connect-timeout 8 \
        --max-time "${3:-180}" -w '%{http_code}' -o "$2" "$1")
}

validate_mirror() {
    printf '%s\n' "$mirror" | grep -Eq '^https://[A-Za-z0-9.-]+(:[0-9]+)?(/[A-Za-z0-9._~/-]*)?$'
}

choose_download() {
    printf 'Download from GitHub: [1] Direct, [2] HTTPS acceleration [%s]: ' "$1" >&2
    IFS= read -r choice || return 1
    case "${choice:-$1}" in
        1) mirror='' ;;
        2)
            printf 'Acceleration URL [%s]: ' "$DEFAULT_MIRROR" >&2
            IFS= read -r mirror || return 1
            mirror=${mirror:-$DEFAULT_MIRROR}
            validate_mirror || { printf '%s\n' 'Invalid HTTPS acceleration URL.' >&2; return 1; }
            ;;
        *) printf '%s\n' 'Select 1 or 2.' >&2; return 1 ;;
    esac
}

github_download() {
    if download "${mirror:+${mirror%/}/}$1" "$2" "${3:-180}"; then return 0; fi
    [ "${http_status:-}" != 404 ] || return 4
    printf 'Could not download %s (HTTP %s).\n' "${1##*/}" "${http_status:-000}" >&2
    [ -t 0 ] && [ -z "$password_stdin" ] || return 1
    next=2
    [ -z "$mirror" ] || next=1
    choose_download "$next" || return 1
    if download "${mirror:+${mirror%/}/}$1" "$2" "${3:-180}"; then return 0; fi
    [ "${http_status:-}" != 404 ] || return 4
    return 1
}

valid_version() {
    printf '%s\n' "$1" | grep -Eq '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(alpha|beta|rc)\.(0|[1-9][0-9]*))?$'
}

select_version() {
    endpoint="$RELEASE_API/latest"
    [ "$channel" = stable ] || endpoint="$RELEASE_API?per_page=20"
    github_download "$endpoint" "$tmp/releases.json" 12 || return "$?"
    [ -s "$tmp/releases.json" ] || return 1
    if ! version=$(jq -r --arg asset "$1" --arg installed "$2" --arg channel "$channel" '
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
              end;
        (if type == "array" then . elif type == "object" and has("tag_name") then [.] else error("invalid release response") end)
        | map(select(.draft == false and ($channel != "stable" or .prerelease == false)
            and any(.assets[]; .name == $asset))
            | .tag_name | select(startswith("v")) | ltrimstr("v")
            | select($channel != "stable" or (contains("-") | not))
            | . as $version | {version: $version, order: order}
            | select($installed == "" or .order > ($installed | order)))
        | max_by(.order) | .version // empty
    ' "$tmp/releases.json"); then return 1; fi
    [ -n "$version" ] || return 4
    valid_version "$version"
}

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
    read -r release target name digest size extra < "$1" || return 1
    [ -z "$extra" ] && [ "$target" = "$2" ] || return 1
    [ -z "$version" ] || [ "$release" = "$version" ] || return 1
    case "$size" in *[!0-9]*|'') return 1 ;; esac
    case "$digest" in *[!a-f0-9]*|'') return 1 ;; esac
    [ "${#digest}" = 64 ]
}

download_manifest() {
    manifest="$tmp/$1.manifest"
    signature="$manifest.sig"
    github_download "$base/$1.manifest" "$manifest" &&
        github_download "$base/$1.manifest.sig" "$signature"
}

verify_package() {
    [ "$(wc -c < "$1" | tr -d ' ')" = "$size" ] || return 1
    actual=$(sha256sum "$1") || return 1
    [ "${actual%% *}" = "$digest" ]
}

script_version() {
    sed -n -e "s/^INSTALLER_VERSION='\([^']*\)'$/\1/p" -e 's/^SCRIPT_VERSION="\([^"]*\)"$/\1/p' "$1"
}

stage_script_update() {
    download_manifest "$1" || die 'Could not download the script manifest.'
    verify_manifest "$manifest" "$signature" || die 'Invalid script signature.'
    read_manifest "$manifest" any && [ "$name" = "$1" ] || die 'Invalid script manifest.'
    github_download "$base/$1" "$tmp/script" || die 'Could not download the script.'
    verify_package "$tmp/script" && "$2" -n "$tmp/script" || die 'Invalid script download.'
    [ "$(script_version "$tmp/script")" = "$version" ] || die 'Script version does not match its manifest.'
}

replace_script() {
    [ -f "$1" ] && [ ! -L "$1" ] || die 'The installed script must be a regular file.'
    [ "$(script_version "$1")" = "$2" ] || die 'The script changed. Run it again.'
    replacement=$(mktemp "$1.update.XXXXXX") || die 'Could not stage the script replacement.'
    cp -- "$tmp/script" "$replacement" && chmod 0755 "$replacement" &&
        mv -f -- "$replacement" "$1" || die 'Could not replace the script.'
    replacement=''
}
