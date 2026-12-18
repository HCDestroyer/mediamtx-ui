#!/bin/bash
# apps/android/build.sh: builds Nodo TV for Android (phones, tablets, Android TV, Google TV, boxes, Fire TV) and runs
# its unit tests. Needs JDK 17, the Android SDK (platform 35) and Gradle; by default it takes them from ~/nodo-build,
# where they can be installed without root. The APKs land in apps/android/dist/.
#   bash apps/android/build.sh                 debug APK (accepts any Nodo when no site keys were given)
#   bash apps/android/build.sh assembleRelease release APK: needs NODO_SITE_KEYS and the NODO_KEYSTORE* variables
# Build settings (see app/build.gradle.kts): NODO_SERVER, NODO_SITE_KEYS, NODO_TECH_PIN.
set -euo pipefail
cd "$(dirname "$0")"
T=${NODO_BUILD_TOOLS:-$HOME/nodo-build}
export JAVA_HOME=${JAVA_HOME:-$T/jdk}
export ANDROID_HOME=${ANDROID_HOME:-$T/sdk}
GRADLE=${GRADLE:-$T/gradle/bin/gradle}
[ -x "$GRADLE" ] || GRADLE=./gradlew # no local Gradle: the wrapper downloads it
TASK=${1:-assembleDebug}
if [ "$TASK" = assembleRelease ] && [ -z "${NODO_SITE_KEYS:-}" ]; then
  echo "a release needs NODO_SITE_KEYS (IPTV -> Ajustes -> App de Nodo -> clave pública del sitio)" >&2
  exit 1
fi
SRC=$PWD
# Gradle on a Windows drive seen from WSL is slow: build a Linux copy.
if [[ "$SRC" == /mnt/* ]]; then
  W=$T/src
  rm -rf "$W" && mkdir -p "$W"
  tar -C "$SRC" --exclude=./build --exclude=./app/build --exclude=./.gradle --exclude=./dist -cf - . | tar -C "$W" -xf -
  cd "$W"
fi
echo "sdk.dir=$ANDROID_HOME" > local.properties
"$GRADLE" --no-daemon --console=plain -q "$TASK" testDebugUnitTest
mkdir -p "$SRC/dist"
find app/build/outputs/apk -name '*.apk' -exec cp {} "$SRC/dist/" \;
ls -la "$SRC/dist"
