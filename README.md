# Nodo Play · material de marketing

Rama `marketing`: logo, mascota (Pantallín), manual de marca, video promocional y capturas del panel.
Es una rama aparte, sin el código de la app.

| Carpeta | Contenido |
| --- | --- |
| `brand/svg/` | Logos y mascota en vectores. **Son los archivos editables**: se abren en Illustrator, Figma o Inkscape. |
| `brand/png/` | Exportados listos para usar (ícono de app 1024 a 16 px, lockups, mono, marca de agua, Pantallín plano y 3D). |
| `brand/favicon.ico` | Favicon (16, 32 y 48 px). |
| `brand/manual-de-marca.pdf` | Manual: casos de uso, tamaños y tamaños mínimos, adaptación por fondo, colores y reglas. |
| `brand/hoja-de-marca.html` | El mismo manual en HTML (usa las carpetas `png/` de al lado). |
| `brand/editables/` | `build.py` genera todos los SVG; `export.js` los pasa a PNG; `capturas.js` captura el panel en modo demo. |
| `video/` | `NODO_PLAY_promo_1080p.mp4` (app, 41 s, motion graphics basados en las capturas reales de Nodo TV de la rama `publicidad`, con Pantallín animado: `PantallinVivo.tsx`) y `NODO_PANEL_promo_1080p.mp4` (panel, 42 s, con la captura real del panel IPTV de la rama `publicidad`), ambos 1080p. `editable/` trae las composiciones Remotion (`PromoNodo` y `PromoPanel`), la mezcla de audio (`mix.py app` y `mix.py panel`) y los guiones de voz. |
| `capturas/` | Capturas del panel de Nodo (modo demo, tema oscuro): inicio, rutas, canal, servicios y móvil. |

## Colores
Grafito `#2b2d33` · Negro pantalla `#0b0c0f` · Lima `#b8ff3d` · Blanco `#ffffff` · Contorno `#6a6f7d` (solo sobre fondo oscuro).

## Regenerar el logo
```
python brand/editables/build.py    # escribe los SVG
node brand/editables/export.js     # los pasa a PNG (requiere @resvg/resvg-js)
```
Los logos son geometría pura (el nombre y la palabra PLAY están dibujados con trazos), así que no dependen de fuentes.

## Notas
- Es un borrador de diseño, no una marca registrada. Falta confirmar que "Nodo" y "Nodo Play" estén libres.
- Solo está dibujado el apellido PLAY; VIVO, GO y STUDIO no.
- Las capturas del panel muestran el logo azul actual de la app; si se adopta esta marca, hay que cambiar el ícono dentro de la app.
- La voz del video se genera con VoiceStudio local (clonada de la voz de Utz Go). No se incluye el audio de referencia.
- `PromoNodo.tsx` es la composición del video; vive en el proyecto Remotion `publi/video` (copia de referencia, no corre sola).
