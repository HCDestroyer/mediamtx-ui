# Las voces que dicen la hora

La cabina dice la hora con voces propias: un locutor (`hombre`) y una locutora (`mujer`). Las hace **Qwen3-TTS**
(Apache 2.0) en una computadora de trabajo, una sola vez. En la cabina y en el repositorio van solo los audios
(`playout/hora/`), nunca el modelo ni estos programas.

El usuario ya eligió las dos voces, y están aquí: `hombre.json` (cálido) y `mujer.json` (cálida). Cada archivo tiene la
descripción de la voz y una frase suya en los códigos del modelo; el modelo sigue desde ahí, así todas las frases son
de la misma persona. **No hay que volver a elegir ni a diseñar nada: solo grabar.**

## Estado

- [x] Voces elegidas y programas probados con el procesador (con 10 frases reales; con GPU todavía no).
- [ ] Grabar `hombre` y `mujer` con la GPU y subir los cuatro archivos. Es lo que se hace con esta guía.
- [ ] Que el usuario las escuche y dé el visto bueno.
- [ ] Instalador nuevo de la cabina y borrador de la v0.14.0, con las voces dentro.

Hasta entonces `playout/hora/hombre.*` es una voz provisional, hecha con otro generador, y no hay `mujer.*`. La
cabina usa las voces que encuentra en esa carpeta: al llegar la segunda, en Automatización → Rotación aparece sola la
tarjeta «Voz de la hora», para elegir locutor o locutora.

## Grabarlas (Windows o Linux, con una GPU NVIDIA de 8 GB o más)

Hace falta Git, **Python 3.12**, FFmpeg en el PATH, el controlador de NVIDIA al día y unos 15 GB libres. El modelo
(4,5 GB) y el que escucha (0,5 GB) se descargan solos de Hugging Face la primera vez. En PowerShell:

```powershell
winget install Python.Python.3.12
winget install Gyan.FFmpeg
```

Abre otra ventana para que encuentre los programas nuevos, y en la carpeta del repositorio:

```powershell
git pull
cd apps/radio-encoder/voice
py -3.12 -m venv .venv
.venv\Scripts\python -m pip install torch==2.11.0 torchaudio==2.11.0 --index-url https://download.pytorch.org/whl/cu128
.venv\Scripts\python -m pip install -r requirements.txt
.venv\Scripts\python -c "import torch; print(torch.cuda.is_available())"
.venv\Scripts\python make.py
```

El penúltimo comando tiene que decir `True`; si dice `False`, grabaría con el procesador, que tarda unos 25 minutos por
voz. En Linux es igual, con `.venv/bin/python`.

`make.py` hace cada voz en cuatro pasos y, si se corta, al repetirlo sigue donde iba:

1. `say.py` dice 60 frases enteras que juntas tienen las 24 horas y los 60 minutos («Son las diez de la mañana, con
   treinta minutos»). Quedan en `takes/`, que no va al repositorio.
2. `cut.py` las escucha con Whisper, descarta la que no diga justo lo pedido y busca el silencio entre hora y minutos.
3. `join.py` elige la mejor toma de cada pieza, da a todas la misma fuerza y el sonido de un micrófono de radio, y
   escribe `playout/hora/<voz>.opus` y `<voz>.json` a -16 LUFS. Si a alguna pieza le faltó una toma buena, `make.py`
   graba otra ronda con otras combinaciones, hasta cuatro.
4. `check.py` escucha el resultado como lo arma la cabina y cuenta cuántas horas se entienden enteras: 84 de 84.

`make.py mujer` hace solo esa. Para grabarla de nuevo, distinta, borra su carpeta en `takes/` y cambia la semilla
(`seed`) en `make.py`.

## Comprobar y subir

Con Go instalado, desde `apps/radio-encoder` (prueba que estén todas las piezas y el volumen):

```powershell
go test ./playout -run Time -count=1
```

Y se suben solo los audios:

```powershell
git add playout/hora
git commit -m "Nodo Radio Cabina: the announcers' voices for the time"
git push
```

Antes de dar las voces por buenas las tiene que oír el usuario. Criterio suyo: tono de locutor profesional, cálido y
fluido; ni tan grave que dé miedo, ni con palabras cortadas.

## Si algo falla

- **`CUDA out of memory`:** cierra lo que use la GPU, o baja `BATCH` en `say.py` (10) a 4.
- **`flash-attn is not installed` y `SoX could not be found`:** son avisos; no hacen falta.
- **Habla sin palabras:** no comprimas el modelo a 8 bits. Con el procesador, eso lo estropeó; `quick.py` lo acelera sin
  tocar los pesos.
- **Sin espacio en el disco:** pon `HF_HOME` en otro disco antes de `make.py` (`$env:HF_HOME = "D:\hf"`).
