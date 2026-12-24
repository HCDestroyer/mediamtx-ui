#!/bin/bash
# Builds Nodo Radio Cabina for Windows: dist/nodo-radio-cabina.exe, dist/ffmpeg.exe and the installer
# dist/nodo-radio-cabina-<version>-setup.exe.
#
#   bash apps/radio-encoder/build.sh [version]
#
# Needs Go (the cabina cross-builds from any system: it has no C code) and Docker (FFmpeg, the first time, and the
# installer, made with NSIS in a Debian container). ffmpeg/bin/ffmpeg.exe is reused once built. The interface
# (web/dist) is committed; `npm run build:booth` at the repository's root makes it again.
set -euo pipefail
cd "$(dirname "$0")"
VERSION=${1:-0.1.0}
[ -f ffmpeg/bin/ffmpeg.exe ] || bash ffmpeg/build.sh

# Docker: the shell's own, or on Windows (Git Bash) the one in WSL, with this folder as WSL sees it.
HERE=$PWD
if docker info >/dev/null 2>&1; then
  dock() { docker "$@"; }
else
  HERE=$(pwd -W | sed -E 's#^([A-Za-z]):#/mnt/\L\1#')
  dock() { MSYS_NO_PATHCONV=1 wsl -d Ubuntu --exec docker "$@"; }
fi

# Icon, manifest (per-monitor DPI) and version of the exe.
NUM=$(echo "$VERSION" | awk -F. '{printf "%d.%d.%d.0", $1, $2, $3}')
sed -E "s/\"[0-9]+\.[0-9]+\.[0-9]+\.0\"/\"$NUM\"/g; s/\"(FileVersion|ProductVersion)\": \"[^\"]*\"/\"\1\": \"$VERSION\"/g" winres/winres.json > winres/winres.gen.json
go run github.com/tc-hib/go-winres@v0.3.3 make --in winres/winres.gen.json --arch amd64
rm winres/winres.gen.json

rm -rf dist && mkdir -p dist
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-H windowsgui -s -w -X main.version=$VERSION" -o dist/nodo-radio-cabina.exe .
rm -f rsrc_windows_amd64.syso
cp ffmpeg/bin/ffmpeg.exe dist/ffmpeg.exe
cp ffmpeg/bin/BUILD-INFO.txt dist/FFMPEG-BUILD.txt
cp ffmpeg/bin/OPUS-LICENSE.txt dist/OPUS-LICENSE.txt
cp LICENSES.txt APACHE-2.0.txt dist/
cp ../../public/licenses/nunito-OFL.txt dist/NUNITO-OFL.txt
cp ../../brand/nodo-radio/app/nodo-radio.ico dist/icon.ico
cp ../../brand/nodo-radio/app/installer-*.bmp dist/

dock run --rm -v "$HERE:/w" -w /w debian:bookworm bash -euo pipefail -c "
apt-get update -qq >/dev/null
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends nsis >/dev/null
makensis -V2 -DVERSION=$VERSION installer.nsi
chown -R \$(stat -c %u:%g /w) dist
"
rm -f dist/icon.ico dist/installer-*.bmp
ls -la dist
sha256sum dist/nodo-radio-cabina-"$VERSION"-setup.exe
