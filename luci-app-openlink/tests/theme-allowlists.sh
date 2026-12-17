#!/bin/sh
# Keep all theme-selection boundaries in sync with the backend renderer.
set -eu

LUA_FILE="luci-app-openlink/luasrc/model/cbi/openlink/settings.lua"
CONFIRM_CONTROLLER="luci-app-openlink/luasrc/controller/openlink.lua"
START_HELPER="luci-app-openlink/root/usr/libexec/openlink-backend-migrate"
CONTROLLER="luci-app-openlink/luasrc/controller/openlink.lua"
LUCI_MAKE="luci-app-openlink/Makefile"
META_MAKE="luci-app-openlink-captive-portal/Makefile"

grep -Eq '\["bangla-business"\][[:space:]]*=[[:space:]]*true' "$LUA_FILE"
grep -Fq '["bangla-business"] = true' "$CONFIRM_CONTROLLER"
grep -Eq 'default\|modern\|corporate\|music\|bangla-business\)' "$START_HELPER"

# Keep the optional audio manager constrained to one bounded MP3 upload.
grep -Fq 'function action_music_upload()' "$CONTROLLER"
grep -Fq 'http.setfilehandler' "$CONTROLLER"
grep -Fq 'MUSIC_UPLOAD_LIMIT = 5 * 1024 * 1024' "$CONTROLLER"
grep -Fq 'openlink_valid_mp3' "$CONTROLLER"
grep -Fq 'fs.rename(temp_path, MUSIC_AUDIO_PATH)' "$CONTROLLER"
grep -Fq 'fs.unlink(MUSIC_AUDIO_PATH)' "$CONTROLLER"
grep -Fq '"admin", "services", "openlink", "music"' "$CONTROLLER"
grep -Fq 'openlink-music-audio' "$LUA_FILE"
grep -Fq 'openlink-music-upload' "$LUA_FILE"
grep -Fq 'accept=".mp3,audio/mpeg"' "$LUA_FILE"
grep -Fq 'credentials:"same-origin"' "$LUA_FILE"
grep -Fq 'PKG_RELEASE:=96' "$LUCI_MAKE"
grep -Fq 'openlink-portal (>=1.0-r100)' "$LUCI_MAKE"
grep -Fq 'PKG_RELEASE:=76' "$META_MAKE"
grep -Fq 'luci-app-openlink (>=1.0-r96)' "$META_MAKE"

echo "Theme allowlists and Music Theme MP3 upload controls passed."
