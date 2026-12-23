# Nodo TV para Android

App nativa de Nodo para **teléfonos, tabletas, Android TV, Google TV, cajas Android (STB) y Fire TV**: un solo APK, desde
Android 6 (API 23). Kotlin, Jetpack Compose y Media3 (ExoPlayer). Habla la **Lineup API** de Nodo
(`agent/modules/iptv/device_openapi.yaml`) en el puerto de abonados; no usa M3U, Xtream ni URLs de terceros.

A diferencia de los lanzadores de LG y Samsung (`tv-apps/`), que abren la Nodo TV web del servidor, esta app reproduce
con su propio reproductor y por eso puede usar **multicast**: es la app de los STB del FTTH.

## Cómo funciona

1. **Servidor.** La primera vez pide la dirección (`10.0.0.1:8080`), salvo que venga grabada de fábrica (`NODO_SERVER`).
2. **Sitio.** Pide `GET /nodo/v1/sitio`. Si la respuesta es la descripción de un Nodo, sigue; si no, muestra "Esa
   dirección no es un servidor Nodo". Se conecta a cualquier Nodo: no compara la firma de la descripción con llaves
   del operador (el servidor la sigue firmando).
3. **Registro.** Se registra con la MAC real cuando el sistema la deja leer (cajas con Android 9 o anterior); si no, con
   un id de instalación. Antes prueba el multicast (el grupo de prueba del sitio), si está en una red de multicast.
4. **Habilitación.** Muestra el código del equipo y espera. Lo habilitan el panel (**IPTV → Equipos por habilitar**),
   el abonado desde el teléfono, o el técnico escribiendo en la TV el usuario y la contraseña del abonado (la
   contraseña no se guarda; tras 5 intentos Nodo bloquea 5 minutos).
5. **Canales.** Abre en el último canal, o en el canal de arranque que fije el operador. Reproduce con la entrega que
   decide el operador y cae sola a la de respaldo si no hay imagen a tiempo: **1,5 s en multicast**, 8 s en HTTP-TS,
   12 s en HLS. El multicast solo se intenta dentro de las redes del canal y con permiso (`multicastPermit`), que la
   app renueva mientras ve y suelta al cambiar a HTTP o salir. Si todas fallan, reintenta sola (3, 6, 12… hasta 30 s).
6. **Cuenta.** Cada 30 s consulta su estado: un cambio de configuración, un corte, un pago registrado o un equipo
   revocado se aplican solos. En corte muestra la pantalla de pago (saldo, cuentas, QR, referencia), con "Ya pagué:
   comprobar" y, si el operador eligió uno, **"Ver <canal del operador>"** con el aviso "Servicio en pausa".
7. **Informe.** Cada 10 minutos manda al panel cuántas veces abrió canales, cuánto tardó, las pausas y las reaperturas.

En **Wi-Fi o enlace inalámbrico** (`link: inalambrico`) guarda un colchón mayor; en multicast por Wi-Fi toma un
`MulticastLock`.

**Audio.** Reproduce con los decodificadores del equipo. Si el equipo no trae el de un audio (AC3, E-AC3 o MP2, que
llegan en canales de satélite), usa el de FFmpeg que va dentro de la app ([ffmpeg/](ffmpeg/README.md), LGPL 2.1, desde
la 0.13.0) y el canal no queda mudo. El video lo decodifica siempre el equipo.

## Control remoto (igual que Nodo TV web)

| Tecla | Hace |
| --- | --- |
| Arriba / Abajo, Canal + / − | Canal siguiente / anterior |
| Números | Marca el canal |
| OK, Derecha | Lista de canales (‹ › cambian de categoría: Todos, ★ Favoritos y las del operador) |
| Mantener OK en la lista | Marca o quita el canal de Favoritos |
| Izquierda, Guía, Amarillo | Guía: todos los canales con lo que dan ahora, su avance y lo que sigue |
| Atrás | Vuelve al canal anterior (en el teléfono, dos veces para salir) |
| Menú, Azul, Ajustes | Opciones: audio, subtítulos, formato de pantalla, favorito, prueba de red, Mi cuenta, modo niños (o «Dejar en modo niños») |
| Verde / Pista de audio | Siguiente idioma de audio |
| Rojo / Subtítulos | Subtítulos sí o no |

En el teléfono: tocar muestra el banner y los botones **Canales** y **Opciones**; deslizar hacia arriba o abajo cambia de
canal.

## Menú técnico

- En la TV: con la lista abierta, **▲** hasta la fila de arriba, **⚙ Opciones** y **mantener OK 3 segundos** (un toque
  corto abre Opciones), o **▲ ▼ ▲ ▼ ▲ con las teclas de volumen o de canal** (ver «Menú escondido y modo Xtream»). En
  el teléfono: **7 toques** en la versión, en "Mi cuenta".
- Pide el PIN de la compilación (`NODO_TECH_PIN`); sin PIN, abre directo.
- Muestra servidor, equipo, entrega en uso y configurada, red, contadores y versión.
- **Cambiar servidor** y **Pantalla de inicio: Nodo** (modo operador): Nodo pasa a ser el inicio de la caja y la caja
  abre directo en TV.
- **Abrir al encender:** la app se abre sola al encender la caja. Sigue el modo del operador (`stb` sí) hasta que el
  técnico lo cambia aquí. Desde Android 10 necesita el permiso «Mostrar sobre otras apps»: si falta, la app lo pide
  y la línea dice «falta el permiso». En Android 14 la app pone un instante una ventana invisible de un punto, porque
  Android solo deja abrirse desde atrás a una app que tiene una ventana en pantalla.
- **Otro servidor** (o **Dejar el otro servidor** si ya está en él): el modo Xtream.

La guía de todo lo que el operador maneja desde el panel para las TV está en [docs/nodo-tv-guia.md](../../docs/nodo-tv-guia.md).

## Compilar

`bash apps/android/build.sh` en Linux o WSL. Necesita JDK 17, el SDK de Android (plataforma 35) y Gradle; por defecto
los toma de `~/nodo-build` (se instalan sin root), y si no hay Gradle usa el *wrapper*. Deja los APK en
`apps/android/dist/` y corre las pruebas unitarias.

| Variable | Para qué |
| --- | --- |
| `NODO_SERVER` | Servidor grabado de fábrica en las cajas del operador. Vacío: la app lo pregunta. |
| `NODO_TECH_PIN` | PIN del menú técnico. |
| `NODO_KEYSTORE`, `NODO_KEYSTORE_PASS`, `NODO_KEY_ALIAS`, `NODO_KEY_PASS` | Clave de firma del APK de release. Va **fuera del repo** y con copia de seguridad: un APK firmado con otra clave no actualiza al anterior. |

```bash
NODO_KEYSTORE=~/claves/nodo.jks NODO_KEYSTORE_PASS=... NODO_KEY_ALIAS=nodo NODO_KEY_PASS=... \
  bash apps/android/build.sh assembleRelease
```

La versión de prueba (`assembleDebug`) se instala junto a la de release (`com.nodo.tv.debug`).

## Instalar

- **Caja Android / Android TV:** activar Opciones de desarrollador → Depuración USB o por red, y `adb connect <ip>`,
  `adb install -r app-release.apk`. O copiar el APK en una memoria USB y abrirlo con un gestor de archivos.
- **Fire TV:** Ajustes → Mi Fire TV → Opciones para desarrolladores → Apps de origen desconocido, y `adb install`.
- **Teléfonos:** el APK firmado desde el portal del operador, o Google Play privado gestionado.

## Modo niños

El operador lo enciende por equipo (Equipos de TV → editar → Modo niños) y marca en Canales y paquetes → Categorías
cuáles son «Para niños»: esos canales salen de inicio (si no marca ninguna, salen todos). Cada familia decide en su TV:
una persona adulta mantiene **Atrás 3 segundos** para salir del modo niños, entra a Opciones → **Canales para niños** y
marca o quita los que quiera (también puede volver a los del operador). Opciones → **Volver al modo niños** lo enciende
otra vez. La elección queda guardada en ese equipo. Nodo TV web (LG, Samsung y navegador) hace lo mismo desde Ajustes.

- **Fichas con foto y programa de ahora.** Cada ficha muestra lo que el canal está dando (renovado cada minuto y
  medio) y el programa de la guía con su avance. Nodo corta un fotograma clave de cada canal infantil con su propia
  librería de transport stream, sin decodificar video, y solo mientras alguna TV en modo niños está encendida; la app
  lo decodifica con el decodificador del equipo. FFmpeg es solo el respaldo: si el servidor lo tiene, la misma imagen
  sale también en JPEG para Nodo TV web. Sin foto, la ficha muestra el logo.
- **PIN de la familia.** La primera vez que un adulto mantiene Atrás, elige un PIN de 4 números (con teclado en
  pantalla para controles sin números). Se pide para salir del modo niños, después de la hora de dormir y para dar más
  tiempo. Si la familia lo olvida, el operador apaga y vuelve a encender el modo niños del equipo.
- **Hora de dormir.** Opciones → Hora de dormir (19:00 a 22:00): desde esa hora hasta las 6:00 sale «Hora de dormir»;
  con el PIN se sigue hasta la mañana.
- **Tiempo de pantalla.** Opciones → Tiempo de pantalla (30 min a 4 h al día): solo cuenta mientras se ve un canal en
  modo niños; las fichas muestran «Te quedan…» y al llegar al límite sale «Se acabó el tiempo de hoy». Con el PIN, media
  hora más.

## Menú escondido y modo Xtream

Como el menú de servicio de un televisor: **▲ ▼ ▲ ▼ ▲ con las teclas de volumen o de canal** (cualquiera de las dos), en
menos de 5 segundos. Las teclas siguen haciendo lo suyo (el volumen sube y baja, el canal cambia); la combinación solo
se vigila. Viendo TV abre el menú técnico (con su PIN, si el APK lo trae); en cualquier otra pantalla, por ejemplo la de
la dirección del servidor, abre directo el **modo Xtream**. También se llega escribiendo `xtream` como dirección.

El modo Xtream reproduce los canales en vivo de un servidor Xtream Codes (el puerto Xtream de un Nodo, o el de otro
panel) con el usuario y la contraseña de una línea: categorías, canales por HTTP-TS con HLS de respaldo, favoritos,
lista y el «ahora y después» del canal en pantalla (`get_short_epg`). Las funciones de Nodo (multicast, modo niños del
operador, pantalla de pago, mensajes, prueba de red) necesitan la API de Nodo y no están en este modo. La línea queda
guardada en el equipo; «Dejar el otro servidor» (menú técnico o Mi cuenta → cerrar sesión) la olvida y vuelve al
servidor Nodo.

En pantalla el modo se llama **Otro servidor** («Usar otro servidor», «Agregar otro servidor»): ningún texto que vea el
televidente nombra Xtream ni a terceros.

## Mensajes del operador

Los avisos que el operador escribe en el panel (Equipos de TV → Mensajes) salen en la app igual que en Nodo TV web:
evento en vivo («Recordarme» antes de empezar, «Ver ahora» lleva al canal, y aviso al empezar si la familia lo pidió),
banner abajo que se oculta a los 10 s, recordatorio en el centro y anuncio al encender a pantalla completa. Uno a la
vez y solo sobre un canal que ya se ve (nunca cargando, con el banner del cambio, la lista o un número a medio
escribir), nunca en modo niños salvo los marcados para niños; OK o Atrás los cierran y cualquier tecla cierra un banner
sin frenar el zapeo. La app pide `GET /nodo/v1/mensajes` al encender y cada 5 minutos y cuenta visto, cerrado y
«Ver ahora» para el panel. Si el mensaje trae imagen (`image`, ruta en el mismo servidor), sale arriba de la tarjeta o
centrada en el anuncio, achicada al decodificarla a unos 1280 px de ancho; si no carga, el mensaje sale sin ella.

## Prueba de red

Opciones → **Prueba de red**: nueve idas y vueltas al servidor (la mediana es la respuesta y su variación la
estabilidad) y unos 3 s de descarga. Muestra cada medida con lo que significa y un veredicto, y manda el resultado al
panel (Equipos de TV → informe de red).

## Pendiente

- Modo *device owner* para las cajas del operador.
- Probar en una caja la actualización desde el nodo (hecha en 0.7.0, ver `docs/nodo-tv-guia.md`).
- Probar en cajas reales: decodificación por hardware, *tunneled playback* y multicast por Ethernet.

## Licencias

AndroidX, Jetpack Compose y Media3: Apache 2.0. ZXing (QR): Apache 2.0. Bouncy Castle (Ed25519): MIT. Sin código GPL.
