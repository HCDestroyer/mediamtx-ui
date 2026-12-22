package com.nodo.tv.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import com.nodo.tv.data.NetProgress
import java.util.Locale

private val NET_STEPS = listOf(
    Triple("rtt", "Respuesta del servidor", "Cuánto tarda un mensaje en ir al servidor de canales y volver."),
    Triple("jitter", "Estabilidad", "Cuánto varía esa respuesta. Si varía mucho, la imagen puede cortarse."),
    Triple("down", "Velocidad de bajada", "Descargamos datos del servidor, como si fueran video."),
)

/** Prueba de red: each measure with what it means, live while it runs, and a verdict at the end. */
@Composable
internal fun NetScreen(p: NetProgress?, tv: Boolean, onAgain: () -> Unit, onClose: () -> Unit, upright: Boolean = false, backPicked: Boolean = false) {
    val r = p?.result
    Column(
        Modifier.fillMaxSize().background(if (upright) C.ink else C.ink.copy(alpha = 0.97f))
            .then(if (upright) Modifier.verticalScroll(rememberScrollState()) else Modifier)
            .padding(horizontal = px(if (upright) 28 else 64), vertical = px(if (upright) 28 else 40)),
        verticalArrangement = Arrangement.spacedBy(px(16)),
    ) {
        if (upright) BackBar("Prueba de red", onClose, null, tv) else T("Prueba de red", 38, weight = FontWeight.Black)
        val channel = p?.via == "canal"
        T(
            if (channel) "Mide la conexión de este equipo con el servidor Xtream. La velocidad se mide con el canal que estaba viendo, que se pausa unos segundos y vuelve solo."
            else "Mide la conexión de este equipo con el servidor de Nodo. El resultado también llega al operador.",
            19, C.soft,
        )
        Spacer(Modifier.height(px(6)))
        NET_STEPS.forEach { (key, title, general) ->
            val text = when {
                !channel || key != "down" -> general
                r != null && r.needMbps > 0 -> "El canal necesita %.1f Mbps para verse sin cortes: %s".format(Locale.US, r.needMbps,
                    if (r.keepsUp) "llega completo." else "llega más lento de lo que se ve.")
                else -> "Leemos el canal como lo haría el reproductor: no pasa de lo que el servidor manda para ese canal."
            }
            val pings = p?.pings.orEmpty()
            val tail = if (pings.size > 1) pings.drop(1) else pings
            val (value, state) = when (key) {
                "rtt" -> when {
                    r != null -> "${r.rttMs} ms" to grade(r.rttMs <= 60, r.rttMs <= 150)
                    tail.isNotEmpty() -> "${tail.sorted()[tail.size / 2].toInt()} ms" to 0
                    else -> "" to 0
                }
                "jitter" -> when {
                    r != null -> "± ${r.jitterMs} ms" to grade(r.jitterMs <= 15, r.jitterMs <= 40)
                    else -> "" to 0
                }
                else -> when {
                    r != null -> "%.1f Mbps".format(Locale.US, r.downMbps) to when {
                        r.channelOnly && r.needMbps > 0 -> if (r.keepsUp) 1 else 3
                        r.channelOnly -> grade(r.downMbps >= 3, r.downMbps >= 1.5)
                        else -> grade(r.downMbps >= 10, r.downMbps >= 5)
                    }
                    p != null && p.downSec > 0 -> "%.1f Mbps".format(Locale.US, p.downBytes * 8 / p.downSec / 1e6) to 0
                    else -> "" to 0
                }
            }
            val running = p != null && r == null && p.phase != "error" && ((key == "rtt" && p.phase == "rtt") || (key == "down" && p.phase == "down") || (key == "jitter" && p.phase == "rtt"))
            Row(
                Modifier.fillMaxWidth().background(if (upright) C.chip else C.panel, RoundedCornerShape(px(22))).padding(horizontal = px(if (upright) 20 else 26), vertical = px(18)),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(px(if (upright) 14 else 20)),
            ) {
                Box(Modifier.size(px(16)).background(when (state) { 1 -> C.green; 2 -> C.gold; 3 -> C.red; else -> if (running) C.gold.copy(alpha = 0.5f) else C.chip }, CircleShape))
                Column(Modifier.weight(1f)) {
                    T(title, 22, weight = FontWeight.Black)
                    T(text, 16, C.muted, maxLines = if (upright) 4 else 2)
                }
                T(value.ifEmpty { if (running) "midiendo…" else "—" }, 26, if (value.isEmpty()) C.muted else C.text, FontWeight.Black)
            }
        }
        val verdict = when {
            p?.phase == "error" -> p.error
            r == null -> "Midiendo… tarda unos segundos."
            r.verdict == "buena" && r.channelOnly -> "Conexión buena: el canal llega sin problema."
            r.verdict == "lenta" && r.channelOnly -> "El canal llega lento: puede haber cortes. Acerque el equipo al módem o use cable."
            r.verdict == "buena" -> "Conexión buena: los canales en HD se ven sin cortes."
            r.verdict == "justa" -> "Conexión justa: alcanza para HD, con poco margen si otros equipos usan internet."
            r.verdict == "inestable" -> "La conexión varía mucho: el equipo guardará más video de reserva para evitar cortes."
            else -> "Conexión lenta: puede haber cortes en canales HD. Acerque el equipo al módem o use cable."
        }
        T(verdict, 22, if (r?.verdict == "buena") C.green else C.gold, FontWeight.Black)
        if (upright) {
            // Standing up the buttons go full width under the verdict, easy to reach with the thumb.
            Spacer(Modifier.height(px(8)))
            Box(Modifier.fillMaxWidth().background(C.gold, RoundedCornerShape(px(28))).clickable(onClick = onAgain).padding(vertical = px(16)), contentAlignment = Alignment.Center) {
                T("Repetir la prueba", 20, C.ink, FontWeight.Black)
            }
            return@Column
        }
        Spacer(Modifier.weight(1f))
        // With a remote a gold ring marks the button OK presses; ‹ › move it, Atrás always goes back.
        val ring = Modifier.border(px(4), C.gold, RoundedCornerShape(px(34))).padding(px(6))
        val noRing = Modifier.padding(px(10))
        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(if (tv && !backPicked) ring else noRing) {
                Box(Modifier.background(C.gold, RoundedCornerShape(px(28))).clickable(onClick = onAgain).padding(horizontal = px(26), vertical = px(14))) {
                    T("Repetir la prueba", 20, C.ink, FontWeight.Black)
                }
            }
            Box(if (tv && backPicked) ring else noRing) {
                Box(Modifier.background(C.chip, RoundedCornerShape(px(28))).clickable(onClick = onClose).padding(horizontal = px(26), vertical = px(14))) {
                    T("Volver", 20, weight = FontWeight.Black)
                }
            }
        }
        if (tv) T("‹ ›: elegir · OK: pulsar · Atrás: volver", 15, C.muted)
    }
}

private fun grade(good: Boolean, fair: Boolean) = if (good) 1 else if (fair) 2 else 3
