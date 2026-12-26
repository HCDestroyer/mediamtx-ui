# Retransmisión: guía para el operador

Lleva un canal del servidor a varias plataformas a la vez (YouTube, Facebook, Twitch, Instagram, TikTok, Kick, X,
LinkedIn, Trovo) o a cualquier servidor RTMP, RTMPS o SRT. Cada destino se enciende, se apaga y se recupera sin afectar a
los demás. Está en las ediciones Full, TV y Site, en el grupo **Retransmisión** del menú, con cuatro páginas:

- **En vivo**: tus transmisiones. **Sala de control** abre una, con su imagen, destinos, título, respaldo y gráficas.
- **Recibir**: señales que llegan de fuera por varias conexiones a la vez (abajo).
- **Destinos**: las cuentas conectadas y los destinos guardados. Se crean una vez y sirven para todas las transmisiones.
- **Estadísticas**: horas, datos enviados, espectadores y reconexiones, por día, por plataforma y por transmisión.

Hace falta el permiso de operador; quien solo mira no ve el grupo. Las claves y los permisos de las cuentas no se vuelven a
mostrar después de guardarlos.

## La primera transmisión

1. **Destinos → Agregar destino**. Elige la plataforma y pega la clave de transmisión que te da. Para YouTube y Facebook es
   mejor **Con la cuenta** (abajo).
2. **En vivo → Nueva transmisión**. Elige el canal y pulsa **Revisar el canal**: dice si sale tal cual o si hay que convertirlo.
3. En **Destinos** marca a dónde va, y guarda.
4. Pulsa **Transmitir**. La sala de control avisa si algo no está bien: la tasa es más de lo que admite una plataforma, faltan
   cuadros clave, no hay sonido o el servidor no alcanza a convertir.

En **Horario** puedes poner días y horas para que se encienda y se apague sola.

## YouTube y Facebook con la cuenta

Con la cuenta conectada, Nodo abre el video en vivo, le pone título y descripción, muestra los espectadores y lo cierra al
terminar. El título y la descripción se pueden cambiar mientras está en vivo, y cada destino puede llevar un título propio.
En los destinos con clave, el título se escribe en la plataforma.

Un administrador prepara antes una aplicación propia, una sola vez, en **Destinos → Configurar aplicaciones**.

**YouTube**

1. En [Google Cloud](https://console.cloud.google.com/) crea un proyecto y activa **YouTube Data API v3**.
2. En la pantalla de consentimiento agrega tu correo como usuario de prueba, o publica la aplicación. En modo de prueba
   Google hace vencer el permiso a los 7 días y hay que conectar la cuenta otra vez.
3. Crea una credencial OAuth de tipo **TVs and Limited Input devices** y copia su ID y su secreto en Nodo.
4. El canal de YouTube tiene que tener activadas las transmisiones en vivo.

**Facebook**

1. En [Meta for Developers](https://developers.facebook.com/) crea una aplicación con **Facebook Login** y activa
   **Login from Devices**.
2. Copia en Nodo el identificador de la aplicación y el **token de cliente** (Configuración → Avanzada).
3. Las páginas que administras funcionan sin la revisión de Meta. Facebook pide una cuenta de 60 días o más y una página con
   100 seguidores o más.

Después, **Conectar YouTube** o **Conectar Facebook** muestra un código. Se escribe en la página de la plataforma, desde
cualquier teléfono o computadora: la contraseña nunca pasa por Nodo.

## Publicación cruzada en Facebook

En un destino de Facebook con cuenta, **Publicación cruzada** muestra el mismo video en vivo también en otras páginas, sin
enviarlo otra vez. Las páginas aparecen cuando las dos tienen aceptada la publicación cruzada entre ellas, en los ajustes de
Facebook. La sala de control dice en qué páginas quedó, porque Facebook no avisa cuando una lo rechaza.

## Una calidad distinta para cada plataforma

En **Calidad** se elige la de la transmisión, y cada destino puede llevar la suya. Ejemplo con un canal en UHD:

- la transmisión en **2160p**, para YouTube y Facebook;
- el destino de tu canal, en **720p**.

También se cambia en la sala de control, junto a cada destino. Los destinos que no cambian siguen sin cortes. Cada calidad
distinta se convierte aparte y gasta procesador; convertir UHD pide una tarjeta de video. «Automático» baja a 1080p lo que
tenga que convertir: para mantener UHD elige 2160p.

## Respaldo: que las salidas no caigan

Si el canal se corta, entra lo que hayas elegido, en este orden:

1. **Canal de respaldo**: otro canal o una ruta del servidor. Se mantiene abierto para entrar en segundos.
2. **Cartel, imagen o video**: se repite hasta que haya señal.

Cuando el canal vuelve y lleva unos segundos estable, regresa solo.

- Con **Convertir**, las plataformas siguen conectadas durante el cambio.
- Con **Sin convertir** (o «Automático» cuando no convierte) el video de respaldo es otro, y las plataformas reconectan unos
  segundos.
- El corte se nota a los 3 segundos sin imagen. Mientras entra el respaldo, la imagen queda quieta unos segundos.
- Un canal que tiene su propia pantalla de espera no se da por cortado: lo que sale es esa pantalla.

## Lo que conviene saber

- Facebook limita cada video en vivo a 8 horas. Nodo abre uno nuevo poco antes, así que la dirección del video cambia.
- Si terminas el video desde la plataforma, Nodo lo vuelve a abrir. Para terminarlo, apágalo en Nodo.
- YouTube cuenta un uso diario por aplicación. Si se acaba, la sala de control lo dice y se recupera al día siguiente.
- Una copia de la configuración con secretos incluye las claves y los permisos de las cuentas: guárdala con cuidado. Al
  restaurarla, las transmisiones quedan apagadas.
- Transmite solo lo que tengas derecho a mostrar: las plataformas cortan o bloquean las cuentas que emiten contenido ajeno.

## Recibir por varios enlaces a la vez

Una unidad móvil puede transmitir por Wi‑Fi, datos móviles y satélite al mismo tiempo. La app o el codificador reparte los
paquetes entre los enlaces, y Nodo los junta, los ordena y pide de nuevo lo que falte. Si un enlace se cae, la señal sigue
por los otros; cuando vuelve, se usa otra vez.

1. **Recibir → Nueva recepción**. Ponle nombre y deja el puerto que propone. La clave y el identificador se crean solos.
2. Abre ese puerto **UDP** en el firewall del servidor y, si está detrás de un router, redirígelo.
3. **Cómo transmitir** muestra la dirección y su código QR. Pon ahí la dirección pública del servidor.
4. En el emisor, usa una app o un codificador que envíe **SRTLA**, pon esa dirección y activa los enlaces que tengas.

La tarjeta muestra cuánto trae cada enlace, qué parte de la señal lleva y si quedó sin enviar. **Perdido** cuenta los
paquetes que no llegaron a tiempo: si pasa de cero con frecuencia, sube el tiempo para juntar los enlaces.

| Enlaces | Tiempo |
|---|---|
| Wi‑Fi, datos móviles, satélite de órbita baja | 2 s |
| Satélite geoestacionario, o señal muy mala | 4 s o más |

Lo recibido es un canal como los demás. Para llevarlo a plataformas, créale una transmisión en **En vivo** y elígelo como
canal. También puede ser una entrada de un canal que ya existe: en su editor, agrega una entrada de tipo **SRTLA, varios
enlaces a la vez**.

Un enlace SRT normal no se puede repartir: el emisor tiene que hablar SRTLA. Cada recepción admite un emisor a la vez, con
hasta 16 enlaces. Los enlaces suman capacidad solo si salen por conexiones distintas; dos teléfonos en el mismo Wi‑Fi no.
