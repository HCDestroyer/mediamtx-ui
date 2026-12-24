package com.nodo.radio.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.nodo.radio.R
import com.nodo.radio.core.Booth

@Composable
fun HomeScreen(booths: List<Booth>, onOpen: (Booth) -> Unit, onRemove: (Booth) -> Unit, go: (Screen) -> Unit) {
    var removing by remember { mutableStateOf<Booth?>(null) }
    Page(stringResource(if (booths.isEmpty()) R.string.home_empty_title else R.string.home_title)) {
        if (booths.isEmpty()) Help(stringResource(R.string.home_empty_text))
        for (b in booths) {
            Row(
                Modifier.fillMaxWidth().clip(RoundedCornerShape(20.dp)).background(Surface).clickable(role = Role.Button) { onOpen(b) }.padding(start = 18.dp, top = 12.dp, bottom = 12.dp, end = 6.dp),
                Arrangement.spacedBy(8.dp), Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f)) {
                    Text(b.name, fontSize = 18.sp, fontWeight = FontWeight.Bold)
                    Text(stringResource(if (b.cloud.isEmpty()) R.string.home_lan_kind else R.string.home_cloud_kind), color = Muted, fontSize = 14.sp)
                }
                TextButton({ removing = b }) { Text(stringResource(R.string.home_remove), color = Muted) }
            }
        }
        Main(stringResource(R.string.home_scan)) { go(Screen.Scan) }
        Other(stringResource(R.string.home_typed)) { go(Screen.Pair(null)) }
        Other(stringResource(R.string.home_cloud)) { go(Screen.Cloud) }
    }
    removing?.let { b ->
        AlertDialog(
            { removing = null },
            confirmButton = { TextButton({ removing = null; onRemove(b) }) { Text(stringResource(R.string.home_remove)) } },
            dismissButton = { TextButton({ removing = null }) { Text(stringResource(R.string.cancel)) } },
            title = { Text(stringResource(R.string.home_remove_title, b.name)) },
            text = { Text(stringResource(R.string.home_remove_text)) },
        )
    }
}
