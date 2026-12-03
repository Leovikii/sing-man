RELEASE_REPO='https://github.com/Leovikii/sing-man/releases/download'
RELEASE_API='https://api.github.com/repos/Leovikii/sing-man/releases'
RELEASE_METADATA='https://raw.githubusercontent.com/Leovikii/sing-man/release-metadata/releases'

select_version() {
    endpoint="$RELEASE_API/latest"
    [ "$channel" = stable ] || endpoint="$RELEASE_API?per_page=20"
    github_download "$endpoint" "$tmp/releases.json" 12 || return "$?"
    [ -s "$tmp/releases.json" ] || return 1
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
