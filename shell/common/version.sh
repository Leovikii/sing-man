# Use the same product version grammar and ordering as the installer.
source shell/common/release.sh
source shell/installer/releases.sh

version::is_valid() { valid_version "$1"; }
version::is_prerelease() { valid_version "$1" && [[ "$1" == *-* ]]; }
version::ge() { allow_install_version "$1" "$2"; }
