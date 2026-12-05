#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 4 ]]; then
    echo 'Usage: bash shell/sign.sh <output-dir> <usign> <private-key> <public-key>' >&2
    exit 2
fi

manifest="$1/install-sing-man.sh.manifest"
"$2" -S -s "$3" -m "$manifest" -x "$manifest.sig"
"$2" -V -q -p "$4" -m "$manifest" -x "$manifest.sig"
