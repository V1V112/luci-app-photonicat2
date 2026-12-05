include $(TOPDIR)/rules.mk

PKG_NAME:=luci-app-photonicat2
PKG_VERSION:=1.1.0
PKG_RELEASE:=1

LUCI_TITLE:=Photonicat 2 power and display management
PHOTONICAT2_RUNTIME_DEPS:=luci-base lua libubus-lua libuci-lua luci-lib-jsonc luci-lib-nixio curl pcat-manager pcat2-display-mini
LUCI_PKGARCH:=$(ARCH_PACKAGES)

# The generic armv8 SDK also builds packages for the opkg-era firmware.
# Keep the companion dependencies in the package metadata without needing
# their sources in this SDK. Firmware builds retain the device selector.
ifeq ($(PHOTONICAT2_SDK),1)
  LUCI_DEPENDS:=@aarch64
  LUCI_EXTRA_DEPENDS:=$(subst $(space),$(comma),$(PHOTONICAT2_RUNTIME_DEPS))
  LUCI_MINIFY_JS:=0
else
  LUCI_DEPENDS:=@TARGET_rockchip_armv8_DEVICE_ariaboard_photonicat2 $(addprefix +,$(PHOTONICAT2_RUNTIME_DEPS))
endif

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
