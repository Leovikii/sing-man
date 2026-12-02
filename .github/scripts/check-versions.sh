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

bash shell/build.sh --check
[[ "$(bash shell/sm.sh --version)" == "$version" ]] || { echo 'sm.sh version must match VERSION' >&2; exit 1; }
bash .github/scripts/release.sh notes >/dev/null

installer=server/packaging/install-sing-man.sh
installer_version=$(sh "$installer" --version)
[[ "$installer_version" == "$version" ]] || { echo 'Installer version must match VERSION' >&2; exit 1; }
diff -u server/packaging/release.pub <(sed -n "/^RELEASE_KEY='/,/'$/p" "$installer" | sed "1s/^RELEASE_KEY='//;\$s/'\$//")
