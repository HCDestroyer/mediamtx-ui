#!/bin/bash
# Builds the small FFmpeg that Nodo Radio Cabina carries (ffmpeg.exe, LGPL 2.1): it turns the booth's sound
# (32-bit float PCM on its standard input) into AAC, MP3 or Opus, in ADTS, MP3, Ogg or MPEG-TS, on its standard
# output, and decodes the automation's audio files (MP3, AAC/M4A, FLAC, Ogg Vorbis/Opus, WAV) and other stations'
# streams (also MPEG-TS, of HLS) to PCM, with their tags. The cabina does the network itself. MP3 comes from LAME (LGPL)
# and Opus from libopus (BSD), both built static from Debian's signed source packages. Runs in Docker (Debian with
# MinGW), so nothing is installed on the machine.
#
#   bash apps/radio-encoder/ffmpeg/build.sh [ffmpeg source checkout]
#
# The source defaults to ~/nodo-build/ffmpeg-src/ffmpeg (the same FFmpeg 6.0.2 as Nodo Play's).
set -euo pipefail
cd "$(dirname "$0")"
SRC=${1:-$HOME/nodo-build/ffmpeg-src/ffmpeg}
OUT=$PWD/bin
mkdir -p "$OUT"
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
mkdir "$WORK/ffmpeg"
git -C "$SRC" archive --format=tar HEAD | tar -C "$WORK/ffmpeg" -xf -
REV=$(git -C "$SRC" rev-parse HEAD)
VER=$(cat "$WORK/ffmpeg/RELEASE")

docker run --rm -v "$WORK:/src" -v "$OUT:/out" debian:bookworm bash -euo pipefail -c '
sed -i "s/^Types: deb\$/Types: deb deb-src/" /etc/apt/sources.list.d/debian.sources
apt-get update -qq >/dev/null
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends mingw-w64 make nasm pkg-config \
  dpkg-dev ca-certificates >/dev/null
trap "chown -R \$(stat -c %u:%g /out) /src /out" EXIT
H=x86_64-w64-mingw32
D=/src/deps
cd /src
apt-get source -qq lame opus >/dev/null 2>&1
ls -d lame-*/ opus-*/
(cd lame-*/ && ./configure -q --host=$H --prefix=$D --enable-static --disable-shared --disable-frontend \
  --disable-decoder --disable-gtktest && make -s -j"$(nproc)" >/dev/null && make -s install >/dev/null)
# No _FORTIFY_SOURCE or stack protector: with MinGW they need libssp, which a static ffmpeg.exe would not find.
(cd opus-*/ && CPPFLAGS=-D_FORTIFY_SOURCE=0 ./configure -q --host=$H --prefix=$D --enable-static --disable-shared \
  --disable-doc --disable-hardening --disable-stack-protector \
  --disable-extra-programs && make -s -j"$(nproc)" >/dev/null && make -s install >/dev/null)
cd ffmpeg
PKG_CONFIG_LIBDIR=$D/lib/pkgconfig ./configure --target-os=mingw32 --arch=x86_64 --cross-prefix=$H- \
  --pkg-config=pkg-config --pkg-config-flags=--static --enable-static --disable-shared --extra-ldflags="-static -L$D/lib" \
  --extra-cflags="-O2 -I$D/include" \
  --disable-everything --disable-autodetect --disable-debug --disable-doc --disable-network \
  --disable-ffplay --disable-ffprobe --enable-ffmpeg --enable-w32threads \
  --enable-libmp3lame --enable-libopus \
  --enable-protocol=pipe,file \
  --enable-demuxer=pcm_f32le,mp3,aac,mov,flac,ogg,wav,w64,aiff,mpegts \
  --enable-decoder=pcm_f32le,pcm_s16le,pcm_s24le,pcm_s32le,pcm_f64le,pcm_u8,pcm_s16be,pcm_s24be,mp3float,mp2float,aac,alac,flac,vorbis,opus \
  --enable-parser=mpegaudio,aac,flac,vorbis,opus \
  --enable-encoder=aac,libmp3lame,libopus,pcm_f32le \
  --enable-muxer=adts,mp3,ogg,mpegts,pcm_f32le,ffmetadata \
  --enable-filter=aresample,aformat,anull \
  --enable-swresample > /src/configure.log 2>&1 || { tail -n 30 /src/configure.log ffbuild/config.log; exit 1; }
grep -E "^License|^External libraries" -A1 /src/configure.log
make -j"$(nproc)" >/dev/null
$H-strip ffmpeg.exe
cp ffmpeg.exe /out/ffmpeg.exe
cp /src/opus-*/COPYING /out/OPUS-LICENSE.txt
echo "LAME $(ls -d /src/lame-*/ | sed -E "s#.*/lame-(.*)/#\1#"), Opus $(ls -d /src/opus-*/ | sed -E "s#.*/opus-(.*)/#\1#")" > /out/deps.txt
'
DEPS=$(cat "$OUT/deps.txt")
rm "$OUT/deps.txt"
cat > "$OUT/BUILD-INFO.txt" <<INFO
FFmpeg $VER ($REV)
MinGW-w64 (Debian bookworm), static, x86_64, no network
Built in: 32-bit float PCM from a pipe; encoders AAC (FFmpeg's), MP3 (LAME) and Opus (libopus); ADTS, MP3, Ogg and
MPEG-TS out; decoders for MP3, AAC/ALAC (M4A), FLAC, Vorbis, Opus and PCM (WAV, AIFF) files, PCM and tags out;
resampling
Libraries: $DEPS, from Debian bookworm's source packages (apt-get source lame opus)
License: LGPL version 2.1 or later (FFmpeg and LAME); libopus is BSD
Source: https://ffmpeg.org/releases/ffmpeg-$VER.tar.xz (build script: apps/radio-encoder/ffmpeg/build.sh)
INFO
ls -la "$OUT"
