#!/usr/bin/env bash
set -euo pipefail

source shell/src/lib/version.sh
version=$(cat VERSION)
version::is_valid "$version"

release_notes() {
    awk -v heading="## $version" '
        /^## / { if (found) exit; found = ($0 == heading); next }
        found && /^- / { print; written = 1 }
        END { if (!written) exit 1 }
    ' docs/CHANGELOG.md || { echo "Missing changelog bullets for $version" >&2; return 1; }
}

if [[ "$1" == notes ]]; then
    release_notes
    exit 0
fi

tag="v$version"
repo="repos/$GITHUB_REPOSITORY"
release_url="https://github.com/$GITHUB_REPOSITORY"
windows=sing-man-windows-x64-setup.exe
assets=("$windows" "$windows.sig")
for package in sing-man-openwrt-x86_64.apk sing-man-debian-amd64.deb sing-man-linux-x64.tar.gz install-sing-man.sh sm.sh; do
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
notes=$(release_notes)
prerelease=false
if version::is_prerelease "$version"; then prerelease=true; fi
latest=true
if "$prerelease"; then latest=false; fi

cd "$2"
printf '%s\n' "$notes" > release-notes.txt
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
