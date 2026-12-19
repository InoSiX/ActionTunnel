package app.actiontunnel

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Checkbox
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.CompletableDeferred
import org.json.JSONObject

// 0.10.0: when a device ignored the last sleep request, say why before trying again
// (what holds it awake: apps, Remote Desktop, Modern Standby), and let an admin close the
// apps on the list and sleep at once.

object SleepGuard {
    class Req(val n: JSONObject, val action: String, val r: JSONObject, val done: CompletableDeferred<List<String>?>)
    var req by mutableStateOf<Req?>(null)

    /** null: cancelled; else the apps to close first (often none). */
    suspend fun check(n: JSONObject, action: String): List<String>? {
        val r = try { AppState.api("GET", "/api/power/sleepcheck", null, n.s("id")) } catch (_: Exception) { return emptyList() }
        if (r.optJSONObject("ignored") == null) return emptyList()
        val d = CompletableDeferred<List<String>?>()
        req = Req(n, action, r, d)
        return d.await()
    }
}

private val holderKind = mapOf("app" to "App", "service" to "Service", "driver" to "Driver", "remote" to "Remote session",
    "viewer" to "Screen viewer", "copies" to "Copies", "system" to "Windows")

@Composable
fun SleepGuardHost() {
    val q = SleepGuard.req ?: return
    val name = q.n.s("name")
    val ig = q.r.o("ignored")
    val hs = q.r.a("holders").objs()
    val closable = if (q.r.b("admin")) hs.filter { it.b("closable") } else emptyList()
    val pick = remember(q) { mutableStateListOf<String>() }
    fun finish(v: List<String>?) { SleepGuard.req = null; q.done.complete(v) }
    val verb = if (q.action == "hibernate") "hibernate" else "sleep"
    AppDialog(onDismissRequest = { finish(null) }, title = { Text("${verb.replaceFirstChar { it.uppercase() }} may be ignored") }, text = {
        Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("$name did not go to sleep the last time (${ago(ig.l("t"))}, asked by ${ig.s("by").ifEmpty { "someone" }}), so this may not work either.", fontSize = 14.sp)
            if (hs.isEmpty()) Text(q.r.s("why"), color = muted(), fontSize = 13.sp)
            else {
                Text("Keeping it awake now:", fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
                hs.forEach { h ->
                    Text("• ${holderKind[h.s("kind")] ?: h.s("kind")}: ${h.s("name")}${if (h.s("reason").isNotEmpty()) " (${h.s("reason")})" else ""}", fontSize = 13.sp)
                }
            }
            closable.forEach { h ->
                val nm = h.s("name")
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.clickable { if (nm in pick) pick.remove(nm) else pick.add(nm) }) {
                    Checkbox(nm in pick, { if (it) pick.add(nm) else pick.remove(nm) })
                    Text("Close $nm first, then $verb at once", fontSize = 14.sp)
                }
            }
            if (closable.isEmpty() && hs.any { it.s("kind") == "app" })
                Text(if (q.r.b("admin")) "These apps cannot be closed from here." else "An admin can close the apps on this list before sleeping.", color = muted(), fontSize = 12.sp)
            Text("Hold the button for 1 second.", color = muted(), fontSize = 12.sp)
        }
    }, confirmButton = {
        HoldButton(verb, MaterialTheme.colorScheme.primary, Modifier.height(44.dp), onHeld = { finish(pick.toList()) }) {
            Text("Hold to $verb", Modifier.padding(horizontal = 18.dp), color = MaterialTheme.colorScheme.primary, fontWeight = FontWeight.SemiBold)
        }
    }, dismissButton = { TextButton({ finish(null) }) { Text("Cancel") } })
}

/** The Waking pill, counting down the device's usual wake time. */
@Composable
fun WakingPill(n: JSONObject) {
    val w = n.o("waking")
    val avg = w.i("avg").takeIf { it > 0 } ?: n.i("wakeAvg")
    var now by remember { mutableStateOf(System.currentTimeMillis() / 1000) }
    LaunchedEffect(w.l("at"), avg) { while (avg > 0) { kotlinx.coroutines.delay(1000); now = System.currentTimeMillis() / 1000 } }
    val left = (avg - (now - w.l("at"))).toInt()
    Pill(if (avg <= 0) "Waking…" else if (left > 0) "Waking… %d:%02d".format(left / 60, left % 60) else "Waking… any moment", warnC())
}
