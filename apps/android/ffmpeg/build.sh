#!/bin/bash
# apps/android/ffmpeg/build.sh: builds libffmpegJNI.so, the audio decoders Nodo Play uses when the device has none
# for a track (AC3, E-AC3, MP2, MP3). It is FFmpeg built as LGPL (no --enable-gpl, no --enable-nonfree) with only those
# decoders, linked into Media3's JNI wrapper (jni/). The libraries land in src/main/jniLibs/ and are committed, so
# building the app does not need the NDK; run this again only to change the decoders or the FFmpeg version.
#   bash apps/android/ffmpeg/build.sh
# Needs the Android NDK r26b and CMake 3.22.1 from the SDK (sdkmanager "ndk;26.1.10909125" "cmake;3.22.1") and the
# FFmpeg source on release/6.0 (git clone --depth 1 --branch release/6.0 https://git.ffmpeg.org/ffmpeg.git).
# It uses the NDK's own make and CMake's ninja, so the host needs no build tools of its own.
set -euo pipefail
cd "$(dirname "$0")"
HERE=$PWD
T=${NODO_BUILD_TOOLS:-$HOME/nodo-build}
NDK=${NDK:-$T/sdk/ndk/26.1.10909125}
CMAKE_DIR=${CMAKE_DIR:-$T/sdk/cmake/3.22.1/bin}
FFMPEG_SRC=${FFMPEG_SRC:-$T/ffmpeg-src/ffmpeg}
API=23 # the app's minSdk
DECODERS=(ac3 eac3 mp3 mp2)
ABIS=(armeabi-v7a arm64-v8a x86 x86_64)

TC=$NDK/toolchains/llvm/prebuilt/linux-x86_64/bin
MAKE=$NDK/prebuilt/linux-x86_64/bin/make
for f in "$TC/clang" "$MAKE" "$CMAKE_DIR/cmake" "$CMAKE_DIR/ninja" "$FFMPEG_SRC/configure"; do
  [ -e "$f" ] || { echo "missing $f" >&2; exit 1; }
done

# Build out of a copy so the FFmpeg checkout stays clean.
W=$T/ffmpeg-work
rm -rf "$W" && mkdir -p "$W/jni"
cp -a "$FFMPEG_SRC" "$W/jni/ffmpeg"
cp "$HERE/jni/ffmpeg_jni.cc" "$HERE/jni/CMakeLists.txt" "$W/jni/"
JOBS=$(nproc)

opts=(--target-os=android --enable-static --disable-shared --disable-doc --disable-programs --disable-everything
  --disable-avdevice --disable-avformat --disable-swscale --disable-postproc --disable-avfilter --disable-symver
  --enable-swresample --disable-v4l2-m2m --disable-vulkan --disable-network --disable-autodetect
  --nm="$TC/llvm-nm" --ar="$TC/llvm-ar" --ranlib="$TC/llvm-ranlib" --strip="$TC/llvm-strip")
for d in "${DECODERS[@]}"; do opts+=(--enable-decoder="$d"); done

for abi in "${ABIS[@]}"; do
  case $abi in
    armeabi-v7a) extra=(--arch=arm --cpu=armv7-a --cross-prefix="$TC/armv7a-linux-androideabi$API-"
                   --extra-cflags="-march=armv7-a -mfloat-abi=softfp" --extra-ldflags="-Wl,--fix-cortex-a8") ;;
    arm64-v8a)   extra=(--arch=aarch64 --cpu=armv8-a --cross-prefix="$TC/aarch64-linux-android$API-") ;;
    x86)         extra=(--arch=x86 --cpu=i686 --cross-prefix="$TC/i686-linux-android$API-" --disable-asm) ;;
    x86_64)      extra=(--arch=x86_64 --cpu=x86-64 --cross-prefix="$TC/x86_64-linux-android$API-" --disable-asm) ;;
  esac
  echo "== FFmpeg $abi"
  (cd "$W/jni/ffmpeg" &&
    ./configure --libdir="android-libs/$abi" --host-cc="$TC/clang" "${extra[@]}" "${opts[@]}" > "$W/configure-$abi.log" &&
    "$MAKE" -j"$JOBS" > "$W/make-$abi.log" && "$MAKE" install-libs >> "$W/make-$abi.log" && "$MAKE" clean > /dev/null)
  echo "== JNI $abi"
  "$CMAKE_DIR/cmake" -S "$W/jni" -B "$W/out/$abi" -G Ninja -DCMAKE_MAKE_PROGRAM="$CMAKE_DIR/ninja" \
    -DCMAKE_TOOLCHAIN_FILE="$NDK/build/cmake/android.toolchain.cmake" -DANDROID_ABI="$abi" \
    -DANDROID_PLATFORM="android-$API" -DCMAKE_BUILD_TYPE=Release > "$W/cmake-$abi.log"
  "$CMAKE_DIR/cmake" --build "$W/out/$abi" >> "$W/cmake-$abi.log"
  mkdir -p "$HERE/src/main/jniLibs/$abi"
  "$TC/llvm-strip" --strip-unneeded -o "$HERE/src/main/jniLibs/$abi/libffmpegJNI.so" "$W/out/$abi/libffmpegJNI.so"
done

# What went in, for the licence notice (README.md) and anyone rebuilding it.
{
  echo "FFmpeg $(cat "$FFMPEG_SRC/RELEASE") ($(git -C "$FFMPEG_SRC" rev-parse HEAD 2>/dev/null || echo unknown))"
  echo "NDK $(basename "$NDK"), API $API, decoders: ${DECODERS[*]}"
  grep -h "^License:" "$W/configure-x86_64.log" || true
} > "$HERE/BUILD-INFO.txt"
cat "$HERE/BUILD-INFO.txt"
ls -la "$HERE"/src/main/jniLibs/*/
