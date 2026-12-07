#!/bin/sh
set -e

[ -z "${IPKG_INSTROOT:-}" ] || exit 0
rm -rf /etc/sing-man /usr/lib/sing-man/state /var/run/sing-man
rm -f /var/lock/sm-manager.lock
for unit in sing-man sing-man-worker sing-man-core sing-man-core-boot; do
    rm -f /etc/rc.d/[SK][0-9][0-9]"$unit"
done
if [ -d /usr/lib/sing-man ]; then rmdir /usr/lib/sing-man 2>/dev/null || true; fi
for accounts in /etc/passwd /etc/shadow /etc/group /etc/gshadow; do
    if [ -f "$accounts" ] && grep -q '^sing-man:' "$accounts"; then
        sed -i '/^sing-man:/d' "$accounts"
        if [ "$accounts" = /etc/shadow ]; then chmod 0600 "$accounts"; fi
    fi
done
