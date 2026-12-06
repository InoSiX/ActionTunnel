package app.actiontunnel

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Warning
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.DialogProperties

// Critical events (0.6.5): a crash, a failed update, a failing disk… An administrator sees each
// one as a popup that stays until it is dismissed (tapping outside or Back does not close it),
// then fades away. The web interface and the Windows app do the same.

@Composable
fun CriticalPopup() {
    val admin = AppState.me.b("master") || AppState.me.s("role") == "admin" || AppState.canAny("users.manage")
    if (!admin) return
    var done by remember { mutableStateOf(setOf<String>()) }
    val seen = Store.str("crit.seen", "").split(',').filter { it.isNotEmpty() }.toSet() + done
    val now = System.currentTimeMillis() / 1000
    val n = Notes.list.firstOrNull { it.s("level") == "critical" && it.s("id") !in seen && now - it.l("t") < 7 * 86400 } ?: return
    var closing by remember(n.s("id")) { mutableStateOf(false) }
    val a by animateFloatAsState(if (closing) 0f else 1f, tween(450), label = "fade")
    LaunchedEffect(closing) {
        if (closing) {
            kotlinx.coroutines.delay(480)
            Store.putStr("crit.seen", (seen + n.s("id")).toList().takeLast(200).joinToString(","))
            done = done + n.s("id") // the next one, if any
        }
    }
    val crit = crit()
    AlertDialog(
        onDismissRequest = {}, // only the button closes it
        properties = DialogProperties(dismissOnBackPress = false, dismissOnClickOutside = false),
        modifier = Modifier.alpha(a).border(2.dp, crit, RoundedCornerShape(24.dp)),
        shape = RoundedCornerShape(24.dp),
        containerColor = MaterialTheme.colorScheme.surface,
        icon = { Icon(Icons.Outlined.Warning, null, tint = crit, modifier = Modifier.size(28.dp)) },
        title = {
            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                Text("CRITICAL · ${n.s("node")} · ${ago(n.l("t"))}", color = crit, fontSize = 11.sp, fontWeight = FontWeight.Bold, letterSpacing = 0.8.sp)
                Text(n.s("title"), fontWeight = FontWeight.SemiBold)
            }
        },
        text = { Text(n.s("body"), fontSize = 14.sp) },
        // Acknowledge (0.8.6): this alert and its repeats stay hidden on all this account's devices until it changes
        dismissButton = {
            androidx.compose.material3.TextButton({ AppState.scope.launchSafe { Notes.ack(n) }; closing = true }, enabled = !closing && n.s("key").isNotEmpty()) { Text("Acknowledge") }
        },
        confirmButton = {
            Row {
                Spacer(Modifier.width(4.dp))
                Button({ closing = true }, enabled = !closing) { Text("Dismiss") }
            }
        },
    )
}
