# Propuesta a Argos: datos de pago en el estado de cuenta (contrato 0.4.0 → 0.5.0)

Estado: **borrador, sin enviar**. Se manda solo con el visto bueno del usuario y se cambia el contrato con PR enlazados
en los dos repos, palabra por palabra.

## Qué se pide

Cuatro campos **opcionales** en la respuesta de `GET /iptv/abonados/{servicio_id}/estado-cuenta` (§4.2 del contrato, el estado de cuenta que
Nodo pide a Argos). Si Argos no los manda, Nodo usa los de su propia configuración (panel → IPTV → Ajustes → «Cómo pagan los
abonados»); si los manda, ganan los de Argos, campo por campo.

| Campo | Tipo | Para qué |
| --- | --- | --- |
| `telefono_soporte` | string | Teléfono que la TV muestra en pago, recordatorio y errores. Reemplaza al de Nodo. |
| `instrucciones_pago` | string, ≤ 200 | Una línea: «Pague en el banco, en agencias o por transferencia». |
| `cuentas_pago` | lista, ≤ 6, de `{banco, tipo?, numero, titular?}` | Cuentas para depositar, tal como se muestran. |
| `qr_pago` | string, ≤ 600 | Texto que la TV dibuja como QR (la página de pago del abonado o el QR del banco). Si falta, la TV usa `enlace_pago`. |

Ninguno es obligatorio y no cambia nada de lo existente: es compatible hacia atrás (versión menor).

## Lo que ya hace Nodo

- Lee los cuatro campos si llegan (`agent/modules/iptv/account.go`, `argosStatement`).
- Valida tamaños: lo que se pase se ignora, no rompe la pantalla.
- La TV (`/tv/`) los muestra en la pantalla de pago y en el recordatorio.

## Preguntas para Argos

1. ¿Las cuentas son por empresa (iguales para todos) o pueden ser por zona o sucursal del abonado?
2. ¿El QR del banco lo tienen como texto (EMV/QR interbancario) o solo como imagen? Si es imagen, haría falta un
   campo más (`qr_pago_imagen`, data URL ≤ 160 KB) o una URL https que Nodo descargue y guarde.
