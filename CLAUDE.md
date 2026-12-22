# Reglas del proyecto

- Las respuestas al usuario van siempre en español: mensajes, resúmenes, preguntas, botones e informes entre sesiones.
- El código, los identificadores, los comentarios del código y los mensajes de commit siguen en inglés, como el resto del repo.
- Los textos de la interfaz del panel van en español (`src/i18n/es.ts`).
- Ningún archivo de código propio pasa de 800 líneas. Al acercarse al límite se parte por tema en archivos más pequeños (unas 300 a 500 líneas cada uno), moviendo el código sin cambiar su comportamiento. Quedan fuera el código de terceros (`agent/third_party/`, `qrcode.js`, los `.min.js`), el panel compilado (`agent/internal/web/dist/`) y `tv.js`, que se genera desde `agent/modules/iptv/tvsrc/` con `node scripts/build-tv-js.mjs`. Lo verifica `src/core/repoRules.test.ts`.
- El panel usa los componentes de HeroUI (`@heroui/react`): nada de `<button>`, `<input>`, `<select>` ni `<textarea>` nativos. La única excepción es un `<input type="file">` oculto que se abre desde un botón de HeroUI, con un comentario `native:` que diga por qué. También lo verifica `src/core/repoRules.test.ts`.
