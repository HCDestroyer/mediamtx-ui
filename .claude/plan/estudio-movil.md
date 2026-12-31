# Nodo Estudio: producir en vivo, primero en la computadora y después en el móvil

Pedido del usuario (2026-12-26): mejorar lo probado con Moblin, con modo estudio como el de OBS, elección del audio
(consola, micrófonos y otros equipos), interfaz parecida a Switcher Studio, cámaras de otros iPhone, ATEM y otras
capturadoras, y Accsoon SeeMo. El mismo día pidió **empezar por el escritorio** y tomar como base las ideas de midulive y
OBS Rust. Estado: la versión 0.5.0 para Windows está hecha en su repositorio (`nodo-estudio`, privado hasta publicarla), con
instalador de 110 MB. Falta probarla con cámaras, consolas y teléfonos de verdad.

## Escritorio primero

El ATEM y las capturadoras entran por USB sin las trabas de iOS, los teléfonos ya sirven de cámara con Moblin y se puede
probar todo en una PC.

### Decidido el 2026-12-26

- **Una sola app libre (GPL‑3.0)**, con el envío por varias conexiones dentro.
- **La licencia se exige en el servidor**, que es quien junta las conexiones. Hoy no se pide ninguna: falta añadirla a
  `nodosvc` y a la recepción. Nunca corta una transmisión en curso.
- El código del envío es nuestro: se publica en el estudio y sigue cerrado en Nodo y en la app de iPhone.
- La app de iPhone va con código propio: la GPL choca con las condiciones de la App Store.

### Motor: la biblioteca de OBS

Misma mezcla de cuatro videos 1080p30 en un i7-8700K con GTX 1650, contando ciclos reales del procesador:

| | OBS 32.2.2 | OBS Rust 1.1.2 | Chromium |
|---|---|---|---|
| Procesador (1 = un hilo de 12) | 0,82 | 0,67 | 0,38 |
| Memoria | 1932 MB | 1956 MB | 655 MB |
| Cuadros perdidos | 0 en 4 min | 0 en 4 min | 0 en 26 s |

Chromium gastó menos, aunque sin sonido, grabación ni interfaz. Se elige `libobs` por las capturadoras, el sonido, los
filtros, HEVC y por correr fuera de la interfaz. De serie, el OBS oficial; OBS Rust queda como alternativa por la misma
interfaz C. La interfaz es nuestra, con HeroUI. Detalle en `docs/motor.md` del repositorio nuevo.

### midulive y OBS Rust

| | midulive | OBS Rust |
|---|---|---|
| Licencia | GPL‑3.0, con crédito obligatorio en «Acerca de» | GPL‑2.0 o posterior |
| Sistemas | solo macOS | Windows, macOS y Linux |
| Estado | v0.5.0, nació en noviembre de 2026 | v1.1.2, 22,6 % de la app pasada a Rust, cambia a diario |

Con el estudio libre se puede usar el código de los dos. El de midulive obliga a poner su crédito en «Acerca de» y a repartir
bajo GPL‑3.0 sin «o posterior».

De ellos, para la primera versión: codificar una vez y enviar a todos, lienzo vertical 9:16 junto al horizontal, revisión
antes de salir al aire (micrófono mudo, fuente negra, destino sin clave), aviso si la gráfica no codifica, dispositivos que
se recuperan solos, grabación que sobrevive a un corte de luz, importar escenas de OBS.

### Lo que añadiría Nodo

1. **Varias conexiones a la vez** dentro del programa: cable, Wi‑Fi y teléfono por USB.
2. **Teléfonos como cámaras** con un QR, con aviso de «al aire».
3. **Relevo en el servidor**: si la PC se apaga, Nodo sigue con la pantalla de espera o un respaldo.
4. **Subir una vez**: el estudio envía una señal y Nodo la reparte a las plataformas.
5. **Canal propio**: el programa entra directo como canal de Nodo TV, y un canal de Nodo entra como fuente.
6. **Radio con imagen**: el audio y el título de Nodo Radio, con cambio de cámara según quién habla.
7. **ATEM** a la par: cortes desde cualquiera de los dos y el mismo aviso de «al aire». En Windows, por USB primero (el
   mismo cable de la imagen) y por red como alternativa.
8. **Escena de emergencia** automática cuando se cae la cámara al aire.
9. **Grabar cada cámara por separado** y repetición instantánea.
10. **Mando desde el móvil**: cortar y mover el volumen desde el teléfono o la tableta.
11. **Ensayo**: todo como en vivo, sin publicar.
12. **Sincronía**: medir el retardo de cada cámara y micrófono con una palmada y corregirlo.

### Hecho en la 0.1.0 (2026-12-26)

- Tomas (cámara, capturadora, teléfono, pantalla, ventana, imagen, video y varias en una), previa y programa, rótulo, reloj,
  sonido, revisión previa, ensayo, espera automática, mando desde el teléfono, grabación aparte.
- Salida por SRT, RTMP o varias conexiones contra la recepción de Nodo: con un enlace que pierde el 2 % y otro que se
  desenchufa, cero errores.
- La red va fuera del motor: la salida SRT de OBS se quedaba colgada al reconectar. Un solo intento de conexión a la vez.
- Falta de lo decidido: exigir en el servidor la licencia de varias conexiones (`nodosvc` y la recepción).

### Hecho en la 0.2.0 (2026-12-26)

Pedido del usuario, con su ReelStore (publicidad en pantallas) como referencia:

- Biblioteca de gráficos encima de la imagen: tercios inferiores en diez estilos, logo, publicidad (imágenes y videos con
  orden, tiempo y transición, y pausa entre vueltas), texto que corre, reloj y páginas web. Se colocan arrastrando, con nueve
  lugares rápidos o con las flechas; se encienden desde la pantalla en vivo y desde el teléfono.
- Página web como toma. El instalador pasa de 20 a 110 MB por el componente que las dibuja (Chromium, el mismo de OBS).
- Ventanas con el estilo del programa: apertura, barra de título, aviso al cerrar, elegir archivos e instalador.
- Prueba larga de la 0.1.0: 25 minutos al aire y grabando con 300 cambios de toma, sin perder un cuadro y con la memoria
  estable.

Siguiente con ReelStore: traer sus listas de reproducción a la publicidad del estudio (hoy se puede poner su reproductor web
como página).

### Hecho en la 0.3.0 (2026-12-26)

- **Con un servidor Nodo:** enlace de un solo uso desde el panel; título, descripción, destinos y su estado en el estudio;
  servidores RTMP o SRT propios con su clave (se guarda en el servidor y no vuelve). Las cuentas de YouTube y Facebook
  siguen en el panel. «Salir al aire» abre los destinos y al terminar los cierra.
- **Licencia de varias conexiones** en el servidor (`servicio-nodo.md`). Sin ella entra una sola conexión.
- **ATEM por USB y por red:** cámaras, cortar, fundir, cuál está al aire y el nombre en pantalla de cada una. Probado con un
  mezclador simulado; por USB, con un ATEM de verdad, falta.
- **Señales por red como tomas:** SRT (llamando o esperando), UDP, RTP, HLS, RTSP y RTMP. Se sale por srtla, SRT, RTMP, HLS,
  UDP y RTP. Probado con señales reales en la misma computadora; el multicast por una red de verdad, falta.
- Fuera por ahora: RIST (la biblioteca del motor cierra el programa si el puerto está ocupado) y WebRTC (no viene en el
  motor). **Recibir srtla directo en el estudio** no está: lo junta un servidor Nodo, que es donde se exige la licencia.
- Corregido: conectar con el servidor tardaba 5 s y ahora 1 s.
- Sigue: grabar cada cámara aparte, repetición y clips; después, vertical con su propio encuadre.

### Hecho en la 0.4.0 (2026-12-26)

- **Ventanas, videos que se repiten y salvapantallas** como tomas (cinco estilos, con texto, reloj o fotos).
- **Cambio automático de cámaras** con el tiempo de cada una; una acción a mano lo deja en pausa hasta que se le diga que siga.
- **Canal automático:** listas de videos, imágenes y tomas; horarios por día y hora; publicidad con botón o cada tantos
  minutos, y al terminar el video sigue donde iba.
- **Grupos y búsqueda** de tomas, hasta 32. **Paneles** guardados: crear, copiar, abrir y borrar (no al aire ni grabando).
- Corregido: un cuadro negro al entrar un video del canal; el aviso «no alcanza a dibujar todo» se quedaba por lo que pasó al
  abrir; las redes por VLAN de Windows («vEthernet») no se usaban para unir conexiones (también en Nodo Enlace).
- **Varios proveedores por un switch:** el programa usa una dirección por tarjeta de red. Hace falta un adaptador por proveedor,
  o un switch con VLAN y una red por VLAN en Windows. Varias IP fijas con varias puertas de enlace en una sola tarjeta no se
  aprovechan todavía: propuesta.

### Hecho en la 0.5.0 (2026-12-26)

- **Regreso al aire:** un vigilante reabre el programa si cae o se congela estando al aire (tras cinco seguidas se queda
  cerrado) y, si se le pide, sigue al encender la computadora. Lo que cierra la persona no se reabre.
- **Varias IP en una sola tarjeta** por un mismo router: cada dirección cuenta como una conexión. El router tiene que mandar
  cada una por su proveedor. Sin probar en una red real.
- **Repeticiones**, **marcador** con cronómetro, cuenta atrás y patrocinadores (debajo, al lado, por turnos, en cada
  anotación), también desde el teléfono.
- **Paneles preparados:** Deportes, Noticias, Canal, En la calle, Concierto, Entrevista o podcast, Iglesia o conferencia.
  «En la calle» no pone todavía el mapa ni la velocidad en pantalla.
- **Cámaras por música o por voz**, **apuntador** en otra pantalla y **letras** por páginas.
- **Panel de botones** propio (varios pasos, color, tecla, teléfono) y **ReelStore**: su salida encima de la imagen, sus capas
  con botones y el programa acomodado en el hueco de la L.
- **Páginas web** que se pueden tocar y con su sonido; cámaras web y USB.
- **Barra de estadísticas** abajo, una línea con iconos: computadora, programa y transmisión; con srtla, cada conexión con su
  velocidad, demora y pérdida. El detalle sale al pasar el ratón o con un clic.
- Corregido: por srtla no se llegaba a un servidor en un cable directo, sin router.
- **Consumo:** escalado nítido automático, miniaturas solo cuando se miran y modo ligero (720p a 30, 0,66 núcleos sin usar la
  tarjeta para codificar; 1,38 a 1080p30). Las repeticiones suman 0,03 núcleos y 140 MB con el programa, 0,13 y 570 MB con cuatro señales.
- **Frente a OBS**, misma escena y grabación: 0,64 núcleos con la tarjeta (OBS 0,49; Nodo empezó el día en 0,79), 0,90 en modo
  ligero sin la tarjeta (OBS 1,56 a 1080p) y 300 MB más, los de la ventana. El motor cuesta lo mismo; la diferencia es la página.
- **Robustez:** copia de los ajustes y recuperación con aviso si el archivo se daña; gráficos y ventana vuelven en 2 a 4
  segundos si su programa muere; miles de órdenes al azar al aire y grabando sin caídas ni huecos en la señal; 30 minutos al
  aire con 712 cambios y 35 repeticiones sin un cuadro perdido.
- **Publicada el 2026-12-26**, primera versión pública: <https://github.com/HCDestroyer/nodo-estudio/releases/tag/v0.5.0>. Autoría
  «© 2026 HC Destroyer», ventana «Acerca de» y las licencias de todo lo que trae.
- **Para la siguiente:** ventana nativa con los componentes propios basados en HeroUI de ReelStore, sacados a una librería
  compartida; la página queda para el mando desde el teléfono. Primero «En vivo», y medirla contra OBS antes de seguir.

### Etapas del escritorio

1. Motor: cámaras, capturadoras y ATEM por USB, pantalla, imágenes y texto; previa y programa con corte y fundido;
   mezclador de audio; salida por varias conexiones y grabación.
2. Teléfonos como cámaras, relevo en el servidor, lienzo vertical y revisión previa.
3. Control del ATEM por USB o por red (en Windows, con `BMDSwitcherAPI64.dll`, que instala el programa del ATEM:
   `ConnectTo` con la dirección vacía conecta solo por USB; sin ese programa, solo por red), mando desde el móvil, cámaras por separado y repetición.
4. Radio con imagen, importar escenas de OBS, DeckLink y NDI según sus licencias.

### Propuestas habladas el 2026-12-26 (sin empezar)

- **ATEM, decidido por el usuario:** se usa de forma normal, como una cámara más por USB. Nada de separar sus cámaras ni de
  recortar su mosaico. Quizá, más adelante, solo el control: elegir cámara, cortar, fundir y ver cuál está al aire.
- **Grabación**: cada cámara en su archivo, limpia, y el sonido en pistas; medir antes cuántas aguanta la tarjeta de video.
  Repetición (normal o lenta, desde cualquier cámara) y clips sobre esas grabaciones. Las cámaras del ATEM no se pueden
  separar por USB.
- **Vertical** con su propio encuadre, destino y grabación. Retransmisión ya sabe sacar un destino en vertical: es la opción
  que no gasta más internet.
- **Retransmisión desde el estudio** (pedido por el usuario): título, descripción, destinos encendidos, y su estado, sin
  abrir el panel. El servidor ya tiene las operaciones (`agent/modules/restream/api.go`), pero solo con sesión de operador:
  falta emparejar el estudio con un código y darle una llave que valga nada más para su transmisión, que se pueda quitar en
  el panel y que nunca reciba las claves de las plataformas. El mismo emparejamiento sirve para la licencia de varias
  conexiones.

## Después, el móvil: una app, dos papeles

- **Cámara**: el teléfono manda su imagen y su sonido a un estudio cercano o directo a Nodo.
- **Estudio** (mejor en tableta): recibe las cámaras, muestra **previa** y **programa**, mezcla el audio y transmite por
  Wi‑Fi y datos móviles a la vez.

La mezcla se hace en el dispositivo, para que el operador la vea sin retardo de internet y siga aunque falle una red.

## Qué permite cada sistema

| Fuente | Android | iPhone | iPad con USB‑C |
|---|---|---|---|
| Cámaras propias | sí | sí | sí |
| Otros teléfonos por la red local | sí | sí | sí |
| ATEM o capturadora HDMI por USB (UVC) | sí, con USB host; hay que probar cada equipo | no: iOS no da cámaras USB en iPhone | sí |
| SeeMo (HDMI a iPhone) | no confirmado | sí, con el SDK que Accsoon da a quien lo pide | sí, con el SDK |
| ATEM Mini Pro por red (RTMP; SRT según firmware) | sí | sí | sí |
| Consola o interfaz de audio USB | sí | sí | sí |

En Android, el equivalente del SeeMo es una capturadora HDMI a USB‑C (UVC).

## Piezas

- Nuestro: motor de varios enlaces `agent/uplink`, SRT (`gosrt`, MIT), receptor RTMP; de Nodo Radio, el micrófono, el
  procesado de audio, el servicio en segundo plano y el emparejamiento por QR.
- Motor de enlaces dentro de Android: biblioteca de Go. Android no deja atar un socket a una interfaz sin permisos de
  sistema: cada socket se ata a su red con `Network.bindSocket`, así que `agent/uplink` necesita ese punto de entrada.
- Mezcla de video con OpenGL ES y MediaCodec; interfaz en Compose.
- USB: AndroidUSBCamera (Apache‑2.0) o la fuente UVC de RootEncoder (Apache‑2.0). Decidir con equipos reales.
- Control del ATEM por red (móvil, o Windows sin el programa del ATEM): sofie-atem-connection (MIT) como referencia del protocolo.
- iPhone y iPad: a partir de Moblin (MIT), conservando su aviso, con nombre e icono propios. Hacen falta una Mac con Xcode
  y una cuenta de desarrollador de Apple, y revisar las licencias de sus 21 paquetes.
- Fuera: código de OBS y de OBS Rust (GPL‑2.0) y de midulive (GPL‑3.0).

## Etapas del móvil

1. **Cámara para Android**: imagen y sonido del teléfono a Nodo por Wi‑Fi y datos a la vez; elegir micrófono del teléfono,
   Bluetooth, con cable o USB, con medidor y ganancia; calidad que se ajusta sola; configuración por QR desde «Recibir».
   Lista cuando pase las cuatro pruebas del iPhone: quitar y devolver el Wi‑Fi y los datos sin cortes.
2. **Modo estudio**: escenas, previa y programa, corte y fundido, textos, logos e imágenes, imagen dentro de imagen,
   mezclador de audio con retardo por fuente, grabación en el dispositivo.
3. **Varias cámaras**: hasta 4 teléfonos por la red local, Android con la app y iPhone con Moblin; se suman por QR, con
   aviso de «al aire» en cada cámara y control de zoom, foco y exposición desde el estudio donde se pueda.
4. **ATEM y capturadoras**: HDMI por USB en Android; cortes, previa y aviso de «al aire» del ATEM por la red.
5. **iPhone y iPad**: la misma experiencia a partir de Moblin, con SeeMo.

El límite de cámaras depende del teléfono: cada una se decodifica en vivo. La app mide el equipo y ofrece lo que aguanta.

## Hace falta del usuario

- Un Android real (marca y modelo) para la etapa 1: el emulador no prueba datos móviles, USB ni calor.
- Modelo del ATEM y de la capturadora para la etapa 4.
- Mac, cuenta de Apple y el SDK pedido a Accsoon para la etapa 5.

## 2026-12-26 — Destinos e interfaz más simple (en `main`, sin versión todavía)

- Pedido del usuario: el panel es confuso, no deja editar los destinos y la interfaz no es concisa.
- Estudio: «Destino y ajustes» en una sola columna; el destino se elige por plataforma con su clave, se cambia y se quita allí mismo; lo que casi no se toca está en «Más ajustes»; «Para empezar» guía la primera vez.
- Un destino hecho en el panel del servidor dice dónde se cambia y abre el panel.
- Arreglo: el archivo de ajustes se escribe desde la primera apertura. En 0.5.0, abrir y cerrar sin cambiar nada hacía que la siguiente vez avisara de un daño que no existía.
- Panel, Retransmisión: editar a la vista en cada destino, transmisión nueva en una sola pantalla, respaldo, horario y estudio en una sola tarjeta.
- Sitio: páginas de privacidad, términos y eliminación de datos, que piden las plataformas para sus aplicaciones.
- Falta: publicar la versión del estudio, y subir el sitio y el panel a los servidores (cada cosa con el visto bueno del usuario).

## Versión 0.6.0 (publicada el 2026-12-26)

<https://github.com/HCDestroyer/nodo-estudio/releases/tag/v0.6.0>, y en las descargas del sitio. Los ajustes de la 0.5.0 se abren completos.

- «Toma» se llama ahora «escena» en todo el programa.
- Sonido: cada entrada se quita desde su fila; escucha por audífonos de una entrada (aunque esté silenciada o fuera del aire)
  o de todo lo que sale. Lo silenciado que se escucha nunca llega al programa (lo prueba `TestEars`, también con la
  computadora cargada). Se niega si los audífonos son el equipo que se captura como «esta computadora».
- «Escenas · Botones · Repetición» en un solo menú, y «Acomodar»: los paneles se mueven, se juntan en pestañas, van en hasta
  tres columnas, y cambia el tamaño de monitores, columnas, escenas y botones. Se guarda en los ajustes de la computadora.
- Los nombres largos se cortan en una línea; completos al pasar el ratón.
- Los monitores ya no quedan en negro debajo de un diálogo ni tapan el menú al bajar la página.
- Falta: verlo en la ventana real (había una instalada y abierta) y con audífonos y micrófonos físicos.

## Ventana nativa, 0.7.0 (publicada el 2026-12-27 en GitHub y en las descargas del sitio)

- La ventana ya no es una página: es un programa en Rust (egui) con los componentes propios que nacieron en ReelStore, en su
  propia caja (`ventana/kit`, `reelstore-ui`). Tiene todas las pantallas. Falta que el usuario elija la licencia de esa caja si
  la quiere en su propio repositorio.
- Misma prueba, misma computadora: 0,61 de un hilo (la de página 0,69, OBS 0,51) y 1,26 GB (1,54 y 1,20).
- Windows frenaba al motor cuando su ventana no era suya o no se veía: se lo pide a toda velocidad, sin eso gastaba un 40 % más.
- Si la ventana se cae, vuelve en menos de un segundo y el aire sigue.
- Arreglo que venía de antes: el primer video de un canal podía salir con un cuadro negro (5 de 12 veces en la prueba; ahora 0 de 12).
- El instalador lleva los dos programas y la barra de tareas los ve como uno. La ventana de antes queda de repuesto en esta versión.
- Falta: probarla con cámaras, micrófonos y audífonos reales.

## Lienzo y pestañas (publicado el 2026-12-27 en la 0.8.0, en GitHub y en las descargas del sitio)

- Pedido: «en el lienzo puedo mover las entradas similar a OBS? También recortes» y «los menús separados con tabs […] ya que
  aparece todo junto y no se entiende».
- Las entradas de una escena se mueven, cambian de tamaño, se recortan por cada lado, se enciman, se duplican, se ocultan y se
  fijan sobre la imagen en vivo, sin complementos. Se guarda en porcentaje (`places`). Lo que está al aire cambia una vez, al guardar.
- Cada ventana va por partes: ajustes de la escena, destino y ajustes, automático, paneles, botones, gráficos, repetición y sonido.
- Varias plataformas a la vez salen por un servidor Nodo; el estudio solo manda a una dirección.

## Formas, neón y gráficos por cámara (publicado el 2026-12-27 en la 0.8.0, en GitHub y en las descargas del sitio)

- Pedido: «recortes, en triángulo, recuadros, borde redondo, agregar colores, animaciones como neón a los lados», «el neón puede
  ser de un color o varios […] permitir seleccionarlo», «también se puede crear y modificarlo» y «asignarle también gráficos según
  la cámara que estará o está en vivo».
- Ocho formas con esquinas redondeadas, línea y luz de uno a seis colores, cuatro movimientos, alrededor o solo a los lados;
  nueve estilos listos y los propios, que se crean, cambian y borran; color de fondo de la escena.
- Lo dibuja un filtro propio en la tarjeta, sin complementos. Seis estrellas con neón animado a 1080p en una GTX 1650 suben su uso
  unos 12 puntos (2 por entrada) y no se pierde ningún cuadro; lo que no tiene forma no cuesta nada.
- Cada cámara del ATEM y cada escena tienen gráficos «mientras está al aire» y «mientras es la siguiente». Con el ATEM simulado
  entran entre 5 y 40 ms después del cambio.

## ATEM de verdad (2026-12-27, un ATEM Mini Pro ISO por USB)

- Imagen 1080p a 29,97; control por USB y por la red que abre su propio cable; cada orden en unos 40 ms. 595 cortes en 12 minutos:
  todos con su imagen y su gráfico, sin cuadros tardíos. La ventana completa también, con sus botones.
- Corregido (en la 0.9.0): un gráfico «sin animación» se quedaba 0,35 s sobre la cámara siguiente.
- El gráfico sale 1 o 2 cuadros antes que su cámara (hasta 3): la imagen tarda más que el aviso.
- Su salida USB acepta programa, la siguiente o todas juntas (orden `CAuS`, salida 1; fuentes 10010, 10011 y 9001), una a la vez; una
  cámara suelta la acepta y no la manda. Las cuatro cámaras separadas solo las graba el ATEM en su disco, por el mismo puerto.
- **Sonido (en la 0.9.0):** al agregar una cámara o capturadora se elige imagen y sonido, solo imagen o solo sonido; cada
  entrada del ATEM va apagada, encendida o con su cámara, con su volumen; se avisa si todas están apagadas.
- **Imágenes (en la 0.9.0):** se cargan en el ATEM, se ponen como Still y se sobreponen con transparencia; menos de medio
  segundo cada una, por USB y por red. El Mini Pro ISO tiene 20 lugares para imágenes y ninguno para videos: un video se pone
  encima desde el estudio y no sale por el HDMI del ATEM.
- **Corregido (en la 0.9.0):** con el ATEM controlado por USB, un micrófono podía quedar mudo y trabar el cierre del motor.
- **Pruebas duras (2026-12-27, en la 0.9.0):** 3 imágenes de 48 megapíxeles cargándose con más de 200 cortes a la vez (el más lento, 93 ms
  por USB y 34 ms por red), 300 órdenes sin sentido, abrirlo y cerrarlo 8 veces seguidas; el ATEM quedó como estaba. Corregido:
  - al cerrar de golpe el control por USB, el ATEM rechazaba la siguiente conexión unos segundos: ahora se despide;
  - preparar una imagen grande detenía los cortes; por la red se podían mandar más órdenes de las que cabían;
  - un número de imagen fuera de rango podía caer en el lugar 0; una foto de teléfono salía acostada;
  - Windows abre a veces el sonido de la cámara y no entrega nada: el estudio la vuelve a abrir solo (4 s) y, si ya sonaba y está
    al aire, no corta la imagen y lo avisa en la revisión.
- **Falta:** oír un micrófono o una cámara con sonido por el ATEM (solo se midió silencio), quitar y poner el cable al aire,
  consola y ATEM a la vez, y las cámaras 1, 3 y 4 con imagen.
- Preguntado por el usuario: grabar cámaras individuales y ver la previa del ATEM.

### Entradas más grandes que el lienzo (2026-12-28, en la 0.9.0)

- Pedido: acomodar videos e imágenes más grandes que el lienzo, o ajustarlos a la pantalla, y que se recuerde.
- Hecho: ajuste por entrada (Completa, Llenar, Estirar, A mano) en «Mover y recortar» y en «En pantalla»; con «Llenar» se arrastra
  para elegir qué parte se ve; «Tamaño original»; el último ajuste elegido vale para las nuevas y sigue tras cerrar.
- Se corrigió de paso: las fotos y los videos verticales de un teléfono entraban acostados; al acercar una imagen grande se perdía
  detalle; una imagen de más de 16 384 píxeles por lado salía en negro sin aviso.
- Falta: verlo con un teléfono real girando mientras transmite (probado con un video que cambia de tamaño al aire).

La 0.9.0 se publicó el 2026-12-28, en GitHub y en las descargas del sitio.

## Una IA que dirige (pedido el 2026-12-28, sin empezar)

Pedido: conectar una IA con oficio de videógrafo profesional que haga de switcher, ponga títulos y maneje zonas creativas.

### Quién decide qué

- **En la computadora, al instante:** cambiar según quién habla o según la música (ya existe en la automatización), los tiempos
  mínimos de cada plano y saltar una cámara caída.
- **La IA, cada pocos segundos:** mira una lámina con todas las escenas en pequeño, los niveles de sonido y lo último que se
  dijo; elige el plano que sigue, los títulos y las zonas. Tarda segundos, así que nunca es quien reacciona a una voz.
- **Si no hay internet o no contesta:** la automatización de siempre sigue sola, sin que se note al aire.

### Lo que puede y lo que no

- Puede: preparar y cambiar escenas, mostrar y quitar gráficos, escribir títulos en los diseños que ya hay, repetir una jugada,
  usar las zonas permitidas.
- No puede: salir al aire ni cortar la transmisión, tocar destinos, claves o ajustes, borrar nada, ni poner un nombre que no esté
  en la lista de personas del programa.
- Tres modos: **Sugiere** (la persona toca para aceptar), **Con permiso** (cambia cámaras sola y pregunta los títulos) y **Sola**.
  Tocar cualquier botón le quita el mando un rato.

### El oficio

- Un estilo por programa: noticias, entrevista, deporte, concierto, culto. Cada uno son reglas escritas que se pueden cambiar:
  duración de los planos, cuándo volver al plano abierto, buscar reacciones, no repetir cámara, no cortar a media palabra.
- Además, instrucciones del programa con palabras propias y la lista de quién es quién.
- **Zonas:** partes del lienzo donde puede poner cosas (título, invitado en recuadro, imagen de apoyo, publicidad) y partes que
  nunca tapa (caras, marcador, logo).

### Etapas

1. Modo Sugiere, con cámaras y títulos, y un registro de cada decisión y su porqué. Probado con programas grabados.
2. Con permiso y Sola, estilos y zonas.
3. Voz a texto en la computadora, para títulos y temas según lo que se dice.
4. Al terminar: mejores momentos y cortes verticales.

### Por decidir

- La cuenta de la IA es del usuario, y la clave la escribe en el programa. Se guarda cifrada en su computadora.
- Las imágenes pequeñas de las cámaras salen hacia el servicio de la IA: el programa lo dice antes de encenderla.
- Modelo: el más capaz decide mejor y cuesta mucho más. Se mide con programas grabados antes de elegir, con un tope de gasto por
  programa.

## Lo aprendido en el primer programa largo (2026-12-30, publicado en Nodo v0.19.0 y Nodo Estudio 0.10.0)

Dos emisiones el 2026-12-28, la primera de 7 horas y con 7 caídas de la señal, la segunda sin cortes. Lo que costó trabajo se
corrigió en el estudio y en el servidor.

- **Todo desde el estudio, sin entrar al panel.** Dos formas de conectar: con el usuario del panel (todas sus transmisiones) o
  con un enlace (solo una, para otra persona). Se agregan, cambian y quitan destinos con su clave; se eligen título, privacidad,
  calidad para todos o para uno, y qué se ve sin señal; se encienden los destinos antes de salir al aire; se crea o cambia de
  transmisión. Si alguien pega una dirección de envío donde va el enlace, el estudio lo dice y la ofrece como destino.
- **Escenas como en vMix:** arrastrar y soltar, orden a mano y grupos con su pestaña.
- **Preview y Program quedan fijos;** solo se desplazan los controles, y la imagen no se pone lenta al bajar.
- **Cambio automático de cámaras de tres clases,** cada una con su propia lista: solo escenas, solo ATEM, o las dos en una lista.
  El del ATEM va a la vez que el de las escenas o el canal. Tocar a mano lo pone en pausa. También en el teléfono.
- **Avisos:** destinos encendidos sin haber salido al aire, y la última media hora antes del límite de 8 horas de Facebook.
- **Una imagen encima en dos toques** desde «En vivo».
- **Registro de cortes:** cada caída, vuelta y cambio de red con su hora, y se guardan los seis registros anteriores. La causa
  de las 7 caídas no se supo porque el registro no lo decía.
- **Servidor:** al encender sin señal ya no salen los últimos segundos del programa anterior, y al empezar el programa el cartel
  se quita a los 3 segundos, no a los 8. Tras un corte siguen siendo 8.
- **Una mano en el ATEM:** quien toca el switcher justo cuando el automático cambia siempre queda con el control.

La versión vieja del servidor no acepta los cambios nuevos, y el estudio lo dice.

## Uniones y pantalla verde (pedido y hecho el 2026-12-30, en `main` del estudio, sin publicar)

Cámaras unidas por corte, degradado o fusión con ancho ajustable, bordes difuminados y pantalla verde (verde, azul u otro color,
tomado de la imagen). Lo que viene sin fondo se respeta. Falta probarlo con una tela y una cámara de verdad.
