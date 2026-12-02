#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 2 ]]; then
    echo 'Usage: bash shell/sign.sh <usign> <private-key|--check>' >&2
    exit 2
fi

root=$(cd "$(dirname "$0")/.." && pwd)
for name in sm.sh install-sing-man.sh; do
    manifest="$root/shell/downloads/$name.manifest"
    if [[ "$2" != --check ]]; then
        "$1" -S -s "$2" -m "$manifest" -x "$manifest.sig"
    fi
    "$1" -V -q -p "$root/server/packaging/release.pub" -m "$manifest" -x "$manifest.sig"
done
