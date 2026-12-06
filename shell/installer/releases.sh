RELEASE_REPO='https://github.com/Leovikii/sing-man/releases/download'
RELEASE_API='https://api.github.com/repos/Leovikii/sing-man/releases'
RELEASE_METADATA='https://raw.githubusercontent.com/Leovikii/sing-man/release-metadata/releases'

select_native_stable() {
    [ "$(jsonfilter -i "$tmp/releases.json" -e '@.draft')" = false ] || return 4
    [ "$(jsonfilter -i "$tmp/releases.json" -e '@.prerelease')" = false ] || return 4
    tag=$(jsonfilter -i "$tmp/releases.json" -e '@.tag_name') || return 1
    case "$tag" in v*) version=${tag#v} ;; *) return 4 ;; esac
    case "$version" in *-*) return 4 ;; esac
    valid_version "$version" || return 1
    jsonfilter -i "$tmp/releases.json" -e '@.assets[*].name' |
        grep -Fxq "${1%.*}-$version.${1##*.}" || return 4
}

native_version_key() {
    release_core=${1%%-*}
    remainder=${release_core#*.}
    stage=3 sequence=0
    case "$1" in
        *-alpha.*) stage=0 sequence=${1##*.} ;;
        *-beta.*) stage=1 sequence=${1##*.} ;;
        *-rc.*) stage=2 sequence=${1##*.} ;;
    esac
    # BusyBox sort does not apply independent numeric ordering to every key.
    for component in "${release_core%%.*}" "${remainder%%.*}" "${remainder##*.}" "$stage" "$sequence"; do
        printf '%08d%s' "${#component}" "$component"
    done
}

newest_native_release() {
    LC_ALL=C sort | tail -n 1
}

select_native_preview() {
    jsonfilter -i "$tmp/releases.json" -e '@[*]' > "$tmp/release-entries" || return 1
    : > "$tmp/release-versions"
    if [ -n "$2" ]; then
        valid_version "$2" || return 1
        printf '%s %s\n' "$(native_version_key "$2")" "$2" >> "$tmp/release-versions"
    fi
    while IFS= read -r entry; do
        printf '%s\n' "$entry" > "$tmp/release-entry.json"
        [ "$(jsonfilter -i "$tmp/release-entry.json" -e '@.draft')" = false ] || continue
        tag=$(jsonfilter -i "$tmp/release-entry.json" -e '@.tag_name') || continue
        case "$tag" in v*) candidate=${tag#v} ;; *) continue ;; esac
        valid_version "$candidate" || continue
        jsonfilter -i "$tmp/release-entry.json" -e '@.assets[*].name' |
            grep -Fxq "${1%.*}-$candidate.${1##*.}" || continue
        printf '%s %s\n' "$(native_version_key "$candidate")" "$candidate" >> "$tmp/release-versions"
    done < "$tmp/release-entries"
    version=$(newest_native_release < "$tmp/release-versions")
    version=${version##* }
    [ -n "$version" ] && [ "$version" != "$2" ] || return 4
}

select_version() {
    endpoint="$RELEASE_API/latest"
    [ "$channel" = stable ] || endpoint="$RELEASE_API?per_page=20"
    github_download "$endpoint" "$tmp/releases.json" 12 2097152 || return "$?"
    [ -s "$tmp/releases.json" ] || return 1
    if [ "$platform" = openwrt ] && command -v jsonfilter >/dev/null; then
        if [ "$channel" = stable ]; then
            select_native_stable "$1" || return "$?"
            if [ -n "$2" ]; then
                valid_version "$2" || return 1
                latest=$(printf '%s %s\n' "$(native_version_key "$version")" "$version" "$(native_version_key "$2")" "$2" | newest_native_release)
                [ "${latest##* }" != "$2" ] || return 4
            fi
        else
            select_native_preview "$1" "$2"
        fi
        return
    fi
    if ! version=$(jq -r --arg stem "${1%.*}" --arg ext "${1##*.}" --arg installed "$2" --arg channel "$channel" "$version_order"'
        (if type == "array" then . elif type == "object" and has("tag_name") then [.] else error("invalid release response") end)
        | map(select(.draft == false and ($channel != "stable" or .prerelease == false))
            | (.tag_name | select(startswith("v")) | ltrimstr("v")) as $version
            | select(($channel != "stable" or ($version | contains("-") | not))
                and any(.assets[]; .name == ($stem + "-" + $version + "." + $ext)))
            | {version: $version, order: ($version | order)}
            | select($installed == "" or .order > ($installed | order)))
        | max_by(.order) | .version // empty
    ' "$tmp/releases.json"); then return 1; fi
    [ -n "$version" ] || return 4
    valid_version "$version"
}
