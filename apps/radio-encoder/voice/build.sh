#!/bin/bash
# Makes the voice that says the time (playout/hora), with Piper in Docker. The program and the model are only used here,
# to make the sound: neither goes in the booth. The voice is "ald", Mexican Spanish, in the public domain (Unlicense).
#   bash apps/radio-encoder/voice/build.sh [folder]   (Linux or WSL; downloads the model, 63 MB, into ~/nodo-build/piper)
# DEPTH (0.75) is how deep the voice is, 1 as it comes; PACE (0.84) how quick it speaks, less is quicker.
set -euo pipefail
cd "$(dirname "$0")"
M=$HOME/nodo-build/piper/model
T=$HOME/nodo-build/piper/said
OUT=${1:-$PWD/../playout/hora}
mkdir -p "$M" "$T" "$OUT"
B=https://huggingface.co/rhasspy/piper-voices/resolve/main/es/es_MX/ald/medium
for f in es_MX-ald-medium.onnx es_MX-ald-medium.onnx.json; do [ -s "$M/$f" ] || curl -fsSL -o "$M/$f" "$B/$f"; done
docker image inspect nodo-voice2 >/dev/null 2>&1 || docker build -q -t nodo-voice2 - <<'D'
FROM python:3.12-slim-bookworm
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends ffmpeg >/dev/null && pip install -q --no-cache-dir "piper-tts>=1.9" onnx numpy
D
docker run --rm --network none -v "$M:/m:ro" -v "$T:/t" -v "$PWD:/v:ro" -v "$OUT:/out" -e DEPTH -e PACE nodo-voice2 \
  sh -c "python /v/make.py /m/es_MX-ald-medium.onnx /out /t && chown $(id -u):$(id -g) /out/*"
ls -l "$OUT"
