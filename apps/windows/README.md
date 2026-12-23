# Nodo Play para Windows

App de Windows 10 y 11 para ver los canales de un servidor Nodo en una PC. Muestra la **Nodo TV web** (la misma de LG
y Samsung, en la copia que trae la app) en una ventana propia con barra de título propia, y reproduce los canales con
**FFmpeg**: se escuchan todos los audios, también AC3 y MP2, que el navegador solo deja mudos, y los canales viejos en
MPEG-2 se ven.

Pesa unos 14 MB instalada (instalador de 4.7 MB). Go, sin código C; usa el WebView2 de Windows (Edge), que Windows 11
trae y Windows 10 casi siempre.

## Cómo funciona

1. **Lanzador.** El de las apps de LG y Samsung (`tv-apps/launcher`, se incluye tal cual en la app): pide la
   dirección del proveedor y recuerda los servidores usados.
2. **Dirección local.** La app escucha en un solo puerto de la PC (47390, o el siguiente libre de su lista si Windows
   lo reservó para Hyper-V, WSL o Docker; el elegido queda en `%LOCALAPPDATA%\NodoPlay\puerto`). El lanzador está en
   `http://nodo.localhost:<puerto>` y cada servidor en un nombre propio, `http://s<hash>.localhost:<puerto>`: Chromium
   manda todo `*.localhost` a la propia PC. La app reenvía al servidor con `X-Forwarded-Host`, así el servidor arma sus
   direcciones hacia ese nombre. Por eso la copia del canal que prepara FFmpeg (`/play/…`) está en la misma dirección
   que la página: la ventana la reproduce sin reglas de sitios cruzados ni de red local, y cada servidor guarda sus datos
   aparte (token del equipo, favoritos). Otro nombre que llegue al puerto se rechaza. La lista de servidores del
   lanzador se guarda también en `servidores.json`, por si el puerto tuviera que cambiar.
3. **Nodo TV propia.** `/tv/` la sirve la app con su copia (`agent/modules/iptv/tv`, que `build.sh` copia): la ventana
   tiene los arreglos de esta versión aunque el servidor tenga una Nodo anterior; solo la API de equipos
   (`/nodo/v1`) es del servidor. Probada con un servidor v0.9.0.
4. **Habilitación.** Igual que una TV: muestra el código. Lo habilita el operador (Equipos de TV), el revendedor
   (**Pantallas** en la línea), el abonado desde el teléfono, o usuario y contraseña en la misma pantalla. En el panel
   aparece como **Windows (Nodo Play)**.
5. **Reproducción.** Nodo TV llama a `window.nodoPlay.open()` con las entregas del canal. La app toma el **MPEG-TS por
   HTTP** del servidor (o su HLS si no lo hay), deja la imagen como viene, pasa el audio elegido a AAC estéreo y
   escribe un HLS corto en `%LOCALAPPDATA%\NodoPlay\canal`, que hls.js reproduce con poco colchón. Cuando FFmpeg dice
   que la imagen es MPEG-2 (o HEVC en una PC que no lo decodifica), vuelve a empezar codificándola a H.264 con el
   codificador de Windows (Media Foundation); recuerda qué canales lo necesitan.
6. **FFmpeg va atado a la app** (un *job* de Windows): si la app se cierra de cualquier forma, FFmpeg termina.

7. **Barra de título propia** (`titlebar.go`, `frame_windows.go`): Windows deja los bordes, la sombra y el ajuste a
   los lados, sin su barra; la de la app va en cada página dentro de un *shadow root* (los estilos y el foco del control
   remoto de la página no la tocan). Arrastrarla mueve la ventana, doble clic maximiza, y tiene minimizar, maximizar y
   cerrar. Sobre un canal se esconde cuando el mouse se queda quieto y vuelve al moverlo; muestra el servidor en uso.

Multicast todavía no: necesita el permiso del servidor y la red del grupo; va en una versión siguiente.

## Teclas

Las de Nodo TV (flechas, OK, Atrás/Esc, números, colores en `r g y b`), más **F11** o doble clic en la imagen para
pantalla completa. Arranca maximizada.

## Compilar

```bash
bash apps/windows/ffmpeg/build.sh   # una vez, en Linux o WSL con Docker: FFmpeg 6.0 LGPL estático (5.9 MB)
bash apps/windows/build.sh 0.1.0    # en Linux, o en Git Bash de Windows (usa el Docker de WSL)
```

Deja en `apps/windows/dist/`: `nodo-play.exe`, `ffmpeg.exe`, `LICENSES.txt`, `FFMPEG-BUILD.txt` y el instalador
`nodo-play-<versión>-setup.exe` (NSIS, por usuario, sin pedir administrador: `%LOCALAPPDATA%\Programs\Nodo Play`,
menú Inicio y escritorio; se desinstala desde Configuración → Aplicaciones).

El instalador no está firmado: Windows SmartScreen avisa la primera vez («Más información» → «Ejecutar de todas formas»).

## Licencias

FFmpeg es LGPL 2.1 y va como programa aparte (`ffmpeg.exe`), que se puede reemplazar; `FFMPEG-BUILD.txt` dice la
versión, las opciones y dónde está la fuente. go-webview2 es MIT. Detalle en `LICENSES.txt`.

## Probar

`go test ./...` en `apps/windows` (en Windows). Registro de la app: `%LOCALAPPDATA%\NodoPlay\nodo-play.log`.
