# Nodo TV: guía para el operador

Cómo se usa lo que el panel de Nodo ofrece para las TV de los abonados: modo niños, mensajes, calidad de las TV, Nodo TV
web y la app Android. Para compilar e instalar cada app están sus propias guías:
[app Android](../apps/android/README.md) y [lanzadores de LG y Samsung](../tv-apps/README.md). El avance de cada punto
está en el [tablero](../.claude/plan/tablero-iptv.md).

Todo esto es del módulo `iptv` (ediciones Full y TV), publicado desde la versión v0.7.0; cada sección dice desde
cuándo está lo más reciente.

## Dónde está cada cosa en el panel

| Menú | Pestañas | Quién lo ve |
|---|---|---|
| Abonados | Abonados (con la ficha de cada uno), En línea, Cobros, Migrar | Operador y Atención |
| Equipos de TV | Equipos, **Calidad**, **Mensajes** | Operador; Atención y Técnico ven Equipos y Calidad |
| Canales y paquetes | Canales, **Audiencia**, Categorías, Bouquets, Paquetes, **Radios**, Logos, Ajustes | Operador |

**Roles del panel** (Usuarios, solo el administrador los asigna):
- **Atención**, para quien cobra o atiende: abonados, cobros, equipos de TV y quién está viendo. No ve la parte técnica.
- **Técnico**, para quien instala y revisa en la calle: activa TVs, las preasigna por MAC, las configura (entrega,
  canal de arranque, modo niños), mira su calidad, y ve Servicios, Rutas y Multicast sin poder cambiarlos. Puede
  buscar al abonado para asignarle la TV, pero no ve cobros, no cambia datos ni contraseñas de abonados y no maneja
  los mensajes. Lo que hace queda en el historial con su nombre.

**La ficha del abonado** se abre tocando su nombre en Abonados. Reúne sus datos, lo que está viendo ahora, sus equipos
de TV con su informe de red, sus cobros, **los mensajes que le tocan ahora** y las acciones (cobrar, editar,
contraseña, M3U, vincular con Argos, eliminar).

## Nombre del Nodo y del servidor (v0.9.1)

- **Ajustes → General → Nombre de este Nodo**: el administrador le pone nombre al Nodo (por ejemplo «Hotel Centro»,
  hasta 60 caracteres). Todos los que abren ese Nodo lo ven en el selector de servidores, en la página Servidores
  (desde la versión siguiente a v0.9.1) y en la pestaña del navegador («Hotel Centro · Nodo»); así dos pestañas de dos Nodos no se confunden. Cada cambio queda
  en el historial y el nombre viaja en el respaldo completo del Nodo (Ajustes → Agente): al restaurarlo vuelve; al
  combinar un archivo sin nombre, el Nodo conserva el suyo.
- **Canales y paquetes → Ajustes → Servidor de abonados → Nombre que ven los reproductores**: el nombre que reciben
  TiviMate, Smarters y las apps de Nodo, y el que antecede a los avisos al celular. Desde la versión siguiente a
  v0.9.1, **vacío usa el nombre del Nodo** (el campo lo muestra en gris); escribe otro solo si los abonados deben ver una marca distinta (por ejemplo «Utz Go»).

## Logos en blanco y negro (v0.9.1)

En **Canales y paquetes → Ajustes → Servidor de abonados**, el interruptor **Logos en blanco y negro** hace que Nodo
convierta los logos de la galería a escala de grises y los entregue así a todos: apps de Nodo, TiviMate, Smarters,
listas M3U y la guía XMLTV. Sirve para que una grilla con logos de mil colores se vea como un solo juego.

- La galería guarda los **originales**: al apagarlo vuelven los colores, sin volver a subir nada.
- Solo se convierten los logos subidos a la galería. Un logo que es un enlace a otro sitio llega con su color a los
  reproductores de terceros; en las apps de Nodo (web y Android) también se ve gris porque la app lo pinta así.
  Para que salga gris en todas partes, tráelo a la galería.
- Los reproductores guardan los logos un tiempo: tras cambiar el interruptor, puede hacer falta refrescar la lista en
  TiviMate o Smarters.

## Detrás de un proxy

Si los abonados entran por un proxy inverso en otro equipo (Nginx Proxy Manager), anota su dirección en **IPTV →
Ajustes → Proxies de confianza**. Sin eso, Nodo ve a todos los abonados con la dirección del proxy, y los errores de
contraseña de uno frenan a los demás. Un proxy en el mismo equipo no hace falta anotarlo. No pongas redes de abonados.

## Revendedores

Un revendedor vende líneas por ti con créditos que le cargas, y en el panel solo ve las suyas.

1. **Revendedores** (en el menú, debajo de Abonados) → **Agregar revendedor**: usuario y contraseña con los que entra
   al panel (la cuenta se crea ahí mismo; si ya tiene una con el rol **Revendedor**, deja la contraseña vacía), qué
   paquetes puede vender y cuántos créditos cuesta cada mes, un máximo de líneas (0 es sin límite) y, al editarlo, si
   está pausado.
2. **Sin vencimiento**: en cada paquete puedes poner un precio único en créditos por una línea que no vence. Si lo dejas
   vacío, el revendedor no ve esa opción para ese paquete.
3. **Cargar créditos** cuando te pague (un número negativo corrige). Cada carga, venta y renovación queda en
   **Movimientos**. Arriba de la lista ves los créditos sin usar, las líneas de los revendedores y los créditos usados
   en el mes. Si no configuraste **Direcciones públicas para abonados** (IPTV → Ajustes), un aviso lo recuerda: sin
   ellas, el mensaje para el cliente lleva la dirección desde la que el revendedor abrió el panel.

El revendedor entra al panel con su cuenta y ve **Mis líneas**: sus créditos (con **Ver movimientos**), **Vender línea**
(usuario, contraseña con **Generar**, paquete y duración), **Renovar** (también puede pasar la línea a otro de sus
paquetes, que se cobra a su precio), **Editar datos** (nombre, contacto, nota), **Pausar**, **Cambiar contraseña**,
**Datos de conexión** (servidor, usuario y lista M3U para la app del cliente) y **Eliminar** (los créditos no se
devuelven). La duración es 1, 3, 6 o 12 meses, **Otro** (de 1 a 36 meses), **Hasta una fecha** (se cobra cada mes
empezado) o **Sin vencimiento** si le pusiste precio a ese paquete; una línea sin vencimiento no se renueva. No ve canales, otros
abonados, equipos de otras líneas ni nada técnico. Si lo quitas, sus líneas siguen funcionando y pasan a ser tuyas.
Al vender (o abrir una prueba) el panel le muestra el **mensaje para el cliente**, listo para mandar por WhatsApp:
servidor, usuario, contraseña, vencimiento y qué app usar, con **Copiar mensaje** y **Enviar por WhatsApp**. Es
la única vez que se ve la contraseña; después, **Datos de conexión** trae el mismo mensaje sin ella.
Sobre su lista, los botones **Todas**, **Vencen en 7 días**, **Vencidas** y **Pruebas** (con cuántas hay en cada una)
le muestran a quién cobrarle la renovación; las que vencen salen ordenadas de la más próxima a la más lejana. **Exportar**
baja a una planilla (CSV para Excel o LibreOffice) las líneas que tiene en pantalla, con la vista y la búsqueda
aplicadas: usuario, nombre, contacto, paquete, vencimiento, estado, si es prueba, nota y última conexión.
**Editar** (en el menú de cada línea, desde la versión siguiente a v0.19.0): el revendedor cambia el usuario, la contraseña
o los dos, además del nombre, el contacto y la nota. La contraseña vacía se queda como está. Al cambiar los datos para
entrar, los equipos y las listas del cliente dejan de entrar hasta que se pongan los nuevos, y sale el mensaje listo para
mandárselos.

**Pantallas** (en el menú de cada línea, desde la versión siguiente a v0.11.1): el revendedor activa el TV del
cliente sin que el cliente escriba usuario ni contraseña. El TV con Nodo Play (Android, LG, Samsung o Windows) muestra
un código al encenderse; el revendedor lo escribe (con o sin guion, en mayúsculas o minúsculas), le pone un nombre si
quiere (Sala, Cuarto) y el TV entra solo con esa línea. La ventana lista los equipos de la línea con su tipo y cuándo se
conectaron, y **Quitar** libera uno: deja de ver y vuelve a mostrar un código. Respeta el máximo de equipos del paquete
y solo encuentra TVs que están esperando; varios códigos equivocados seguidos lo hacen esperar un momento.

Al renovar con un paquete más caro se cobra también la diferencia de cada mes que la línea ya tenía pagado; la pantalla
lo dice antes de confirmar. Una línea que cortó o dio de baja el operador, solo él la vuelve a activar, y un revendedor
desactivado no puede cambiar nada.

**Líneas de prueba** (desde la versión siguiente a v0.9.1): en el revendedor, **Líneas de prueba por día** dice cuántas
líneas gratis de 24 horas puede abrir en cualquier periodo de 24 horas (0 = ninguna). El revendedor ve el botón
**Línea de prueba · quedan/total** junto a **Vender línea**: pide usuario, contraseña y paquete (uno de los que vende), no
descuenta créditos y la línea sale con la etiqueta «Prueba». Cuenta en su máximo de líneas. Si el cliente se queda, el
revendedor la **Renueva** y ahí se cobra como una venta. Si nadie la renueva, Nodo la quita sola 3 días después de
vencer, para que las pruebas muertas no llenen su cupo de líneas. Cada prueba, y cada prueba quitada, queda en sus
Movimientos; en **Abonados** el operador las ve con la etiqueta «Prueba».

**Pasar una línea a un revendedor** (desde la versión siguiente a v0.9.1): en **Abonados**, el botón **⋯** de la línea →
**Pasar a un revendedor**, y elige quién la tiene, o **El operador** para devolverla. La línea pasa tal cual, con su
paquete y su vencimiento; no se cobran ni devuelven créditos, y el traspaso queda en los **Movimientos** del revendedor
que la recibe y del que la pierde. Un revendedor pausado o que ya tiene todas sus líneas no puede recibirla, y una línea
vinculada a Argos sigue siendo del operador. En la lista, las líneas de un revendedor llevan la etiqueta «de usuario». El
filtro **Dueño**, junto a Estado, muestra solo las líneas propias, solo las de revendedores o las de uno en particular
(aparece cuando hay revendedores y quien mira puede verlos).

## Modo niños

**Qué hace el operador**
- Lo enciende por equipo: Equipos de TV → editar → Modo niños.
  En Nodo TV para LG y Samsung el cambio llega solo en un minuto, sin reiniciar la TV; lo mismo un aviso de pago.
- Marca en Canales y paquetes → Categorías cuáles son «Para niños». Esos canales salen de inicio; si no marca ninguna,
  salen todos.
- Si una familia olvida su PIN: apagar y volver a encender el modo niños de ese equipo lo borra. Si fue la familia la
  que dejó la TV en modo niños, encenderlo y apagarlo en el panel borra el PIN y también quita el de la familia.

**Qué decide la familia en su TV** (se guarda en ese equipo, el operador no lo ve ni lo cambia)
- **Dejar en modo niños** (app Android, Opciones): la TV queda en modo niños aunque el operador no lo haya encendido,
  y vuelve a él cada vez que se enciende. Pide elegir el PIN si todavía no hay. Salir con el PIN vale hasta el próximo
  encendido; **Quitar el modo niños** (en Opciones, fuera del modo niños) lo saca para siempre.
- **Canales para niños:** quita o agrega canales a los del operador, o vuelve a los del operador.
- **PIN de la familia:** cuatro números, elegidos la primera vez que un adulto mantiene Atrás 3 segundos. Se pide
  para salir del modo niños, para seguir después de la hora de dormir y para dar más tiempo.
- **Hora de dormir:** de 19:00 a 22:00. Desde esa hora hasta las 6:00 sale «Hora de dormir»; con el PIN se sigue hasta
  la mañana.
- **Tiempo de pantalla:** de 30 minutos a 4 horas al día. Solo cuenta mientras se ve un canal en modo niños; las fichas
  muestran «Te quedan…» y al llegar al límite sale «Se acabó el tiempo de hoy». Con el PIN, media hora más.

**Fichas con foto y programa de ahora**
- Cada ficha muestra lo que el canal está dando, renovado cada minuto y medio, y el programa de la guía con su avance.
- Nodo corta un fotograma clave de cada canal infantil con su propia librería de transport stream, sin decodificar
  video, y solo mientras alguna TV en modo niños está encendida. La app Android lo decodifica con el decodificador del
  equipo.
- **FFmpeg es solo el respaldo:** si el servidor lo tiene, la misma imagen sale también en JPEG, que es lo que usa
  Nodo TV web (los TV LG y Samsung no decodifican un fotograma suelto). Sin FFmpeg, la ficha web muestra el logo y el
  programa de ahora.

## Emisoras propias en este servidor

La edición TV trae **Nodo Radio** apagada. Se enciende en **Administración → Radio**, y desde ahí el mismo servidor
recibe las cabinas y sirve las emisoras: ver [la guía de radio](nodo-radio-guia.md#en-el-mismo-servidor-que-nodo-tv).
Para que las TV las oigan, agrégalas en **Radios**, como se explica abajo.

## Radio en Nodo Play

Canales y paquetes → **Radios** → Agregar emisora. Las emisoras salen en la sección **Radio** de Nodo TV web (LG,
Samsung, Windows y navegador) y de la app Android (desde la próxima versión de la app).

**Cada emisora** lleva nombre, la dirección de su transmisión (Icecast, SHOUTcast, Nodo Radio, HTTP, la .pls/.m3u
que da su web o una HLS .m3u8), un género opcional, el logo (de la galería o una dirección), quién la escucha (todos los
abonados, o solo los de algunos paquetes), «Para niños», «Visible en las TV» y el orden.

**¿No aparece en la app?** Si la línea del abonado no tiene paquete (solo bouquets sueltos), ve la emisora solo con «Todos
los abonados» encendido. La app necesita la versión 0.14.0 o posterior en Android, y vuelve a pedir la lista cada 10
minutos o al abrirla. Las emisoras propias (Nodo Radio) también se agregan aquí, con su dirección de «Cómo conectar».

**Probar** abre la emisora desde el Nodo un momento y dice qué encontró: el formato y la calidad («Se escucha: MP3
64 kbit/s»), si es HLS, si manda el título de lo que suena, o por qué no se puede usar.

**Emisoras HLS:** el Nodo sigue la lista en vivo y entrega el audio a la TV como una sola transmisión (AAC o MP3), así
que se oyen en todas las TV igual que una de Icecast. Sirven las de audio AAC o MP3, en segmentos de audio o MPEG-TS;
de una lista con varias calidades toma la mejor hasta 320 kbit/s. No sirven las cifradas ni las de segmentos fMP4:
Probar lo dice.

**Lo que suena ahora:** si la emisora manda el título de la canción (Icecast, SHOUTcast y Nodo Radio lo hacen), la TV
lo muestra debajo del nombre y lo cambia cuando cambia la canción.

**Archivo del catálogo:** las emisoras viajan en el archivo del catálogo (Canales y paquetes → Exportar/Importar), con
sus paquetes por nombre. Al importar, una emisora con la misma dirección o el mismo nombre se actualiza; «Reemplazar»
quita las que no están en el archivo. Una emisora cuyos paquetes no existen en este Nodo se deja fuera (si no, la
oirían todos), y un archivo de un Nodo anterior a las radios no las toca.

**Cómo llega a la TV:** la TV escucha por el Nodo con un permiso del equipo que vence solo; nunca ve la dirección de
la emisora. Una TV sin habilitar, un abonado en corte o una emisora de otro paquete no se oyen. Si la emisora se cae,
la TV lo dice y lo reintenta sola.

**En la TV:** Opciones → Radio (en Android, la primera fila de Opciones), Ajustes → Radio, o el botón Radio de la
barra con el ratón. ▲ ▼ elige, OK escucha,
CH+ CH− pasa a la siguiente, Atrás vuelve al canal. Mientras suena la radio la imagen descansa. En modo niños hay un
botón **Radio** arriba de los mosaicos y solo salen las emisoras marcadas «Para niños». La TV recuerda la última
emisora. Al salir de la app en una TV o caja, la radio se detiene.

**En el teléfono (Nodo Play Android):** botón **Radio** en la barra, junto a Opciones (en modo niños, si hay
emisoras «Para niños»). La radio sigue sonando con la pantalla apagada o con otra app abierta: una notificación
muestra la emisora y la canción y tiene pausa y reproducir, igual que la pantalla bloqueada, los auriculares y el
auto. Al desconectar los auriculares se pausa. Quitar la app de las recientes la detiene.

## Mensajes en las TV

Equipos de TV → **Mensajes** → Nuevo mensaje.

**Tipos**
| Tipo | Cómo se ve |
|---|---|
| Evento en vivo | Tarjeta «Hoy 20:00 · en vivo» con el canal. Antes de empezar ofrece «Recordarme»; ya empezado, «Ver ahora» lleva al canal. A quien pidió el recordatorio se le avisa cuando empieza. |
| Banner | Una línea abajo que se oculta sola a los 10 segundos. |
| Recordatorio | Una tarjeta en el centro que se cierra con OK: mantenimiento, avisos, pagos. |
| Anuncio al encender | Pantalla completa una sola vez, al encender; se salta con OK. |

**A quién:** todos, un paquete, una zona, por estado (al día, morosos, cortados) o un abonado (por su usuario).

**Imagen (opcional):** un JPEG, PNG o WebP de hasta 8 MB, mejor horizontal (16:9): el afiche del partido, una
promoción, una foto para el anuncio al encender. Sale arriba en el recordatorio y el evento, y centrada en el anuncio;
el banner es solo texto. Se elige en el mismo formulario del mensaje y se puede cambiar o quitar al editarlo.

- **Nodo la achica al subirla:** a lo más 1280 px de ancho y unos 300 KB (JPEG). Una imagen ya liviana queda como vino.
- **Las TV la bajan antes de mostrar el mensaje y la guardan.** Al encender, en seguida; un mensaje que llega con la TV
  encendida espera una pausa al azar de hasta 30 s antes de bajar la imagen, así cientos de TV no la piden a la vez
  por la misma red que los canales. El mensaje sale cuando la imagen ya está en la TV; si no carga, sale sin imagen.
  El anuncio al encender no espera.

**Cuándo:** fechas de inicio y fin (vacías: desde ya y sin fin), horario del día (también pasando la medianoche, por
ejemplo de 22:00 a 6:00) y cuántas veces al día lo ve cada TV.

**Una sola vez por TV:** en «Cuántas veces sale», para un aviso que cada TV debe ver una vez y no más (un corte
programado, un pago recibido, un canal nuevo). Sale a los pocos segundos en las TV encendidas y, en las apagadas,
cuando se encienden; Nodo guarda qué TV ya lo vio, así que no se repite aunque la reinicien o reinstalen la app. Con
«Hasta» deja de esperar a las que no se encendieron. La tarjeta del mensaje dice cuántas TV lo vieron.

**Reglas que protegen al que está viendo**
- Uno a la vez, y solo sobre un canal que ya se ve: nunca mientras carga, ni con el banner del cambio de canal, la
  lista, el teclado de números u otra pantalla abierta.
- Nunca en modo niños, salvo los mensajes marcados «También en modo niños».
- Siempre se cierran con OK o Atrás; cualquier otra tecla cierra un banner y deja seguir zapeando.

**Cuentas:** cada mensaje muestra si está en pantalla ahora, programado, en pausa o terminado, y cuántas veces se vio,
se cerró y se pulsó «Ver ahora». Se puede pausar, editar o borrar. Las TV piden los mensajes al encender y cada 5
minutos.

**Pendiente:** mensajes por sitio u hotel (parqueado con los hoteles).

## Calidad de las TV

Equipos de TV → **Calidad**. Sirve para encontrar las TV que se ven mal antes de que llamen, y para Atención cuando un
cliente dice «se me corta».

- Cada TV manda su informe de red: una prueba de velocidad hasta Nodo a los pocos segundos de ver un canal y luego cada
  seis horas, y cada 10 minutos lo que pasa mientras se ve (cortes de imagen, canales reabiertos, tiempo de apertura).
- La pestaña ordena las TV habilitadas de peor a mejor: **red con problemas**, **regular**, **buena** y **sin
  informe**. Se filtra por fibra o inalámbrico (lo decide el acceso del abonado o la red del equipo).
- Por cada TV dice qué falla en palabras simples y qué revisar:

| Lo que ve | Qué revisar |
|---|---|
| Inalámbrico con cortes o inestable | El enlace de radio del abonado (alineación, señal, interferencia), o más colchón con HTTP-TS y respaldo HLS |
| Camino corto hasta Nodo pero inestable | El Wi-Fi de la casa: mejor la TV por cable o un repetidor |
| Poca velocidad (menos de 6 Mbps) | El plan de internet o qué más usa la línea |
| Pierde paquetes en fibra | La ONT, la fibra o el puerto (potencia óptica, errores) |
| Abre lento los canales | El tipo de entrega: HTTP-TS si usa HLS, o multicast si está en la red de fibra |

- Un informe de hace más de un día se marca como viejo.
- Cada informe dice también **con qué reproductor ve la TV**: «reproductor de la TV» (el propio del televisor),
  «reproductor hls.js» o «reproductor del navegador». Sirve cuando una sola TV se ve mal y las demás no.
- **Últimos días** (7, 14, 30 o 60): cada día, cuántas TV se vieron con red con problemas, regular o buena, por el peor
  informe que mandó cada una ese día. Pasando el mouse por un día salen sus números, y «Ver como tabla» los muestra
  todos. Nodo guarda dos meses.
- **Por zona:** las zonas de los abonados (la de su ficha), primero las que tienen más problemas; cada TV cuenta por su
  peor día del período. Sirve para ver si el problema es de un sector (un nodo de fibra, un enlace de radio) y no de
  una casa.
- **Zonas que empeoraron:** Nodo avisa solo, arriba de la pestaña y en los pendientes de Inicio, cuando en una zona al
  menos 2 TV (de 3 o más que mandan informe) tuvieron red con problemas en los últimos 2 días, y eso es claramente peor
  que la semana anterior (sube 20 puntos y al menos se duplica). Una sola casa nunca hace saltar la zona, y una zona
  que siempre anda mal tampoco: el aviso es para lo que cambió. Los abonados sin zona no cuentan.

## Audiencia

En **Canales y paquetes → Audiencia** se ve qué canales mira la gente, cuánto y a qué hora. Nodo cuenta cada minuto
quién está viendo cada canal, sin importar cómo lo recibe (app de Nodo, Nodo TV web, listas M3U/Xtream o multicast),
y guarda la suma por hora durante 120 días.

- **Viendo ahora**: cuántos espectadores hay en este momento y en cuántos hogares, y cada canal con sus espectadores
  y cómo lo reciben (app, lista M3U o multicast). Se actualiza solo cada 10 segundos.
- Debajo: horas vistas entre todos, el máximo de espectadores a la vez, cuántos canales se vieron y cuántos no.
- **Canales más vistos**: los 15 primeros con sus horas, su parte del total y cuántos llegaron a verlo a la vez;
  «Ver como tabla» muestra todos.
- **A qué hora se ve**: espectadores en promedio a cada hora del día (útil para saber cuándo mandar un mensaje o
  hacer un mantenimiento).
- **Canales que nadie vio**: candidatos a revisar al armar los paquetes.
- Período: últimos 7, 30 o 90 días. Si Nodo empezó a contar hace menos, el informe lo dice.

No guarda quién vio qué: solo cuántos por canal y por hora.

## Señal de los canales

Arriba de **Canales y paquetes → Canales** está «Señal de los canales»: qué canales perdieron la señal en los
últimos 7 o 30 días, cuánto tiempo, cuántos cortes y qué parte del tiempo la tuvieron, con un cuadrito por día
(verde con señal, amarillo menos de 30 min sin señal, rojo 30 min o más, gris no corrió). Nodo lo revisa cada minuto;
un canal detenido desde el panel no cuenta. Sirve para ver qué fuentes hay que revisar; el aviso en el momento llega
por «Avisos al celular».

## Avisos al celular

IPTV → Ajustes → **Avisos al celular** manda fuera del panel lo que necesita a alguien:

- **Una zona empeoró** (lo mismo que avisa la pestaña Calidad). Si la zona sigue mal, se repite cada 3 días.
- **Una TV nueva espera que la activen**, con su código, modelo y MAC. Solo las que llegan después de encender el aviso.
- **Un canal se quedó sin señal** más de 3 minutos (ninguna de sus entradas trae datos), y **cuando vuelve**, con
  cuánto tiempo estuvo caído. Un canal detenido a propósito desde el panel no cuenta como falla.

Destinos (uno o los dos):

1. **Telegram**: crea un bot con @BotFather, copia su token, agrega el bot al grupo de los técnicos y pon el id del grupo
   (empieza con -100). El panel nunca vuelve a mostrar el token; «Quitar el token» lo borra.
2. **Webhook**: una dirección https propia que recibe cada aviso como JSON
   (`event`: `canal_sin_senal`, `canal_con_senal`, `zona_empeoro`, `tv_esperando` o `prueba`; `text`; `at`;
   `server`; `data`).

Guarda y pulsa **Mandar una prueba**. Nodo revisa cada minuto. Si un destino falla, el aviso igual cuenta como
entregado por el otro y el error queda a la vista en la tarjeta.

## Guía de programación

- La señal de cada canal trae lo que da **ahora y lo que sigue** (EIT), y muchas también **los próximos días** (EIT
  schedule, por lo general 3 a 7 días). Nodo los lee solo, sin configurar nada; la tarjeta de la guía dice cuántos
  canales la toman de su señal. La programación lejana llega más lento que la cercana: tras encender un canal, la
  semana completa puede tardar unos minutos en aparecer.
- Para los canales cuya señal no trae los próximos días, Nodo importa guías **XMLTV**: Canales y paquetes →
  **Ajustes → Guía de programación**. Si un canal tiene guía importada, esa manda sobre la de su señal. Pon una o más direcciones (`.xml` o `.xml.gz`,
  hasta 5), pulsa **Guardar** y luego **Actualizar ahora**; después se importa sola cada 6 horas.
- Cada canal se enlaza por su **ID de guía** (columna de la lista de canales; es el `channel id` de la guía XMLTV) y,
  si no lo tiene, por el nombre (sin mayúsculas, acentos ni «HD»). La tarjeta muestra cuántos canales tienen guía,
  si alguna dirección falló y qué canales se quedaron sin guía.
- Si todas las direcciones fallan, se queda la guía que había. Se guardan 8 días.
- Quién la ve: los reproductores Xtream (TiviMate, Smarters, Kodi) por `xmltv.php`, que ahora trae la semana, y las
  apps de Nodo en su banner y su guía. Donde la señal trae EIT, el ahora/después sale de la señal.
- En Nodo TV web y en la app Android (0.8.0), la **Guía** (tecla amarilla o «g»; en Android también ◄) tiene a la derecha la programación del día del canal elegido:
  ▶ entra en ella, ▲ ▼ recorre los programas y muestra la descripción, ◀ vuelve a los canales, OK pone el canal.
- En Nodo TV web y en la app Android (0.9.0), dentro de esa programación ◀ ▶ cambian de día (hoy, mañana y los siguientes que tenga la guía).
  OK sobre un programa que aún no empieza pone un **aviso** (⏰): cuando empieza, la TV muestra «Empieza ahora · su
  aviso» y OK pone el canal. Los avisos se guardan en la TV, no en el servidor; hasta 30, y no salen en modo niños.

## Nodo TV web (LG, Samsung, Windows y navegador)

- Se abre en `http://<servidor>:<puerto de abonados>/tv/`. Los lanzadores de LG y Samsung solo recuerdan esa
  dirección y la abren, así la app no se reinstala cuando Nodo se actualiza.
- Tiene lo mismo que la app Android en modo niños (fotos con JPEG si el servidor tiene FFmpeg, programa de ahora, PIN,
  hora de dormir, tiempo de pantalla) y en mensajes.
- Ajustes: botón azul, tecla «m» o «Ajustes» al final de la fila de categorías.
- **Reproductor.** En las LG (webOS) la TV reproduce los canales con **su propio reproductor**; en Samsung y en el
  navegador, con hls.js. En una LG de 2020 (webOS 5), hls.js mostraba un partido rayado de a ratos mientras un
  modulador y una Android TV con la misma señal se veían bien; con el reproductor de la TV, el mismo canal se vio limpio.
  Ajustes → Prueba de red → **Reproductor** dice cuál usa. Para comparar, agregar `&player=hlsjs` a la dirección de
  Nodo TV vuelve a usar hls.js.

### Una sola TV se ve rayada o se congela

1. Si el mismo canal se ve bien en el modulador o en otro equipo, la señal está bien: el problema es de esa TV.
2. En Calidad, mire su informe: cortes de imagen y canales reabiertos apuntan a la red (Wi-Fi, enlace); sin cortes y
   aun así rayada, apunta al reproductor o a la imagen de la TV.
3. Vea qué reproductor usa (línea del equipo o Ajustes de la TV). En una LG debe decir «reproductor de la TV»: si dice
   hls.js, ese Nodo todavía no tiene la versión con el reproductor nativo.
4. Revise los ajustes de imagen del televisor (movimiento suave tipo TruMotion, reducción de ruido MPEG): en partidos a
   veces dibujan rayas que no vienen en la señal.
5. Una TV con poca memoria libre se traba unos segundos y vuelve sola; reiniciar el televisor la libera.
- **Otro servidor sin Nodo (apps de LG y Samsung).** El lanzador de la app tiene **Otro servidor**: el abonado escribe la
  dirección de su servidor, el servicio de Nodo comprueba que esté «Habilitado en las apps», y con su usuario y
  contraseña la TV se conecta directo, sin Nodo. Si no está habilitado: «Ese servidor no tiene una licencia activa de
  Nodo». Al quitarle la habilitación, la TV deja de entrar la próxima vez que se abre.
- **Otro servidor.** Botón **Otro servidor** en la pantalla del código, enlace debajo del ingreso con usuario y
  contraseña, y fila en Ajustes. Atajos: **▲ ▼ ▲ ▼ ▲** (flechas o canal) en menos de 5 segundos; en un teléfono, 7
  toques seguidos en el título; o escribir `xtream` como usuario. Un select con «Este mismo servidor», los servidores que autorizó la licencia del Nodo
  **por nombre y logo** (con buscador si son muchos) y **Otra dirección (escribirla)**, que se comprueba contra el
  servicio de Nodo como en las apps sin Nodo; pide usuario y contraseña de una línea y muestra sus categorías, canales, favoritos y lo
  que están dando. La TV nunca dice «Xtream»: dice «Otro servidor», y para salir Ajustes → **Volver a Nodo**.
  - Los autorizados por la licencia no muestran su dirección. Esos servidores salen del **catálogo del servicio de Nodo**: en
    Administración → Licencias va la **licencia de Nodo TV**, y en Ajustes → App de Nodo un buscador para agregar servidores del catálogo por
    nombre. Cada uno se autoriza al guardar y todos se revisan una vez al día, informando el uso. Cada autorización
    vence: sin respuesta del servicio sigue andando hasta esa fecha, y después se apaga sola. El panel muestra
    «Autorizado hasta el…» o «No autorizado» con el motivo.
  - La TV entra a esos servidores **a través de este Nodo**: las listas de video salen con enlaces cifrados, y Nodo
    quita la dirección de las respuestas y pasa también los logos de los canales. Contrato en
    `.claude/plan/servicio-nodo.md`; la dirección y la clave pública del servicio se ponen al compilar la versión
    (variables `NODO_SERVICE_URL` y `NODO_SERVICE_KEY` del repositorio).
  - Mensajes, pantalla de pago, modo niños del operador y prueba de red necesitan una cuenta de Nodo y no están en este modo.

## Nodo Play para Windows

- Para ver los canales en una PC con Windows 10 u 11: se instala con `nodo-play-<versión>-setup.exe` (sin pedir
  administrador; queda en el menú Inicio y en el escritorio). La primera vez pide la dirección del servidor, como las
  apps de LG y Samsung, y muestra el código del equipo: se habilita como una TV (Equipos de TV, **Pantallas** del
  revendedor, el teléfono del abonado o usuario y contraseña). En el panel aparece como **Windows (Nodo Play)**.
- Es la misma Nodo TV web, pero los canales los prepara **FFmpeg dentro de la app**: se escuchan todos los audios
  (también AC3 y MP2, mudos en el navegador) y los canales en MPEG-2 se ven. Ajustes → Prueba de red → **Reproductor**
  dice «el de la app de Windows (con FFmpeg)».
- **F11**, doble clic en la imagen o el botón de la barra: pantalla completa. Abre maximizada y vuelve al último canal.
  La barra de título es la de la app (nombre del servidor, pantalla completa, minimizar, maximizar, cerrar) y se
  esconde sobre el canal hasta mover el mouse.
- **Otro servidor** en la pantalla de la dirección, como en LG y Samsung: el servicio de Nodo comprueba que el
  servidor esté «Habilitado en las apps» y la app entra con el usuario y la contraseña de la línea. Pasa por la app,
  así que se escuchan todos los audios. Necesita que la versión se compile con `NODO_SERVICE_URL`.
- Desde la 0.1.1 la app trae su propia Nodo TV: funciona igual con servidores anteriores (probada con v0.9.0), con
  todos los audios. Multicast todavía no.
- El instalador no está firmado: la primera vez Windows avisa; «Más información» → «Ejecutar de todas formas».

## App Android

- Se conecta solo a servidores Nodo verificados con la firma del operador y se habilita con el código que muestra (o
  con el usuario y la contraseña del abonado, en la misma pantalla).
- Tiene modo niños, mensajes, guía, favoritos, prueba de red y pantalla de pago.
- **Al primer inicio pregunta dónde se va a ver**: «Televisor» (control remoto, la imagen siempre a lo ancho) o
  «Teléfono o tableta» (pantalla táctil). Viene marcado lo que el equipo parece ser; se cambia después en
  **Ajustes → Este equipo** (pide confirmación). Una caja que el operador puso como Televisor en el panel no pregunta.
- **En teléfono la pantalla gira como se sostenga.** Derecho: la imagen arriba y debajo lo que se ve ahora, los
  botones Guía, Opciones y Pantalla completa, las categorías y la lista de canales (tocar cambia de canal; mantener
  presionado agrega o quita de Favoritos). La Guía, las Opciones, los mensajes y la pantalla completa se abren a lo
  ancho (el teléfono gira solo); «Vertical» vuelve. Tocar la imagen también la pone en pantalla completa.

### Actualizar la app desde el nodo (sin tienda)

1. Genera el APK nuevo (con un `versionCode` mayor y **la misma clave de firma**: Android no instala uno firmado con
   otra).
2. Panel → **Equipos de TV → Equipos → App de Android → Subir APK**. Nodo lee el paquete y la versión del propio APK;
   no hay que escribir nada.
3. Cada TV con una versión anterior muestra «Actualización» sobre la imagen al consultar al servidor (en menos de un
   minuto). OK la baja, comprueba que el archivo es el mismo que subiste y abre el instalador de Android; Atrás la
   deja para mañana. En modo niños no aparece. En **Opciones → Mi cuenta → Buscar actualización** se consulta al
   servidor en el momento, aunque se haya dejado para mañana; con una cuenta Xtream no está.
4. La primera vez Android pide permitir que Nodo TV instale apps («Permitir de esta fuente»). Desde Android 12, una
   vez que Nodo TV se instaló a sí misma, las siguientes actualizaciones ya no piden confirmar.
5. En la misma tarjeta el panel muestra qué versión tiene cada TV y cuántas faltan. «Dejar de ofrecer» la quita: las
   TVs se quedan con la que tienen.

### Menú escondido

Como el menú de servicio de un televisor: **▲ ▼ ▲ ▼ ▲ con las teclas de volumen o de canal** (se pueden mezclar), en
menos de 5 segundos. Las teclas no dejan de funcionar mientras se marca.

- **Viendo TV** abre el menú técnico, con su PIN si la compilación lo trae (`NODO_TECH_PIN`): diagnóstico, cambiar
  servidor, Nodo como pantalla de inicio y **Cuenta Xtream**.
- **En cualquier otra pantalla**, por ejemplo la de la dirección del servidor, abre directo la cuenta Xtream.
- También se llega al menú técnico desde la lista de canales (▲ hasta **⚙ Opciones** y mantener OK 3 segundos; en el
  teléfono, 7 toques en la versión) y al
  cuenta Xtream escribiendo `xtream` como dirección del servidor.
- En algunas cajas Android TV el sistema se queda con las teclas de volumen; ahí, usar las de canal.

### Cuenta Xtream

Excepción a la regla de app cerrada: desde la 0.10.0 es una opción a la vista, porque el operador tiene servidores
Xtream en producción. Se entra con «Usar una cuenta Xtream» en la pantalla del servidor o en la de habilitar el equipo
(también sigue en el menú técnico y con la combinación de teclas).

- Pide el servidor, el usuario y la contraseña de una línea Xtream; sirve con el puerto Xtream de un Nodo o con otro
  panel Xtream.
- Muestra categorías, canales (HTTP-TS con respaldo HLS), favoritos, la lista y el «ahora y después» del canal en
  pantalla.
- No tiene las funciones de Nodo: multicast, modo niños del operador, pantalla de pago, mensajes ni prueba de red.
- La línea queda guardada en el equipo hasta «Dejar esta cuenta» (en su pantalla o en el menú técnico, o Mi cuenta →
  cerrar sesión), que la olvida y vuelve al servidor Nodo.
- Al abrir la app con una línea guardada se ve «Conectando…» y entra sola, sin pasar por el formulario.
- Muchos canales de paneles Xtream vienen de satélite en 1080i (entrelazado), y el decodificador de varios teléfonos
  no los muestra. Si llega el video pero no aparece imagen, o el decodificador falla, la app cambia sola al
  decodificador por software de Android y lo recuerda en ese equipo. Si un canal igual no arranca, la tarjeta
  «Recuperando la señal» dice qué vio el reproductor (estado, códec, segundos en memoria y error).

### Volver desde Ajustes y prueba de red en vertical (0.11.2)

- Desde Ajustes, «‹ Volver» regresa al canal que se estaba viendo y lo pone de nuevo (antes quedaba en negro). Desde
  «Agregar cuenta», Volver regresa a Ajustes.
- La **prueba de red** tiene vista vertical en el teléfono.
- Con cuentas Xtream la prueba lee el reloj del canal (PCR) para saber cuánto necesita ese canal. Si llega a ese ritmo,
  la conexión es buena aunque la cifra sea baja: un canal en vivo no se manda más rápido de lo que se ve.

### Teléfono: Mi cuenta, Ajustes, guía vertical y EPG de Xtream (0.11.1)

- **Opciones** se agrupa en secciones (Este canal, Cuenta y equipo, Niños). Lo que abre otra pantalla lleva ›.
- **Mi cuenta** ocupa la pantalla entera, derecha o acostada, con «‹ Volver». Muestra el estado (Al día, Pago
  pendiente, En pausa), el estado de cuenta, este equipo y la versión, y abajo «Cerrar sesión». Con el control remoto el
  foco empieza en Volver, así que un OK de más ya no cierra la sesión.
- **Ajustes** es una lista con secciones: cuentas (toque para usar, «En uso», «Quitar» pide confirmación, agregar
  servidor Nodo o cuenta Xtream) y Este equipo (tipo de equipo, con confirmación).
- **Guía en vertical:** el teléfono ya no gira. Cada canal muestra lo de ahora con su avance y lo que sigue. Un toque
  abre debajo «▶ Ver ahora» y la programación de los próximos días.
- **Con un menú abierto** (Opciones, guía, Mi cuenta…), deslizar sobre la imagen ya no cambia de canal.
- **Prueba de red con cuentas Xtream:** mide la respuesta del servidor Xtream y la velocidad leyendo el canal que se
  estaba viendo (se pausa unos segundos, porque muchas líneas aceptan una sola conexión, y vuelve solo). La velocidad no
  pasa de lo que el servidor manda para ese canal, así que el veredicto se ajusta a eso.
- **EPG de Xtream:** la guía pide lo de ahora y lo que sigue de todos los canales (seis a la vez, cada 5 minutos). Un
  canal sin guía se vuelve a preguntar a la media hora. La programación de los próximos días también llega por Xtream.
  Si el servidor Xtream no tiene EPG cargada (`get_short_epg` vacío, XMLTV sin programas), no hay nada que mostrar.

### Imagen entrelazada: campos juntados y recuperados (0.11.0)

Muchos canales de satélite llegan entrelazados y en campos: cada imagen va en dos mitades, líneas pares e impares.
En teléfonos eso causaba imagen congelada con el audio siguiendo, rayas al cambiar de canal y saltos. Había dos causas:

- **Campos perdidos:** algunos codificadores mandan la segunda mitad en un paquete sin marca de tiempo. El lector TS
  de Media3 la descartaba en silencio y el decodificador recibía media imagen. El emulador lo disimula; un teléfono raya o
  se congela. Ahora la app recupera esas mitades.
- **Una mitad por bloque:** muchos decodificadores de teléfono se traban si reciben cada mitad por separado. Ahora la app
  junta las dos mitades en un solo bloque, como lo guarda un archivo MP4. Las imágenes completas y el video progresivo
  pasan sin cambios.
- También une al cuadro las piezas que el lector cortaba sueltas (delimitador, parámetros, SEI).
- El aviso de un canal que no arranca dice cuántos pares se juntaron y cuántas mitades se recuperaron.
- Media3 pasó a la 1.9.4, que corrige un cierre del lector con paquetes sin marca de tiempo. Por eso la app pide ahora
  **Android 6 o más nuevo** (antes Android 5).
- Vale para Xtream (http-ts) y multicast. HLS va por otro lector.

### Ajustes (0.11.0)

Opciones → **Ajustes** junta dos cosas:

En una TV, Opciones se abre con la tecla Menú, la azul o la de configuración del control, y también desde la lista de
canales: OK, luego ▲ desde el primer canal sube a la fila **★ Favoritos · ⚙ Opciones**, que está arriba de las
categorías; ‹ › elige entre las dos, OK abre y ▼ o Atrás vuelve a los canales. Así ‹ › en las categorías solo recorre
categorías. Sirve con controles que no tienen tecla Menú.

- **Cuentas:** las cuentas guardadas (ver abajo).
- **Este equipo:** dice si se usa como televisor o como teléfono o tableta. «Cambiar a…» pregunta antes de hacer
  nada, porque la pantalla se reorganiza entera. «Sí, cambiar» lo aplica; «No» lo deja como estaba.

Ya no está en las Opciones del canal. «Ajustes y cuentas» también abre esta pantalla desde las pantallas del servidor y
de Xtream.

### Guía con el dedo (0.11.0)

- Un toque en un canal muestra su programación; otro toque lo pone.
- ◀ ▶ cambian de día.
- Tocar un programa que ya empezó lo pone. Tocar uno que viene activa o quita el aviso.

### Varias cuentas (0.10.5)

**Ajustes → Cuentas** muestra las cuentas
guardadas en ese equipo: servidores Nodo y líneas Xtream, la última usada primero.

- Un toque cambia de cuenta sin volver a escribir nada. Un servidor Nodo vuelve con el token que ese equipo ya tenía
  allí, así que no pide habilitarlo de nuevo.
- «+ Servidor Nodo» y «+ Cuenta Xtream» agregan otra. Cada cuenta se guarda la primera vez que se ven canales con ella.
- «Quitar» pide confirmación («¿Quitar?») para que un OK de más en el control no borre una cuenta.
- Las cuentas (con usuario y contraseña de las líneas Xtream) quedan solo en ese equipo.

### Teléfono: barra, controles y video (0.10.6)

- **Vertical:** bajo la imagen hay una sola barra con iconos: Canal + (▲), Canal − (▼), Número, Guía, Opciones y Ampliar.
- **Tocar la imagen ya no la gira:** muestra los controles encima. Volumen (+, nivel, −) a la izquierda; ▲/▼ de canal a la derecha, como en un control remoto; Ampliar al centro. Solo «Ampliar» pasa a pantalla completa.
- **Opciones y Mi cuenta (0.10.8)** se abren como hoja sobre los canales, sin girar el teléfono. Tocar fuera la cierra.
- **Deslizar sobre la imagen (0.10.8):** hacia arriba, siguiente canal; hacia abajo, el anterior; hacia la derecha, vuelve al último canal visto.
- **Horizontal:** volumen en el borde izquierdo y ▲/▼ en el derecho, más los chips Vertical, 123, Canales, Guía y Opciones.
- **El volumen en pantalla** mueve el mismo volumen multimedia que las teclas del teléfono.
- **Opciones → Video:** Automático, Del equipo o Por software. Muestra qué decodificador está usando el canal en ese momento.
  - En Automático se usa el decodificador del equipo.
  - Solo el canal que no muestra imagen pasa al decodificador por software, y el equipo lo recuerda para ese canal. Antes el cambio valía para todos los canales y algunos se veían rayados o congelados.
  - Si un canal se ve mal, pruebe «Del equipo».
  - Desde la 0.10.7 el cambio automático solo ocurre si el decodificador del equipo da error. Si el primer cuadro tarda, el reproductor espera un poco más y no cambia. Los canales de satélite sin cuadros IDR (solo cuadros I con punto de recuperación) tardan en mostrar imagen. Antes eso los mandaba al decodificador por software, que en teléfonos raya el video entrelazado y da saltos.
- **Diagnóstico de canal caído:** el aviso ahora incluye la causa real del error, no solo el código (p. ej. `ERROR_CODE_IO_UNSPECIFIED (SocketException: …)`).

### Botones en el teléfono (0.10.4)

En vertical, debajo del canal: **‹ Anterior · 123 · Siguiente ›**. «123» abre un teclado para ir al canal por número.
No aparecen en modo niños ni con el servicio cortado. «Ampliar» pone la imagen a pantalla completa.

## El panel en el celular (v0.9.1)

- Las pestañas de cada página van en una fila si caben y, si no, pasan a la siguiente; nunca hay que deslizar de lado.
- En **Servicios** cada fila deja a la vista iniciar/detener y guarda vista previa, editar, historial y eliminar
  en el botón **⋯** (desde la versión siguiente a v0.9.1).
- En **Multicast** cada canal ocupa una fila: número, nombre, grupo y SID, con el interruptor de salida al final.
- La cabecera muestra el nombre del servidor completo; el estado de la conexión queda como un ícono de color
  (verde conectado, naranja con aviso, rojo sin conexión).

## Probar en una demo local

Para probar sin tocar los servidores reales, un Nodo de demostración en el Linux del PC (WSL) con canales reales:

- Panel en el puerto 9990, usuario `admin`; la contraseña cambia en cada arranque y queda en `~/nodo-demo/LEEME.txt`.
- Nodo TV web y Xtream en el puerto 10090 del PC. Abonado de prueba: `demo` / `demo-nodo-1`.
- Desde otro equipo de la red se usa la IP del PC; si no conecta, hay que abrir el puerto 10090 en el firewall de
  Windows.
- La demo empieza de cero en cada arranque: base nueva, contraseña nueva y sin equipos.

## Qué falta probar en equipos reales

- La app Android no se ha abierto todavía en una caja, TV ni emulador: compila y pasa sus pruebas, nada más.
- La foto de las fichas de niños en Android (decodificar el fotograma con el equipo).
- Las teclas de volumen para el menú escondido en cada modelo de caja.
- El lanzador de Samsung en un TV real (el de LG ya se probó en una LG webOS 5, con un partido en vivo).
- La actualización desde el nodo en una caja: el permiso de instalar, el instalador de Android y que vuelva a abrir
  en modo Televisor.
