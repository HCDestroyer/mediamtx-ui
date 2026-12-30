# Retransmisión: guía para el operador

Lleva un canal del servidor a varias plataformas a la vez (YouTube, Facebook, Twitch, Instagram, TikTok, Kick, X,
LinkedIn, Trovo) o a cualquier servidor RTMP, RTMPS o SRT. Cada destino se enciende, se apaga y se recupera sin afectar a
los demás. Está en las ediciones Full, TV y Site, en el grupo **Retransmisión** del menú, con cuatro páginas:

- **En vivo**: tus transmisiones. **Sala de control** abre una, con su imagen, destinos, título, respaldo y gráficas.
- **Recibir**: señales que llegan de fuera, por varias conexiones a la vez o por una sola (abajo).
- **Destinos**: las cuentas conectadas y los destinos guardados. Se crean una vez y sirven para todas las transmisiones.
- **Estadísticas**: horas, datos enviados, espectadores y reconexiones, por día, por plataforma y por transmisión.

Hace falta el permiso de operador; quien solo mira no ve el grupo. Cada persona ve solo sus cuentas, sus destinos y sus
transmisiones ([Quién ve qué](#quién-ve-qué)). Las claves y los permisos de las cuentas no se vuelven a
mostrar después de guardarlos.

## Quién ve qué

- Una cuenta de YouTube o Facebook es de quien la conectó, y un destino de quien lo creó. Nadie más los ve ni los usa.
- **Destinos → Compartir** deja que otra persona del panel transmita en un destino. No ve la clave ni la dirección, y no lo
  puede cambiar ni compartir. La cuenta no se comparte: se comparte el destino.
- Al quitar a alguien, lo que esté enviando a ese destino se corta en ese momento.
- Una transmisión la maneja quien la creó, y también quien pueda usar todos sus destinos.
- Un administrador ve en **De otras personas** el nombre y el dueño de lo que hay. Puede terminarlo o quitarlo, pero no
  transmitir ahí ni ver cómo está conectado. El archivo de configuración que exporta no lleva las claves de otras personas.
- Al eliminar un usuario se eliminan también sus cuentas, destinos y transmisiones.
- Lo que ya existía antes de esta separación queda a nombre del administrador más antiguo, que lo comparte con quien haga falta.

El dueño del servidor sigue teniendo la última palabra: puede cambiar la contraseña de una persona o leer el disco. Para una
separación total, cada cliente necesita su propio servidor.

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

1. En [Meta for Developers](https://developers.facebook.com/) crea una aplicación con el caso de uso
   **Administrar todo en tu página**. El de solo inicio de sesión no sirve: no da permiso para publicar. En la configuración
   del inicio de sesión con Facebook activa **Login from Devices**.
2. Copia en Nodo el identificador de la aplicación y el **token de cliente** (Configuración → Avanzada).
3. Sin la revisión de Meta funciona para quien tenga un rol en la aplicación (administrador, desarrollador o probador). Para
   que otras personas conecten sus páginas, Meta debe aprobar antes `pages_show_list`, `pages_read_engagement` y
   `pages_manage_posts`.
4. Facebook pide una cuenta de 60 días o más y una página con 100 seguidores o más.

Después, **Conectar YouTube** o **Conectar Facebook** muestra un código. Se escribe en la página de la plataforma, desde
cualquier teléfono o computadora: la contraseña nunca pasa por Nodo.

## Publicación cruzada en Facebook

Pide tres permisos más, que Meta también revisa, así que viene apagada. Un administrador la activa en **Destinos → Configurar
aplicaciones** y las páginas se conectan otra vez.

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
- Hacia un destino SRT, un corte de red de medio segundo no se nota: lo perdido se vuelve a enviar. Con un corte más largo
  el destino se desconecta y vuelve solo unos segundos después de que regrese la red.
- El corte se nota a los 3 segundos sin imagen. Mientras entra el respaldo, la imagen queda quieta unos segundos.
- Un canal que tiene su propia pantalla de espera no se da por cortado: lo que sale es esa pantalla.

## Lo que conviene saber

- Facebook limita cada video en vivo a 8 horas. Nodo abre uno nuevo poco antes, así que la dirección del video cambia.
- Si terminas el video desde la plataforma, Nodo lo vuelve a abrir. Para terminarlo, apágalo en Nodo.
- YouTube cuenta un uso diario por aplicación. Si se acaba, la sala de control lo dice y se recupera al día siguiente.
- Una copia de la configuración con secretos incluye las claves y los permisos de las cuentas: guárdala con cuidado. Al
  restaurarla, las transmisiones quedan apagadas.
- Transmite solo lo que tengas derecho a mostrar: las plataformas cortan o bloquean las cuentas que emiten contenido ajeno.

## Recibir una señal

En **Recibir → Nueva recepción** eliges cómo llega:

| Cómo llega | Para qué sirve |
|---|---|
| **Varios enlaces** | Suma Wi‑Fi, cable, datos móviles y satélite. Si uno se cae, siguen los otros. |
| **Un enlace, SRT** | Programas de computadora con una sola conexión. Va cifrado y recupera lo que se pierde. |
| **Un enlace, RTMP** | Apps de teléfono y equipos que solo tienen RTMP. Va sin cifrar y aguanta peor una mala conexión. |

1. Ponle nombre y deja el puerto que propone. Las claves se crean solas.
2. Abre ese puerto en el firewall del servidor (**UDP**; en RTMP, **TCP**) y, si está detrás de un router, redirígelo. Las
   recepciones RTMP comparten el mismo puerto; las demás usan uno cada una.
3. **Cómo transmitir** muestra los pasos y los datos para tu programa. Pon ahí la dirección pública del servidor.

| Programa | Un enlace | Varios enlaces |
|---|---|---|
| OBS, OBS Rust | SRT o RTMP | con Nodo Enlace |
| vMix | SRT o RTMP | con Nodo Enlace |
| PRISM Live | computadora: SRT o RTMP; teléfono: RTMP | en computadora, con Nodo Enlace |
| CameraFi Live | RTMP | no |
| App o codificador con SRTLA | — | directo |

Lo recibido es un canal como los demás. Para llevarlo a plataformas, créale una transmisión en **En vivo** y elígelo como
canal. También puede ser una entrada de un canal que ya existe: en su editor, agrega una entrada de tipo **SRTLA**, **SRT**
o **RTMP** que espera al emisor.

Cada recepción admite un emisor a la vez. Quien tenga la dirección puede transmitir a ese canal: no la publiques.

### Varios enlaces a la vez

El emisor reparte los paquetes entre los enlaces, y Nodo los junta, los ordena y pide de nuevo lo que falte. La tarjeta
muestra cuánto trae cada enlace, qué parte de la señal lleva y si quedó sin enviar. **Perdido** cuenta los paquetes que no
llegaron a tiempo: si pasa de cero con frecuencia, sube el tiempo para juntar los enlaces.

| Enlaces | Tiempo |
|---|---|
| Wi‑Fi, datos móviles, satélite de órbita baja | 2 s |
| Satélite geoestacionario, o señal muy mala | 4 s o más |

Un enlace SRT normal no se puede repartir: el emisor tiene que hablar SRTLA. Admite hasta 16 enlaces, que suman capacidad
solo si salen por conexiones distintas; dos teléfonos en el mismo Wi‑Fi no.

### Licencia para varios enlaces

Sin licencia, cada señal entra por un solo enlace. Si ese enlace se cae, el emisor puede seguir por otro, con un corte de unos segundos. Con licencia, la señal usa todos a la vez y no se corta.

La clave se escribe en **Licencias → Recibir por varias conexiones**. La licencia dice cuántas señales pueden usar varios enlaces al mismo tiempo. Si vence, no se corta nada de lo que está al aire: solo las señales nuevas entran por un enlace.

## Nodo Estudio: el programa se maneja desde otra computadora

Todo lo de una transmisión se maneja desde Nodo Estudio, sin entrar al panel. En **Destino y ajustes**, elige **Varios a la vez, con un servidor Nodo**. Hay dos formas de conectarlo:

- **Con tu usuario.** Escribe la dirección del panel, tu usuario y tu contraseña (y el código del teléfono, si lo usas). El estudio ve todas tus transmisiones, tus destinos guardados y los canales que esperan una señal. La contraseña no se guarda en la computadora.
- **Con un enlace.** Es para otra persona: maneja solo esa transmisión. En el panel, abre la transmisión y, en la tarjeta **Nodo Estudio**, pulsa **Conectar un estudio** y copia el enlace. Sirve una sola vez y vence a los 10 minutos.

El canal de la transmisión debe ser uno de **Recibir**: así el estudio pone solo la dirección a donde envía.

Desde el estudio se puede:

- Agregar, cambiar y quitar destinos: YouTube, Facebook, Twitch u otro servidor, con su clave.
- Encender y apagar cada destino, y ver su estado y cuántos miran.
- Cambiar el título, la descripción y quién puede verlo. Cada cuenta conectada puede llevar su propio título.
- Elegir la calidad de todos, o una distinta para un destino.
- Elegir qué se ve sin señal: nada, un cartel con texto o una imagen.
- Encender los destinos antes de salir al aire, para que la gente ya vea la espera.
- Salir al aire: abre los destinos encendidos, y al terminar los cierra.
- Si entraste con tu usuario: pasar de una transmisión a otra, cambiarle el nombre y crear una nueva.

El estudio nunca muestra las claves guardadas. Las cuentas de YouTube y Facebook se conectan en el panel, y los videos de espera se suben allí. Para quitarle el permiso a un estudio, usa el botón junto a su nombre: lo que está en vivo sigue igual. Si a una persona se le quita el acceso al panel, su estudio también deja de poder cambiar nada.

## Nodo Enlace: transmitir por varias conexiones desde una computadora

Los programas de transmisión envían por una sola conexión. Nodo Enlace se abre junto a ellos en la misma computadora, recibe
su señal y la reparte entre todas las redes que haya: cable, Wi‑Fi, un módem o un teléfono por USB, una antena satelital.

1. En el panel crea una recepción de **Varios enlaces** y copia la dirección de **Cómo transmitir**.
2. Abre Nodo Enlace, pégala en **Destino** y pulsa **Conectar**.
3. En **Tu programa** elige con qué transmites:
   - **OBS**: activa en OBS **Herramientas → Ajustes del servidor WebSocket** y pulsa en Nodo Enlace **Buscar OBS en este
     equipo**. Luego, **Configurar OBS para usar Enlace**. Desde ahí también se inicia y se detiene la transmisión. Sirve
     igual con OBS Rust. Si OBS está en otra computadora, escribe su dirección y su contraseña a mano.
   - **vMix y otros**: copia los datos que muestra.
4. En **Calidad** pulsa **Medir conexiones**. Tarda 7 segundos y conviene repetirlo en cada lugar nuevo.
5. Transmite. Cada conexión muestra cuánto lleva.

| Uso de una conexión | Qué hace |
|---|---|
| **Usar** | Lleva lo que aguanta |
| **Reserva** | Solo entra cuando las demás no alcanzan. Para datos móviles con límite |
| **No usar** | Queda fuera |

### Calidad

Nodo Enlace mira la tarjeta de video y el procesador del equipo y lo que dan las conexiones, y elige con eso el tamaño, los
cuadros por segundo y los Mbps. Un equipo sencillo transmite a 480p o 720p sin perder cuadros; uno con buena tarjeta llega a
4K si las conexiones lo permiten. La tarjeta **Calidad** dice qué pone el límite.

| Qué prefieres | Para qué |
|---|---|
| **Automática** | Buena imagen, hasta 1080p |
| **Más movimiento** | Deportes: 50 o 60 cuadros antes que tamaño |
| **Máxima** | Todo lo que den el equipo y las conexiones, hasta 4K |
| **Ahorrar datos** | Hasta 720p, con poco consumo |

- **Ajustar mientras transmites** (encendido): si las conexiones dejan de alcanzar, OBS baja los Mbps sin cortar la señal.
  Cuando se recuperan sube por pasos: alrededor de un minuto si volvió una conexión, y unos dos si solo mejoró la que había.
- **Usar H.265** da la misma imagen con un tercio menos de datos. Úsalo solo si quien recibe lo admite: casi todas las
  plataformas piden H.264.
- Si el equipo pierde cuadros aparece un aviso con **Usar una más ligera**. Al cambiar el tamaño, la transmisión se corta
  uno o dos segundos y sigue sola.
- Medir gasta hasta 50 MB por conexión. Las de reserva no se tocan.

En OBS se crea un perfil llamado **Nodo Enlace**, con el audio y los atajos del tuyo. Tu perfil y tus escenas quedan como
están; **Volver a mi perfil** lo pone otra vez. También aparece un perfil **Nodo Enlace (ajuste)**: se usa para cambiar los
Mbps sin cortar.

### Lo que conviene saber de Nodo Enlace

En **Opciones**, **Enviar todo por todas las conexiones** manda la señal completa por cada una: no se nota si se cae alguna,
pero no se suma la velocidad. **Recibir también de otros equipos de la red** deja que una cámara o un teléfono envíe su SRT a
la computadora.

- Las conexiones aparecen y desaparecen solas al conectarlas. Una que se corta deja de usarse en menos de un segundo y
  vuelve cuando responde.
- Con vMix y otros programas la calidad la pones tú: la suma de las conexiones tiene que pasar de la tasa del video, con un
  tercio de margen. Si no alcanzan, Nodo Enlace avisa.
- Dos redes que salen por el mismo proveedor o el mismo router no suman.
- En un equipo Linux sin pantalla: `nodo-enlace-linux-amd64 run -to "srtla://…"`. `networks` lista las redes que ve.

## Enviar desde el servidor por varias conexiones

Un servidor Nodo con dos o más salidas a internet también puede repartir lo que envía a otro servidor Nodo. En el canal,
agrega una salida de tipo **SRTLA** con la dirección de la recepción del otro servidor. Usa todas las salidas; para
elegirlas, añade sus nombres a la dirección: `&links=eth0,wan2`.
