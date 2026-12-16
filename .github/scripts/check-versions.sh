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
    [[ "$old_version" == 0.1.0 && "$version" == 0.1.0-rc.2 ]] || version::ge "$version" "$old_version" || { echo 'Product version decreased' >&2; exit 1; }
fi

source shell/common/release.sh
installer_version=$(cat shell/installer/VERSION)
[[ "$installer_version" != *$'\n'* ]] && valid_version "$installer_version" || exit 1
bash .github/scripts/release.sh notes >/dev/null
