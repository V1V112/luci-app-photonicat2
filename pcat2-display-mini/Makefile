include $(TOPDIR)/rules.mk

PKG_NAME:=pcat2-display-mini
PKG_RELEASE:=6

PKG_SOURCE_PROTO:=git
PKG_SOURCE_URL:=https://github.com/photonicat/photonicat2_mini_display.git
PKG_SOURCE_DATE:=2026-11-04
PKG_SOURCE_VERSION:=a13b0fa01656e547a61140085740e15b3605ca8a
PKG_MIRROR_HASH:=skip

PKG_LICENSE:=GPL-3.0-only
PKG_LICENSE_FILES:=README.md
ifeq ($(PHOTONICAT2_SDK),1)
  PKG_SKIP_DOWNLOAD:=1
else
  PKG_BUILD_DEPENDS:=golang/host
endif
PKG_BUILD_PARALLEL:=1

GO_PKG:=github.com/photonicat/photonicat2_mini_display
GO_PKG_BUILD_PKG:=$(GO_PKG)
GO_PKG_INSTALL_EXTRA:=config(_debian)?\.json
GO_PKG_LDFLAGS_X:=main.version=$(PKG_VERSION)

ifeq ($(PHOTONICAT2_SDK),1)
  PHOTONICAT2_TARGET:=@aarch64
else
  PHOTONICAT2_TARGET:=@TARGET_rockchip_armv8_DEVICE_ariaboard_photonicat2 +luci-app-mt5700m +mt5700m-transport +iw
endif

include $(INCLUDE_DIR)/package.mk
ifeq ($(PHOTONICAT2_SDK),1)
  DISPLAY_BINARY:=$(PHOTONICAT2_DISPLAY_STAGE)/pcat2_mini_display
  DISPLAY_RESOURCES:=$(PHOTONICAT2_DISPLAY_STAGE)

  define Build/Prepare
	$(INSTALL_DIR) $(PKG_BUILD_DIR)
  endef

  define Build/Compile
  endef
else
  include $(TOPDIR)/feeds/packages/lang/golang/golang-package.mk
  DISPLAY_BINARY:=$(GO_PKG_BUILD_BIN_DIR)/photonicat2_mini_display
  DISPLAY_RESOURCES:=$(PKG_BUILD_DIR)

  define Build/Prepare
	$(call Build/Prepare/Default)
	$(CP) ./files/*.go $(PKG_BUILD_DIR)/
  endef
endif

define Package/pcat2-display-mini
  SECTION:=utils
  CATEGORY:=Utilities
  TITLE:=Photonicat 2 mini display
  URL:=https://github.com/photonicat/photonicat2_mini_display
  DEPENDS:=$(PHOTONICAT2_TARGET)
  $(if $(filter 1,$(PHOTONICAT2_SDK)),EXTRA_DEPENDS:=luci-app-mt5700m$(comma) mt5700m-transport$(comma) iw)
endef

define Package/pcat2-display-mini/preinst
#!/bin/sh
case "$${IPKG_INSTROOT}" in
  ""|/) ;;
  *) exit 0 ;;
esac
[ -r /tmp/sysinfo/board_name ] && [ "$$(cat /tmp/sysinfo/board_name)" = 'ariaboard,photonicat2' ] && exit 0
echo 'pcat2-display-mini requires Ariaboard Photonicat 2.' >&2
exit 1
endef

define Package/pcat2-display-mini/conffiles
/etc/config/pcat2-display-mini
/etc/pcat2_mini_display-user_config.json
endef

define Package/pcat2-display-mini/install
	$(INSTALL_DIR) $(1)/usr/bin $(1)/etc/init.d $(1)/etc/config $(1)/usr/share/pcat2_mini_display
	$(INSTALL_BIN) $(DISPLAY_BINARY) $(1)/usr/bin/pcat2_mini_display
	$(INSTALL_BIN) ./files/pcat2-display-mini.init $(1)/etc/init.d/pcat2-display-mini
	$(INSTALL_CONF) ./files/pcat2-display-mini.config $(1)/etc/config/pcat2-display-mini
	$(INSTALL_DATA) ./files/managed-settings-v2 $(1)/usr/share/pcat2_mini_display/
	$(INSTALL_DATA) ./files/warthog618-sms.LICENSE $(1)/usr/share/pcat2_mini_display/
	$(CP) $(DISPLAY_RESOURCES)/assets $(DISPLAY_RESOURCES)/themes $(1)/usr/share/pcat2_mini_display/
endef

$(eval $(call BuildPackage,pcat2-display-mini))
