#!/usr/bin/env bash
set -euo pipefail

project="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
format="${1:?Specify ipk or apk}"
output="$(realpath -m "${2:?Specify the output directory}")"
display_stage="$(realpath "${3:?Specify the prepared display payload}")"
[[ -x $display_stage/pcat2_mini_display && -d $display_stage/assets && -d $display_stage/themes ]]
suite=(pcat-manager pcat2-display-mini luci-app-photonicat2)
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

./scripts/feeds update base packages luci
./scripts/feeds install glib2 libusb-1.0 libjson-c
for package in "${suite[@]}"; do
  cp -a "$project/$package" "package/$package"
done
build_args=(PHOTONICAT2_SDK=1 "PHOTONICAT2_DISPLAY_STAGE=$display_stage" CONFIG_AUTOREMOVE=)

# The SDK already supplies the target, toolchain and package format.
cat >> .config <<'CONFIG'
# CONFIG_ALL is not set
# CONFIG_ALL_KMODS is not set
# CONFIG_ALL_NONSHARED is not set
CONFIG_PACKAGE_pcat-manager=m
CONFIG_PACKAGE_pcat2-display-mini=m
CONFIG_PACKAGE_luci-app-photonicat2=m
CONFIG
make defconfig "${build_args[@]}"
grep -Fx 'CONFIG_TARGET_ARCH_PACKAGES="aarch64_generic"' .config
for package in "${suite[@]}"; do
  grep -Fx "CONFIG_PACKAGE_$package=m" .config
done
if [[ $format == apk ]]; then
  grep -Fx 'CONFIG_USE_APK=y' .config
else
  if grep -Fxq 'CONFIG_USE_APK=y' .config; then
    printf 'Expected the opkg SDK.\n' >&2
    exit 1
  fi
fi

make -j"$(nproc)" package/luci-app-photonicat2/compile "${build_args[@]}" V=s
for name in "${suite[@]}"; do
  mapfile -t packages < <(find bin -type f -name "$name[-_]*.$format")
  if [[ ${#packages[@]} -ne 1 ]]; then
    printf 'Expected one aarch64_generic .%s for %s.\n' "$format" "$name" >&2
    exit 1
  fi
  package="${packages[0]}"
  case "$name" in
    luci-app-photonicat2) payload_path=./usr/libexec/rpcd/photonicat2 ;;
    pcat-manager) payload_path=./usr/bin/pcat-manager ;;
    pcat2-display-mini) payload_path=./usr/bin/pcat2_mini_display ;;
  esac

  if [[ $format == ipk ]]; then
    tar -xzf "$package" -O ./control.tar.gz | tar -xz -C "$scratch"
    grep -Fx 'Architecture: aarch64_generic' "$scratch/control"
    grep -Fq 'ariaboard,photonicat2' "$scratch/preinst"
    tar -xzf "$package" -O ./data.tar.gz | tar -xzOf - "$payload_path" > "$scratch/payload"
  else
    sdk_apk=staging_dir/host/bin/apk
    "$sdk_apk" adbdump "$package" > "$scratch/apk-metadata"
    grep -E 'arch:[[:space:]]+aarch64_generic' "$scratch/apk-metadata"
    grep -Eq 'pre-install:' "$scratch/apk-metadata"
    grep -Eq 'pre-upgrade:' "$scratch/apk-metadata"
    grep -FRq 'ariaboard,photonicat2' build_dir/target-*/"$name"*/apk-aarch64_generic/"$name"/preinst
    cp "staging_dir"/target-*/root-rockchip/"${payload_path#./}" "$scratch/payload"
  fi
  if [[ $name == luci-app-photonicat2 ]]; then
    grep -Fq 'go_get_status.json' "$scratch/payload"
    grep -Fq '"device_controls"' "$scratch/payload"
    grep -Fq '"fan_settings"' "$scratch/payload"
    for view in photonicat2 photonicat2-power; do
      view_path="./www/luci-static/resources/view/$view.js"
      if [[ $format == ipk ]]; then
        tar -xzf "$package" -O ./data.tar.gz | tar -xOzf - "$view_path" > "$scratch/$view.js"
      else
        cp "staging_dir"/target-*/root-rockchip/"${view_path#./}" "$scratch/$view.js"
      fi
    done
    grep -Fq 'require view.photonicat2-power as powerControls' "$scratch/photonicat2.js"
    grep -Fq 'power_policy' "$scratch/photonicat2-power.js"
    for dependency in pcat-manager pcat2-display-mini; do
      if [[ $format == ipk ]]; then
        grep '^Depends:' "$scratch/control" | grep -q "$dependency"
      else
        grep -Fq "$dependency" "$scratch/apk-metadata"
      fi
    done
  else
    if [[ $name == pcat-manager ]]; then
      grep -aFq 'luci-fan-set' "$scratch/payload"
    fi
    readelf -h "$scratch/payload" > "$scratch/elf-header"
    grep -Eq 'Machine:[[:space:]]+AArch64' "$scratch/elf-header"
  fi
  cp "$package" "$output/"
done
