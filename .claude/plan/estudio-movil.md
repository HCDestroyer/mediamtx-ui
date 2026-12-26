# Nodo Estudio: producir en vivo, primero en la computadora y después en el móvil

Pedido del usuario (2026-12-26): mejorar lo probado con Moblin, con modo estudio como el de OBS, elección del audio
(consola, micrófonos y otros equipos), interfaz parecida a Switcher Studio, cámaras de otros iPhone, ATEM y otras
capturadoras, y Accsoon SeeMo. El mismo día pidió **empezar por el escritorio** y tomar como base las ideas de midulive y
OBS Rust. Estado: propuesta; solo hay mediciones, ningún código.

## Escritorio primero

El ATEM y las capturadoras entran por USB sin las trabas de iOS, los teléfonos ya sirven de cámara con Moblin y se puede
probar todo en una PC.

### Motor: Chromium medido, Rust preferido

Medido en un i7-8700K con GTX 1650: cámaras simuladas NV12 1080p30 desde la memoria, mezcla WebGL2 y H.264 por hardware
a 1080p30. Edge 159, el mismo motor que WebView2. Sin contar MJPEG, interfaz ni sonido.

| Cámaras | Cuadros | Procesador (1 = un hilo de 12) | Memoria | Tarjeta gráfica |
|---|---|---|---|---|
| 1 | 240/240 | 0,30 | 465 MB | 27 % |
| 4 | 240/240 | 0,47 | 528 MB | 38 % |
| 8 | 240/240 | 0,74 | 616 MB | 60 % |
| 4, minimizado | 240/240 | 0,45 | 570 MB | 35 % |

La tarjeta ya marcaba 26 % sin la prueba. La comparación con FFmpeg por CUDA no vale: no sostuvo el tiempo real.

Chromium alcanza, pero deja fuera cosas que un estudio necesita: aquí no codifica HEVC, no da las tarjetas DeckLink ni NDI,
el motor se actualiza solo y un fallo de la página cortaría la transmisión. Propuesta: **motor propio en Rust, en un proceso
aparte, e interfaz con HeroUI**. Si la interfaz se cierra, la transmisión sigue.

- Video: `wgpu` (MIT o Apache‑2.0) o Direct3D 11; captura con Media Foundation y `windows-capture` (MIT); codificador por
  hardware. Sonido: WASAPI. Red: `agent/uplink`, SRT y RTMP que ya tenemos.
- Primer paso: repetir la tabla con el motor nativo. Si no mejora con claridad, se vuelve a decidir.

### midulive y OBS Rust

| | midulive | OBS Rust |
|---|---|---|
| Licencia | GPL‑3.0, con crédito obligatorio en «Acerca de» | GPL‑2.0 |
| Sistemas | solo macOS | Windows, macOS y Linux |
| Estado | v0.5.0, nació en noviembre de 2026 | v1.1.2, 22,6 % de la app pasada a Rust, cambia a diario |

Las funciones y las ideas se pueden tomar; el código no, mientras Nodo Estudio sea cerrado. La otra vía es publicar el
estudio como programa libre aparte, que hable con Nodo por la red: entonces sí se puede partir de su código. Decide el
usuario.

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
7. **ATEM** a la par: cortes desde cualquiera de los dos y el mismo aviso de «al aire».
8. **Escena de emergencia** automática cuando se cae la cámara al aire.
9. **Grabar cada cámara por separado** y repetición instantánea.
10. **Mando desde el móvil**: cortar y mover el volumen desde el teléfono o la tableta.
11. **Ensayo**: todo como en vivo, sin publicar.
12. **Sincronía**: medir el retardo de cada cámara y micrófono con una palmada y corregirlo.

### Etapas del escritorio

1. Motor: cámaras, capturadoras y ATEM por USB, pantalla, imágenes y texto; previa y programa con corte y fundido;
   mezclador de audio; salida por varias conexiones y grabación.
2. Teléfonos como cámaras, relevo en el servidor, lienzo vertical y revisión previa.
3. Control del ATEM por red, mando desde el móvil, cámaras por separado y repetición.
4. Radio con imagen, importar escenas de OBS, DeckLink y NDI según sus licencias.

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
- Control del ATEM por red: sofie-atem-connection (MIT) como referencia del protocolo.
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
