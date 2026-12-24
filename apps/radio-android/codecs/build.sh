#!/bin/bash
# apps/radio-android/codecs/build.sh: builds the encoders Android does not have for the phone's own booth:
# libnodomp3.so (LAME, LGPL) and libnodoopus.so (libopus, BSD), for the four Android ABIs. They land in
# app/src/main/jniLibs/ and are committed, so building the app does not need the NDK; run this again only to change them.
#   bash apps/radio-android/codecs/build.sh
# Needs the Android NDK r26b from the SDK (sdkmanager "ndk;26.1.10909125") and Docker, only to fetch Debian's signed
# source packages of LAME and Opus (the same ones as the booth's FFmpeg).
set -euo pipefail
cd "$(dirname "$0")"
HERE=$PWD
T=${NODO_BUILD_TOOLS:-$HOME/nodo-build}
NDK=${NDK:-$T/sdk/ndk/26.1.10909125}
API=24 # the app's minSdk
TC=$NDK/toolchains/llvm/prebuilt/linux-x86_64/bin
MAKE=$NDK/prebuilt/linux-x86_64/bin/make
for f in "$TC/clang" "$MAKE"; do [ -e "$f" ] || { echo "missing $f" >&2; exit 1; }; done
W=$T/radio-codecs
mkdir -p "$W/src"
if ! ls -d "$W"/src/lame-*/ "$W"/src/opus-*/ > /dev/null 2>&1; then
  docker run --rm -v "$W/src:/src" debian:bookworm bash -euo pipefail -c '
    sed -i "s/^Types: deb\$/Types: deb deb-src/" /etc/apt/sources.list.d/debian.sources
    apt-get update -qq > /dev/null
    DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends dpkg-dev ca-certificates > /dev/null
    cd /src && apt-get source -qq lame opus > /dev/null 2>&1
    chown -R $(stat -c %u:%g /src) /src'
fi
LAME=$(ls -d "$W"/src/lame-*/ | head -1) OPUS=$(ls -d "$W"/src/opus-*/ | head -1)

one() { # one ABI
  local abi=$1 host=$2 cc="$TC/$3$API-clang" b="$W/$1"
  rm -rf "$b" && mkdir -p "$b/lame" "$b/opus" "$b/lib"
  export CC="$cc" AR="$TC/llvm-ar" RANLIB="$TC/llvm-ranlib" STRIP="$TC/llvm-strip" NM="$TC/llvm-nm" CFLAGS="-O2 -fPIC" MAKE
  (cd "$b/lame" && "$LAME/configure" -q --host="$host" --enable-static --disable-shared --disable-frontend --disable-decoder \
    --disable-gtktest > configure.log 2>&1 && "$MAKE" -s -j3 > make.log 2>&1)
  (cd "$b/opus" && "$OPUS/configure" -q --host="$host" --enable-static --disable-shared --disable-doc \
    --disable-extra-programs > configure.log 2>&1 && "$MAKE" -s -j3 > make.log 2>&1)
  local out="$HERE/../app/src/main/jniLibs/$abi"
  mkdir -p "$out"
  # 16 KB pages: Android 15 devices may ask for them.
  local link=(-O2 -fPIC -shared -Wl,-z,max-page-size=16384 -Wl,--gc-sections -Wl,--exclude-libs,ALL)
  "$cc" "${link[@]}" -DNODO_MP3 -I"$LAME/include" "$HERE/codecs_jni.c" "$b/lame/libmp3lame/.libs/libmp3lame.a" -lm -o "$b/lib/libnodomp3.so"
  "$cc" "${link[@]}" -DNODO_OPUS -I"$OPUS/include" "$HERE/codecs_jni.c" "$b/opus/.libs/libopus.a" -lm -o "$b/lib/libnodoopus.so"
  for l in nodomp3 nodoopus; do "$TC/llvm-strip" --strip-unneeded -o "$out/lib$l.so" "$b/lib/lib$l.so"; done
  echo "$abi ok"
}
pids=()
one armeabi-v7a arm-linux-androideabi armv7a-linux-androideabi & pids+=($!)
one arm64-v8a aarch64-linux-android aarch64-linux-android & pids+=($!)
one x86 i686-linux-android i686-linux-android & pids+=($!)
one x86_64 x86_64-linux-android x86_64-linux-android & pids+=($!)
for p in "${pids[@]}"; do wait "$p"; done

cp "$LAME/COPYING" "$HERE/LAME-LICENSE.txt"
cp "$OPUS/COPYING" "$HERE/OPUS-LICENSE.txt"
{
  echo "libnodomp3.so: LAME $(basename "$LAME" | sed 's/^lame-//'), LGPL 2 or later (LAME-LICENSE.txt)"
  echo "libnodoopus.so: Opus $(basename "$OPUS" | sed 's/^opus-//'), BSD (OPUS-LICENSE.txt)"
  echo "Sources: Debian bookworm's source packages (apt-get source lame opus), unchanged. NDK $(basename "$NDK"), API $API."
  echo "Build script: apps/radio-android/codecs/build.sh"
} > "$HERE/BUILD-INFO.txt"
cat "$HERE/BUILD-INFO.txt"
ls -la "$HERE"/../app/src/main/jniLibs/*/
