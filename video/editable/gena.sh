#!/bin/bash
# Frases del video de la app (con capturas reales) con la voz de Utz Go.
cd "$(dirname "$0")"
REF="F:/Desings/Utz Go/publi/voz/referencia_voz.mp3"
gen() { curl -s -m 280 -o "$1.wav" -X POST http://127.0.0.1:3900/generate -F "text=$2" -F "language=Spanish" -F "num_step=64" -F "speed=1.05" -F "ref_audio=@$REF"; echo "$1 $(stat -c%s $1.wav)"; }
gen a2 "Enciende tu tele con un código, o con tu usuario y contraseña. Lista en segundos."
gen a3 "Canales en vivo en alta definición. Cambia con un botón y mira qué sigue, en pantalla."
gen a4 "Lista por categorías, favoritos, y una guía de varios días con recordatorios."
gen a5 "En tu LG, tu Samsung, tu Android TV, tu celular o el navegador."
gen a6 "Nodo Pléi. Pídelo a tu operador."
