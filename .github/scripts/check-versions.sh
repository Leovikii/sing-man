#!/usr/bin/env bash
set -euo pipefail

source shell/common/version.sh
version=$(cat VERSION)
version::is_valid "$version"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-(alpha|beta|rc)\.[0-9]+)?$ ]]
for file in cmd/cli/frontend/package.json cmd/gui/frontend/package.json ui/package.json; do
    jq -e --arg version "$version" '.version == $version' "$file" >/dev/null || {
        echo "Version mismatch in $file" >&2
        exit 1
    }
done

base=$1
if git cat-file -e "$base:VERSION" 2>/dev/null; then
    old_version=$(git show "$base:VERSION")
    version::ge "$version" "$old_version" || { echo 'Product version decreased' >&2; exit 1; }
fi

test -n "$(cat shell/installer/VERSION)"
bash .github/scripts/release.sh notes >/dev/null
