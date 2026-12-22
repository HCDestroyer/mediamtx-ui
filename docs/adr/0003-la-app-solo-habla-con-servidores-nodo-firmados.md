# ADR-0003 · La app solo habla con servidores Nodo, verificados por firma Ed25519

- **Estado:** Aceptada
- **Fecha:** fase 3 del plan (app Android)
- **Quién decidió:** dueño del proyecto

## Contexto

La app de TV va en cajas y televisores del abonado y se entrega con la marca del operador. Si pudiera abrir cualquier servidor,
un abonado podría usarla con listas de terceros y el operador perdería el control de su servicio.

## Decisión

La app pide `GET /nodo/v1/sitio` y verifica la firma Ed25519 del descriptor con las claves públicas del operador que lleva
grabadas (`NODO_SITE_KEYS`; varias permiten rotar la clave). Si no valida, muestra «Este servidor no es de su proveedor» y no
sigue. El servidor firma con una clave propia (`keyFile` en el módulo `iptv`); todos los nodos de un operador llevan la misma.
Una compilación de prueba sin claves se conecta a cualquier Nodo y lo avisa en «Mi cuenta» y en el menú técnico. Una
compilación de release exige `NODO_SITE_KEYS`.

## Consecuencias

- Sin M3U ni URLs de terceros dentro de la app (con la única excepción del ADR-0005).
- La clave privada del sitio es un secreto del operador: perderla obliga a reinstalar las apps con una clave nueva.
- La clave de firma del APK va fuera del repo y con copia: un APK firmado con otra clave no actualiza al anterior.

## Alternativas descartadas

Confiar en la dirección del servidor (se falsifica); un servidor central de verificación (un punto de falla ajeno al nodo).
