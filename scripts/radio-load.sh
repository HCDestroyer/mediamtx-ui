#!/usr/bin/env bash
# Load test of Nodo Radio on Linux: a local Nodo service issues a license without limits, a radio agent built with
# its key serves one station fed by an FFmpeg booth (MP3 128 kbit/s), and agent/tools/radio-load connects N listeners.
# Needs Go, FFmpeg, curl and python3. Everything listens on 127.0.0.1 and lives in ~/radioload.
# Usage: [N=10000] [HLS=0] [RAMP=20s] [FOR=60s] [META=true] [REC=true] scripts/radio-load.sh   (HLS: players by HLS
# besides the N; REC: the station records what is on the air)
set -euo pipefail
N=${N:-10000}; RAMP=${RAMP:-20s}; FOR=${FOR:-60s}; META=${META:-false}; HLS=${HLS:-0}; REC=${REC:-false}
SRC="$(cd "$(dirname "$0")/.." && pwd)/agent"
W=~/radioload; rm -rf $W; mkdir -p $W/svc $W/radio; cd $SRC
export GOFLAGS=-buildvcs=false PATH=$PATH:~/sdk/go/bin
go build -o $W/nodo-service ./cmd/nodo-service
go build -o $W/radio-load ./tools/radio-load
cd $W
pids=()
cleanup() { for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done; }
trap cleanup EXIT
./nodo-service -listen 127.0.0.1:19991 -data svc -mediamtx-rtsp "" -mediamtx-api "" >svc.log 2>&1 & pids+=($!)
until [ -s svc/token ] && curl -sf http://127.0.0.1:19991/ >/dev/null; do sleep 0.2; done
ST=$(cat svc/token)
PUB=$(curl -s -H "Authorization: Bearer $ST" http://127.0.0.1:19991/api/v1/service/settings | python3 -c 'import json,sys;print(json.load(sys.stdin)["publicKey"])')
KEY=$(curl -s -H "Authorization: Bearer $ST" -H 'Content-Type: application/json' -d '{"client":"Carga","radio":{"stations":0,"listeners":0,"outputs":0}}' http://127.0.0.1:19991/api/v1/service/licenses | python3 -c 'import json,sys;print(json.load(sys.stdin)["key"])')
cd $SRC; go build -ldflags "-X nodo/agent/modules/radio.serviceURL=http://127.0.0.1:19991 -X nodo/agent/modules/radio.serviceKey=$PUB" -o $W/nodo-radio ./cmd/nodo-radio; cd $W
./nodo-radio -listen 127.0.0.1:19990 -data radio >radio.log 2>&1 & RPID=$!; pids+=($RPID)
until [ -s radio/token ] && curl -sf http://127.0.0.1:19990/ >/dev/null; do sleep 0.2; done
RT=$(cat radio/token); api() { curl -s -H "Authorization: Bearer $RT" -H 'Content-Type: application/json' "$@"; }
api -X PUT -d '{"port":18000,"shoutcastPort":-1,"burstMs":2000,"metaInt":16000,"maxListeners":0,"srtPort":0}' http://127.0.0.1:19990/api/v1/radio/settings >/dev/null
api -X PUT -d "{\"key\":\"$KEY\"}" http://127.0.0.1:19990/api/v1/radio/license | python3 -c 'import json,sys;d=json.load(sys.stdin);print("license",d["mode"],d["limits"])'
PW=$(api -d '{"id":"live","name":"Carga","public":true,"shortUrl":true,"record":{"on":'$REC'}}' http://127.0.0.1:19990/api/v1/radio/stations | python3 -c 'import json,sys;print(json.load(sys.stdin)["inputs"][0]["password"])')
ffmpeg -hide_banner -loglevel error -re -f lavfi -i sine=frequency=440 -ac 2 -c:a libmp3lame -b:a 128k -content_type audio/mpeg -f mp3 "icecast://source:$PW@127.0.0.1:18000/live" >ff.log 2>&1 & pids+=($!)
until curl -s http://127.0.0.1:18000/status-json.xsl | grep -q listenurl; do sleep 0.2; done
echo "booth on the air; agent pid $RPID"
./radio-load -url http://127.0.0.1:18000/live -n $N -ramp $RAMP -for $FOR -kbps 128 -meta=$META -hls $HLS -pid $RPID || echo "radio-load exit $?"
grep -ci "error\|panic" radio.log || true
