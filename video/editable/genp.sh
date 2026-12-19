#!/bin/bash
# Frases del video del panel con la voz de Utz Go (VoiceStudio local).
cd "$(dirname "$0")"
REF="F:/Desings/Utz Go/publi/voz/referencia_voz.mp3"
gen() { curl -s -m 280 -o "$1.wav" -X POST http://127.0.0.1:3900/generate -F "text=$2" -F "language=Spanish" -F "num_step=64" -F "speed=1.05" -F "ref_audio=@$REF"; echo "$1 $(stat -c%s $1.wav)"; }
gen p1 "El panel de Nodo. Toda tu señal, bajo control."
gen p2 "Mira tus canales en vivo, cuántos lectores tienes y cuánto ancho de banda usas."
gen p3 "Transcodifica, reenvía a otras plataformas y prueba cada canal con vista previa."
gen p4 "Servicios estables que siguen al aire aunque cambie la fuente. Y también desde tu celular."
gen p5 "Instálalo con una sola línea. Nodo, el panel de tu señal."
