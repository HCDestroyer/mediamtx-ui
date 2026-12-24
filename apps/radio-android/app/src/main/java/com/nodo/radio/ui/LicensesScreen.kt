package com.nodo.radio.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.nodo.radio.R

/** The notices and licences of what the app carries from others (assets/licencias.txt). */
@Composable
fun LicensesScreen(onBack: () -> Unit) {
    val context = LocalContext.current
    val parts = remember {
        context.assets.open("licencias.txt").bufferedReader().use { it.readText() }.split(Regex("\\n\\s*\\n")).filter { it.isNotBlank() }
    }
    BackHandler { onBack() }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(20.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        item { TextButton(onBack) { Text(stringResource(R.string.back)) } }
        item { Text(stringResource(R.string.licenses), Modifier.semantics { heading() }, fontSize = 24.sp, lineHeight = 29.sp, fontWeight = FontWeight.Black) }
        // The lines of a licence are cut for a wide page: here they follow on.
        items(parts) { Text(it.trim().replace(Regex("\\n[ \\t]*"), if (it.length < 700 && "Licencia:" in it) "\n" else " "), color = Muted, fontSize = 13.sp, lineHeight = 19.sp) }
    }
}
