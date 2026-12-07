include $(TOPDIR)/rules.mk

PKG_NAME:=pcat-manager
PKG_RELEASE:=4

PKG_SOURCE_PROTO:=git
PKG_SOURCE_URL:=https://github.com/photonicat/rockchip_rk3568_pcat_manager.git
PKG_SOURCE_DATE:=2026-11-17
PKG_SOURCE_VERSION:=a482b941bdbb0b303fbb4522a82cb843a086d32f
PKG_MIRROR_HASH:=skip

PKG_BUILD_DEPENDS:=meson/host

ifeq ($(PHOTONICAT2_SDK),1)
  PHOTONICAT2_TARGET:=@aarch64
else
  PHOTONICAT2_TARGET:=@TARGET_rockchip_armv8_DEVICE_ariaboard_photonicat2 +kmod-photonicat-pm
endif

include $(INCLUDE_DIR)/package.mk
include $(INCLUDE_DIR)/meson.mk

define Package/pcat-manager
  SECTION:=utils
  CATEGORY:=Utilities
  TITLE:=Photonicat 2 power management service
  URL:=https://github.com/photonicat/rockchip_rk3568_pcat_manager
  DEPENDS:=$(PHOTONICAT2_TARGET) +glib2 +libusb-1.0 +libjson-c
  $(if $(filter 1,$(PHOTONICAT2_SDK)),EXTRA_DEPENDS:=kmod-photonicat-pm (>=0))
endef

define Package/pcat-manager/preinst
#!/bin/sh
case "$${IPKG_INSTROOT}" in
  ""|/) ;;
  *) exit 0 ;;
esac
[ -r /tmp/sysinfo/board_name ] && [ "$$(cat /tmp/sysinfo/board_name)" = 'ariaboard,photonicat2' ] && exit 0
echo 'pcat-manager requires Ariaboard Photonicat 2.' >&2
exit 1
endef

define Package/pcat-manager/conffiles
/etc/config/pcat-manager
/etc/pcat-manager.conf
/etc/pcat-manager-userdata.conf
endef

define Package/pcat-manager/install
	$(INSTALL_DIR) $(1)/usr/bin $(1)/etc/init.d $(1)/etc/config
	$(INSTALL_BIN) $(MESON_BUILD_DIR)/src/pcat-manager $(1)/usr/bin/
	$(INSTALL_BIN) ./files/pcat-manager.init $(1)/etc/init.d/pcat-manager
	$(INSTALL_CONF) ./files/pcat-manager.config $(1)/etc/config/pcat-manager
	$(INSTALL_CONF) $(PKG_BUILD_DIR)/conf/pcat-manager.conf.sample $(1)/etc/pcat-manager.conf
endef

$(eval $(call BuildPackage,pcat-manager))
