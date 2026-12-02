#!/usr/bin/env bash
set -euo pipefail

source shell/src/lib/version.sh
version=$(cat VERSION)
version::is_valid "$version"
tag="v$version"
repo="repos/$GITHUB_REPOSITORY"
release_url="https://github.com/$GITHUB_REPOSITORY"
windows=sing-man-windows-x64-setup.exe
assets=("$windows" "$windows.sig")
for package in sing-man-openwrt-x86_64.apk sing-man-debian-amd64.deb sing-man-linux-x64.tar.gz; do
    assets+=("$package" "$package.manifest" "$package.manifest.sig")
done
assets+=(sing-box-openwrt-x86_64.manifest sing-box-openwrt-x86_64.manifest.sig latest.json release-notes.txt)
expected_assets=$(printf '%s\n' "${assets[@]}" SHA256SUMS | sort)

release_state() {
    local release status
    if git ls-remote --exit-code --refs origin "refs/tags/$tag" >/dev/null; then
        release=$(gh api "$repo/releases/tags/$tag") || return 1
        if ! jq -e --arg tag "$tag" '.tag_name == $tag and .draft == false' <<< "$release" >/dev/null ||
           [[ $(jq -r '.assets[].name' <<< "$release" | sort) != "$expected_assets" ]]; then
            echo "Existing tag $tag lacks a complete published release" >&2
            return 1
        fi
        printf 'published\n'
    else
        status=$?
        [[ "$status" == 2 ]] || return "$status"
        printf 'missing\n'
    fi
}

if [[ "$1" == plan ]]; then
    base=$2
    git cat-file -e "$base^{commit}"
    if git cat-file -e "$base:VERSION" 2>/dev/null; then
        previous=$(git show "$base:VERSION")
        version::ge "$version" "$previous"
        if [[ "$version" == "$previous" ]]; then
            echo 'publish=false' >> "$GITHUB_OUTPUT"
            exit 0
        fi
    fi
    state=$(release_state)
    if [[ "$state" == missing ]]; then
        echo 'publish=true' >> "$GITHUB_OUTPUT"
    else
        echo 'publish=false' >> "$GITHUB_OUTPUT"
    fi
    exit 0
fi
[[ "$1" == publish ]]

state=$(release_state)
if [[ "$state" == published ]]; then
    echo "$tag is already published."
    exit 0
fi

sha=$(git rev-parse HEAD)
[[ "$sha" == "$GITHUB_SHA" ]]
key_digest=$(sha256sum server/packaging/release.pub | cut -d ' ' -f1)
install_commands=$(sed -n '/^<!-- release-install-start -->$/,/^<!-- release-install-end -->$/{ /^<!-- release-install-/d; p; }' server/README.md)
[[ -n "$install_commands" ]]
prerelease=false
if version::is_prerelease "$version"; then prerelease=true; fi
latest=true
if "$prerelease"; then latest=false; fi

cd "$2"
{
    printf '## Sing Man %s\n\n' "$version"
    printf '%s\n\n' 'Windows x64, OpenWrt 25.12.6 x86_64 and Debian 13 amd64.'
    printf '%s\n\n' 'Windows includes a Tauri updater signature. Windows may show an unrecognized publisher.'
    printf '[SSH installer](%s/blob/%s/server/packaging/install-sing-man.sh) · [Server public key](%s/blob/%s/server/packaging/release.pub) · [Source](%s/tree/%s)\n\n' \
        "$release_url" "$tag" "$release_url" "$tag" "$release_url" "$tag"
    printf 'Server public key SHA-256: `%s`\n' "$key_digest"
    printf '\n%s\n' "$install_commands"
} > release-notes.txt
jq -n --arg version "$version" --arg url "$release_url/releases/download/$tag/$windows" \
    --rawfile signature "$windows.sig" \
    '{version: $version, platforms: {"windows-x86_64-nsis": {url: $url, signature: ($signature | rtrimstr("\n") | rtrimstr("\r"))}}}' \
    > latest.json
jq -e '.platforms["windows-x86_64-nsis"].signature | length > 0' latest.json >/dev/null
sha256sum "${assets[@]}" > SHA256SUMS
assets+=(SHA256SUMS)
sha256sum -c SHA256SUMS

drafts=$(gh api --paginate --slurp "$repo/releases?per_page=100" |
    jq --arg tag "$tag" '[.[][] | select(.tag_name == $tag and .draft)]')
case "$(jq 'length' <<< "$drafts")" in
    0)
        gh release create "$tag" --target "$sha" --draft --title "Sing Man $version" \
            --notes-file release-notes.txt --prerelease="$prerelease" --latest="$latest"
        ;;
    1)
        [[ "$(jq -r '.[0].target_commitish' <<< "$drafts")" == "$sha" ]] || {
            echo "Draft $tag belongs to a different commit" >&2
            exit 1
        }
        ;;
    *) echo "Multiple drafts found for $tag" >&2; exit 1 ;;
esac

gh release upload "$tag" "${assets[@]}" --clobber
draft=$(gh api --paginate --slurp "$repo/releases?per_page=100" |
    jq -e --arg tag "$tag" --arg sha "$sha" 'first(.[][] | select(.tag_name == $tag and .draft and .target_commitish == $sha))')
[[ "$(jq -r '.assets[].name' <<< "$draft" | sort)" == "$expected_assets" ]]
for asset in "${assets[@]}"; do
    digest=$(sha256sum "$asset" | cut -d ' ' -f1)
    size=$(stat -c %s "$asset")
    jq -e --arg name "$asset" --arg digest "sha256:$digest" --argjson size "$size" \
        'any(.assets[]; .name == $name and .state == "uploaded" and .digest == $digest and .size == $size)' \
        <<< "$draft" >/dev/null
done

# An external tag created while assets were uploading must not claim this draft.
[[ "$(release_state)" == missing ]]
gh release edit "$tag" --draft=false --notes-file release-notes.txt --prerelease="$prerelease" --latest="$latest"
[[ "$(git ls-remote --exit-code --refs origin "refs/tags/$tag" | cut -f1)" == "$sha" ]]
curl -fsSL --retry 4 --retry-all-errors "$release_url/releases/download/$tag/latest.json" | cmp - latest.json
