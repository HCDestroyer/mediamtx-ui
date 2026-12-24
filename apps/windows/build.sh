#!/bin/bash
# Builds Nodo Play for Windows: dist/nodo-play.exe, dist/ffmpeg.exe and the installer dist/nodo-play-<version>-setup.exe.
#
#   bash apps/windows/build.sh [version]
#
# Needs Go (the Windows app cross-builds from any system: it has no C code) and Docker (FFmpeg, the first time, and
# the installer, made with NSIS in a Debian container). ffmpeg/bin/ffmpeg.exe is reused once built.
set -euo pipefail
cd "$(dirname "$0")"
ROOT=$(cd ../.. && pwd)
VERSION=${1:-0.1.3}
[ -f ffmpeg/bin/ffmpeg.exe ] || bash ffmpeg/build.sh

# Docker: the shell's own, or on Windows (Git Bash) the one in WSL, with this folder as WSL sees it.
HERE=$PWD
if docker info >/dev/null 2>&1; then
  dock() { docker "$@"; }
else
  HERE=$(pwd -W | sed -E 's#^([A-Za-z]):#/mnt/\L\1#')
  dock() { MSYS_NO_PATHCONV=1 wsl -d Ubuntu --exec docker "$@"; }
fi

# The launcher is the TV apps' one (tv-apps/launcher): it is embedded in the app as it is.
rm -rf launcher && mkdir launcher && cp "$ROOT"/tv-apps/launcher/* launcher/
# NODO_SERVICE_URL (the repository variable, as for the TV packages) turns on the launcher's «Otro servidor».
printf '// Written by build.sh.\nwindow.NODO_DEFAULT_SERVER = "%s";\nwindow.NODO_SERVICE_URL = "%s";\n' "${NODO_SERVER:-}" "${NODO_SERVICE_URL:-}" > launcher/config.js
[ -n "${NODO_SERVICE_URL:-}" ] || echo "NODO_SERVICE_URL unset: the app has no «Otro servidor»"
# Nodo TV is the servers' one (agent/modules/iptv/tv): the window runs this copy whatever version the server has.
rm -rf tv && mkdir tv && cp "$ROOT"/agent/modules/iptv/tv/* tv/

# Icon, manifest (per-monitor DPI) and version of the exe.
NUM=$(echo "$VERSION" | awk -F. '{printf "%d.%d.%d.0", $1, $2, $3}')
sed -E "s/\"[0-9]+\.[0-9]+\.[0-9]+\.0\"/\"$NUM\"/g; s/\"(FileVersion|ProductVersion)\": \"[^\"]*\"/\"\1\": \"$VERSION\"/g" winres/winres.json > winres/winres.gen.json
go run github.com/tc-hib/go-winres@v0.3.3 make --in winres/winres.gen.json --arch amd64
rm winres/winres.gen.json

mkdir -p dist
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-H windowsgui -s -w -X main.version=$VERSION" -o dist/nodo-play.exe .
cp ffmpeg/bin/ffmpeg.exe dist/ffmpeg.exe
cp ffmpeg/bin/BUILD-INFO.txt dist/FFMPEG-BUILD.txt
cp LICENSES.txt dist/LICENSES.txt
cp winres/icon.ico dist/icon.ico

dock run --rm -v "$HERE:/w" -w /w debian:bookworm bash -euo pipefail -c "
apt-get update -qq >/dev/null
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends nsis >/dev/null
makensis -V2 -DVERSION=$VERSION installer.nsi
chown -R \$(stat -c %u:%g /w) dist
"
rm -f dist/icon.ico
ls -la dist
sha256sum dist/nodo-play-"$VERSION"-setup.exe
