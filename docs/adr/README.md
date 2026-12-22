# Registros de decisiones de arquitectura (ADR)

Una página corta por decisión que cuesta cambiar: qué se decidió, por qué y qué consecuencias trae. Sirven para que quien
llegue después (o una sesión nueva) no tenga que adivinar ni volver a discutir lo ya resuelto.

Cómo se usa:

- Un archivo por decisión: `NNNN-titulo-corto.md`, con el siguiente número libre. No se renumeran ni se borran.
- Si una decisión cambia, se escribe otra y la anterior pasa a «Reemplazada por ADR-NNNN»; así queda la historia.
- Estados: **Propuesta**, **Aceptada**, **Reemplazada**.
- Se parte de [`plantilla.md`](plantilla.md). Texto en español; nombres de código y rutas, como están en el repo.
- Las decisiones aún sin tomar siguen en `.claude/plan/tablero-iptv.md` (sección «Decisiones abiertas»); al tomarlas, pasan aquí.

| N.º | Decisión | Estado |
|---|---|---|
| [0001](0001-modulos-que-el-nucleo-nunca-importa.md) | Los módulos se enchufan por interfaz y el núcleo nunca los importa | Aceptada |
| [0002](0002-una-sola-binaria-con-el-panel-embebido.md) | Un solo binario por edición, con el panel embebido y sin CGO | Aceptada |
| [0003](0003-la-app-solo-habla-con-servidores-nodo-firmados.md) | La app solo habla con servidores Nodo, verificados por firma Ed25519 | Aceptada |
| [0004](0004-el-operador-decide-la-entrega.md) | El operador decide cómo se entrega cada canal; el usuario no elige | Aceptada |
| [0005](0005-cuenta-xtream-como-excepcion.md) | Cuenta Xtream en la app como única excepción a «solo servidores Nodo» | Aceptada |
