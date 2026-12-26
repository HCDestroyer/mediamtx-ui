# Nodo Estudio: la app móvil para producir en vivo

Pedido del usuario (2026-12-26): una versión para Android que mejore lo probado con Moblin, con modo estudio como el de
OBS, elección del audio (consola, micrófonos y otros equipos), interfaz parecida a Switcher Studio, cámaras de otros
iPhone, ATEM y otras capturadoras, y Accsoon SeeMo. Estado: propuesta, nada empezado.

## Una app, dos papeles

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

## Etapas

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
