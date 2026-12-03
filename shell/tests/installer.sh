#!/usr/bin/env bash
set -euo pipefail

usign=$(realpath "$1")
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export TEST_ROOT="$work" TEST_USIGN="$usign"
export PATH="$work/bin:$PATH"
mkdir "$work/bin" "$work/assets" "$work/systemd" "$work/config"
"$usign" -G -s "$work/key.sec" -p "$work/key.pub"
printf 'ID=openwrt\n' > "$work/os-release"
awk -v key="$work/key.pub" -v root="$work" '
    /^RELEASE_KEY=/ {
        getline comment < key; getline public < key
        printf "RELEASE_KEY=\047%s\n%s\047\n", comment, public
        getline
        next
    }
    {gsub(/\/etc\/os-release/, root "/os-release"); gsub(/\/var\/lock/, root "/lock");
     gsub(/\/run\/systemd\/system/, root "/systemd");
     gsub(/command -v sing-box/, "command -v isolated-test-no-core");
     gsub(/\/etc\/sing-man/, root "/config"); gsub(/\/usr\/lib\/sing-man\/state/, root "/state"); print}
' shell/downloads/install-sing-man.sh > "$work/installer"

cat > "$work/bin/id" <<'EOF'
#!/bin/sh
printf '0\n'
EOF
cat > "$work/bin/usign" <<'EOF'
#!/bin/sh
exec "$TEST_USIGN" "$@"
EOF
cat > "$work/bin/apk" <<'EOF'
#!/bin/sh
case "$1" in
    --print-arch) printf 'x86_64\n' ;;
    info) [ "$3" = sing-man ] && [ -f "$TEST_ROOT/installed" ] ;;
    update) printf 'apk update\n' >> "$TEST_ROOT/network" ;;
    add) cp "$4" "$TEST_ROOT/installed" ;;
    *) exit 1 ;;
esac
EOF
cat > "$work/bin/dpkg" <<'EOF'
#!/bin/sh
case "$1" in --print-architecture) printf 'amd64\n' ;; *) exit 1 ;; esac
EOF
cat > "$work/bin/sing-man" <<'EOF'
#!/bin/sh
case "$1" in
    version)
        if [ -f "$TEST_ROOT/installed" ]; then printf 'Sing Man %s\n' "$(cat "$TEST_ROOT/installed")";
        else printf 'Sing Man 0.1.0-alpha.4\n'; fi ;;
    update) printf '%s\n' "$@" > "$TEST_ROOT/app-update" ;;
    install-core) printf '%s\n' "$@" > "$TEST_ROOT/core-installed" ;;
    setup)
        IFS= read -r password
        [ "$password" = fixture-password ] || exit 1
        touch "$TEST_ROOT/config/host.json" || exit 1
        printf '%s\n' "$3" > "$TEST_ROOT/setup" ;;
    enable|restart) printf '%s\n' "$1" >> "$TEST_ROOT/service-actions" ;;
    health)
        test -f "$TEST_ROOT/config/host.json" || exit 1
        if [ "${2:-}" = --url ]; then
            bind=$(cat "$TEST_ROOT/setup")
            case "$bind" in
                '[::]:'*) printf 'https://192.0.2.1:%s/\n' "${bind##*:}" ;;
                *) printf 'https://%s/\n' "$bind" ;;
            esac
        fi ;;
    uninstall) rm -f "$TEST_ROOT/installed" ;;
    *) exit 1 ;;
esac
EOF
cat > "$work/bin/curl" <<'EOF'
#!/bin/sh
printf 'curl\n' >> "$TEST_ROOT/network"
while [ "$#" -gt 1 ]; do
    case "$1" in -o) target=$2; shift ;; esac
    shift
done
case "$1" in
    */main/shell/downloads/*) cp "$TEST_ROOT/assets/${1##*/}" "$target" ;;
    */release-metadata/releases/v0.1.0-alpha.10/*.manifest|*/release-metadata/releases/v0.1.0-alpha.10/*.manifest.sig)
        cp "$TEST_ROOT/assets/${1##*/}" "$target" ;;
    */releases/latest)
        if [ ! -f "$TEST_ROOT/stable.json" ]; then printf 404; exit 22; fi
        cp "$TEST_ROOT/stable.json" "$target" ;;
    */releases\?per_page=20) cp "$TEST_ROOT/releases.json" "$target" ;;
    */releases/download/v0.1.0-alpha.10/*.apk) cp "$TEST_ROOT/assets/${1##*/}" "$target" ;;
    *) printf 500; exit 22 ;;
esac
printf 200
EOF
chmod +x "$work/bin/"*

cat > "$work/releases.json" <<'EOF'
[
  {"tag_name":"v0.1.0-alpha.9","draft":false,"prerelease":true,"assets":[{"name":"sing-man-openwrt-x86_64-0.1.0-alpha.9.apk"}]},
  {"tag_name":"v0.1.0-alpha.10","draft":false,"prerelease":true,"assets":[{"name":"sing-man-openwrt-x86_64-0.1.0-alpha.10.apk"}]},
  {"tag_name":"v0.1.0","draft":true,"prerelease":false,"assets":[{"name":"sing-man-openwrt-x86_64-0.1.0.apk"}]}
]
EOF


printf '0.1.0-alpha.3\n' > "$work/installed"
printf '5\n0\n' | TERM=xterm NO_COLOR=1 script -qec "sh '$work/installer'" /dev/null > "$work/menu"
grep -Eq '^  Installed app +0\.1\.0-alpha\.3' "$work/menu"
grep -Fq "Installer       $(cat shell/installer/VERSION)" "$work/menu"
grep -Eq '^  Update channel +Stable only' "$work/menu"
grep -Eq '^  Update channel +Include previews' "$work/menu"
grep -Fq 'Set up WebUI' "$work/menu"
grep -Fq 'Reset WebUI password' "$work/menu"
grep -Fq 'Change WebUI address' "$work/menu"
if grep -Fq $'\e' "$work/menu"; then exit 1; fi
rm "$work/installed"
printf '\nn\n' | script -qec "sh '$work/installer' install" /dev/null > "$work/no-stable"
grep -Fq 'Install a preview release? [y/N]' "$work/no-stable"
sh "$work/installer" update --channel preview --mirror https://relay.example
diff -u <(printf 'update\napp\n0.1.0-alpha.10\nhttps://relay.example\n') "$work/app-update"
printf '%s\n' '{"tag_name":"v0.1.0","draft":false,"prerelease":false,"assets":[{"name":"sing-man-openwrt-x86_64-0.1.0.apk"}]}' > "$work/stable.json"
sh "$work/installer" update
diff -u <(printf 'update\napp\n0.1.0\n\n') "$work/app-update"

sign_asset() {
    local name=$1 manifest=$2 arch=$3 digest
    digest=$(sha256sum "$work/assets/$name")
    printf '%s %s %s %s %s\n' "${4:-0.1.0-alpha.10}" "$arch" "$name" "${digest%% *}" \
        "$(stat -c %s "$work/assets/$name")" > "$work/assets/$manifest.manifest"
    "$usign" -S -s "$work/key.sec" -m "$work/assets/$manifest.manifest"
}

printf '0.1.0-alpha.10\n' > "$work/assets/sing-man-openwrt-x86_64-0.1.0-alpha.10.apk"
sign_asset sing-man-openwrt-x86_64-0.1.0-alpha.10.apk sing-man-openwrt-x86_64.apk x86_64
printf '%s\n' fixture-password | sh "$work/installer" install --channel preview --core-preview --mirror https://relay.example --bind 127.0.0.1:8443 --password-stdin
cmp "$work/installed" "$work/state/app-current.apk"
diff -u <(printf 'install-core\n--connection\nhttps://relay.example\n--preview\n') "$work/core-installed"
diff -u <(printf 'enable\nrestart\n') "$work/service-actions"
cat > "$work/bin/stty" <<'EOF'
#!/bin/sh
echo 'OpenWrt setup called external stty' >&2
exit 1
EOF
chmod +x "$work/bin/stty"
printf '\n\nfixture-password\nfixture-password\n' |
    script -qec "bash '$work/installer' setup" /dev/null > "$work/interactive-setup"
grep -Fq 'Allow public WebUI access? [y/N]' "$work/interactive-setup"
grep -Fq 'Panel: https://127.0.0.1:8443/' "$work/interactive-setup"
grep -Fxq '127.0.0.1:8443' "$work/setup"
printf 'y\n9443\nfixture-password\nfixture-password\n' |
    script -qec "bash '$work/installer' setup" /dev/null > "$work/public-setup"
grep -Fq 'Panel: https://192.0.2.1:9443/' "$work/public-setup"
grep -Fxq '[::]:9443' "$work/setup"
rm "$work/bin/stty"
sh "$work/installer" install
test "$(cat "$work/installed")" = 0.1.0-alpha.10
sh "$work/installer" uninstall
test ! -f "$work/installed"
test -f "$work/config/host.json"
rm -f "$work/network"
sh "$work/installer" install --file "$work/assets/sing-man-openwrt-x86_64-0.1.0-alpha.10.apk"
cmp "$work/installed" "$work/state/app-current.apk"
test ! -e "$work/network"

asset="$work/assets/install-sing-man.sh"
sed "s/^INSTALLER_VERSION=.*/INSTALLER_VERSION='0.1.0-alpha.10'/" "$work/installer" > "$asset"
sign_asset install-sing-man.sh install-sing-man.sh any

cp "$work/installer" "$work/debian-installer"
cp "$asset" "$work/signed-script"
printf '# tampered\n' >> "$asset"
if sh "$work/installer" self-update; then
    echo 'Tampered installer was accepted' >&2
    exit 1
fi
cmp "$work/installer" "$work/debian-installer"
cp "$work/signed-script" "$asset"
cp "$work/installer" "$work/menu-installer"
printf '4\n0\n' | script -qec "sh '$work/menu-installer'" /dev/null > "$work/menu-update"
grep -Eq '^  Installer +0\.1\.0-alpha\.10' "$work/menu-update"
sh "$work/installer" self-update
test "$(sh "$work/installer" --version)" = 0.1.0-alpha.10
sh "$work/installer" self-update | grep -Fq 'No newer script is available in the repository.'
printf 'ID=debian\n' > "$work/os-release"
sh "$work/debian-installer" self-update
test "$(sh "$work/debian-installer" --version)" = 0.1.0-alpha.10

toolkit_update() (
    local test_platform=$1
    # Load the generated functions without starting the interactive entry point.
    # shellcheck disable=SC1090
    source <(sed '$d' shell/downloads/sm.sh)
    # shellcheck disable=SC2034
    RELEASE_KEY=$(cat "$work/key.pub")
    # shellcheck disable=SC2034
    PLATFORM=$test_platform INSTALL_PATH="$work/$test_platform-sm.sh"
    # shellcheck disable=SC2034
    SCRIPT_VERSION=$(script_version "$INSTALL_PATH")
    # shellcheck disable=SC2034
    TMP_DIR=$(mktemp -d "$work/toolkit.XXXXXX")
    ui::confirm() { return 0; }
    self::update
)

cp shell/downloads/sm.sh "$work/openwrt-sm.sh"
cp shell/downloads/sm.sh "$work/debian-sm.sh"
sed 's/^SCRIPT_VERSION=.*/SCRIPT_VERSION="0.1.0-alpha.10"/' shell/downloads/sm.sh > "$work/assets/sm.sh"
sign_asset sm.sh sm.sh any
cp "$work/assets/sm.sh" "$work/signed-toolkit"
printf '# tampered\n' >> "$work/assets/sm.sh"
if toolkit_update openwrt; then
    echo 'Tampered toolkit was accepted' >&2
    exit 1
fi
cmp shell/downloads/sm.sh "$work/openwrt-sm.sh"
cp "$work/signed-toolkit" "$work/assets/sm.sh"
toolkit_update openwrt
test "$(bash "$work/openwrt-sm.sh" --version)" = 0.1.0-alpha.10
toolkit_update openwrt | grep -F '仓库没有更新的脚本版本。'

sed 's/^SCRIPT_VERSION=.*/SCRIPT_VERSION="0.1.0"/' shell/downloads/sm.sh > "$work/assets/sm.sh"
sign_asset sm.sh sm.sh any 0.1.0
toolkit_update debian
test "$(bash "$work/debian-sm.sh" --version)" = 0.1.0
