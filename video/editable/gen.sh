#!/bin/bash
# Genera las frases de Nodo Play con la voz de Utz Go (referencia_voz.mp3) en VoiceStudio local.
cd "$(dirname "$0")"
REF="F:/Desings/Utz Go/publi/voz/referencia_voz.mp3"
gen() { curl -s -m 280 -o "$1.wav" -X POST http://127.0.0.1:3900/generate -F "text=$2" -F "language=Spanish" -F "num_step=64" -F "speed=$3" -F "ref_audio=@$REF"; echo "$1 $(stat -c%s $1.wav)"; }
gen n1 "Presentamos Nodo Pléi." 1.0
gen n2 "Todos tus canales favoritos, deportes, películas y series, en vivo desde tu celular." 1.05
gen n3 "En tu tevé, tu tablet o tu computadora." 1.05
gen n4 "Rápido, fluido y sin cortes." 1.05
gen n5 "Descarga Nodo Pléi. Tu tele, donde tú estés." 1.05
