# Nodo Radio: guía para el operador

Cómo poner una emisora al aire con Nodo Radio y usar lo que trae: el servidor (con su panel) y **Nodo Radio Cabina**, el
programa de la cabina. Los detalles técnicos de la cabina están en [su guía](../apps/radio-encoder/README.md) y el
avance del proyecto en el [plan](../.claude/plan/nodo-radio.md).

Las direcciones de esta guía son de ejemplo: `radio.example` es tu servidor de radio.

## Instalar el servidor

En un Linux con systemd (amd64 o arm64):

```bash
curl -fsSL https://raw.githubusercontent.com/HCDestroyer/mediamtx-ui/main/scripts/get.sh | sudo NODO_EDITION=radio bash
```

Al terminar muestra la dirección del panel, el usuario `admin` y su contraseña, una sola vez. Sin licencia queda en modo
demo: 1 emisora, 10 oyentes y 1 calidad. En la misma página de la versión están el instalador de la cabina para Windows
y la app para Android; el de la cabina se sube en **Ajustes de radio → Programa de las cabinas**, y desde ahí la
descargan las cabinas.

### En el mismo servidor que Nodo TV

La edición **TV** ya trae Nodo Radio, **apagada**: no abre puertos ni hace nada hasta que la enciendas.

1. En el panel, con la cuenta de administrador: **Administración → Radio** y enciende **Nodo Radio en este servidor**.
2. En **Administración → Licencias** pon la licencia de radio. Ahí está también la de Nodo TV: una misma clave puede servir
   para las dos. Sin ella la radio queda en modo demo.
3. Abre en el firewall los puertos de la tabla de [Puertos](#puertos). Aquí **SRT usa el 10890**, porque el 8890 es del
   servidor de video.

En el menú aparece el grupo **Nodo Radio** con **Emisoras**, **Oyentes** y **Ajustes de radio**, y en el inicio un acceso directo y el aviso
de las emisoras sin cabina. Si la apagas, se desconectan las cabinas y los oyentes, pero las emisoras y sus ajustes se
conservan. En **Usuarios → Roles**, el permiso **Emisoras** decide quién las ve o las cambia.

Un respaldo o un `radio.json` de un servidor de la edición Radio sigue encendido al pasarlo a la edición TV, y conserva
sus puertos: revisa que el de SRT no sea el 8890.

## Dónde está cada cosa

**En el panel del servidor**

| Menú | Qué hay |
|---|---|
| Emisoras | Cada emisora con lo que suena, sus cabinas por prioridad, cada una con su «Conectar», oyentes, grabaciones y página |
| Audiencia | Cuánta gente escucha, a qué horas, con qué y en qué calidad; descarga para la hoja de cálculo |
| Licencias (en Administración) | La licencia de la radio y la de Nodo TV, con lo que permite cada una |
| Ajustes de radio | Puertos, dirección pública, avisos al celular y el instalador para las cabinas |

**En la cabina**

| Página | Qué hay |
|---|---|
| Al aire | El botón para salir al aire, los niveles y el título de lo que suena, automático o manual |
| Automatización, Biblioteca, Listas | La música que la cabina pone sola, y el micrófono |
| Cartuchera, Eventos, Publicidad | Cortinas, lo que pasa a hora fija, y las cuñas con su informe |
| Audio | De dónde toma el sonido, el nivelador, el limitador y el monitor |
| Salidas, Red | A dónde transmite, la prueba de conexión y el túnel |
| Ajustes | Cómo se comporta el programa, la versión nueva y la copia de los ajustes |

## Primera emisora, paso a paso

1. En el panel, **Emisoras → Nueva emisora**: escribe el nombre y guarda. Con eso ya tiene su punto de montaje y la
   contraseña de su primera cabina, y se abre **Cómo conectar** con sus datos.
2. Elige con qué va a transmitir. Con **Nodo Radio Cabina (PC)** es una sola dirección, que lleva todo: cópiala. Para
   ZaraRadio, BUTT, RadioBOSS, Mixxx u otro programa están los datos de cada uno, y para el celular un código.
3. En **Nodo Radio Cabina**, en **Al aire** toca **Agregar la emisora** (o **Salidas → Agregar salida**) y pega la
   dirección: llena todo sola. **Probar conexión** dice si llega y si la clave es la correcta, sin salir al aire. Guarda.
4. En **Audio** elige la entrada (abajo) y en **Al aire** toca **SALIR AL AIRE**. Entrar y cortar piden confirmación, por si
   el toque fue sin querer. La cabina dice **Al aire** solo cuando un servidor está recibiendo su sonido; si no lo
   logra dice **Sin conexión** y sigue probando.
   En el panel, **Cómo conectar** lo dice al momento: «Todavía no conecta», «Conectada y al aire» o «Conectada, en espera».
5. De vuelta en **Cómo conectar**, abre la **dirección para los oyentes** y dásela a TuneIn, a los directorios y a tu
   web. Lleva una clave al azar para que nadie la adivine por el nombre; si se filtra, «Cambiar la dirección» deja la
   vieja sin efecto al instante.

Usa el mismo formato y la misma calidad en todas las cabinas de una emisora: si cambian, algunos reproductores se
cortan al pasar de una a otra. MP3 de 128 kbps lo entienden todos; AAC de 64 suena parecido con la mitad de datos.

### Más de una cabina

Cada emisora puede tener varias: el estudio, un móvil, un celular. Cada una tiene su propia contraseña y su propia
dirección, así que cada computadora o celular usa la suya.

1. En **Emisoras**, bajo las cabinas de la emisora, toca **Agregar cabina**. También se puede desde **Cómo conectar**.
2. Escribe su nombre y elige cuándo sale al aire: **Apenas se conecta** (toma el aire aunque otra esté transmitiendo, y
   al cortar vuelve la de antes) o **Solo si no hay otra** (queda de respaldo).
3. Ahí mismo salen sus datos. Para verlos otro día, toca **Conectar** en la fila de esa cabina, o elige la emisora y la
   cabina arriba, en **Cómo conectar**.

## De dónde toma el sonido la cabina

| Si la radio tiene | Entrada en «Audio» |
|---|---|
| Consola | La entrada de línea, o el USB de la consola, conectada a su salida de programa |
| ZaraRadio u otro programa, sin consola | «Lo que suena en los parlantes». Dale a ZaraRadio una salida de sonido solo para él, o también saldrán los sonidos de Windows |
| Nada: la cabina pone la música | «Automatización de la cabina» |

**Nivelar el volumen** sirve para la consola, una línea o ZaraRadio. Con la automatización no hace falta: ya iguala sus
temas. El **limitador** conviene dejarlo encendido.

## Que la radio nunca se calle

- **Varias cabinas**: en **Editar → Cabinas y entradas** cada una tiene su contraseña y su prioridad. Va al aire la de
  mayor prioridad que esté transmitiendo; al irse, la siguiente toma el aire sola. Así un estudio móvil se superpone a
  la programación base.
- **Relevo**: una entrada que toma el stream de otro servidor, como respaldo.
- **Audio de espera**: uno o varios audios que suenan cuando no transmite nadie. Súbelos en el formato de la cabina.
- **Detector de silencio**: si la cabina al aire manda silencio, toma el aire la siguiente o el audio de espera.
- **Avisos al celular** (Ajustes de radio): por Telegram o a un webhook, cuando una emisora se queda sin cabina o en
  silencio, y cuando vuelve. Guarda y usa **Mandar una prueba**. En cada emisora se pueden apagar, y en cada cabina
  está «Avisar si se desconecta».

## Automatización

1. En **Biblioteca** agrega la carpeta de la música.
2. En **Audio** elige «Automatización de la cabina» y en **Automatización** toca **Reproducir**. En modo **Automático**
   nunca se detiene; en **Asistido** toca solo lo que pones en la cola.
3. Opcional: el **reloj de rotación** dice en qué orden van las categorías a cada hora, y las **marcas** de un tema
   ajustan dónde entra, dónde se mezcla y con qué volumen.

### Categorías

Agrupan la música para el reloj de rotación y las identificaciones: Éxitos, Baladas, Identificaciones…

- **Crear una**: con **Nueva categoría**, en **Biblioteca → Categorías** o en el mismo reloj cuando haga falta. Escribe el
  nombre y marca sus temas en la lista; se puede buscar por artista, tema o carpeta.
- **Tus archivos no se tocan**: la cabina solo anota en qué categoría va cada tema. No mueve, no renombra ni borra nada.
- **Si ya tienes la música en subcarpetas**, cada una es una categoría sin hacer nada. Un tema que pones a mano en otra
  deja la de su carpeta; al quitarlo de ahí, vuelve a ella.
- Cada tema está en una sola categoría. Una sin temas se salta en la rotación.
- **Quitar** una categoría que creaste no quita sus temas de la biblioteca.

### Lo demás de la automatización

- **Listas**: programas que preparas una vez y mandas a la cola a mano o con un evento. Importa y descarga M3U.
- **Eventos**: a una hora, o cada hora, media hora o 15 minutos, tocar un archivo, cargar una lista, decir la hora,
  arrancar o parar.
- **Decir la hora**: la cabina trae un locutor y una locutora, no hay que preparar audios. Se elige en Automatización →
  Rotación, **Voz de la hora**. Con el botón **Decir la hora** la dice en el momento; con un evento, sola, cada hora y sobre la música. Si prefieres la voz de tu
  locutor, elige **Mis audios** y la carpeta con tus archivos (1030.mp3 para las 10:30, 10.mp3 para toda la hora).
- **Cartuchera**: las teclas F1 a F12 tocan cortinas y efectos sobre la música. Una tecla puede repetirse hasta que la
  toques otra vez, para un fondo mientras hablas.
- **Otra radio**: conecta con la transmisión de otra emisora (un noticiero en cadena, una misa, un partido) hasta que la
  quites o por el tiempo que digas, en el momento o con un evento. Sin límite, las cuñas y los eventos entran a su hora y
  después vuelve; si se cae, suena un tema y se intenta de nuevo. Con un tiempo, al cumplirse o si se corta vuelve la
  música. Las que usas seguido se **guardan con nombre** para elegirlas con un toque. Sirven las
  direcciones MP3, AAC y HLS (`.m3u8`), las listas `.m3u` y `.pls`, y también un audio grabado que esté en internet. Si
  el HLS trae video, sale solo el sonido. Si esa emisora dice qué canción suena, tus oyentes ven ese título; si no, ven su
  nombre. No sirven los que llevan licencia (DRM). Pide antes el permiso de esa emisora.
- **Identificación sobre la música** (Automatización → Rotación): cada tantos temas, una identificación de la categoría que
  elijas suena sobre el comienzo del tema.
- **Parar al terminar**: el tema al aire suena entero y ahí se detiene, para empezar un programa en vivo.

### Micrófono

En **Automatización**, la tarjeta **Micrófono**:

1. Elige la entrada y toca **Probar sin salir al aire**. Habla como en el programa y mueve **Nivel del micrófono** hasta que la
   barra llegue a la zona amarilla. Si dice «Satura», bájalo.
2. **Música bajo la voz** decide cuánto baja la música mientras hablas.
3. **Escuchar mi voz** te la devuelve en los audífonos que elijas, con su propio volumen. Úsalo solo con audífonos: con
   parlantes cerca se acopla. Funciona en la cabina de Windows.
4. **Abrir micrófono** te pone al aire. **Silenciar** calla la voz un momento (para toser) sin que la música suba.

### Lo que ven los oyentes

En **Al aire**, «Suena ahora» tiene dos modos. **Automático** muestra el tema que suena. **Manual** deja fijo lo que
escribas, por ejemplo el nombre del programa, hasta que vuelvas a Automático.

Si la cabina se cierra o se va la luz, al abrirla sigue con la misma cola y por donde iba.

## Publicidad y constancia

1. **Publicidad → Cuñas**: anunciante, archivo y, si quieres, desde y hasta cuándo.
2. **Tandas**: las horas, los días y qué cuñas suenan, todas o por turnos. La tanda espera el final del tema, salvo que
   marques que lo corte.
3. **Informe**: sale de lo que de verdad sonó. Una cuña cortada, o que sonó sin ninguna salida al aire, no cuenta como
   emitida. Se descarga por fechas y anunciante.

## Para los oyentes

- **Página pública** (Editar → Página pública): un reproductor con tu logo, tu color y los últimos temas. En **Página**
  están el enlace para compartir y el código para ponerlo dentro de tu web.
- **HLS**: la dirección que termina en `.m3u8`, en «Cómo conectar». No se corta al pasar de wifi a datos; a cambio se
  oye unos 20 segundos después.
- **Otras calidades** (Editar): por ejemplo AAC de 48 kbps para celulares. Las hace el servidor y necesita FFmpeg.
- **Página de estado** e índice del puerto de radio: solo muestran las emisoras marcadas como públicas.

## Grabaciones y audiencia

**Grabación del aire** (Editar) guarda lo que oyen los oyentes, en archivos de una hora, los días que elijas; pon un
espacio máximo si el disco es chico. Se escuchan, descargan y borran en **Grabaciones**.

**Audiencia** cuenta una escucha desde los diez segundos. No guarda la dirección de nadie. Las horas son las del servidor.

## Puertos

| Puerto | Para qué | Quién debe llegar |
|---|---|---|
| 8000 TCP | Oyentes, página pública, HLS y cabinas por Icecast | Todos |
| 8001 TCP | Codificadores SHOUTcast v1 (ZaraRadio). Se puede apagar | Las cabinas |
| 8890 UDP (SRT); 10890 en la edición TV | Cabinas por SRT | Las cabinas |
| El del panel, TCP | Administrar | Solo tú |

Los puertos se cambian en **Ajustes de radio**. Si una cabina está en una red que no quieres abrir, únela con el
**túnel WireGuard** (Red → Túnel, con el código que da el servidor en Ajustes → Túneles): el audio va cifrado y no hace
falta abrir puertos en la cabina.

## Poner la radio en https

Hace falta si tu web usa https: el navegador no deja sonar en ella un reproductor que llega por http. Pon un proxy con
certificado **en la misma máquina** que la radio y escribe la dirección nueva en **Ajustes de radio → Dirección
pública** (`https://radio.example`).

Con nginx:

```nginx
server {
  listen 443 ssl;
  server_name radio.example;
  ssl_certificate     /etc/letsencrypt/live/radio.example/fullchain.pem;
  ssl_certificate_key /etc/letsencrypt/live/radio.example/privkey.pem;

  location / {
    proxy_pass http://127.0.0.1:8000;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $remote_addr;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_buffering off;            # el audio pasa al instante
    proxy_request_buffering off;    # también el que manda una cabina
    client_max_body_size 0;
    proxy_read_timeout 1h;
    proxy_send_timeout 1h;
  }
}
```

Con Caddy, que saca el certificado solo:

```
radio.example {
  reverse_proxy 127.0.0.1:8000 {
    flush_interval -1
  }
}
```

- **`X-Forwarded-For` tiene que llevar la dirección real del oyente.** Nodo Radio solo le cree a un proxy de la misma
  máquina, y solo a la última dirección. Sin ella, todos los oyentes parecen uno solo: la audiencia sale mal y las
  claves equivocadas de uno frenan a los demás.
- nginx cuenta dos conexiones por oyente: sube `worker_connections` (y el límite de archivos abiertos) para miles.
- **Las cabinas no van por el proxy**: ZaraRadio, BUTT y otros hablan el protocolo viejo de Icecast, que un proxy web
  no entiende. Mándalas por SRT, o por Icecast directo al puerto 8000. «Cómo conectar»
  ya da el puerto de la radio, no el 443, aunque la dirección pública sea https.

## La cabina en la nube

El mismo programa de la cabina corre en un servidor y se maneja desde el navegador, también en el celular. Es la forma
de tener la automatización encendida sin una computadora en la radio.

```
nodo-radio-encoder password -settings cabina.json      # pide la clave
nodo-radio-encoder serve -listen 127.0.0.1:8095 -settings cabina.json
```

Escucha solo en esa máquina: ponle delante el mismo proxy de arriba, con otro nombre (`cabina.example`) y el puerto
8095. Los encabezados `X-Forwarded-For` y `X-Forwarded-Proto` valen igual: el primero para contar bien los intentos de
clave, el segundo para que la sesión viaje solo por https. Necesita FFmpeg instalado.

## Control remoto desde el celular

Con la app **Nodo Radio** para Android manejas la cabina de la computadora desde el celular: salir al aire o cortar, la
música, la cartuchera, los eventos, las listas y la publicidad. Y con **Hablar al aire** tu voz entra desde el celular
sobre lo que suena, mientras la música baja sola. El celular va en la misma red que la computadora, o en cualquier otra
si los dos están en el túnel del servidor (abajo).

1. En la cabina: **Ajustes → Control remoto desde el celular**, activa **Permitir celulares**. Si Windows pregunta,
   permite el acceso en redes privadas.
2. Toca **Vincular un celular** y escanea el código con la app. Sin cámara, escribe la dirección y la clave.
3. El celular queda en la lista. Con **Quitar** deja de poder entrar en el momento.

- La clave sirve para un solo celular y vence a los cinco minutos. La conexión va cifrada.
- Desde el celular no se ven ni se cambian las salidas, sus claves, el túnel ni los ajustes: eso queda en la computadora.
- Para salir del control remoto, toca **Volver** arriba o el botón Atrás del celular. Vale también si la cabina no contesta.
- Habla un celular a la vez. Si se corta el wifi, o sales de la app, tu voz deja de salir a los pocos segundos.
- Usa audífonos: con la radio sonando cerca, el celular la vuelve a tomar.
- La app también abre una cabina en la nube, con su dirección https.

## Transmitir desde el celular, sin computadora

La misma app hace del celular una cabina completa: tu voz, tu música y una cartuchera salen directo a la emisora. Sirve
para exteriores y para locutores fuera del estudio.

1. En el panel, en **Emisoras**, toca **Agregar cabina** y ponle un nombre. Con **Apenas se conecta** entra por encima de la
   principal, y al cortar la principal vuelve sola. Con **Solo si no hay otra**, queda de respaldo.
2. En la fila de esa cabina toca **Conectar**, elige **Celular** y escanea el código con la app. Lleva la contraseña de la
   cabina: no lo publiques. Sin cámara, en la app toca **Agregar → Escribir los datos de una emisora**.
3. Toca **Salir al aire** y abre el **Micrófono**. La línea de arriba dice si suenas tú o si estás en espera porque hay
   otra cabina con más prioridad.

- **Volver**, arriba a la izquierda, o el botón Atrás del celular, te llevan a la lista para cambiar de cabina, de emisora o
  de modo. Si estás al aire, la app pregunta: volver sin cortar, cortar y volver, o quedarte.
- Un celular puede tener varias emisoras, y varias cabinas de una misma emisora: cada una sale en la lista con su nombre.
- El celular manda el mismo formato que la emisora (MP3, AAC u Opus), así los reproductores no se cortan al entrar.
  Con poca señal, elige **Ahorrar datos** en Ajustes.
- La música baja sola mientras hablas. Cada cartucho se lanza con un toque.
- **Escuchar la emisora** te deja oír cuándo entrar y se calla mientras sales tú. Usa audífonos: con el micrófono
  abierto no suena nada por el altavoz, para que no haga eco.
- Sigue al aire con la pantalla apagada o en otra app. Si se cae la red, reconecta solo. Durante una llamada, Android
  silencia el micrófono; la música sigue.
- **Guardar lo que sale al aire** deja una copia en el celular (Android 10 o más nuevo).
- También transmite a cualquier servidor Icecast.
- Si Android apaga la app al rato, quítala del ahorro de batería en los ajustes del celular.

## El celular en el túnel

Con el túnel, el celular llega a tu servidor cifrado y desde cualquier red, sin abrir puertos en el estudio. Sirve para
las dos cosas: transmitir, y manejar la cabina de la computadora cuando no estás en su red.

1. En el servidor: **Ajustes → Túneles → Agregar sitio**, de tipo Nodo, con el nombre del celular. Escanea el código con
   la app. Es para un solo celular; para otro, agrega otro sitio.
2. Toca **Unir** y luego **Permitir el túnel**: Android lo pregunta una vez. Solo lo usa esta app.
3. **Para transmitir por él**: en la emisora del celular, **Ajustes → Ir por el túnel**.
4. **Para manejar la cabina desde fuera**: une también la computadora (Red → Túnel WireGuard, con su propio código) y
   abre la cabina una vez desde el celular en la misma red. Desde ahí la encuentra sola en cualquier red.

- Se conecta solo cuando hace falta y se cierra al dejar de usarlo.
- Android permite un solo túnel a la vez: si usas otra VPN, se desconecta mientras esta app usa el suyo.
- El servidor solo pasa al celular hacia el control remoto de las cabinas, y la conexión con la cabina va cifrada de
  punta a punta: el servidor no la ve.
- Si pierdes el celular, quita su sitio en Túneles y quítalo de la lista de celulares de la cabina.

## Copias y versiones nuevas

- **La cabina**: Ajustes → «Guardar una copia» baja un archivo con todo lo configurado. Lleva las claves de tus
  emisoras, así que guárdalo bien. No lleva los audios.
- **Versión nueva de la cabina**: sube el instalador en **Ajustes de radio → Programa de las cabinas**. Cada cabina lo
  avisa y lo descarga cuando quiera el operador; al abrirlo la cabina se cierra y sale del aire hasta que vuelve.
- **Dos emisoras en una computadora**: `nodo-radio-cabina.exe window -settings C:\Radio\segunda.json` abre otra cabina.
  Cada archivo de ajustes va en su propia carpeta.

## Si algo falla

| Qué pasa | Qué mirar |
|---|---|
| La salida dice «Reintentando» | Editar la salida → Probar conexión: dice en qué paso falla (nombre, conexión o clave) |
| Se corta por ratos | Red → Medir subida. Baja la calidad o pasa la salida a SRT |
| Al aire, pero sin sonido | Los niveles en «Al aire»: si no se mueven, la entrada de Audio es otra |
| Suena lo que no debía | Con «Lo que suena en los parlantes» sale todo lo de esa salida, también los avisos de Windows |
| No salen los títulos por SRT | El «Puerto web de la emisora» en la salida: es el puerto de la radio (8000), y hay que llegar a él |
| La página o el reproductor no suena en tu web | La web es https y la radio http: mira «Poner la radio en https» |
| La app no encuentra la cabina desde fuera | Los dos tienen que estar en el mismo túnel, con el servidor y la cabina en su última versión. En Túneles, los dos sitios salen conectados |
| Una calidad no arranca | Falta FFmpeg en el servidor |
| El celular dice «en espera» | Hay una cabina con más prioridad al aire: súbele la prioridad a la del celular |
| «Modo demo» | Sin licencia: 1 emisora, 10 oyentes y 1 calidad. Se pone en Administración → Licencias |
| «El servidor no tiene esa emisora» en la cabina | Créala en el panel, en Emisoras, y pega en la salida la dirección de «Conectar» |
