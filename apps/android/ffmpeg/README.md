# Decodificadores de audio FFmpeg para Nodo Play

Nodo Play reproduce con los decodificadores del equipo. Algunos celulares, tabletas y TV Box no traen los de **AC3,
E-AC3 o MP2**, audios que llegan en canales de satélite: sin este módulo esos canales se ven sin sonido. Con él, el
reproductor usa primero el decodificador del equipo y, si no hay, el de FFmpeg (`EXTENSION_RENDERER_MODE_ON` en
`app/.../player/NodoPlayer.kt`). El video sigue siendo siempre del equipo.

## Qué hay aquí

| Parte | Origen | Licencia |
| --- | --- | --- |
| `src/main/java/androidx/media3/decoder/ffmpeg/` | Media3 1.9.4, `libraries/decoder_ffmpeg` (solo audio; sin el renderizador de video experimental) | Apache 2.0 |
| `jni/ffmpeg_jni.cc`, `jni/CMakeLists.txt` | Media3 1.9.4, el puente JNI | Apache 2.0 |
| `src/main/jniLibs/*/libffmpegJNI.so` | FFmpeg compilado por `build.sh` y enlazado con el puente | **LGPL 2.1 o posterior** |

FFmpeg va compilado **sin `--enable-gpl` ni `--enable-nonfree`** y solo con los decodificadores `ac3`, `eac3`, `mp3` y
`mp2` (el de `mp3` también lee MP2, que Media3 le pasa con ese nombre). La versión exacta, el NDK y la licencia que
dio `configure` quedan en [BUILD-INFO.txt](BUILD-INFO.txt). Es una librería aparte (`libffmpegJNI.so`), cargada en tiempo
de ejecución: quien quiera puede reemplazarla por otra compilada con `build.sh`, como pide la LGPL.

Código fuente de FFmpeg: <https://git.ffmpeg.org/ffmpeg.git>, rama `release/6.0`, el commit de `BUILD-INFO.txt`.

## Volver a compilarlo

Solo hace falta para cambiar los decodificadores o la versión de FFmpeg; la app se compila con las `.so` del repo.

```bash
~/nodo-build/sdk/cmdline-tools/latest/bin/sdkmanager "ndk;26.1.10909125" "cmake;3.22.1"
git clone --depth 1 --branch release/6.0 https://git.ffmpeg.org/ffmpeg.git ~/nodo-build/ffmpeg-src/ffmpeg
bash apps/android/ffmpeg/build.sh
```

Usa el `make` del NDK y el `ninja` de CMake, así que no necesita herramientas instaladas en el sistema. Tarda unos
4 minutos y deja las cuatro arquitecturas (armeabi-v7a, arm64-v8a, x86, x86_64), de 0,8 a 1 MB cada una.
