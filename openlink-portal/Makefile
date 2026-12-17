include $(TOPDIR)/rules.mk

PKG_NAME:=openlink-portal
PKG_VERSION:=1.0
PKG_RELEASE:=100
# r100 adds an origin-restricted LuCI embedding policy for the authenticated Payments Manager.
# r99 ships the refreshed secure Payments UI and environment-specific broker
# settings, including the SSLCOMMERZ Invoice/Bangla QR manager entry. The hosted
# broker keeps merchant credentials encrypted; none are written to router UCI.
# r98 queues trusted-FAS voucher device conflicts for administrator identity review.
# r95 adds privacy-minimized manual-payment notifications. r96 rejects
# credential-bearing Rocket GET profiles. r97 adds saved per-device upload/download
# caps for the next voucher, Trial or Provider Pass authorization.
PKG_LICENSE:=GPL-3.0-only AND BSD-3-Clause
PKG_MAINTAINER:=OpenLink Project Maintainers

# Use the X-WRT staged Go host compiler. The packages feed's Go values
# framework derives the target GOOS/GOARCH and CPU/float ABI from this SDK's
# ARCH and Kconfig values (GO_ARM, GO_ARM64, GO_MIPS, etc.).
# Payment credentials are runtime values entered through authenticated LuCI
# setup and encrypted by the hosted broker, never build-time parameters or
# router files. Preserve secrets exactly; omit them from all SDK artifacts.
# Voucher idle_timeout is passed to openNDS as the ninth ndsctl auth argument.
# openNDS 12 enforces this per-client value; 11.2 ignores the trailing argument
# and continues to enforce the gateway-wide authidletimeout.
PKG_BUILD_DEPENDS:=golang/host
PKG_BUILD_PARALLEL:=1
GO_HOST_VERSION:=1.27
GO_BIN:=$(STAGING_DIR_HOSTPKG)/lib/go-$(GO_HOST_VERSION)/bin/go

PKG_BUILD_DIR:=$(BUILD_DIR)/$(PKG_NAME)

include $(INCLUDE_DIR)/package.mk
include $(TOPDIR)/feeds/packages/lang/golang/golang-values.mk

# The X-WRT sstrip pass can leave Go ELF section metadata pointing beyond EOF.
# Match the pinned packages feed's golang-package.mk workaround even though
# this package invokes the Go compiler directly instead of GoPackage helpers.
ifneq ($(CONFIG_USE_SSTRIP),)
  ifneq ($(CONFIG_DEBUG),)
    STRIP:=$(TARGET_CROSS)strip --strip-unneeded --remove-section=.comment --remove-section=.note
  else
    STRIP:=$(TARGET_CROSS)strip --strip-all
  endif
endif

define Package/openlink-portal
  SECTION:=net
  CATEGORY:=Network
  SUBMENU:=Captive Portals
  TITLE:=OpenLink Captive Portal
  URL:=https://github.com/arafatrahmanzami/luci-app-openlink
  DEPENDS:=$(GO_ARCH_DEPENDS) +opennds +curl +ca-bundle +nftables-json +jsonfilter
  EXTRA_DEPENDS:=opennds (>=11.2.0-r1)
endef

define Package/openlink-portal/description
  OpenLink Captive Portal with Go backend and web frontend.
endef

define Build/Prepare
	# Remove the previous package build directory so stale Go sources cannot survive.
	rm -rf $(PKG_BUILD_DIR)
	mkdir -p $(PKG_BUILD_DIR)
	$(CP) ./backend/. $(PKG_BUILD_DIR)/
endef

define Build/Compile
	test -x $(GO_BIN) || { echo "X-WRT Go host compiler not found: $(GO_BIN)"; exit 1; }
	test -n "$(GO_OS)" -a -n "$(GO_ARCH)" || { echo "OpenWrt Go target mapping is empty (GO_OS=$(GO_OS), GO_ARCH=$(GO_ARCH))"; exit 1; }
	$(GO_BIN) version
	cd $(PKG_BUILD_DIR) && \
	GOOS=$(GO_OS) GOARCH=$(GO_ARCH) \
	GO386=$(GO_386) GOAMD64=$(GO_AMD64) \
	GOARM=$(GO_ARM) GOARM64=$(GO_ARM64) \
	GOMIPS=$(GO_MIPS) GOMIPS64=$(GO_MIPS64) GOPPC64=$(GO_PPC64) \
	CGO_ENABLED=0 GOPROXY=off GOTOOLCHAIN=local GOENV=off \
	$(GO_BIN) build -buildvcs=false -trimpath -ldflags="-s -w" -o voucher_server .
endef

define Package/openlink-portal/postinst
#!/bin/sh
[ -n "$${IPKG_INSTROOT}" ] && exit 0

# The package upgrade replaces voucher_server on disk.
# Restart only an already-running backend; preserve an intentionally stopped
# service and leave the firewall and openNDS untouched.
if pidof voucher_server >/dev/null 2>&1; then
    /etc/init.d/voucher restart || exit 1
fi

exit 0
endef

define Package/openlink-portal/install
	$(INSTALL_DIR) $(1)/opt/voucher
	$(INSTALL_DIR) $(1)/etc/uci-defaults
	# Preserve OpenLink's runtime data and encrypted administrator key in
	# firmware configuration backups. These paths contain sensitive records.
	$(INSTALL_DIR) $(1)/lib/upgrade/keep.d
	$(INSTALL_DATA) ./files/sysupgrade/keep.d/openlink $(1)/lib/upgrade/keep.d/openlink
	$(INSTALL_BIN) ./files/scripts/custombinauth.sh $(1)/opt/voucher/custombinauth.sh
	$(INSTALL_DIR) $(1)/usr/libexec
	$(INSTALL_BIN) ./files/scripts/openlink-dhcp-script-wrapper $(1)/usr/libexec/openlink-dhcp-script-wrapper
	$(INSTALL_BIN) ./files/scripts/openlink-dhcp-fingerprint-hook $(1)/usr/libexec/openlink-dhcp-fingerprint-hook
	$(INSTALL_BIN) ./files/scripts/openlink-identity-walledgarden $(1)/usr/libexec/openlink-identity-walledgarden
	$(INSTALL_BIN) ./files/opennds-custombinauth.uci $(1)/etc/uci-defaults/99-openlink-custombinauth
	$(INSTALL_BIN) $(PKG_BUILD_DIR)/voucher_server $(1)/opt/voucher/

	# Create persistent data directory for Go backend
	$(INSTALL_DIR) $(1)/data

	# Install the active OpenNDS FAS portal themes.
	# The old standalone NoDogSplash root page/splash files are not part of this package.
	$(INSTALL_DIR) $(1)/www/voucher/themes
	$(CP) ./files/themes/*.html $(1)/www/voucher/themes/
	$(INSTALL_DATA) ./files/provider-copy.js $(1)/www/voucher/provider-copy.js

	# Background audio is optional. Do not fail package builds when no licensed
	# audio asset is supplied; the current source intentionally ships no MP3.
	if [ -s ./files/music.mp3 ]; then \
		$(INSTALL_DATA) ./files/music.mp3 $(1)/www/voucher/music.mp3; \
	fi

	# Install the compiled React admin panel
	$(INSTALL_DIR) $(1)/www/voucher/admin
	# Install only the current static admin UI. The hashed legacy bundle remains in source history but is not packaged.
	$(INSTALL_DATA) ./files/admin/index.html $(1)/www/voucher/admin/index.html
	$(INSTALL_DATA) ./files/admin/app.js $(1)/www/voucher/admin/app.js
	$(INSTALL_DATA) ./files/admin/app.css $(1)/www/voucher/admin/app.css
	# Preserve the standalone Provider Pass history and payment-plan pages.
	$(INSTALL_DATA) ./files/admin/provider-pass-history.html $(1)/www/voucher/admin/provider-pass-history.html
	$(INSTALL_DATA) ./files/admin/payment-plans.html $(1)/www/voucher/admin/payment-plans.html

	# Install init script
	$(INSTALL_DIR) $(1)/etc/init.d
	$(INSTALL_BIN) ./files/voucher-server.init $(1)/etc/init.d/voucher

	# Install UCI defaults
endef

$(eval $(call BuildPackage,openlink-portal))
