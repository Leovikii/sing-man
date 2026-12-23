#!/usr/bin/env bash
set -euo pipefail

source shell/common/version.sh
version=$(cat VERSION)
version::is_valid "$version"
[[ $(grep -m1 '^\*\*[0-9]' docs/DEVELOPMENT.md) == "**$version "* ]] || { echo 'Development target mismatch' >&2; exit 1; }
[[ $(grep -m1 '^## ' docs/CHANGELOG.md) == "## $version" ]] || { echo 'Changelog target mismatch' >&2; exit 1; }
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
    if [[ "$version" == "$old_version" ]] && ! git diff --quiet "$base" -- \
        cmd/cli cmd/gui cmd/winservice internal ui go.mod go.sum package.json pnpm-lock.yaml pnpm-workspace.yaml \
        ':!**/*_test.go' ':!**/tests/**' ':!**/*.md'; then
        echo 'Product changes require a new version' >&2
        exit 1
    fi
fi

installer_version=$(cat shell/installer/VERSION)
valid_version "$installer_version"
if git cat-file -e "$base:shell/installer/VERSION" 2>/dev/null; then
    old_installer=$(git show "$base:shell/installer/VERSION")
    version::ge "$installer_version" "$old_installer" || { echo 'Installer version decreased' >&2; exit 1; }
    if [[ "$installer_version" == "$old_installer" ]] && ! git diff --quiet "$base" -- shell/downloads/install-sing-man.sh; then
        echo 'Installer changes require a new script version' >&2
        exit 1
    fi
fi
bash .github/scripts/release.sh notes >/dev/null
