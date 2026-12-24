#!/usr/bin/env bash
set -euo pipefail

# Boot a disposable guest with only the management port forwarded to loopback.
package=$1
shift
work=$(mktemp -d)
cleanup() {
    if [[ -n ${guest:-} ]]; then
        kill "$guest" 2>/dev/null || true
        wait "$guest" || true
    fi
    rm -rf -- "$work"
}
trap cleanup EXIT
image=openwrt-25.12.6-x86-64-generic-ext4-combined.img.gz
cache="${RUNNER_TEMP:-$work}/openwrt-image"
mkdir -p "$cache"
if [[ ! -f "$cache/$image" ]]; then
    curl -fsSL --retry 2 --max-time 120 "https://downloads.openwrt.org/releases/25.12.6/targets/x86/64/$image" -o "$work/router.gz"
    mv "$work/router.gz" "$cache/$image"
fi
echo "f8538784d0288b4133a99ac2a68443e4922ffde6343e80df56a5882364b9d499  $cache/$image" | sha256sum -c -
gzip -dc "$cache/$image" > "$work/router.raw"
size=$(stat -c %s "$package")
cp "$package" "$work/package.raw"
truncate -s %512 "$work/package.raw"
mkfifo "$work/input"
exec 3<> "$work/input"
qemu-system-x86_64 -m 768 -smp 2 -display none -monitor none -serial stdio \
    -drive "file=$work/router.raw,format=raw" \
    -drive "file=$work/package.raw,format=raw,if=virtio,readonly=on" \
    -netdev user,id=lan,net=192.168.1.0/24,restrict=on,hostfwd=tcp:127.0.0.1:19784-192.168.1.1:9091 \
    -device e1000,netdev=lan <&3 > "$work/console" 2>&1 &
guest=$!
wait_for() {
    for _ in {1..100}; do
        if grep -aFq "$1" "$work/console"; then return; fi
        if ! kill -0 "$guest" 2>/dev/null; then break; fi
        sleep 1
    done
    tail -c 1400 "$work/console" >&2
    exit 1
}
wait_for 'entered forwarding state'
printf '\n' >&3
wait_for 'root@OpenWrt:'
install='apk --no-network --repositories-file /dev/null add --allow-untrusted /tmp/test.apk'
echo "head -c $size /dev/vda >/tmp/test.apk && $install && sing-man" >&3
wait_for 'Enter Apply'
printf '2' >&3
wait_for 'No profiles'
printf '\r' >&3
wait_for 'Subscription URL'
printf '\033[D' >&3
wait_for 'Configuration file'
printf '\tDraft\t/etc/openwrt_release\r\r' >&3
wait_for 'not valid JSON'
printf '\033[D\r3' >&3
wait_for 'Listen address'
printf 'q' >&3
wait_for '[?1049l'
echo "sing-man webui listen --bind 0.0.0.0:9091 --names localhost >/tmp/names 2>&1 || { grep -q 'initialize the WebUI' /tmp/names && test ! -e /etc/sing-man/host.json && echo names-'rejected'; }" >&3
wait_for 'names-rejected'
echo "sing-man webui status | grep 'Enabled: false' && ! grep -i ':2383 .* 0A ' /proc/net/tcp* && sing-man init --webui --names localhost && sing-man init && sing-man webui status --wait && echo web-'ready'" >&3
wait_for 'web-ready'
"$@" http://localhost:19784/
echo "grep -q 'dark' /etc/sing-man/settings.json && grep -q 'pink' /etc/sing-man/settings.json && sing-man app uninstall && test ! -x /usr/bin/sing-man && echo uninstall-'ok'" >&3
wait_for 'uninstall-ok'
# Simulate directories recreated by extracting a sysupgrade archive.
echo "mkdir -p -m 0755 /etc/sing-man/profiles /usr/lib/sing-man/state && $install && echo restored-'ok'" >&3
wait_for 'restored-ok'
echo "ls -ld /etc/sing-man/profiles | grep '^drwx------' && ls -ld /usr/lib/sing-man/state | grep '^drwx------' && echo private-'ok'" >&3
wait_for 'private-ok'
