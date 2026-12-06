#!/bin/sh
set -e

[ -z "${IPKG_INSTROOT:-}" ] || exit 0
if [ -x /usr/bin/sing-man ]; then
    /usr/bin/sing-man prepare-uninstall
else
    failed=0
    for unit in sing-man sing-man-worker sing-man-core-boot sing-man-core; do
        init=/etc/init.d/$unit
        [ -x "$init" ] || continue
        "$init" running && { "$init" stop || failed=1; }
        "$init" disable || failed=1
    done
    exit "$failed"
fi
