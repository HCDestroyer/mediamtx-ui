#!/usr/bin/env bash
# One-line installer: downloads the latest Nodo release for this machine, checks it against the
# SHA256SUMS of the same release (that finds a damaged download; it does not prove who published it) and installs it.
#
#   curl -fsSL https://raw.githubusercontent.com/HCDestroyer/mediamtx-ui/main/scripts/get.sh | sudo bash
#   curl -fsSL .../get.sh | sudo NODO_VERSION=v0.1.1 bash -s -- 9980 nodo
#   curl -fsSL .../get.sh | sudo NODO_EDITION=tv bash
#
# Environment: NODO_EDITION (full, site, tv or radio; asked on the terminal when unset, full when there is none), NODO_VERSION
# (default latest), NODO_REPO (owner/name), NODO_BASE_URL (release mirror), plus everything install.sh understands.
# Arguments are passed on to install.sh: [port] [name].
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
# The edition: the variable, else a question on the terminal (stdin is this script when piped from curl), else full.
edition="${NODO_EDITION:-}"
if [ -z "$edition" ] && [ -r /dev/tty ] && [ -w /dev/tty ] && { : </dev/tty; } 2>/dev/null; then
  {
    echo "Which Nodo edition?"
    echo "  1) Full  - everything: satellite receivers, softcam, IPTV, multicast (default)"
    echo "  2) TV    - IPTV for hotels and FTTH: subscribers, Xtream/M3U, multicast plan, udpxy gateway; Nodo Radio, turned off"
    echo "  3) Site  - the core only: services, failover, UDP/RTP/SRT, HTTP play"
    echo "  4) Radio - Nodo Radio: stations, booths and listeners; no TV"
    printf "Choose [1-4, Enter = 1]: "
  } >/dev/tty
  read -r pick </dev/tty || pick=""
  case "$pick" in 2|tv|TV) edition=tv;; 3|site|Site) edition=site;; 4|radio|Radio) edition=radio;; *) edition=full;; esac
fi
case "${edition:-full}" in
  full|"") file="nodo-agent_${version}_linux_${arch}.tar.gz"; edition=full;;
  site|tv|radio) file="nodo-agent-${edition}_${version}_linux_${arch}.tar.gz";;
  *) die "unknown edition: $edition (full, site, tv or radio)";;
esac

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
echo "Downloading Nodo $version ($edition edition) for linux/$arch…"
curl -fsSL -o "$tmp/$file" "$base/download/$version/$file" || die "could not download $file (does release $version exist?)"
curl -fsSL -o "$tmp/SHA256SUMS" "$base/download/$version/SHA256SUMS" || die "could not download the checksum list"

# The list holds one line per tarball; check only the one we downloaded.
( cd "$tmp" && grep -E "[ *]\.?/?$file\$" SHA256SUMS | sed -E 's#( [* ]?)\./#\1#' | sha256sum -c - >/dev/null ) \
  || die "checksum mismatch: $file is not the file its SHA256SUMS lists (damaged or altered on the way, or a mirror whose files do not match). Nothing was installed."
echo "Checksum OK."

tar -xzf "$tmp/$file" -C "$tmp"
dir="$tmp/${file%.tar.gz}"
[ -x "$dir/install.sh" ] || die "the archive has no install.sh"
exec "$dir/install.sh" "$@"
