package app.actiontunnel

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.launch
import org.json.JSONArray
import org.json.JSONObject

// Power commands: every one is sent only after the button is held for three seconds,
// and shutting down asks once more. Buttons can be hidden per device; the choice is
// saved with the account, so the web and Windows app hide the same ones.

const val HOLD_MS = 1000

fun powerHidden(node: String, act: String): Boolean {
    val h = AppState.prefs.o("powerHidden")
    return h.a(node).strs().contains(act) || h.a("*").strs().contains(act)
}

fun setPowerHidden(node: String, act: String, hide: Boolean) {
    val p = JSONObject(AppState.prefs.toString())
    val h = p.optJSONObject("powerHidden") ?: JSONObject().also { p.put("powerHidden", it) }
    val l = h.a(node).strs().toMutableSet()
    if (hide) l += act else l -= act
    h.put(node, JSONArray(l.toList()))
    AppState.prefs = p
    AppState.savePrefs()
}

/** Sends a power command after the checks: shutdown asks first, risky ones ask for the fingerprint. */
suspend fun sendPower(n: JSONObject, a: PowerAct, extra: JSONObject = JSONObject()): Boolean {
    if (a.confirm && !AppState.confirmBiometric("${a.label} ${n.s("name")}")) return false
    val body = JSONObject(extra.toString()).put("action", a.id).put("client", Notes.clientId())
    if (a.id == "sleep" || a.id == "hibernate") {
        val close = SleepGuard.check(n, a.id) ?: return false
        if (close.isNotEmpty()) body.put("close", org.json.JSONArray(close)).put("force", true)
    }
    AppState.api("POST", "/api/power", body, n.s("id"))
    AppState.toast("${a.label}: sent to ${n.s("name")}")
    return true
}

/**
 * A button that acts only after it is held for [ms]. A ring fills while it is held;
 * letting go early cancels and says how to use it.
 *
 * 0.9.2: the wait is timed with the clock (delay), not with the ring's animation. The ring was
 * the timer before, and Android shortens or skips animations when the phone's animation scale
 * is lowered (Developer options, or "Remove animations" / battery saver on Samsung), so the
 * command went out after about a second instead of three.
 */
@Composable
fun HoldButton(label: String, tint: Color, modifier: Modifier = Modifier, ms: Int = HOLD_MS, onHeld: () -> Unit, content: @Composable () -> Unit) {
    var prog by remember { mutableStateOf(0f) }
    val scope = rememberCoroutineScope()
    val ring = MaterialTheme.colorScheme.primary
    Box(modifier.clip(RoundedCornerShape(50)).pointerInput(label) {
        detectTapGestures(onPress = {
            val t0 = android.os.SystemClock.uptimeMillis()
            val ringJob = scope.launch {
                while (true) {
                    prog = ((android.os.SystemClock.uptimeMillis() - t0).toFloat() / ms).coerceIn(0f, 1f)
                    kotlinx.coroutines.delay(16)
                }
            }
            val job = scope.launch {
                kotlinx.coroutines.delay(ms.toLong())
                onHeld()
            }
            val released = tryAwaitRelease()
            ringJob.cancel()
            prog = 0f
            if (job.isActive) {
                job.cancel()
                if (released) {
            val sec = ms / 1000
            AppState.toast("Hold $label for $sec ${if (sec == 1) "second" else "seconds"} to send it")
        }
            }
        })
    }, contentAlignment = Alignment.Center) {
        Canvas(Modifier.fillMaxSize()) {
            if (prog > 0f) drawArc(ring, -90f, 360f * prog, false, topLeft = Offset(2f, 2f),
                size = Size(size.width - 4f, size.height - 4f), style = Stroke(width = 3.dp.toPx(), cap = StrokeCap.Round))
        }
        content()
    }
}

/** The buttons on a Home power tile. */
@Composable
fun PowerButtons(n: JSONObject) {
    var ask by remember { mutableStateOf<PowerAct?>(null) }
    val acts = powerActs(n)
    if (acts.isEmpty()) { Text("All power buttons are hidden. Show them in Settings › Power buttons.", color = muted(), fontSize = 12.sp); return }
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
        acts.forEach { a ->
            HoldButton(a.label, if (a.confirm) warnC() else MaterialTheme.colorScheme.onSurface, Modifier.size(40.dp), onHeld = {
                if (a.id == "shutdown") ask = a else AppState.scope.launchSafe { sendPower(n, a) }
            }) { Icon(a.icon, a.label, Modifier.size(21.dp), tint = if (a.confirm) warnC() else MaterialTheme.colorScheme.onSurface) }
        }
    }
    ask?.let { a -> ShutdownConfirm(n, a, JSONObject()) { ask = null } }
}

@Composable
fun ShutdownConfirm(n: JSONObject, a: PowerAct, extra: JSONObject, onDone: () -> Unit) {
    AppDialog(onDismissRequest = onDone, title = { Text("Shut down ${n.s("name")}?") }, text = {
        Text(buildString {
            append("${n.s("name")} turns off completely. ")
            append(if (n.s("wake") == "ready") "You can wake it again from here with Wake-on-LAN." else "Someone may need to press its power button to turn it back on.")
            if (n.b("relay")) append(" It holds the relay right now, so phones away from home lose their connection until another device takes over.")
        }, fontSize = 14.sp)
    }, confirmButton = {
        Button({ onDone(); AppState.scope.launchSafe { sendPower(n, a, extra) } }, colors = ButtonDefaults.buttonColors(containerColor = crit())) { Text("Shut down") }
    }, dismissButton = { TextButton(onDone) { Text("Cancel") } })
}

/** More power options: a delay, or after the transfers. Sending needs the 1-second hold too. */
@Composable
fun PowerDialog(n: JSONObject, onDismiss: () -> Unit) {
    val acts = powerActs(n, all = true)
    var act by remember { mutableStateOf(acts.firstOrNull()?.id ?: "") }
    var delay by remember { mutableStateOf("0") }
    var whenAt by remember { mutableStateOf("") }
    var force by remember { mutableStateOf(false) }
    var ask by remember { mutableStateOf(false) }
    val a = acts.find { it.id == act }
    fun extra() = jobj("delay" to ((delay.toIntOrNull() ?: 0) * 60), "when" to whenAt, "force" to force)
    AppDialog(onDismissRequest = onDismiss, title = { Text("Power · ${n.s("name")}") }, text = {
        Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            SelectField("Action", act, acts.map { it.id to it.label }) { act = it }
            androidx.compose.material3.OutlinedTextField(delay, { delay = it.filter { c -> c.isDigit() }.take(4) }, label = { Text("Delay (minutes)") }, singleLine = true,
                modifier = Modifier.fillMaxWidth(), keyboardOptions = androidx.compose.foundation.text.KeyboardOptions(keyboardType = androidx.compose.ui.text.input.KeyboardType.Number))
            SelectField("When", whenAt, listOf("" to "Now (or after the delay)", "transfers" to "When all copies have finished")) { whenAt = it }
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.clickable { force = !force }) {
                Checkbox(force, { force = it }); Text("Skip the countdown shown to whoever is using the PC", fontSize = 14.sp)
            }
            Text("Hold the button for 1 second to send.", color = muted(), fontSize = 12.sp)
        }
    }, confirmButton = {
        if (a != null) HoldButton(a.label, MaterialTheme.colorScheme.primary, Modifier.height(44.dp), onHeld = {
            if (a.id == "shutdown") ask = true else { onDismiss(); AppState.scope.launchSafe { sendPower(n, a, extra()) } }
        }) {
            Text("Hold to ${a.label.lowercase()}", Modifier.padding(horizontal = 18.dp), color = MaterialTheme.colorScheme.primary, fontWeight = FontWeight.SemiBold)
        }
    }, dismissButton = { TextButton(onDismiss) { Text("Cancel") } })
    if (ask && a != null) ShutdownConfirm(n, a, extra()) { ask = false; onDismiss() }
}

/** Settings › Power buttons: which buttons each device's tile shows. */
@Composable
fun PowerButtonsCard() {
    val nodes = AppState.nodes().filter { hasPower(it) }
    if (nodes.isEmpty()) return
    var node by remember { mutableStateOf(nodes.first().s("id")) }
    var ver by remember { mutableStateOf(0) }
    val n = nodes.find { it.s("id") == node } ?: nodes.first()
    Card(padding = 12) {
        Text("Power buttons", fontWeight = FontWeight.SemiBold)
        Text("Choose which buttons a device's power tile shows. Hidden ones are still under ⋯ on the tile.", color = muted(), fontSize = 12.sp)
        SelectField("Device", node, nodes.map { it.s("id") to it.s("name") }) { node = it }
        key(ver) {
            powerActs(n, all = true).forEach { a ->
                val shown = !powerHidden(n.s("id"), a.id)
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().clickable { setPowerHidden(n.s("id"), a.id, shown); ver++ }) {
                    Checkbox(shown, { setPowerHidden(n.s("id"), a.id, !it); ver++ })
                    Icon(a.icon, null, Modifier.size(18.dp), tint = muted()); Gap(8)
                    Text(a.label, fontSize = 14.sp)
                }
            }
        }
    }
}

@Composable
private fun key(k: Any, content: @Composable () -> Unit) = androidx.compose.runtime.key(k) { content() }
