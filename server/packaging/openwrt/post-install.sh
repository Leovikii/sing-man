#!/bin/sh
set -e

[ -z "${IPKG_INSTROOT:-}" ] || exit 0
. /lib/functions.sh
pkgname=sing-man
add_group_and_user
if [ ! -d /etc/sing-man ]; then
    mkdir -m 0750 /etc/sing-man
fi
chgrp sing-man /etc/sing-man
chmod 0750 /etc/sing-man
for file in host.json https.crt https.key; do
    if [ -f "/etc/sing-man/$file" ]; then
        chgrp sing-man "/etc/sing-man/$file"
        chmod 0640 "/etc/sing-man/$file"
    fi
done
