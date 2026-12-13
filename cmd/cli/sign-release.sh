#!/usr/bin/env bash
# RC 1 only. Beta clients fetch the original usign suffix.
set -euo pipefail
usign=$1 private_key=$2 public_key=$3
shift 3
(( $# > 0 ))
for manifest in "$@"; do
    "$usign" -S -s "$private_key" -m "$manifest" -x "$manifest.sig"
    "$usign" -V -q -p "$public_key" -m "$manifest" -x "$manifest.sig"
done
