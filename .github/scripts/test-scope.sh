#!/usr/bin/env bash
set -euo pipefail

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
