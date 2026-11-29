#!/usr/bin/env bash
# One-line installer: downloads the latest Nodo release for this machine, verifies its checksum and installs it.
#
#   curl -fsSL https://raw.githubusercontent.com/HCDestroyer/mediamtx-ui/main/scripts/get.sh | sudo bash
#   curl -fsSL .../get.sh | sudo NODO_VERSION=v0.1.1 bash -s -- 9980 nodo
#
# Environment: NODO_VERSION (default latest), NODO_REPO (owner/name), NODO_BASE_URL (release mirror), plus everything
# install.sh understands. Arguments are passed on to install.sh: [port] [name].
set -euo pipefail

die() { echo "error: $*" >&2; exit 1; }

repo="${NODO_REPO:-HCDestroyer/mediamtx-ui}"
base="${NODO_BASE_URL:-https://github.com/$repo/releases}"
version="${NODO_VERSION:-latest}"

case "$(uname -s)" in Linux) ;; *) die "Nodo's agent runs on Linux only";; esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64;;
  aarch64|arm64) arch=arm64;;
  *) die "unsupported architecture: $(uname -m) (amd64 and arm64 are available)";;
esac
command -v curl >/dev/null || die "curl is required"
command -v sha256sum >/dev/null || die "sha256sum is required"

if [ "$version" = latest ]; then
  version="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "$base/latest" | sed 's#.*/tag/##')"
  case "$version" in v[0-9]*) ;; *) die "could not find the latest release at $base/latest";; esac
fi
file="nodo-agent_${version}_linux_${arch}.tar.gz"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
echo "Downloading Nodo $version for linux/$arch…"
curl -fsSL -o "$tmp/$file" "$base/download/$version/$file" || die "could not download $file (does release $version exist?)"
curl -fsSL -o "$tmp/SHA256SUMS" "$base/download/$version/SHA256SUMS" || die "could not download the checksum list"

# The list holds one line per tarball; check only the one we downloaded.
( cd "$tmp" && grep -E "[ *]\.?/?$file\$" SHA256SUMS | sed -E 's#( [* ]?)\./#\1#' | sha256sum -c - >/dev/null ) \
  || die "checksum mismatch for $file: the download is corrupt or was altered. Nothing was installed."
echo "Checksum OK."

tar -xzf "$tmp/$file" -C "$tmp"
dir="$tmp/${file%.tar.gz}"
[ -x "$dir/install.sh" ] || die "the archive has no install.sh"
exec "$dir/install.sh" "$@"
