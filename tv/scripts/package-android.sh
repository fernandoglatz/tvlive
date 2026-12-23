#!/usr/bin/env bash
# Package the TV app for Android TV and Fire TV as an .apk, for one server reached at one or
# more addresses, tried in that order at every start (the last one without asking):
#   TVLIVE_SERVER=http://192.168.1.10:8080,https://tvlive.example.com scripts/package-android.sh [out.apk]
# Needs JDK 17 and the Android SDK (ANDROID_HOME, default ~/Android/Sdk). The APK is signed
# with certificates/android/tvlive.jks, created on the first run: keep it, an update signed
# with another key does not install over the app. Install with
# `adb connect <tv ip>:5555 && adb install -r out.apk`.
# TVLIVE_ANDROID_STAGE=<dir> only writes the app's files there (no SDK needed).
set -euo pipefail
cd "$(dirname "$0")/.."
OUT="$(cd "$(dirname "${1:-tvlive.apk}")" && pwd)/$(basename "${1:-tvlive.apk}")"

usage() {
  echo "set TVLIVE_SERVER to the tvlive server's addresses, in the order to try them, e.g." >&2
  echo "TVLIVE_SERVER=http://192.168.1.10:8080,https://tvlive.example.com" >&2
  exit 1
}
SERVERS=()
IFS=',' read -r -a PARTS <<< "${TVLIVE_SERVER:-}"
for part in "${PARTS[@]}"; do
  part="$(echo "$part" | tr -d '[:space:]')"
  part="${part%/}"
  [[ -z "$part" ]] && continue
  [[ "$part" =~ ^https?://[^/[:space:]\"\'\\,]+$ ]] || usage
  SERVERS+=("$part")
done
[[ ${#SERVERS[@]} -gt 0 ]] || usage
LIST="$(IFS=','; echo "${SERVERS[*]}")"
LAST="${SERVERS[${#SERVERS[@]}-1]}"

# One version for every build: the Samsung one's (config.xml).
VERSION="$(sed -n 's/.*<widget[^>]* version="\([0-9.]*\)".*/\1/p' config.xml)"
[[ "$VERSION" =~ ^([0-9]+)\.([0-9]+)\.([0-9]+)$ ]] || { echo "no version in config.xml" >&2; exit 1; }
CODE=$(( 10#${BASH_REMATCH[1]} * 1000000 + 10#${BASH_REMATCH[2]} * 1000 + 10#${BASH_REMATCH[3]} ))

STAGE="${TVLIVE_ANDROID_STAGE:-}"
if [[ -z "$STAGE" ]]; then
  WORK="$(mktemp -d)"
  trap 'rm -rf "$WORK"' EXIT
  STAGE="$WORK/assets"
fi
WWW="$STAGE/www"
rm -rf "$WWW"
mkdir -p "$WWW"
cp -R icon.png src "$WWW/"
# Samsung's webapis.js does not exist on Android.
grep -v '\$WEBAPIS' index.html > "$WWW/index.html"
grep -v '\$WEBAPIS' app.html > "$WWW/app.html"
# The app picks the address (MainActivity, before the page loads) and tells it through its
# bridge; the last address stands in should the bridge be missing.
sed -i.bak "s#server: ''#server: (root.TvLiveAndroid \&\& root.TvLiveAndroid.server()) || '$LAST', version: '$VERSION'#" "$WWW/src/config.js" && rm -f "$WWW/src/config.js.bak"
grep -q "|| '$LAST'" "$WWW/src/config.js" || { echo "could not write the server address" >&2; exit 1; }
echo "$LIST" > "$STAGE/servers"
if [[ -n "${TVLIVE_ANDROID_STAGE:-}" ]]; then
  echo "staged the Android app in $STAGE for $LIST, version $VERSION (code $CODE)"
  exit 0
fi

export ANDROID_HOME="${ANDROID_HOME:-$HOME/Android/Sdk}"
[[ -d "$ANDROID_HOME/platforms" ]] || { echo "no Android SDK in $ANDROID_HOME (set ANDROID_HOME)" >&2; exit 1; }

# The signing key: made once, then every APK is signed with it.
KEYS="$(cd .. && pwd)/certificates/android"
KEYSTORE="$KEYS/tvlive.jks"
if [[ ! -f "$KEYSTORE" ]]; then
  mkdir -p "$KEYS"
  chmod 700 "$KEYS"
  ( umask 077; head -c 24 /dev/urandom | base64 | tr -d '/+=' > "$KEYS/password.txt" )
  keytool -genkeypair -keystore "$KEYSTORE" -storetype PKCS12 -alias tvlive -keyalg RSA -keysize 3072 \
    -validity 36500 -dname "CN=tvlive" -storepass:file "$KEYS/password.txt" >/dev/null 2>&1
  echo "made the signing key $KEYSTORE (keep it: updates must be signed with it)"
fi
export TVLIVE_KEYSTORE="$KEYSTORE"
TVLIVE_KEYSTORE_PASSWORD="$(cat "$KEYS/password.txt")"
export TVLIVE_KEYSTORE_PASSWORD

(cd android && ./gradlew --quiet assembleRelease -PtvliveAssets="$STAGE" -PtvliveVersionName="$VERSION" \
  -PtvliveVersionCode="$CODE" -PtvliveServers="$LIST")
cp android/app/build/outputs/apk/release/app-release.apk "$OUT"
echo "wrote $OUT for $LIST, version $VERSION ($(du -h "$OUT" | cut -f1))"
