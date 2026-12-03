# Shared by the two standalone OpenWrt menus.
EXPANSION_PENDING=/etc/sing-man-expand.pending

expand_error() {
    printf '%s\n' "$*" >&2
    return 1
}

expand_detect() {
    expand_mount=$(awk '$5 == "/" { for (i=7; i<NF; i++) if ($i == "-") print $3, $(i+1), $6 }' /proc/self/mountinfo) || return 1
    case "$expand_mount" in *' ext4 rw'|*' ext4 rw,'*) ;; *) return 1 ;; esac
    expand_sys=$(readlink -f "/sys/dev/block/${expand_mount%% *}") || return 1
    expand_number=$(cat "$expand_sys/partition") || return 1
    expand_parent=${expand_sys%/*}
    expand_disk=/dev/${expand_parent##*/}
    expand_root=/dev/${expand_sys##*/}
    [ -b "$expand_disk" ] && [ -b "$expand_root" ] && [ ! -e "$expand_parent/partition" ] || return 1
    [ "$(cat "$expand_parent/queue/logical_block_size")" = 512 ] || return 1
    expand_start=$(cat "$expand_sys/start") && expand_size=$(cat "$expand_sys/size") &&
        expand_total=$(cat "$expand_parent/size") || return 1
    [ "$expand_number" -ge 1 ] && [ "$expand_number" -le 4 ] &&
        [ "$expand_start" -gt 0 ] && [ "$expand_size" -gt 0 ] &&
        [ "$expand_total" -le 4294967296 ] && [ "$((expand_start + expand_size))" -le "$expand_total" ]
}

expand_plan_table() {
    awk -v root="$1" -v total="$2" -v current_start="$3" -v current_size="$4" '
        /^label: dos$/ { dos=1 }
        /^unit: sectors$/ { sectors=1 }
        /^sector-size: / && $2 != 512 { bad=1 }
        /[[:space:]]*:[[:space:]]*start=/ {
            row=$0
            sub(/.*start=[[:space:]]*/, "", row); sub(/,.*/, "", row); start=row+0
            row=$0
            sub(/.*size=[[:space:]]*/, "", row); sub(/,.*/, "", row); size=row+0
            row=tolower($0)
            if (start < 1 || size < 1 || start+size > total || row ~ /type=(0?[5f]|85)(,|[[:space:]]|$)/) bad=1
            if ($1 == root) {
                target++
                if (start != current_start || (size != current_size && start+size != total)) bad=1
                sub(/size=[[:space:]]*[0-9]+/, sprintf("size=%12.0f", total-start))
            } else if (start+size > current_start) bad=1
        }
        { print }
        END { if (!dos || !sectors || bad || target != 1) exit 1 }
    ' "$5"
}

# The stock image has no cpio writer. Linux loads the small recovery archive in newc format.
expand_cpio_padding() {
    case $(($1 % 4)) in
        1) printf '\000\000\000' ;;
        2) printf '\000\000' ;;
        3) printf '\000' ;;
    esac
}

expand_cpio_entry() {
    expand_entry=$1 expand_mode=$2 expand_bytes=$3 expand_device=$4 expand_link=$5
    expand_name_bytes=$((${#expand_entry} + 1))
    expand_inode=$((expand_inode + 1))
    printf '070701%08x%08x00000000000000000000000100000000%08x0000000000000000%08x%08x%08x00000000' \
        "$expand_inode" "$expand_mode" "$expand_bytes" "$expand_device" "$((expand_device != 0))" "$expand_name_bytes" || return 1
    printf '%s\000' "$expand_entry" && expand_cpio_padding "$((110 + expand_name_bytes))" || return 1
    if [ -n "$expand_link" ]; then
        printf '%s' "$expand_link" || return 1
    elif [ "$expand_bytes" -ne 0 ]; then
        cat "$expand_entry" || return 1
    fi
    expand_cpio_padding "$expand_bytes"
}

expand_cpio() (
    cd "$1" || exit 1
    find . -print > "$2" || exit 1
    expand_inode=0
    while IFS= read -r expand_path; do
        expand_link_text='' expand_length=0 expand_major=0
        case "$expand_path" in
            ./dev/console) expand_permissions=$((020600)); expand_major=5 ;;
            ./bin/sh) expand_permissions=$((0120777)); expand_link_text=busybox; expand_length=7 ;;
            *)
                if [ -d "$expand_path" ]; then expand_permissions=$((0040755))
                elif [ -f "$expand_path" ] && [ ! -L "$expand_path" ]; then
                    expand_permissions=$((0100755))
                    expand_length=$(wc -c < "$expand_path") || exit 1
                else exit 1; fi ;;
        esac
        expand_cpio_entry "$expand_path" "$expand_permissions" "$expand_length" "$expand_major" "$expand_link_text" || exit 1
    done < "$2"
    expand_cpio_entry TRAILER!!! 0 0 0 ''
)

expand_offline() {
    [ "$(uname -m)" = x86_64 ] && [ -r /sys/kernel/kexec_loaded ] || return 1
    expand_kernel=/boot/boot/vmlinuz
    [ -s "$expand_kernel" ] || expand_kernel=/boot/vmlinuz
    [ -s "$expand_kernel" ] || return 1
    [ "$(cat /sys/kernel/kexec_loaded)" = 0 ] || return 1
    case "${expand_root##*/}" in *[!a-zA-Z0-9_]*) return 1 ;; esac
    [ "$(cat "$expand_sys/size")" = "$expand_expected" ] || return 1

    printf '%s\n' 'This ext4 image needs to be resized while unmounted.' >&2
    printf 'Reboot into the offline resize, then return to this menu? [y/N] ' >&2
    IFS= read -r expand_answer || return 1
    case "$expand_answer" in y|Y) ;; *) return 1 ;; esac

    set --
    command -v kexec >/dev/null || set -- "$@" kexec
    command -v e2fsck >/dev/null || set -- "$@" e2fsprogs
    command -v od >/dev/null || set -- "$@" coreutils-od
    if [ "$#" -gt 0 ]; then apk update && apk add "$@" || return 1; fi

    expand_tree=$expand_tmp/initramfs
    mkdir -p "$expand_tree/bin" "$expand_tree/dev" "$expand_tree/proc" "$expand_tree/sys" || return 1
    expand_uuid=$(od -An -tx1 -j 1128 -N 16 "$expand_root" | tr -d ' \t\r\n') || return 1
    case "$expand_uuid" in ''|*[!0-9a-f]*) return 1 ;; esac
    [ "${#expand_uuid}" -eq 32 ] || return 1
    for expand_binary in /bin/busybox "$(command -v e2fsck)" "$(command -v resize2fs)" "$(command -v od)"; do
        [ -x "$expand_binary" ] || return 1
        cp -L "$expand_binary" "$expand_tree/bin/${expand_binary##*/}" || return 1
        if ! /lib/ld-musl-x86_64.so.1 --list "$expand_binary" > "$expand_tmp/libraries"; then return 1; fi
        awk '{for (i=1; i<=NF; i++) if ($i ~ /^\//) print $i}' "$expand_tmp/libraries" > "$expand_tmp/paths" || return 1
        while IFS= read -r expand_library; do
            mkdir -p "$expand_tree${expand_library%/*}" && cp -L "$expand_library" "$expand_tree$expand_library" || return 1
        done < "$expand_tmp/paths"
    done
    ln -s busybox "$expand_tree/bin/sh" || return 1
    : > "$expand_tree/dev/console" || return 1
    {
        printf '#!/bin/sh\ndevice=%s\nstart=%s\nsize=%s\nuuid=%s\n' \
            "${expand_root##*/}" "$expand_start" "$expand_expected" "$expand_uuid"
        cat <<'EOF'
PATH=/bin
export PATH
bb=/bin/busybox
finish() {
    printf 'Sing Man offline resize: %s\n' "$*"
    "$bb" sync
    "$bb" reboot -f
    while :; do "$bb" sleep 30; done
}
"$bb" mount -t sysfs sysfs /sys && "$bb" mount -t proc proc /proc || finish 'could not mount recovery filesystems'
for wait in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do
    [ ! -r "/sys/class/block/$device/dev" ] || break
    "$bb" sleep 1
done
[ "$("$bb" cat "/sys/class/block/$device/start")" = "$start" ] &&
    [ "$("$bb" cat "/sys/class/block/$device/size")" = "$size" ] || finish 'root partition identity or size changed'
devnum=$("$bb" cat "/sys/class/block/$device/dev") || finish 'missing recovery block device'
if "$bb" grep -Fq " $devnum " /proc/self/mountinfo; then finish 'root partition is already mounted'; fi
"$bb" mknod "/dev/$device" b "${devnum%:*}" "${devnum#*:}" || finish 'could not create recovery block device'
actual=$(/bin/od -An -tx1 -j 1128 -N 16 "/dev/$device" | "$bb" tr -d ' \t\r\n')
[ "$actual" = "$uuid" ] || finish 'file system UUID changed'
status=0
/bin/e2fsck -fp "/dev/$device" || status=$?
[ "$status" -le 1 ] || finish 'ext4 check did not permit resizing'
/bin/resize2fs "/dev/$device" || finish 'resize2fs failed'
finish 'completed'
EOF
    } > "$expand_tree/init" || return 1
    chmod 0755 "$expand_tree/init" || return 1
    expand_cpio "$expand_tree" "$expand_tmp/archive-entries" > "$expand_tmp/recovery.cpio" || return 1
    gzip -c "$expand_tmp/recovery.cpio" > "$expand_tmp/recovery.img" || return 1
    expand_args=$(awk '{for (i=1; i<=NF; i++) if ($i != "noinitrd" && $i !~ /^(rdinit|init|panic)=/) printf "%s ", $i}' /proc/cmdline) || return 1
    kexec -l "$expand_kernel" --initrd="$expand_tmp/recovery.img" --append="${expand_args}rdinit=/init panic=10" || return 1

    expand_record=$(mktemp /etc/.sing-man-expand.XXXXXXXX) || { kexec -u; return 1; }
    if ! { printf '%s\n' "$expand_resume" > "$expand_record" && mv -f "$expand_record" "$expand_pending" && sync; }; then
        kexec -u
        return 1
    fi
    if ! mount -o remount,ro /boot; then kexec -u; return 1; fi
    if ! mount -o remount,ro /; then
        mount -o remount,rw /boot
        kexec -u
        printf '%s\n' 'Could not make the root file system read-only for the offline resize.' >&2
        printf 'Restart normally, then return to this menu to finish expansion? [y/N] ' >&2
        IFS= read -r expand_answer || return 1
        case "$expand_answer" in y|Y) if sync && reboot; then exit 1; fi ;; esac
        return 1
    fi
    kexec -e
    mount -o remount,rw /
    mount -o remount,rw /boot
    kexec -u
    return 1
}

openwrt_expand() (
    umask 077
    expand_detect || expand_error 'Expansion requires a directly mounted ext4 root partition on a supported block disk.' || exit 1
    expand_identity="$expand_sys:$expand_start:$expand_size:$expand_total"
    printf 'Root partition: %s on %s. Unallocated space after it: %s MiB.\n' \
        "$expand_root" "$expand_disk" "$(((expand_total - expand_start - expand_size) / 2048))"
    printf 'Back up the device before changing its partition table. Continue? [y/N] ' >&2
    IFS= read -r expand_answer || exit 1
    case "$expand_answer" in y|Y) ;; *) exit 1 ;; esac

    set --
    command -v sfdisk >/dev/null || set -- "$@" sfdisk
    command -v partx >/dev/null || set -- "$@" partx-utils
    command -v resize2fs >/dev/null || set -- "$@" resize2fs
    command -v flock >/dev/null || set -- "$@" flock
    if [ "$#" -gt 0 ]; then
        apk update && apk add "$@" || expand_error 'Could not install the expansion tools.' || exit 1
    fi

    mkdir -p /var/lock || exit 1
    exec 8>/var/lock/sing-man-expand.lock || exit 1
    flock -n 8 || expand_error 'Another expansion is in progress.' || exit 1
    expand_detect && [ "$expand_identity" = "$expand_sys:$expand_start:$expand_size:$expand_total" ] ||
        expand_error 'Root disk or partition geometry changed. Reopen the expansion menu.' || exit 1

    expand_tmp=$(mktemp -d) || exit 1
    trap 'rm -rf "$expand_tmp"' EXIT
    sfdisk --dump "$expand_disk" > "$expand_tmp/before" || exit 1
    expand_plan_table "$expand_root" "$expand_total" "$expand_start" "$expand_size" "$expand_tmp/before" > "$expand_tmp/after" ||
        expand_error 'Expansion needs a primary MBR root partition with no following or overlapping partitions.' || exit 1

    expand_expected=$((expand_total - expand_start))
    expand_id=$(awk '/^label-id: / { print $2 }' "$expand_tmp/before")
    [ -n "$expand_id" ] || expand_error 'The disk has no partition table identifier.' || exit 1
    expand_pending=$EXPANSION_PENDING
    expand_resume="$expand_root:$expand_id:$expand_start:$expand_expected"
    if [ -e "$expand_pending" ] || [ -L "$expand_pending" ]; then
        [ ! -L "$expand_pending" ] && [ -f "$expand_pending" ] && [ "$(cat "$expand_pending")" = "$expand_resume" ] ||
            expand_error 'The disk or partition does not match the pending expansion.' || exit 1
    fi
    # sfdisk can change padding when it prints the new sector count.
    tr -d ' \t' < "$expand_tmp/after" > "$expand_tmp/expected" || exit 1
    tr -d ' \t' < "$expand_tmp/before" > "$expand_tmp/actual" || exit 1
    if ! cmp -s "$expand_tmp/expected" "$expand_tmp/actual"; then
        expand_line=$(awk -v root="$expand_root" '$1 == root { sub(/^[^:]*:[[:space:]]*/, ""); print }' "$expand_tmp/after")
        printf '%s\n' "$expand_line" | sfdisk --no-reread --no-tell-kernel -N "$expand_number" "$expand_disk" || exit 1
        sfdisk --dump "$expand_disk" > "$expand_tmp/written" || exit 1
        tr -d ' \t' < "$expand_tmp/written" > "$expand_tmp/actual" || exit 1
        cmp -s "$expand_tmp/expected" "$expand_tmp/actual" || expand_error 'Unexpected partition table after expansion. File system left untouched.' || exit 1
    fi
    if [ "$(cat "$expand_sys/size")" != "$expand_expected" ]; then
        partx --update --nr "$expand_number" "$expand_disk" || :
    fi
    if [ "$(cat "$expand_sys/size")" != "$expand_expected" ]; then
        expand_record=$(mktemp /etc/.sing-man-expand.XXXXXXXX) || exit 1
        printf '%s\n' "$expand_resume" > "$expand_record" && mv -f "$expand_record" "$expand_pending" || exit 1
        printf '%s\n' 'The partition changed, but the kernel still sees its old size.' >&2
        printf 'Reboot now? Reopen the menu after reboot to finish. [y/N] ' >&2
        IFS= read -r expand_answer || exit 1
        case "$expand_answer" in y|Y) sync && reboot ;; esac
        exit 1
    fi
    expand_before=$(df -Pk / | awk 'NR == 2 { print $2 }') || exit 1
    if ! resize2fs "$expand_root"; then
        expand_after=$(df -Pk / | awk 'NR == 2 { print $2 }') || exit 1
        df -h /
        expand_offline || :
        if [ "$expand_after" -gt "$expand_before" ]; then
            printf '%s\n' 'The file system grew only part of the way. Checking installation space can continue.' >&2
            exit 2
        fi
        expand_error 'The file system could not be expanded online.'
        exit 1
    fi
    rm -f "$expand_pending" || exit 1
    df -h /
)
