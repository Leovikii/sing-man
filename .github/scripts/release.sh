#!/usr/bin/env bash
set -euo pipefail

source shell/common/version.sh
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
checkout=$(git rev-parse --show-toplevel)
repo="repos/$GITHUB_REPOSITORY"
release_url="https://github.com/$GITHUB_REPOSITORY"
branch='release-metadata'
windows="sing-man-windows-x64-$version-setup.exe"
debian="sing-man-debian-amd64-$version.deb"
openwrt="sing-man-openwrt-x86_64-$version.apk"
assets=("$windows" "$debian" "$openwrt")
expected_assets=$(printf '%s\n' "${assets[@]}" | sort)
metadata=(latest.json)
for name in sing-man-debian-amd64.deb sing-man-openwrt-x86_64.apk; do
    metadata+=("$name.manifest" "$name.manifest.sig")
done

published_release() {
    gh api "$repo/releases/${1:-tags/$tag}" |
        jq -e --arg tag "$tag" 'select(.tag_name == $tag and .draft == false and .immutable == false)'
}

release_state() {
    local release status
    if git -C "$checkout" ls-remote --exit-code --refs origin "refs/tags/$tag" >/dev/null; then
        release=$(published_release) || return 1
        if [[ $(jq -r '.assets[].name' <<< "$release" | sort) != "$expected_assets" ]]; then
            echo "Existing tag $tag lacks a complete app release" >&2
            return 1
        fi
        printf 'published\n'
    else
        status=$?
        [[ "$status" == 2 ]] || return "$status"
        printf 'missing\n'
    fi
}

sha=$(git rev-parse HEAD)
if [[ "$1" == repair-plan ]]; then
    [[ "$2" == "$tag" ]]
    release_state >/dev/null
    printf 'publish=true\nsha=%s\n' "$sha" >> "$GITHUB_OUTPUT"
    exit 0
fi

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
        printf 'publish=true\nsha=%s\n' "$sha" >> "$GITHUB_OUTPUT"
    else
        echo 'publish=false' >> "$GITHUB_OUTPUT"
    fi
    exit 0
fi
[[ "$1" == publish && "$sha" == "$RELEASE_SHA" ]]
state=$(release_state)
if [[ -n "${REPAIR_TAG:-}" ]]; then
    [[ "$REPAIR_TAG" == "$tag" ]]
elif [[ "$state" == published ]]; then
    echo "$tag is already published."
    exit 0
fi

notes=$(release_notes)
prerelease=false
if version::is_prerelease "$version"; then prerelease=true; fi
latest=true
if "$prerelease"; then latest=false; fi

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
dest="$work/metadata"
folder="releases/$tag"
printf '%s\n' "$notes" > "$work/notes"
cd "$2"
jq -n --arg version "$version" --arg url "$release_url/releases/download/$tag/$windows" \
    --rawfile signature "$windows.sig" \
    '{version: $version, platforms: {"windows-x86_64-nsis": {url: $url, signature: ($signature | rtrimstr("\n") | rtrimstr("\r"))}}}' \
    > latest.json
jq -e '.platforms["windows-x86_64-nsis"].signature | length > 0' latest.json >/dev/null
sha256sum "${assets[@]}" "${metadata[@]}" > SHA256SUMS
sha256sum -c SHA256SUMS

verify_assets() {
    local release=$1 asset digest size
    [[ $(jq -r '.assets[].name' <<< "$release" | sort) == "$expected_assets" ]] || return 1
    for asset in "${assets[@]}"; do
        digest=$(sha256sum "$asset" | cut -d ' ' -f1)
        size=$(stat -c %s "$asset")
        jq -e --arg name "$asset" --arg digest "sha256:$digest" --argjson size "$size" \
            'any(.assets[]; .name == $name and .state == "uploaded" and .digest == $digest and .size == $size)' \
            <<< "$release" >/dev/null || return 1
    done
}

download_public() {
    curl -fsSL --retry 4 --retry-all-errors --max-time 120 "$1"
}

gh auth setup-git
git init -q -b "$branch" "$dest"
git -C "$dest" config user.name github-actions
git -C "$dest" config user.email '41898282+github-actions[bot]@users.noreply.github.com'
git -C "$dest" remote add origin "$release_url.git"
if git -C "$dest" ls-remote --exit-code --heads origin "$branch" >/dev/null; then
    git -C "$dest" fetch -q --depth=1 origin "$branch"
    git -C "$dest" reset -q --hard FETCH_HEAD
else
    [[ "$?" == 2 && "$state" == missing ]]
fi

publish_metadata() {
    git -C "$dest" add -- "$folder"
    if ! git -C "$dest" diff --cached --quiet; then
        git -C "$dest" commit -qm "$1 $tag"
        git -C "$dest" push -q origin "HEAD:refs/heads/$branch"
    fi
}

verify_metadata() {
    local revision asset
    revision=$(git -C "$dest" rev-parse HEAD)
    for asset in "${metadata[@]}"; do
        download_public "https://raw.githubusercontent.com/$GITHUB_REPOSITORY/$branch/$folder/$asset?revision=$revision" |
            cmp - "$asset" || return 1
    done
}

verify_public() {
    local asset
    verify_assets "$(published_release "${1:-}")" || return 1
    for asset in "${assets[@]}"; do
        download_public "$release_url/releases/download/$tag/$asset" | cmp - "$asset" || return 1
    done
    [[ $(git -C "$checkout" ls-remote --exit-code --refs origin "refs/tags/$tag" | cut -f1) == "$sha" ]]
}

if [[ -n "${REPLACE_RELEASE_ID:-}" ]]; then
    [[ "${REPAIR_TAG:-}" == "$tag" && "$REPLACE_RELEASE_ID" =~ ^[0-9]+$ ]]
    if [[ "$state" == published ]]; then
        current_release=$(published_release)
        jq -e --arg id "$REPLACE_RELEASE_ID" '(.id | tostring) == $id' <<< "$current_release" >/dev/null
        previous_tag=$(git -C "$checkout" ls-remote --exit-code --refs origin "refs/tags/$tag" | cut -f1)
        gh api --method DELETE "$repo/releases/$REPLACE_RELEASE_ID" --silent
        git -C "$checkout" push --force-with-lease="refs/tags/$tag:$previous_tag" origin ":refs/tags/$tag"
        state=missing
    fi
fi

if [[ "$state" == published ]]; then
    old_release=$(published_release)
    old_metadata=$(git -C "$dest" rev-parse HEAD)
    [[ -d "$dest/$folder" ]]
    old_tag=$(git -C "$checkout" ls-remote --exit-code --refs origin "refs/tags/$tag" | cut -f1)
    git -C "$checkout" fetch -q --no-tags origin "$old_tag"
    mkdir "$work/previous"
    gh release download "$tag" --dir "$work/previous"
    jq -r '.body // ""' <<< "$old_release" > "$work/previous-notes"
    for asset in "${assets[@]}"; do test -s "$work/previous/$asset"; done
    backup_assets=()
    for asset in "${assets[@]}"; do backup_assets+=("$work/previous/$asset"); done

    restore_release() {
        local result=$?
        trap - EXIT
        if [[ "$result" -ne 0 ]]; then
            if ! (gh release upload "$tag" "${backup_assets[@]}" --clobber &&
                gh release edit "$tag" --notes-file "$work/previous-notes"); then
                echo "::error::Unable to restore previous assets or notes for $tag"
            fi
            if [[ "$old_tag" != "$sha" ]]; then
                git -C "$checkout" push --force-with-lease="refs/tags/$tag:$sha" origin "$old_tag:refs/tags/$tag" ||
                    echo "::error::Check whether the tag for $tag needs restoration"
            fi
            if [[ $(git -C "$dest" rev-parse HEAD) != "$old_metadata" ]]; then
                (git -C "$dest" restore --source="$old_metadata" --worktree -- "$folder" &&
                    publish_metadata Restore) ||
                    echo "::error::Unable to restore metadata for $tag"
            fi
        fi
        rm -rf -- "$work"
        exit "$result"
    }
    trap restore_release EXIT

    mkdir -p "$dest/$folder"
    cp -- "${metadata[@]}" "$dest/$folder/"
    publish_metadata Repair
    verify_metadata
    gh release upload "$tag" "${assets[@]}" --clobber
    gh release edit "$tag" --notes-file "$work/notes"
    if [[ "$old_tag" != "$sha" ]]; then
        git -C "$checkout" push --force-with-lease="refs/tags/$tag:$old_tag" origin "$sha:refs/tags/$tag"
    fi
    verify_public
    exit
fi

drafts=$(gh api --paginate --slurp "$repo/releases?per_page=100" |
    jq --arg tag "$tag" '[.[][] | select(.tag_name == $tag and .draft)]')
case "$(jq 'length' <<< "$drafts")" in
    0)
        draft_id=$(gh api --method POST "$repo/releases" -f tag_name="$tag" \
            -f target_commitish="$sha" -f name="Sing Man $version" -F body=@"$work/notes" \
            -F draft=true -F prerelease="$prerelease" -f make_latest="$latest" |
            jq -er '.id | numbers')
        ;;
    1)
        if [[ "$(jq -r '.[0].target_commitish' <<< "$drafts")" != "$sha" ]]; then
            echo "::error::Draft $tag belongs to a different commit"
            exit 1
        fi
        draft_id=$(jq -er '.[0].id | numbers' <<< "$drafts")
        ;;
    *) echo "Multiple drafts found for $tag" >&2; exit 1 ;;
esac

echo "Verifying draft $draft_id for $tag at $sha"
draft_matches() {
    local draft
    draft=$(gh api "$repo/releases/$draft_id") &&
        jq -e --arg tag "$tag" --arg sha "$sha" '.draft and .tag_name == $tag and .target_commitish == $sha' <<< "$draft" >/dev/null &&
        verify_assets "$draft"
}

if ! draft_matches; then
    gh release upload "$tag" "${assets[@]}" --clobber
    for attempt in 1 2 3 4 5; do
        if draft_matches; then break; fi
        if [[ "$attempt" == 5 ]]; then
            echo "::error::Draft $draft_id did not match the source commit and expected asset hashes"
            exit 1
        fi
        sleep 2
    done
fi
mkdir -p "$dest/$folder"
cp -- "${metadata[@]}" "$dest/$folder/"
publish_metadata Publish
verify_metadata

# A tag created while the draft was being staged must not claim it.
[[ "$(release_state)" == missing ]]
gh api --method PATCH "$repo/releases/$draft_id" -F draft=false -f make_latest="$latest" --silent
verify_public "$draft_id"
