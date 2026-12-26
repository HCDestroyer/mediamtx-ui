#!/bin/bash
# Builds Nodo Enlace: for Windows dist/nodo-enlace.exe and its installer dist/nodo-enlace-<version>-setup.exe, and for
# Linux (a small computer in the field) dist/nodo-enlace-linux-amd64 and -arm64.
#
#   bash apps/enlace/build.sh [version]
#
# Needs Go and Docker (NSIS in a Debian container). The page (web/dist) is committed; `npm run build:enlace` at the
# repository's root makes it again.
set -euo pipefail
cd "$(dirname "$0")"
VERSION=${1:-0.1.0}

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
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-H windowsgui -s -w -X main.version=$VERSION" -o dist/nodo-enlace.exe .
rm -f rsrc_windows_amd64.syso
for arch in amd64 arm64; do
  GOOS=linux GOARCH=$arch CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "dist/nodo-enlace-linux-$arch" .
done
cp LICENSES.txt dist/
cp ../../public/licenses/nunito-OFL.txt dist/NUNITO-OFL.txt
cp ../../brand/nodo-enlace/nodo-enlace.ico dist/icon.ico

dock run --rm -v "$HERE:/w" -w /w debian:bookworm bash -euo pipefail -c "
apt-get update -qq >/dev/null
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends nsis >/dev/null
makensis -V2 -DVERSION=$VERSION installer.nsi
chown -R \$(stat -c %u:%g /w) dist
"
rm -f dist/icon.ico
ls -la dist
sha256sum dist/nodo-enlace-"$VERSION"-setup.exe
