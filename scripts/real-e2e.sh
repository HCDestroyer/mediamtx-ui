#!/usr/bin/env bash
# End-to-end test of the panel against a REAL MediaMTX: builds the agent, lets it download the official MediaMTX
# build (verified SHA-256), runs it supervised, publishes a test stream with FFmpeg and drives the panel with
# Playwright (e2e/real.e2e.cjs). Needs: go, node, ffmpeg, Playwright's Chromium, network access to GitHub.
#
#   scripts/real-e2e.sh [mediamtx-version]        default v1.21.4
set -euo pipefail

version="${1:-v1.21.4}"
root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
pids=()
cleanup() {
  for p in "${pids[@]:-}"; do kill "$p" 2>/dev/null || true; done
  pkill -f "$work/nodo-agent" 2>/dev/null || true
  rm -rf "$work"
}
trap cleanup EXIT

echo "== building the agent (panel included)"
(cd "$root/agent" && CGO_ENABLED=0 go build -o "$work/nodo-agent" ./cmd/nodo-agent)

echo "== downloading MediaMTX $version through the agent's own manager"
"$work/nodo-agent" mediamtx -data "$work/data" install "$version"
"$work/nodo-agent" mediamtx -data "$work/data" enable
password='correct horse battery'
NODO_PASSWORD="$password" "$work/nodo-agent" passwd -data "$work/data" admin >/dev/null

echo "== starting the agent (it starts MediaMTX)"
NODO_TOKEN=tok "$work/nodo-agent" -listen 127.0.0.1:9980 -data "$work/data" >"$work/agent.log" 2>&1 &
pids+=($!)
for _ in $(seq 1 40); do curl -fsS http://127.0.0.1:9980/healthz >/dev/null 2>&1 && break; sleep 0.5; done
for _ in $(seq 1 40); do
  curl -fsS -u "admin:$password" http://127.0.0.1:9980/mediamtx/v3/info >/dev/null 2>&1 && break; sleep 0.5
done
curl -fsS -u "admin:$password" http://127.0.0.1:9980/mediamtx/v3/info

echo "== publishing a test stream to the path 'humo'"
ffmpeg -loglevel error -re -f lavfi -i testsrc=size=640x360:rate=25 -f lavfi -i sine=frequency=440 \
  -c:v libx264 -preset ultrafast -tune zerolatency -g 25 -b:v 600k -c:a aac \
  -f rtsp -rtsp_transport tcp rtsp://127.0.0.1:8554/humo >"$work/publisher.log" 2>&1 &
pids+=($!)
sleep 4

echo "== driving the panel"
NODO_URL=http://127.0.0.1:9980/ NODO_ADMIN_PASSWORD="$password" NODO_TOKEN=tok node "$root/e2e/real.e2e.cjs"

echo "== a stabilized MPEG-TS service publishing into the real MediaMTX (over SRT)"
ffmpeg -loglevel error -y -f lavfi -i testsrc=size=640x360:rate=25 -f lavfi -i sine=frequency=440 -t 6 \
  -c:v libx264 -preset ultrafast -g 25 -b:v 500k -c:a aac -f mpegts "$work/clip.ts"
curl -fsS -H 'Authorization: Bearer tok' -X POST http://127.0.0.1:9980/api/v1/services -d '{
  "name":"Servicio Real","enabled":true,
  "inputs":[{"url":"file://'"$work"'/clip.ts#rate=600"}],"backup":{"mode":"active"},
  "profile":{"serviceId":7,"pmtPid":4096,"streams":[{"pid":256,"kind":"video"},{"pid":257,"kind":"audio","fallbackAny":true}]},
  "outputs":[{"url":"mediamtx://servicio_real"}]}' >/dev/null
ok=0
for _ in $(seq 1 30); do
  tracks="$(curl -fsS -u "admin:$password" http://127.0.0.1:9980/mediamtx/v3/paths/list | python3 -c "
import sys,json
for p in json.load(sys.stdin)['items']:
    if p['name']=='servicio_real' and p.get('online'): print(','.join(t['codec'] for t in p.get('tracks2',[])))")"
  [ "$tracks" = "H264,MPEG-4 Audio" ] && { ok=1; break; }
  sleep 1
done
[ "$ok" = 1 ] || { echo "FAIL the service did not publish H264+AAC into MediaMTX"; exit 1; }
echo "PASS the service's stabilized stream is live in MediaMTX ($tracks)"
curl -fsS -L -o /dev/null http://127.0.0.1:8888/servicio_real/index.m3u8 && echo "PASS and MediaMTX serves it as HLS"
