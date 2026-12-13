#!/usr/bin/env bash
# Package the TV app for LG webOS TVs and projectors as an .ipk, for one server:
#   TVLIVE_SERVER=http://192.168.1.10:8080 scripts/package-webos.sh [out.ipk]
# Needs LG's webOS CLI (npm i -g @webos-tools/cli) for ares-package; install with
# `ares-install --device <name> out.ipk` once the TV is in Developer Mode.
# TVLIVE_WEBOS_STAGE=<dir> only writes the app's files there (no CLI needed).
set -euo pipefail
cd "$(dirname "$0")/.."
OUT="$(cd "$(dirname "${1:-tvlive.ipk}")" && pwd)/$(basename "${1:-tvlive.ipk}")"
SERVER="${TVLIVE_SERVER:-}"
SERVER="${SERVER%/}"
if [[ ! "$SERVER" =~ ^https?://[^/[:space:]\"\'\\]+$ ]]; then
  echo "set TVLIVE_SERVER to the tvlive server address, e.g. TVLIVE_SERVER=http://192.168.1.10:8080" >&2
  exit 1
fi
# One version for both builds: the Samsung one's (config.xml).
VERSION="$(sed -n 's/.*<widget[^>]* version="\([0-9.]*\)".*/\1/p' config.xml)"
[[ -n "$VERSION" ]] || { echo "no version in config.xml" >&2; exit 1; }
APP_ID="com.fernandoglatz.tvlive"

STAGE="${TVLIVE_WEBOS_STAGE:-}"
if [[ -z "$STAGE" ]]; then
  command -v ares-package >/dev/null || { echo "ares-package is not installed: npm i -g @webos-tools/cli" >&2; exit 1; }
  WORK="$(mktemp -d)"
  trap 'rm -rf "$WORK"' EXIT
  STAGE="$WORK/app"
fi
mkdir -p "$STAGE"
cp -R icon.png src "$STAGE/"
# Samsung's webapis.js does not exist on webOS.
grep -v '\$WEBAPIS' index.html > "$STAGE/index.html"
grep -v '\$WEBAPIS' app.html > "$STAGE/app.html"
sed -i.bak "s#server: ''#server: '$SERVER', version: '$VERSION'#" "$STAGE/src/config.js" && rm -f "$STAGE/src/config.js.bak"
grep -q "server: '$SERVER'" "$STAGE/src/config.js" || { echo "could not write the server address" >&2; exit 1; }
# disableBackHistoryAPI: the remote's Back key reaches the app (keyCode 461).
cat > "$STAGE/appinfo.json" <<JSON
{
  "id": "$APP_ID",
  "version": "$VERSION",
  "vendor": "tvlive",
  "type": "web",
  "main": "index.html",
  "title": "tvlive",
  "icon": "icon.png",
  "largeIcon": "icon.png",
  "bgColor": "#0b0f14",
  "resolution": "1920x1080",
  "disableBackHistoryAPI": true
}
JSON
[[ -n "${TVLIVE_WEBOS_STAGE:-}" ]] && { echo "staged the webOS app in $STAGE for $SERVER"; exit 0; }

ares-package --no-minify -o "$WORK" "$STAGE" >/dev/null
mv "$WORK/${APP_ID}_${VERSION}_all.ipk" "$OUT"
echo "wrote $OUT for $SERVER ($(du -h "$OUT" | cut -f1))"
