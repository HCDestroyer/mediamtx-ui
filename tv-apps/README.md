# Nodo Play (Nodo TV) para LG y Samsung

La app se llama **Nodo Play** en los televisores, con el ícono de Pantallín sobre cuadro lima (marca en la rama
`marketing`: `brand/`). En el código y en esta guía sigue llamándose Nodo TV.

La app de TV es un **lanzador**: pide una vez la dirección del servidor Nodo, la recuerda y abre la
Nodo TV que el propio servidor sirve en `http://<servidor>:<puerto de abonados>/tv/`. Por eso la app no
se vuelve a instalar cuando Nodo se actualiza: los cambios llegan con Nodo.

**Otro servidor (sin Nodo).** Para el abonado cuyo proveedor solo tiene Xtream, el lanzador ofrece **Otro servidor**:
abre la copia de Nodo TV que trae el paquete (`tv/`): el abonado escribe la dirección de su servidor, el servicio de
Nodo dice si está habilitado («Habilitado en las apps») y, si lo está, la TV se conecta directo con el usuario y la
contraseña de la línea; si no, avisa que ese servidor no tiene licencia activa de Nodo. La próxima vez entra sola. Sale del paquete solo si se arma con `NODO_SERVICE_URL` (la misma variable del
repositorio que usan las versiones): `NODO_SERVICE_URL=https://<servicio> bash tv-apps/build.sh`. Los cambios de
ese modo llegan reinstalando la app.

- `launcher/`: la pantalla del lanzador (HTML, CSS y JS simples, sin compilar).
- `webos/`: manifiesto `appinfo.json` e iconos de LG webOS.
- `tizen/`: manifiesto `config.xml` e icono de Samsung Tizen.
- `build.sh`: arma `build/webos` y `build/tizen` y, si están instaladas las herramientas, los paquetes.

Android (teléfonos, Android TV, cajas y Fire TV) tiene su app nativa con multicast en `apps/android`.

## Arranque (igual que la app Android)

- Con un servidor guardado, o el que trae el paquete, entra solo («Conectando con…», 2,5 s; una tecla para cambiarlo).
- Si no, pide «la dirección de su proveedor» y muestra los **servidores guardados** para elegir o quitar.
- Flechas del control para moverse; Atrás vuelve al servidor en uso o cierra la app.
- Para un operador: `NODO_SERVER=10.0.0.1:8080 bash tv-apps/build.sh` arma el paquete con su servidor ya puesto.

En LG (webOS) Nodo TV reproduce con el reproductor de la propia TV y no con hls.js: en una LG webOS 5, hls.js rayaba
la imagen de a ratos y el reproductor de la TV no. `&player=hlsjs` en la dirección vuelve a hls.js para comparar.

Los TV de 2020 (LG webOS 5, Tizen viejo) traen Chrome 68: Nodo TV dibuja el foco y los espacios de las filas con un
respaldo propio cuando el navegador no los tiene.

## Cómo la ve el abonado

1. Abre **Nodo TV**. La primera vez escribe la dirección que le da el proveedor (por ejemplo `10.0.0.1:8080`).
2. Aparece el código del equipo. El técnico lo habilita en el panel (**IPTV → Equipos por habilitar**) o
   escribe en el TV el usuario y la contraseña del abonado.
3. Las veces siguientes la app entra sola en 2,5 segundos. Para cambiar de servidor: una tecla durante
   "Conectando…", o el enlace **Cambiar servidor** que muestra Nodo TV en las pantallas de código y de aviso.

El equipo se registra con su tipo (`webos` o `tizen`), así el panel muestra qué TV es.

## LG webOS

1. Instalar el [webOS TV CLI](https://webostv.developer.lge.com/develop/tools/cli-installation) (`ares-*`): `npm install -g @webos-tools/cli`.
2. `bash tv-apps/build.sh` deja `tv-apps/build/com.nodo.tv_0.4.0_all.ipk`.
3. En el TV: activar el **Developer Mode** (app de LG Content Store, con una cuenta de desarrollador LG),
   después `ares-setup-device` con la IP del TV y `ares-install -d <tv> tv-apps/build/com.nodo.tv_0.4.0_all.ipk`.
   El modo desarrollador caduca a las 50 horas y se renueva desde la misma app.
4. Para muchos TV sin modo desarrollador, la vía es publicar la app en LG Content Store (privada o
   pública) o el modo hotel/Pro:Centric del TV.

## Samsung Tizen

1. Instalar **Tizen Studio** con la extensión TV y crear un perfil de certificado Samsung
   (Certificate Manager) con el DUID del TV.
2. `TIZEN_PROFILE=<perfil> bash tv-apps/build.sh` deja `tv-apps/build/NodoTV.wgt` firmado.
3. En el TV: Apps → teclear `12345` → **Developer mode** encendido con la IP del PC, reiniciar el TV;
   luego `sdb connect <ip del tv>` y `tizen install -n tv-apps/build/NodoTV.wgt -t <tv>`.
4. Para muchos TV, la vía es Samsung Apps TV Seller Office o el modo hotel (Samsung LYNK/HBU) del TV.

## Qué hay que probar en un TV real

Probado en una LG webOS 5 (2020, Chrome 68, por Wi-Fi), con un partido en vivo de unas tres horas:

- El lanzador instala, recuerda el servidor y abre su Nodo TV; también reconoce la tecla para cambiar de servidor.
- El video arranca con el reproductor de la TV y con hls.js. Con hls.js se vio rayado de a ratos; con el de la TV,
  limpio, por eso LG usa el suyo.
- El abonado cambió de canal con el control durante el partido.
- La memoria: con el reproductor de la TV la página usa unos 55 MB; con hls.js, unos 100 MB.

Falta:

- Samsung: todo. Los números y Canal +/− se registran en el lanzador; hay que confirmar que siguen llegando dentro
  de la página del servidor.
- LG: Atrás y Canal +/− uno por uno, y «Otro servidor» con una línea real.
- Que el aviso de pantallas en uso y la pantalla de pago se lean bien a 3 metros.
