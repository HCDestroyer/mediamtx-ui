package com.nodo.radio.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.nodo.radio.R
import com.nodo.radio.core.Booth
import com.nodo.radio.core.Finder
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext

private sealed class Phase {
    data object Finding : Phase()
    data class Here(val booth: Booth, val attempt: Int) : Phase()
    data object Lost : Phase()
    data object Gone : Phase()
}

/** One booth: finds it, opens its page, and when it is lost keeps looking until it comes back. */
@Composable
fun BoothScreen(booth: Booth, onLeave: () -> Unit, onMoved: (Booth) -> Unit, onPairAgain: () -> Unit) {
    var known by remember { mutableStateOf(booth) }
    var phase by remember { mutableStateOf<Phase>(Phase.Finding) }
    var attempt by remember { mutableIntStateOf(0) }
    LaunchedEffect(attempt) {
        if (known.cloud.isNotEmpty()) { // its page is the one that knows; after a failure, let the network breathe
            if (attempt > 0) { phase = Phase.Lost; delay(4000) }
            phase = Phase.Here(known, attempt)
            return@LaunchedEffect
        }
        while (true) {
            when (val at = withContext(Dispatchers.IO) { Finder.locate(known) }) {
                is Finder.Place.Here -> {
                    if (at.booth != known) { known = at.booth; onMoved(at.booth) }
                    phase = Phase.Here(at.booth, attempt)
                    return@LaunchedEffect
                }
                Finder.Place.Gone -> { phase = Phase.Gone; return@LaunchedEffect }
                Finder.Place.Lost -> { phase = Phase.Lost; delay(3000) }
            }
        }
    }
    when (val p = phase) {
        is Phase.Here -> BoothPage(p.booth, p.attempt, onLeave) { phase = Phase.Finding; attempt++ }
        else -> {
            BackHandler { onLeave() }
            Column(Modifier.fillMaxSize().padding(28.dp), Arrangement.spacedBy(16.dp, Alignment.CenterVertically), Alignment.CenterHorizontally) {
                Mark(72)
                when (p) {
                    Phase.Gone -> {
                        Said(stringResource(R.string.booth_gone), stringResource(R.string.booth_gone_text))
                        Main(stringResource(R.string.home_scan)) { onPairAgain() }
                    }
                    Phase.Lost -> {
                        Said(stringResource(R.string.booth_lost), stringResource(if (known.cloud.isEmpty()) R.string.booth_lost_text else R.string.booth_lost_cloud))
                        CircularProgressIndicator()
                    }
                    else -> {
                        Text(stringResource(R.string.booth_finding, known.name), textAlign = TextAlign.Center)
                        CircularProgressIndicator()
                    }
                }
                Other(stringResource(R.string.back), onLeave)
            }
        }
    }
}

@Composable
fun Said(title: String, text: String) {
    Text(title, fontSize = 21.sp, lineHeight = 26.sp, textAlign = TextAlign.Center)
    Text(text, color = Muted, fontSize = 15.sp, lineHeight = 21.sp, textAlign = TextAlign.Center)
}
