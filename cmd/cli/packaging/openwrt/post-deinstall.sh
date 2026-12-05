#!/bin/sh
set -e

[ -z "${IPKG_INSTROOT:-}" ] || exit 0
rm -rf /etc/sing-man /usr/lib/sing-man/state /var/run/sing-man
rm -f /var/lock/sm-manager.lock
if [ -d /usr/lib/sing-man ]; then rmdir /usr/lib/sing-man; fi
for accounts in /etc/passwd /etc/shadow /etc/group /etc/gshadow; do
    if [ -f "$accounts" ] && grep -q '^sing-man:' "$accounts"; then
        sed -i '/^sing-man:/d' "$accounts"
    fi
done
