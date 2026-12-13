#!/usr/bin/env bash
# Package the TV app as an UNSIGNED .wgt (no Tizen Studio needed), for one server:
#   TVLIVE_SERVER=http://192.168.1.10:8080 scripts/package-wgt.sh [out.wgt]
# Sign and install it with a widget-signing installer (Tizen Studio, or a tool such as
# apps2samsung: `apps2samsung-cli install tvlive.wgt --tv <ip> --tizen-cert public`).
set -euo pipefail
cd "$(dirname "$0")/.."
OUT="$(cd "$(dirname "${1:-tvlive.wgt}")" && pwd)/$(basename "${1:-tvlive.wgt}")"
SERVER="${TVLIVE_SERVER:-}"
SERVER="${SERVER%/}"
if [[ ! "$SERVER" =~ ^https?://[^/[:space:]\"\'\\]+$ ]]; then
  echo "set TVLIVE_SERVER to the tvlive server address, e.g. TVLIVE_SERVER=http://192.168.1.10:8080" >&2
  exit 1
fi
command -v zip >/dev/null || { echo "zip is not installed" >&2; exit 1; }
BUILD="$(mktemp -d)"
trap 'rm -rf "$BUILD"' EXIT
cp -R config.xml icon.png index.html app.html src "$BUILD/"
sed -i.bak "s#server: ''#server: '$SERVER'#" "$BUILD/src/config.js" && rm -f "$BUILD/src/config.js.bak"
grep -q "server: '$SERVER'" "$BUILD/src/config.js" || { echo "could not write the server address" >&2; exit 1; }
rm -f "$OUT"
(cd "$BUILD" && zip -qr -X "$OUT" config.xml icon.png index.html app.html src)
echo "wrote $OUT for $SERVER ($(du -h "$OUT" | cut -f1), unsigned)"
