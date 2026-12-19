#!/bin/bash
cd "$(dirname "$0")"
REF="F:/Desings/Utz Go/publi/voz/referencia_voz.mp3"
curl -s -m 280 -o n6.wav -X POST http://127.0.0.1:3900/generate -F "text=Y si operas la señal, el panel de Nodo controla tus canales y servicios en vivo." -F "language=Spanish" -F "num_step=64" -F "speed=1.05" -F "ref_audio=@$REF"
echo "n6 $(stat -c%s n6.wav)"
