#!/bin/bash
# tv-apps/build.sh: assemble the LG webOS and Samsung Tizen packages of Nodo TV in tv-apps/build/.
# The packages only hold the launcher (it remembers the Nodo server and opens its /tv/), so a new Nodo version never
# needs a new package. With the vendors' tools on the PATH it also packs them:
#   webOS: ares-package (webOS CLI)                 -> build/com.nodo.tv_<version>_all.ipk
#   Tizen: tizen package (Tizen Studio CLI) with the security profile named in TIZEN_PROFILE -> build/NodoTV.wgt
set -euo pipefail
cd "$(dirname "$0")"
rm -rf build && mkdir -p build/webos build/tizen
for t in webos tizen; do
  cp launcher/index.html launcher/launcher.js launcher/launcher.css build/$t/
  cp $t/* build/$t/
done
echo "folders: build/webos build/tizen"
if command -v ares-package >/dev/null; then
  ares-package build/webos -o build
else
  echo "ares-package not found: install the webOS CLI to make the .ipk"
fi
if command -v tizen >/dev/null && [ -n "${TIZEN_PROFILE:-}" ]; then
  tizen package -t wgt -s "$TIZEN_PROFILE" -- build/tizen && mv build/tizen/*.wgt build/
else
  echo "tizen not found or TIZEN_PROFILE unset: install Tizen Studio and make a certificate profile to sign the .wgt"
fi
