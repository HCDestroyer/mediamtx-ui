#!/bin/bash
# tv-apps/build.sh: assemble the LG webOS and Samsung Tizen packages of Nodo TV in tv-apps/build/.
# The packages hold the launcher (it remembers the Nodo server and opens its /tv/, so a new Nodo version needs no new
# package) and a copy of Nodo TV for «Otro servidor», which opens the servers of the Nodo service's list for the apps
# without a Nodo (NODO_SERVICE_URL, the same repository variable as the releases; empty: no «Otro servidor»).
# With the vendors' tools on the PATH it also packs them:
#   webOS: ares-package (webOS CLI)                 -> build/com.nodo.tv_<version>_all.ipk
# NODO_SERVER (optional) presets the server the launcher opens.
#   Tizen: tizen package (Tizen Studio CLI) with the security profile named in TIZEN_PROFILE -> build/NodoPlay_<version>.wgt
#   (on Windows it also finds tizen.bat in C:\tizen-studio, where Tizen Studio installs).
set -euo pipefail
cd "$(dirname "$0")"
rm -rf build && mkdir -p build/webos build/tizen
# NODO_SERVER="10.0.0.1:8080" makes a package for one server: it opens there without asking (it can still be changed).
for t in webos tizen; do
  cp launcher/index.html launcher/launcher.js launcher/launcher.css launcher/nunito-latin.woff2 launcher/nodo-mark.svg launcher/THIRD_PARTY_NUNITO_LICENSE.txt build/$t/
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
tizen_cli() {
  if command -v tizen >/dev/null; then tizen "$@"
  # Git Bash: cmd takes the batch file and its arguments as one line (the paths here have no spaces).
  elif [ -f /c/tizen-studio/tools/ide/bin/tizen.bat ]; then cmd //c "C:\\tizen-studio\\tools\\ide\\bin\\tizen.bat $*"
  else return 127; fi
}
if [ -n "${TIZEN_PROFILE:-}" ] && { command -v tizen >/dev/null || [ -f /c/tizen-studio/tools/ide/bin/tizen.bat ]; }; then
  dir=build/tizen; command -v cygpath >/dev/null && dir=$(cygpath -w "$PWD/build/tizen")
  version=$(sed -n 's/.*<widget[^>]* version="\([^"]*\)".*/\1/p' tizen/config.xml)
  # The .wgt is named after the app's <name> ("Nodo Play.wgt"): give it a name without spaces and with the version.
  tizen_cli package -t wgt -s "$TIZEN_PROFILE" -- "$dir" && mv build/tizen/*.wgt "build/NodoPlay_${version}.wgt" && echo "build/NodoPlay_${version}.wgt"
else
  echo "tizen not found or TIZEN_PROFILE unset: install Tizen Studio and make a certificate profile to sign the .wgt"
fi
