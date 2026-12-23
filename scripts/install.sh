#!/usr/bin/env bash
# Installs (or upgrades) nodo-agent, panel included, as a systemd service.
#
#   sudo ./install.sh [port] [name]        defaults: 9980 nodo
#
# First install: registers the service, downloads MediaMTX, creates the "admin" account with a random password
# (printed once at the end) and starts everything. Running it again upgrades the binary and keeps your data.
#
# Environment (all optional):
#   NODO_ADMIN_PASSWORD        password for the first "admin" account instead of a random one
#   NODO_SKIP_MEDIAMTX=1       do not download MediaMTX
#   NODO_MEDIAMTX_RELEASE_URL  MediaMTX release mirror
#   NODO_SKIP_FFMPEG=1         do not install FFmpeg with the system package manager
#   NODO_NO_START=1            install without starting the service
#   NODO_PREFIX=DIR            install under DIR instead of / (packaging and tests; no systemd is touched)
set -euo pipefail

die() { echo "error: $*" >&2; exit 1; }
# A command that fails under `set -e` must not end the script without a word.
trap 'echo "error: the installer stopped at line $LINENO (exit $?). Nothing after that step ran." >&2' ERR
say() { printf '%s\n' "$*"; }

PREFIX="${NODO_PREFIX:-}"
port="${1:-9980}"
name="${2:-nodo}"
case "$port" in ''|*[!0-9]*) die "the port must be a number, got '$port'";; esac
case "$name" in [a-z]*) ;; *) die "the service name must start with a lowercase letter";; esac

[ -n "$PREFIX" ] || [ "$(id -u)" = 0 ] || die "run it as root: sudo ./install.sh"
here="$(cd "$(dirname "$0")" && pwd)"
[ -x "$here/nodo-agent" ] || die "nodo-agent not found next to this script"

bin="$PREFIX/usr/bin/nodo-agent"
data="$PREFIX/etc/nodo/$name"
unit="$PREFIX/etc/systemd/system/$name.service"
systemd=0
if [ -z "$PREFIX" ] && command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then systemd=1; fi

upgrade=0
[ -f "$unit" ] && upgrade=1

if [ "$upgrade" = 1 ] && [ "$systemd" = 1 ]; then
  say "Existing installation found: upgrading (your data stays in /etc/nodo/$name)."
  systemctl stop "$name" 2>/dev/null || true
fi

# Replace the binary atomically so a failed copy never leaves a half-written file.
install -d "$(dirname "$bin")"
install -m 0755 "$here/nodo-agent" "$bin.new"
mv -f "$bin.new" "$bin"
say "Installed $("$bin" -version) to ${bin#"$PREFIX"}"
# The «Servicio» edition runs without MediaMTX (and without FFmpeg).
# The «Radio» edition runs without MediaMTX; FFmpeg stays for transcoding.
case "$("$bin" edition 2>/dev/null || true)" in
  service) NODO_SKIP_MEDIAMTX=1; NODO_SKIP_FFMPEG=1 ;;
  radio) NODO_SKIP_MEDIAMTX=1 ;;
esac

if [ "$upgrade" = 0 ]; then
  "$bin" init -root "${PREFIX:-/}" "$port" "$name" >/dev/null
  if [ "${NODO_SKIP_MEDIAMTX:-0}" != 1 ]; then
    mirror=()
    [ -z "${NODO_MEDIAMTX_RELEASE_URL:-}" ] || mirror=(-release-url "$NODO_MEDIAMTX_RELEASE_URL")
    if "$bin" mediamtx -data "$data" "${mirror[@]}" install latest; then
      "$bin" mediamtx -data "$data" enable >/dev/null
    else
      say "warning: could not download MediaMTX now. Install it later from the panel (Binarios) or with: nodo-agent mediamtx install"
    fi
  fi
fi

# FFmpeg adapts RTMP, RTSP and HLS inputs and transcodes; UDP, SRT, DVB and softcam work without it. It comes from the
# distribution (security updates included), only when it is missing and the installer really runs on the machine.
if [ -z "$PREFIX" ] && [ "${NODO_SKIP_FFMPEG:-0}" != 1 ] && ! command -v ffmpeg >/dev/null 2>&1; then
  if command -v apt-get >/dev/null 2>&1; then pm=(apt-get install -y ffmpeg)
  elif command -v dnf >/dev/null 2>&1; then pm=(dnf install -y ffmpeg-free)
  elif command -v pacman >/dev/null 2>&1; then pm=(pacman -S --noconfirm ffmpeg)
  elif command -v apk >/dev/null 2>&1; then pm=(apk add ffmpeg)
  else pm=(); fi
  if [ "${#pm[@]}" -gt 0 ] && "${pm[@]}" >/dev/null 2>&1; then
    say "FFmpeg installed."
  else
    say "note: FFmpeg could not be installed. Only udp://, rtp://, http:// MPEG-TS, srt://, dvb:// and file:// services will run; install ffmpeg yourself for the rest."
  fi
fi

# First account: only when there is none, so an upgrade never resets a password.
password=""
if [ ! -s "$data/users.json" ] && [ ! -s "$data/nodo.db" ]; then # accounts live in nodo.db; users.json only on old installs
  if [ -n "${NODO_ADMIN_PASSWORD:-}" ]; then
    password="$NODO_ADMIN_PASSWORD"
  else
    # Never `tr … </dev/urandom | head -c N`: head closes the pipe, tr dies of SIGPIPE and, with pipefail, the whole
    # script exits silently. Read a finite amount of random bytes so every stage can finish.
    raw="$(head -c 512 /dev/urandom | LC_ALL=C tr -dc 'A-Za-z0-9')"
    password="${raw:0:14}"
    [ "${#password}" = 14 ] || die "could not generate a password"
  fi
  NODO_PASSWORD="$password" "$bin" passwd -data "$data" admin >/dev/null
fi

if [ "$systemd" = 1 ] && [ "${NODO_NO_START:-0}" != 1 ]; then
  systemctl daemon-reload
  systemctl enable "$name" >/dev/null 2>&1
  systemctl restart "$name"
  ok=0
  for _ in $(seq 1 30); do
    if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then ok=1; break; fi
    sleep 0.5
  done
  [ "$ok" = 1 ] || { say "warning: the service did not answer on port $port yet; see: journalctl -u $name -e"; }
fi

# What the user needs next, in the order they need it.
ips="$(hostname -I 2>/dev/null || true)"
say ""
say "Nodo is installed."
if [ -n "$ips" ]; then
  for ip in $ips; do say "  Open in your browser:  http://$ip:$port"; done
else
  say "  Open in your browser:  http://<this-server>:$port"
fi
if [ -n "$password" ]; then
  say "  Username: admin"
  say "  Password: $password      (shown only now; change it in Ajustes, or reset it with: nodo-agent passwd admin)"
else
  say "  Sign in with your existing account (forgot it? sudo nodo-agent passwd admin)"
fi
say "  In the panel choose \"Conectar este equipo\" and sign in with those credentials."
if [ "$systemd" = 1 ]; then
  say "  Status:  systemctl status $name      Logs: journalctl -u $name -f"
fi
say "  Uninstall:  sudo nodo-agent uninstall $name   (add -purge to delete your data too)"
