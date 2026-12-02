#!/usr/bin/env bash
set -euo pipefail

root=$(git rev-parse --show-toplevel)
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
export RELEASE_FIXTURE="$work" GIT_CONFIG_GLOBAL="$work/gitconfig" GIT_CONFIG_NOSYSTEM=1
export GITHUB_REPOSITORY=Leovikii/sing-man GITHUB_OUTPUT="$work/plan"
export PATH="$work/bin:$PATH"

mkdir -p "$work/bin" "$work/build" "$work/source/shell/common" "$work/source/docs"
cp "$root"/VERSION "$work/source/"
cp "$root"/shell/common/version.sh "$work/source/shell/common/"
cp "$root"/docs/CHANGELOG.md "$work/source/docs/"
git init -q --bare "$work/remote"
git config --global url."file://$work/remote".insteadOf https://github.com/Leovikii/sing-man.git
cd "$work/source"
git init -q -b main
git config user.name 'Release test'
git config user.email release-test@example.invalid
git remote add origin https://github.com/Leovikii/sing-man.git
git add .
printf '0.0.0\n' > VERSION
git add VERSION
git commit -qm 'Create previous release source'
base=$(git rev-parse HEAD)
cp "$root"/VERSION .
git add VERSION
git commit -qm 'Create source'
export RELEASE_SHA
RELEASE_SHA=$(git rev-parse HEAD)
git push -q origin HEAD:refs/heads/main
tag="v$(cat VERSION)"
export tag

cat > "$work/bin/gh" <<'SH'
#!/usr/bin/env bash
set -euo pipefail
draft() {
    local assets=$1 state=true
    if [[ -f "$RELEASE_FIXTURE/published" ]]; then state=false; fi
    jq -n --arg tag "$tag" --arg sha "$RELEASE_SHA" --argjson draft "$state" \
        --argjson assets "$assets" \
        '{id:123, tag_name:$tag, target_commitish:$sha, draft:$draft, immutable:false, assets:$assets}'
}
case "$*" in
    'auth setup-git') ;;
    'api --paginate --slurp '*)
        if [[ -f "$RELEASE_FIXTURE/resume" ]]; then
            draft "$(cat "$RELEASE_FIXTURE/assets")" | jq -s '[.]'
        elif [[ -f "$RELEASE_FIXTURE/created" ]]; then
            echo 'The release list must not be used to verify a new draft' >&2
            exit 1
        else
            echo '[[]]'
        fi ;;
    'api --method POST '*)
        touch "$RELEASE_FIXTURE/created"
        draft '[]' ;;
    "release upload $tag "*)
        if [[ -f "$RELEASE_FIXTURE/assets" ]]; then echo 'Unexpected duplicate upload' >&2; exit 1; fi
        shift 3
        for asset in "$@"; do
            [[ "$asset" == --clobber ]] && continue
            digest=$(sha256sum "$asset" | cut -d ' ' -f1)
            jq -n --arg name "$asset" --arg digest "sha256:$digest" --argjson size "$(stat -c %s "$asset")" \
                '{name:$name, digest:$digest, size:$size, state:"uploaded"}'
        done | jq -s . > "$RELEASE_FIXTURE/assets" ;;
    "api repos/$GITHUB_REPOSITORY/releases/123")
        # The first read after upload intentionally has a stale asset list.
        if [[ -f "$RELEASE_FIXTURE/assets" && ! -f "$RELEASE_FIXTURE/stale" ]]; then
            touch "$RELEASE_FIXTURE/stale"
            draft '[]'
        elif [[ -f "$RELEASE_FIXTURE/assets" ]]; then
            draft "$(cat "$RELEASE_FIXTURE/assets")"
        else
            draft '[]'
        fi ;;
    'api --method PATCH '*)
        if [[ ! -f "$RELEASE_FIXTURE/allow-publish" ]]; then
            touch "$RELEASE_FIXTURE/reached-publish"
            exit 1
        fi
        git --git-dir="$RELEASE_FIXTURE/remote" update-ref "refs/tags/$tag" "$RELEASE_SHA"
        touch "$RELEASE_FIXTURE/published" ;;
    *) echo "Unexpected fixture request: $*" >&2; exit 1 ;;
esac
SH

cat > "$work/bin/curl" <<'SH'
#!/usr/bin/env bash
set -euo pipefail
url=${!#}
if [[ "$url" == *raw.githubusercontent.com* ]]; then
    file=${url#*/release-metadata/}
    git --git-dir="$RELEASE_FIXTURE/remote" show "release-metadata:${file%%\?*}"
else
    cat "$RELEASE_FIXTURE/build/${url##*/}"
fi
SH
chmod +x "$work/bin/"*
bash "$root/.github/scripts/release.sh" plan "$base"
grep -Fx 'publish=true' "$GITHUB_OUTPUT"
grep -Fx "sha=$RELEASE_SHA" "$GITHUB_OUTPUT"
version=${tag#v}
for file in "sing-man-windows-x64-$version-setup.exe"{,.sig} \
    "sing-man-debian-amd64-$version.deb" "sing-man-openwrt-x86_64-$version.apk" \
    sing-man-debian-amd64.deb.manifest{,.sig} sing-man-openwrt-x86_64.apk.manifest{,.sig} \
    sing-box-openwrt-x86_64.manifest{,.sig}; do
    printf '%s\n' "$file" > "$work/build/$file"
done

if [[ "${1:-}" == fresh ]]; then
    touch "$work/allow-publish"
    bash "$root/.github/scripts/release.sh" publish "$work/build"
    test -f "$work/published"
    exit 0
fi

if bash "$root/.github/scripts/release.sh" publish "$work/build"; then
    echo 'The injected publication failure should be reported' >&2
    exit 1
fi
test -f "$work/reached-publish"
test -f "$work/stale"
test ! -f "$work/published"

touch "$work/resume" "$work/allow-publish"
bash "$root/.github/scripts/release.sh" repair-plan "$tag"
grep -Fx 'publish=true' "$GITHUB_OUTPUT"
REPAIR_TAG="$tag" bash "$root/.github/scripts/release.sh" publish "$work/build"
test -f "$work/published"
