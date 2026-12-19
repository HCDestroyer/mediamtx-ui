#!/bin/bash
# tv-apps/build.sh: assemble the LG webOS and Samsung Tizen packages of Nodo TV in tv-apps/build/.
# The packages hold the launcher (it remembers the Nodo server and opens its /tv/, so a new Nodo version needs no new
# package) and a copy of Nodo TV for «Otro servidor», which opens the servers of the Nodo service's list for the apps
# without a Nodo (NODO_SERVICE_URL, the same repository variable as the releases; empty: no «Otro servidor»).
# With the vendors' tools on the PATH it also packs them:
#   webOS: ares-package (webOS CLI)                 -> build/com.nodo.tv_<version>_all.ipk
# NODO_SERVER (optional) presets the server the launcher opens.
#   Tizen: tizen package (Tizen Studio CLI) with the security profile named in TIZEN_PROFILE -> build/NodoTV.wgt
set -euo pipefail
cd "$(dirname "$0")"
rm -rf build && mkdir -p build/webos build/tizen
# NODO_SERVER="10.0.0.1:8080" makes a package for one server: it opens there without asking (it can still be changed).
for t in webos tizen; do
  cp launcher/index.html launcher/launcher.js launcher/launcher.css launcher/nunito-latin.woff2 launcher/THIRD_PARTY_NUNITO_LICENSE.txt build/$t/
  printf '// Written by build.sh.\nwindow.NODO_DEFAULT_SERVER = "%s";\nwindow.NODO_SERVICE_URL = "%s";\n' "${NODO_SERVER:-}" "${NODO_SERVICE_URL:-}" > build/$t/config.js
  mkdir -p build/$t/tv && cp ../agent/modules/iptv/tv/* build/$t/tv/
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
