include $(TOPDIR)/rules.mk

PKG_NAME:=luci-app-photonicat2
PKG_VERSION:=1.0.0
PKG_RELEASE:=2

LUCI_TITLE:=Photonicat 2 power and display management
LUCI_DEPENDS:=@TARGET_rockchip_armv8_DEVICE_ariaboard_photonicat2 +luci-base +pcat-manager +pcat2-display-mini +lua +libubus-lua +libuci-lua +luci-lib-jsonc +luci-lib-nixio +curl
LUCI_PKGARCH:=all

include $(TOPDIR)/feeds/luci/luci.mk

# call BuildPackage - OpenWrt buildroot signature
