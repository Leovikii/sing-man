#!/usr/bin/env bash
set -euo pipefail

source shell/src/lib/version.sh
version=$(cat VERSION)
version::is_valid "$version"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-(alpha|beta|rc)\.[0-9]+)?$ ]]
for file in desktop/src-tauri/tauri.conf.json desktop/frontend/package.json server/frontend/package.json ui/package.json; do
    jq -e --arg version "$version" '.version == $version' "$file" >/dev/null || {
        echo "Version mismatch in $file" >&2
        exit 1
    }
done
[[ "$(sed -n 's/^version = "\([^"]*\)"$/\1/p' desktop/src-tauri/Cargo.toml)" == "$version" ]]

base=$1
if git cat-file -e "$base:VERSION" 2>/dev/null; then
    old_version=$(git show "$base:VERSION")
    version::ge "$version" "$old_version" || { echo 'Product version decreased' >&2; exit 1; }
fi

shell_version=$(sed -n 's/^SCRIPT_VERSION="\([^"]*\)"$/\1/p' shell/src/config.sh)
[[ "$shell_version" == "$version" ]] || { echo 'SCRIPT_VERSION must match VERSION' >&2; exit 1; }
bash .github/scripts/release.sh notes >/dev/null

installer=server/packaging/install-sing-man.sh
installer_version=$(sh "$installer" --version)
version::is_valid "$installer_version"
diff -u server/packaging/release.pub <(sed -n "/^RELEASE_KEY='/,/'$/p" "$installer" | sed "1s/^RELEASE_KEY='//;\$s/'\$//")
installer_hash=$(sha256sum "$installer" | cut -d ' ' -f 1)
test "$(grep -Fc "$installer_hash" README.md)" = 1
test "$(grep -Fc "/releases/download/v$version/sing-man-windows-x64-setup.exe" README.md)" = 1
test "$(grep -Fc "/v$version/server/packaging/install-sing-man.sh" README.md)" = 2
test "$(grep -Fc "sh install-sing-man.sh install --version $version" README.md)" = 2
if git cat-file -e "$base:$installer" 2>/dev/null && ! git diff --quiet "$base" HEAD -- "$installer"; then
    old_installer_version=$(git show "$base:$installer" | sed -n "s/^INSTALLER_VERSION='\([^']*\)'$/\1/p")
    if [[ -n "$old_installer_version" ]]; then
        version::gt "$installer_version" "$old_installer_version" || { echo 'Increment INSTALLER_VERSION' >&2; exit 1; }
    fi
fi
