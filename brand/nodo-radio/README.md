# Nodo Radio: identidad

El logo es Pantallín convertido en radio, sobre el cuadrado verde lima (`#b8ff3d`) con negro pantalla (`#0b0c0f`) y gris
cuerpo (`#2b2d33`), la misma paleta de Nodo Play. La tipografía del nombre es Nunito ExtraBold, convertida a trazos.

| Carpeta | Contenido |
| --- | --- |
| `svg/` | Fuentes vectoriales: marca (`mark`), figura sola sobre oscuro y sobre claro, monocromos negro y blanco, logos horizontal y vertical (oscuro y claro), maskable y capas adaptativas de Android. |
| `png/` | Iconos de 16 a 1024 px, redondos y maskable de 192 y 512, monocromos, figura sola y los logos con nombre a 4x. |
| `backgrounds/` | Pantalla de carga vertical (1080x1920) y horizontal (1920x1080), tarjeta para redes (1200x630), banner de TV (640x360) y dos fondos de pantalla. |
| `android/res/` | `mipmap-*` con `ic_launcher`, `ic_launcher_round` y `ic_launcher_foreground`, el icono adaptativo y el color de fondo, listos para copiar a un `res/`. |
| `app/` | `nodo-radio.ico` (16 a 256 px) para el programa de Windows, `favicon.ico`, `favicon.svg`, `apple-touch-icon.png` y las imágenes del instalador (`installer-side.bmp` e `installer-header.bmp`). |

## Uso

- Por debajo de 48 px se usa siempre la marca (`mark`), sin nombre.
- Sobre fondo oscuro, el logo con nombre oscuro. Sobre fondo claro, el claro (el verde se oscurece para que se lea).
- Para un solo color (sellos, grabado, fax) están los monocromos: la pantalla, la perilla y los puntos quedan vacíos.
- No se estira ni se gira, y la antena siempre apunta arriba a la derecha.

## Regenerar

```sh
python3 scripts/brand/radio_logo.py tv-apps/launcher/nunito-latin.woff2   # SVG (necesita fontTools y brotli)
node scripts/brand/render-radio-logo.cjs                                  # PNG, ICO y recursos de Android (playwright y ImageMagick)
node scripts/brand/render-radio-installer.cjs                             # imágenes del instalador de la cabina (playwright)
```
