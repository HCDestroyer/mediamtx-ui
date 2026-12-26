#!/usr/bin/env bash
# Cross-compiles the installable (panel included) for Linux and writes tarballs plus checksums to release/.
# Uses the panel already embedded in the repo; run scripts/build-agent.sh --panel-only first if src/ changed.
# The public editions are built (EDITIONS="full site tv radio" by default): full is nodo-agent_<version>_linux_<arch>.tar.gz, the
# others nodo-agent-<edition>_<version>_linux_<arch>.tar.gz. The binary inside is always called nodo-agent, and
# `nodo-agent update` downloads the tarballs of its own edition.
# Usage: [EDITIONS="full site tv radio"] scripts/release.sh [version]
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
version="${1:-$(git -C "$root" describe --tags --always 2>/dev/null || echo dev)}"
out="$root/release"
rm -rf "$out" && mkdir -p "$out"

# NODO_SERVICE_URL and NODO_SERVICE_KEY are the Nodo service (licenses, relay authorizations) and its Ed25519
# public key; they come from the build environment (repository variables in CI) so they are not in the source.
iptv="nodo/agent/modules/iptv"
radio="nodo/agent/modules/radio"
license="nodo/agent/internal/svclicense"
flags="-s -w -X main.version=$version -X $iptv.nodoVersion=$version -X $radio.nodoVersion=$version -X $license.Version=$version"
[ -n "${NODO_SERVICE_URL:-}" ] && flags="$flags -X $iptv.serviceURL=$NODO_SERVICE_URL -X $radio.serviceURL=$NODO_SERVICE_URL -X $license.URL=$NODO_SERVICE_URL"
[ -n "${NODO_SERVICE_KEY:-}" ] && flags="$flags -X $iptv.serviceKey=$NODO_SERVICE_KEY -X $radio.serviceKey=$NODO_SERVICE_KEY -X $license.Key=$NODO_SERVICE_KEY"
for edition in ${EDITIONS:-full site tv radio}; do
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
