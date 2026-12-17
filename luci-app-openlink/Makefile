include $(TOPDIR)/rules.mk

PKG_NAME:=luci-app-openlink
PKG_VERSION:=1.0
PKG_RELEASE:=96
# r96 adds the authenticated Payments & Providers manager inside LuCI.
PKG_LICENSE:=GPL-3.0-only AND MIT
PKG_MAINTAINER:=OpenLink Project Maintainers
include $(INCLUDE_DIR)/package.mk

define Package/luci-app-openlink
  SECTION:=luci
  CATEGORY:=LuCI
  SUBMENU:=3. Applications
  TITLE:=OpenLink Captive Portal UI
  URL:=https://github.com/arafatrahmanzami/luci-app-openlink
  DEPENDS:=+luci-base +luci-compat +openlink-portal +jshn +jsonfilter +uci +rpcd-mod-file +rpcd-mod-ucode +ucode-mod-fs +ucode-mod-ubus +ucode-mod-uci
  EXTRA_DEPENDS:=openlink-portal (>=1.0-r100)
endef

define Build/Compile
endef

define Package/luci-app-openlink/conffiles
/etc/config/openlink
endef

define Package/luci-app-openlink/install
	# Install the CBI model and package-local transaction/controller/template code.
	$(INSTALL_DIR) $(1)/usr/lib/lua/luci/model/cbi/openlink
	$(INSTALL_DATA) ./luasrc/model/cbi/openlink/settings.lua $(1)/usr/lib/lua/luci/model/cbi/openlink/settings.lua
	$(INSTALL_DIR) $(1)/usr/lib/lua/luci/controller
	$(INSTALL_DATA) ./luasrc/controller/openlink.lua $(1)/usr/lib/lua/luci/controller/openlink.lua
	$(INSTALL_DIR) $(1)/usr/lib/lua/luci/openlink
	$(INSTALL_DATA) ./luasrc/openlink/transaction.lua $(1)/usr/lib/lua/luci/openlink/transaction.lua
	$(INSTALL_DATA) ./luasrc/openlink/form.lua $(1)/usr/lib/lua/luci/openlink/form.lua
	$(INSTALL_DATA) ./luasrc/openlink/voucher_list.lua $(1)/usr/lib/lua/luci/openlink/voucher_list.lua
	$(INSTALL_DIR) $(1)/usr/lib/lua/luci/view/openlink
	$(INSTALL_DATA) ./luasrc/view/openlink/confirm.htm $(1)/usr/lib/lua/luci/view/openlink/confirm.htm
	$(INSTALL_DATA) ./luasrc/view/openlink/payments.htm $(1)/usr/lib/lua/luci/view/openlink/payments.htm

	# Install the LuCI menu and ACL
	$(INSTALL_DIR) $(1)/usr/share/luci/menu.d
	$(INSTALL_DATA) ./root/usr/share/luci/menu.d/*.json $(1)/usr/share/luci/menu.d/

	# Install the OpenLink portal status view.
	$(INSTALL_DIR) $(1)/www/luci-static/resources/view/openlink
	$(INSTALL_DATA) ./htdocs/luci-static/resources/view/openlink/status.js $(1)/www/luci-static/resources/view/openlink/status.js

	# Install the local QR generator; no external QR service is used.
	$(INSTALL_DIR) $(1)/www/luci-static/resources/openlink
	$(INSTALL_DATA) ./htdocs/luci-static/resources/openlink/qrcode.js $(1)/www/luci-static/resources/openlink/qrcode.js

	# Retain the QR generator's MIT license.
	$(INSTALL_DIR) $(1)/usr/share/licenses/luci-app-openlink
	$(INSTALL_DATA) ./files/licenses/qrcode-generator-MIT.txt $(1)/usr/share/licenses/luci-app-openlink/qrcode-generator-MIT.txt


	$(INSTALL_DIR) $(1)/usr/share/rpcd/acl.d
	$(INSTALL_DATA) ./root/usr/share/rpcd/acl.d/*.json $(1)/usr/share/rpcd/acl.d/

	# Install native rpcd Ucode provider and isolated worker.
	$(INSTALL_DIR) $(1)/usr/share/rpcd/ucode $(1)/usr/share/ucode/openlink
	$(INSTALL_DATA) ./root/usr/share/rpcd/ucode/openlink.uc $(1)/usr/share/rpcd/ucode/openlink.uc
	$(INSTALL_DATA) ./root/usr/share/ucode/openlink/worker.uc $(1)/usr/share/ucode/openlink/worker.uc

	$(INSTALL_DIR) $(1)/usr/libexec
	$(INSTALL_BIN) ./root/usr/libexec/openlink-wireless $(1)/usr/libexec/openlink-wireless
	$(INSTALL_BIN) ./root/usr/libexec/openlink-voucher $(1)/usr/libexec/openlink-voucher
	$(INSTALL_BIN) ./root/usr/libexec/openlink-backend-migrate $(1)/usr/libexec/openlink-backend-migrate
	$(INSTALL_BIN) ./root/usr/libexec/openlink-hotspot-ttl $(1)/usr/libexec/openlink-hotspot-ttl


	# Install the default UCI config
	$(INSTALL_DIR) $(1)/etc/config
	$(INSTALL_DATA) ./root/etc/config/openlink $(1)/etc/config/openlink

	# Install the auto-creation UCI-defaults script
	$(INSTALL_DIR) $(1)/etc/uci-defaults
	$(INSTALL_BIN) ./root/etc/uci-defaults/99-openlink-setup $(1)/etc/uci-defaults/99-openlink-setup
endef

define Package/luci-app-openlink/postinst
#!/bin/sh
[ -n "$${IPKG_INSTROOT}" ] && exit 0

# Remove only the superseded standalone Lua-Ubus provider.
# Keep the legacy setup helper during the r15 transition for recovery.
rm -f /usr/libexec/rpcd/openlink || exit 1

# Reload rpcd so it loads the newly installed native Ucode provider.
/etc/init.d/rpcd reload

# Invalidate the cached LuCI route index so the package-local controller
# replaces the old JSON CBI route without requiring a web-server restart.
rm -f /tmp/luci-indexcache

# Intentionally do not migrate UCI state or start/stop/restart services here.
# Lifecycle changes are performed only by an explicit authenticated action.
endef

$(eval $(call BuildPackage,luci-app-openlink))
