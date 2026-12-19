#!/usr/bin/env bash
# Cross-compiles the installable (panel included) for Linux and writes tarballs plus checksums to release/.
# Uses the panel already embedded in the repo; run scripts/build-agent.sh --panel-only first if src/ changed.
# Every edition is built (EDITIONS="full site tv" by default): full is nodo-agent_<version>_linux_<arch>.tar.gz, the
# others nodo-agent-<edition>_<version>_linux_<arch>.tar.gz. The binary inside is always called nodo-agent, and
# `nodo-agent update` downloads the tarballs of its own edition.
# Usage: [EDITIONS="full site tv"] scripts/release.sh [version]
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
version="${1:-$(git -C "$root" describe --tags --always 2>/dev/null || echo dev)}"
out="$root/release"
rm -rf "$out" && mkdir -p "$out"

# NODO_WHITELIST_URL is the operator's service that authorizes the web app's Xtream relay servers; it comes from
# the build environment (a repository variable in CI) so the address is not in the source.
flags="-s -w -X main.version=$version"
[ -n "${NODO_WHITELIST_URL:-}" ] && flags="$flags -X nodo/agent/modules/iptv.whitelistURL=$NODO_WHITELIST_URL"
for edition in ${EDITIONS:-full site tv}; do
  case "$edition" in
    full) prefix="nodo-agent"; cmd="./cmd/nodo-agent" ;;
    *) prefix="nodo-agent-$edition"; cmd="./cmd/nodo-$edition" ;;
  esac
  [ -d "$root/agent/$cmd" ] || { echo "unknown edition: $edition" >&2; exit 1; }
  for arch in amd64 arm64; do
    name="${prefix}_${version}_linux_${arch}"
    stage="$out/$name"
    mkdir -p "$stage"
    (cd "$root/agent" && CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath \
      -ldflags "$flags" -o "$stage/nodo-agent" "$cmd")
    cp "$root/scripts/install.sh" "$stage/install.sh"
    tar -C "$out" -czf "$out/$name.tar.gz" "$name"
    rm -rf "$stage"
  done
done
(cd "$out" && sha256sum ./*.tar.gz > SHA256SUMS)
ls -l "$out"
