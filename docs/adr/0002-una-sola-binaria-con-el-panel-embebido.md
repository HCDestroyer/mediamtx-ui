# ADR-0002 · Un solo binario por edición, con el panel embebido y sin CGO

- **Estado:** Aceptada
- **Fecha:** 2026 (antes de v0.6)
- **Quién decidió:** dueño del proyecto

## Contexto

Los nodos se instalan en servidores y cajas pequeñas por personas que no son desarrolladores, con un instalador y
actualizaciones desde el propio nodo. Cada pieza extra (un servidor web, una base instalada aparte, un runtime) es algo más
que puede fallar o quedar desactualizado.

## Decisión

El agente es un binario Go por edición que lleva el panel React dentro (`agent/internal/web/dist`, `go:embed`). Las bases son
SQLite en Go puro (`modernc.org/sqlite`, WAL), sin CGO, de modo que se compila de forma cruzada con `CGO_ENABLED=0`. FFmpeg es
opcional y solo actúa como adaptador de protocolos (`-c copy`).

## Consecuencias

- Instalar y actualizar es copiar un archivo; `rollback` y `restore-db` operan sobre archivos conocidos.
- No hay `-race` sin CGO en máquinas sin compilador: la CI lo corre (`go test -race`).
- El panel embebido queda tan viejo como la última construcción de `dist`; se regenera con `scripts/build-agent.sh` al liberar.
- Las bases se copian con `VACUUM INTO` (consistentes y en uso) antes de migrar y al actualizar.

## Alternativas descartadas

Panel y agente como servicios separados (dos cosas que desplegar y versionar); SQLite con CGO (compilación cruzada más
difícil); una base servidor (operación pesada para un nodo de hotel).
