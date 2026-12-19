#!/bin/bash
# Frases nuevas del video del panel (con la captura real del panel IPTV).
cd "$(dirname "$0")"
REF="F:/Desings/Utz Go/publi/voz/referencia_voz.mp3"
gen() { curl -s -m 280 -o "$1.wav" -X POST http://127.0.0.1:3900/generate -F "text=$2" -F "language=Spanish" -F "num_step=64" -F "speed=1.05" -F "ref_audio=@$REF"; echo "$1 $(stat -c%s $1.wav)"; }
gen q2 "Todo tu servicio de televisión en un solo panel: abonados, equipos de tevé, canales y paquetes, y cobros."
gen q3 "Mira quién está pagando, quién está viendo ahora, y qué tienes que hacer hoy."
