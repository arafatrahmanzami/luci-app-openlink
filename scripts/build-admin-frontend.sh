#!/bin/sh
set -eu

ROOT="$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)"
SOURCE="$ROOT/frontend-admin"
DEST="$ROOT/openlink-portal/files/admin"

for file in index.html app.js app.css; do
    [ -s "$SOURCE/$file" ] || {
        echo "Missing admin frontend source: $SOURCE/$file" >&2
        exit 1
    }
done

mkdir -p "$DEST"
cp "$SOURCE/index.html" "$DEST/index.html"
cp "$SOURCE/app.js" "$DEST/app.js"
cp "$SOURCE/app.css" "$DEST/app.css"
chmod 0644 "$DEST/index.html" "$DEST/app.js" "$DEST/app.css"

if command -v node >/dev/null 2>&1; then
    node --check "$SOURCE/app.js"
fi

cmp "$SOURCE/index.html" "$DEST/index.html"
cmp "$SOURCE/app.js" "$DEST/app.js"
cmp "$SOURCE/app.css" "$DEST/app.css"
echo "OpenLink admin frontend built into openlink-portal/files/admin."
