#!/bin/sh
set -e

[ -z "${IPKG_INSTROOT:-}" ] || exit 0
# sysupgrade may recreate parent directories with the default umask.
for dir in /etc /etc/sing-man /etc/sing-man/profiles /usr /usr/lib /usr/lib/sing-man /usr/lib/sing-man/state; do
    [ -L "$dir" ] || [ -e "$dir" ] || continue
    if [ ! -L "$dir" ] && [ -d "$dir" ] && [ "$(ls -nd "$dir" | awk '{print $3}')" = 0 ]; then
        continue
    fi
    echo "Unsafe Sing Man directory: $dir" >&2
    exit 1
done
. /lib/functions.sh
pkgname=sing-man
add_group_and_user
mkdir -p /usr/lib/sing-man/state
chmod 0700 /usr/lib/sing-man/state
if [ -d /etc/sing-man/profiles ]; then
    chmod 0700 /etc/sing-man/profiles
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
