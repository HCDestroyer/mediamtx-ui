#!/bin/bash
# Builds the small FFmpeg that Nodo Play for Windows carries (ffmpeg.exe, LGPL 2.1): it takes a channel from Nodo
# (multicast, HTTP-TS or HLS), keeps the picture as it comes and turns the sound into AAC, which the app's player
# plays. Only what that needs is built in, plus the Windows H.264 encoder (Media Foundation) for the rare channel in
# MPEG-2 video. Runs in Docker (Debian with MinGW), so nothing is installed on the machine.
#
#   bash apps/windows/ffmpeg/build.sh [ffmpeg source checkout]
#
# The source defaults to ~/nodo-build/ffmpeg-src/ffmpeg (the same FFmpeg 6.0.2 as the Android decoders).
set -euo pipefail
cd "$(dirname "$0")"
SRC=${1:-$HOME/nodo-build/ffmpeg-src/ffmpeg}
OUT=$PWD/bin
mkdir -p "$OUT"
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
git -C "$SRC" archive --format=tar HEAD | tar -C "$WORK" -xf -
REV=$(git -C "$SRC" rev-parse HEAD)
VER=$(cat "$WORK/RELEASE")

docker run --rm -v "$WORK:/src" -v "$OUT:/out" debian:bookworm bash -euo pipefail -c '
apt-get update -qq >/dev/null
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends mingw-w64 make nasm pkg-config >/dev/null
cd /src
./configure --target-os=mingw32 --arch=x86_64 --cross-prefix=x86_64-w64-mingw32- --pkg-config=pkg-config \
  --enable-static --disable-shared --extra-ldflags=-static --extra-cflags=-O2 \
  --disable-everything --disable-autodetect --disable-debug --disable-doc \
  --disable-ffplay --disable-ffprobe --enable-ffmpeg --enable-w32threads \
  --enable-network --enable-schannel --enable-mediafoundation \
  --enable-protocol=file,pipe,http,https,tcp,tls,udp,hls,crypto \
  --enable-demuxer=mpegts,hls,aac,ac3,eac3,mp3 \
  --enable-muxer=hls,mpegts \
  --enable-parser=h264,hevc,aac,aac_latm,ac3,mpegaudio,mpegvideo \
  --enable-decoder=h264,hevc,mpeg2video,aac,aac_latm,ac3,eac3,mp2,mp2float,mp3,mp3float \
  --enable-encoder=aac,h264_mf \
  --enable-bsf=h264_mp4toannexb,hevc_mp4toannexb,aac_adtstoasc,extract_extradata \
  --enable-filter=aresample,aformat,anull,null,format,scale,yadif \
  --enable-swresample --enable-swscale | grep -E "^License|^External libraries" -A1
make -j"$(nproc)" >/dev/null
x86_64-w64-mingw32-strip ffmpeg.exe
cp ffmpeg.exe /out/ffmpeg.exe
chown -R $(stat -c %u:%g /out) /src
'
cat > "$OUT/BUILD-INFO.txt" <<EOF
FFmpeg $VER ($REV)
MinGW-w64 (Debian bookworm), static, x86_64
Built in: network (http, https with SChannel, udp, hls), mpegts and hls in and out, AAC encoder, Media Foundation
H.264 encoder, decoders h264 hevc mpeg2video aac ac3 eac3 mp2 mp3
License: LGPL version 2.1 or later
Source: https://ffmpeg.org/releases/ffmpeg-$VER.tar.xz (build script: apps/windows/ffmpeg/build.sh)
EOF
ls -la "$OUT"
