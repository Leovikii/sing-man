#!/bin/sh
set -e

[ -z "${IPKG_INSTROOT:-}" ] || exit 0
/usr/bin/sing-man prepare-uninstall
