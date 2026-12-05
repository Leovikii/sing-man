#!/bin/sh
set -e

[ -z "${IPKG_INSTROOT:-}" ] || exit 0
. /lib/functions.sh
pkgname=sing-man
add_group_and_user
if [ ! -d /usr/lib/sing-man/state ]; then
    mkdir -p -m 0700 /usr/lib/sing-man/state
fi
if [ ! -d /etc/sing-man ]; then
    mkdir -m 0750 /etc/sing-man
fi
chgrp sing-man /etc/sing-man
chmod 0750 /etc/sing-man
for file in host.json; do
    if [ -f "/etc/sing-man/$file" ]; then
        chgrp sing-man "/etc/sing-man/$file"
        chmod 0640 "/etc/sing-man/$file"
    fi
done
