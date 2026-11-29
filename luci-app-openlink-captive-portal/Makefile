include $(TOPDIR)/rules.mk
PKG_NAME:=luci-app-openlink-captive-portal
PKG_VERSION:=1.0
PKG_RELEASE:=1
include $(INCLUDE_DIR)/package.mk

# A meta-package has no build system or runtime files of its own.
define Build/Compile
	true
endef

define Package/luci-app-openlink-captive-portal
  SECTION:=net
  CATEGORY:=Network
  TITLE:=OpenLink Captive Portal (All-In-One)
  DEPENDS:=+luci-app-openlink +openlink-portal +opennds +curl
endef

define Package/luci-app-openlink-captive-portal/description
  Full suite for OpenLink Captive Portal with Go backend and LuCI.
endef

# This is an intentionally empty convenience meta-package. The runtime files
# are installed by luci-app-openlink and openlink-portal.
define Package/luci-app-openlink-captive-portal/install
	$(INSTALL_DIR) $(1)
endef

$(eval $(call BuildPackage,luci-app-openlink-captive-portal))
