include $(TOPDIR)/rules.mk

PKG_NAME:=luci-app-photonicat2
PKG_VERSION:=1.3.0
PKG_RELEASE:=1

LUCI_TITLE:=Photonicat 2 power and display management
PHOTONICAT2_RUNTIME_DEPS:=luci-base lua libubus-lua libuci-lua luci-lib-jsonc luci-lib-nixio curl pcat-manager pcat2-display-mini
LUCI_PKGARCH:=$(ARCH_PACKAGES)
# Match the companion revisions that implement the bundled features.
LUCI_EXTRA_DEPENDS:=pcat-manager (>=2026.11.17~a482b941-r4), pcat2-display-mini (>=2026.11.04~a13b0fa0-r11)

# The generic armv8 SDK also builds packages for the opkg-era firmware.
# Firmware builds retain the exact device selector. The packaged
# dependencies and live board check apply to both build modes.
ifeq ($(PHOTONICAT2_SDK),1)
  LUCI_DEPENDS:=@aarch64
  LUCI_MINIFY_JS:=0
else
  LUCI_DEPENDS:=@TARGET_rockchip_armv8_DEVICE_ariaboard_photonicat2
endif
LUCI_DEPENDS+=$(addprefix +,$(PHOTONICAT2_RUNTIME_DEPS))

define Package/$(PKG_NAME)/preinst
#!/bin/sh
case "$${IPKG_INSTROOT}" in
  ""|/) ;;
  *) exit 0 ;;
esac
[ -r /tmp/sysinfo/board_name ] && [ "$$(cat /tmp/sysinfo/board_name)" = 'ariaboard,photonicat2' ] && exit 0
echo 'luci-app-photonicat2 requires Ariaboard Photonicat 2.' >&2
exit 1
endef

include $(TOPDIR)/feeds/luci/luci.mk

# call BuildPackage - OpenWrt buildroot signature
