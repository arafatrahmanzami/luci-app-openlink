include $(TOPDIR)/rules.mk
PKG_NAME:=luci-app-openlink-captive-portal
PKG_VERSION:=1.0
PKG_RELEASE:=76
PKG_LICENSE:=GPL-3.0-only
PKG_MAINTAINER:=OpenLink Project Maintainers
include $(INCLUDE_DIR)/package.mk

# This convenience package contains no source code; it only pulls in the
# backend, LuCI app, and OpenNDS dependencies.
define Package/luci-app-openlink-captive-portal
  SECTION:=net
  CATEGORY:=Network
  TITLE:=OpenLink Captive Portal (All-In-One)
  URL:=https://github.com/arafatrahmanzami/luci-app-openlink
  PKGARCH:=all
  DEPENDS:=+luci-app-openlink +openlink-portal +opennds +curl
  EXTRA_DEPENDS:=luci-app-openlink (>=1.0-r96), openlink-portal (>=1.0-r100)
endef

define Package/luci-app-openlink-captive-portal/description
  Full suite for OpenLink Captive Portal with Go backend and LuCI.
endef

# Override the package framework's default make invocation. The package
# payload is intentionally empty; its runtime files are installed by the
# luci-app-openlink and openlink-portal dependencies.
define Build/Compile
:
endef

define Package/luci-app-openlink-captive-portal/install
	$(INSTALL_DIR) $(1)
endef

$(eval $(call BuildPackage,luci-app-openlink-captive-portal))
