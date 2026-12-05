#!/usr/bin/env bash
set -euo pipefail

project="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
format="${1:?Specify ipk or apk}"
output="$(realpath -m "${2:?Specify the output directory}")"
case "$format" in
  ipk) directory="releases/24.10.7" ;;
  apk) directory="snapshots" ;;
  *) printf 'Unsupported package format: %s\n' "$format" >&2; exit 1 ;;
esac

scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT
mkdir -p "$output"
cd "$scratch"
mirror="https://downloads.immortalwrt.org/$directory/targets/rockchip/armv8"
curl -fSL --retry 4 --retry-all-errors "$mirror/sha256sums" -o sha256sums
if ! read -r checksum sdk < <(awk '
  $2 ~ /^\*?immortalwrt-sdk(-[^\/[:space:]]+)?-rockchip-armv8_[^\/[:space:]]+\.Linux-x86_64\.tar\.zst$/ {
    sub(/^\*/, "", $2)
    print $1, $2
    exit
  }' sha256sums); then
  printf 'No rockchip/armv8 SDK was found in %s/sha256sums.\n' "$mirror" >&2
  exit 1
fi
curl -fSL --retry 4 --retry-all-errors "$mirror/$sdk" -o "$sdk"
printf '%s  %s\n' "$checksum" "$sdk" | sha256sum -c -
mkdir sdk
tar --zstd -xf "$sdk" -C sdk --strip-components=1
cd sdk

./scripts/feeds update luci
mkdir package/luci-app-photonicat2
cp -a "$project"/{Makefile,htdocs,root} package/luci-app-photonicat2/

# The SDK already supplies the target, toolchain and package format.
cat >> .config <<'CONFIG'
# CONFIG_ALL is not set
# CONFIG_ALL_KMODS is not set
# CONFIG_ALL_NONSHARED is not set
CONFIG_PACKAGE_luci-app-photonicat2=m
CONFIG
make defconfig PHOTONICAT2_SDK=1
grep -Fx 'CONFIG_TARGET_ARCH_PACKAGES="aarch64_generic"' .config
grep -Fx 'CONFIG_PACKAGE_luci-app-photonicat2=m' .config
if [[ $format == apk ]]; then
  grep -Fx 'CONFIG_USE_APK=y' .config
else
  if grep -Fxq 'CONFIG_USE_APK=y' .config; then
    printf 'Expected the opkg SDK.\n' >&2
    exit 1
  fi
fi

make -j"$(nproc)" package/luci-app-photonicat2/compile PHOTONICAT2_SDK=1 CONFIG_AUTOREMOVE= V=s
mapfile -t packages < <(find bin/packages/aarch64_generic -type f -name "luci-app-photonicat2*.$format")
if [[ ${#packages[@]} -ne 1 ]]; then
  printf 'Expected exactly one aarch64_generic .%s package.\n' "$format" >&2
  exit 1
fi
package="${packages[0]}"

if [[ $format == ipk ]]; then
  tar -xzf "$package" -O ./control.tar.gz | tar -xz -C "$scratch"
  grep -Fx 'Architecture: aarch64_generic' "$scratch/control"
  grep '^Depends:' "$scratch/control" | grep -q 'pcat-manager'
  grep '^Depends:' "$scratch/control" | grep -q 'pcat2-display-mini'
  grep -Fq 'ariaboard,photonicat2' "$scratch/preinst"
else
  staging_dir/host/bin/apk adbdump "$package" > "$scratch/apk-metadata"
  grep -E 'arch:[[:space:]]+aarch64_generic' "$scratch/apk-metadata"
  grep -Eq 'pcat-manager' "$scratch/apk-metadata"
  grep -Eq 'pcat2-display-mini' "$scratch/apk-metadata"
  grep -Eq 'pre-install:' "$scratch/apk-metadata"
  grep -Eq 'pre-upgrade:' "$scratch/apk-metadata"
  grep -FRq 'ariaboard,photonicat2' build_dir/target-*/luci-app-photonicat2*/apk-aarch64_generic/luci-app-photonicat2/preinst
fi
cp "$package" "$output/"
