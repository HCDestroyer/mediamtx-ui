#!/usr/bin/env bash
# Installs Nodo into a temporary prefix with no password given and checks that the installer reaches the end and prints
# one. It guards against the installer dying silently half way (a pipefail + SIGPIPE bug once hid the password).
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"; trap 'rm -rf "$work"' EXIT
mkdir -p "$work/pkg" "$work/root"
(cd "$root/agent" && CGO_ENABLED=0 go build -o "$work/pkg/nodo-agent" ./cmd/nodo-agent)
cp "$root/scripts/install.sh" "$work/pkg/"
out="$(NODO_PREFIX="$work/root" NODO_SKIP_MEDIAMTX=1 bash "$work/pkg/install.sh" 9981 nodo 2>&1)"
echo "$out"
echo "$out" | grep -Eq '^  Password: [A-Za-z0-9]{14} ' || { echo "FAIL: the installer did not print a 14-character password" >&2; exit 1; }
[ -s "$work/root/etc/nodo/nodo/nodo.db" ] || { echo "FAIL: the admin account was not created (no nodo.db)" >&2; exit 1; }
# A second run is an upgrade: it must finish too and must not print a new password.
again="$(NODO_PREFIX="$work/root" NODO_SKIP_MEDIAMTX=1 bash "$work/pkg/install.sh" 9981 nodo 2>&1)"
echo "$again" | grep -q 'Password:' && { echo "FAIL: an upgrade must not reset the password" >&2; exit 1; }
echo "PASS installer"
