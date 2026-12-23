#!/usr/bin/env bash
set -euo pipefail

root=$PWD
script=$PWD/.github/scripts/checks.mjs
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
cd "$work"
git init -q
export GITHUB_OUTPUT="$work/jobs"
check() {
    mkdir -p "$(dirname "$1")"
    touch "$1"
    git add "$1"
    git -c user.name=test -c user.email=test@example.invalid commit -qm "$1"
    : > "$GITHUB_OUTPUT"
    node "$script" scope HEAD^
    printf 'windows=%s\nserver=%s\nshell=%s\n' "$2" "$3" "$4" | diff -u - "$GITHUB_OUTPUT"
}
git -c user.name=test -c user.email=test@example.invalid commit --allow-empty -qm baseline
check docs/plan.md false false false
check cmd/gui/window.go true false false
check internal/manager/state.go false true false
check shell/build.sh false true true
check cmd/cli/frontend/src/client.ts true true false
check internal/configuration/profile.go true true false
check internal/apprelease/update.go true true true
check ui/src/frontend.tsx true true true
check .github/workflows/ci.yml true true true

cd "$root"
cp --parents VERSION shell/common/{version,release}.sh shell/installer/{releases.sh,VERSION} shell/downloads/install-sing-man.sh \
    docs/{CHANGELOG,DEVELOPMENT}.md cmd/{cli,gui}/frontend/package.json ui/package.json .github/scripts/{check-versions,release}.sh "$work"
cd "$work"
git add .
git -c user.name=test -c user.email=test@example.invalid commit -qm versions
printf 'docs\n' >> docs/plan.md
touch cmd/gui/window_test.go
git add cmd/gui/window_test.go
bash .github/scripts/check-versions.sh HEAD
for file in cmd/gui/window.go shell/downloads/install-sing-man.sh docs/CHANGELOG.md docs/DEVELOPMENT.md; do
    printf '## invalid\n' > "$file"
    if bash .github/scripts/check-versions.sh HEAD; then echo "Accepted invalid $file" >&2; exit 1; fi
    git restore "$file"
done
