package app.actiontunnel

import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONObject

// The cancel prompt on a PC as a pill, wake-ups nobody asked for, and the history of
// power requests a device did not follow.

/** What is on a PC's screen right now: "shutdown", "countdown", and when it runs out. */
data class Prompt(val action: String, val stage: String, val end: Long)

object PowerPrompts {
    val now = mutableStateMapOf<String, Prompt>()

    suspend fun fetch() {
        val r = try { AppState.api("GET", "/api/power/prompts").o("prompts") } catch (_: Exception) { JSONObject() }
        val t = System.currentTimeMillis()
        val ids = r.keys().asSequence().toSet()
        now.keys.filter { it !in ids }.forEach { now.remove(it) }
        ids.forEach { id -> val p = r.o(id); now[id] = Prompt(p.s("action"), p.s("stage"), t + p.i("left") * 1000L) }
    }
}

private val promptWord = mapOf("shutdown" to "Turning off", "sleep" to "Going Zzz", "hibernate" to "Going Zzz",
    "restart" to "Restarting", "signout" to "Signing out")

/** "Turning off: 0:30", while that PC asks whoever is there. */
@Composable
fun PromptPill(id: String) {
    val p = PowerPrompts.now[id] ?: return
    var t by remember { mutableStateOf(System.currentTimeMillis()) }
    LaunchedEffect(p.end) { while (true) { t = System.currentTimeMillis(); kotlinx.coroutines.delay(500) } }
    val left = ((p.end - t + 999) / 1000).coerceAtLeast(0)
    val word = promptWord[p.action] ?: "Power action"
    Spacer(Modifier.width(6.dp))
    Pill(if (p.stage == "message") "$word: on hold" else "$word: %d:%02d".format(left / 60, left % 60), warnC())
}

fun canSeePower(id: String) = AppState.can("power.sleep", id) || AppState.can("power.restart", id) || AppState.can("power.wake", id)

/** A device that woke by itself and has not been dismissed yet. */
fun unseenWoke(n: JSONObject): JSONObject? = n.optJSONObject("woke")?.takeIf { AppState.prefs.o("wakeSeen").l(n.s("id")) < it.l("t") }

private fun dismissWoke(id: String, t: Long) {
    val p = JSONObject(AppState.prefs.toString())
    val seen = p.optJSONObject("wakeSeen") ?: JSONObject().also { p.put("wakeSeen", it) }
    seen.put(id, t)
    AppState.prefs = p
    AppState.savePrefs()
}

/** "See what can wake it", under the message about a wake-up nobody asked for. */
@Composable
fun WakeTasksLink(n: JSONObject) {
    if (!AppState.can("metrics.view", n.s("id"))) return
    var open by remember { mutableStateOf(false) }
    Text("See what can wake it", fontSize = 13.sp, color = MaterialTheme.colorScheme.primary, textDecoration = TextDecoration.Underline,
        modifier = Modifier.clickable { open = true }.padding(vertical = 4.dp))
    if (open) WakeTasksDialog(n) { open = false }
}

/** What Windows itself said about the wake-up. */
@Composable
fun WakeWinText(win: String) {
    if (win.isNotEmpty()) Text("powercfg /lastwake\n$win", fontSize = 11.sp, color = muted())
}

/** Wake on LAN: every device, what last woke it and the tasks that can. */
@Composable
fun WakeScreen() {
    val nodes = AppState.nodes()
    val others = AppState.site.a("wakeDevices").objs()
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        items(nodes) { n ->
            TileBox {
                WakeHead(n.s("id"), n.s("name"), n.b("online"))
                val w = n.optJSONObject("lastWake")
                if (n.s("os") == "synology") Text("No wake tasks or wake history on a Synology.", fontSize = 12.sp, color = muted())
                else {
                    if (w != null) {
                        Text("Last wake ${ago(w.l("t"))}: ${w.s("msg")}", fontSize = 13.sp)
                        WakeWinText(w.s("win"))
                    } else Text(if (n.s("os") == "windows") "No wake from sleep recorded yet." else "What woke it is only recorded on Windows.", fontSize = 12.sp, color = muted())
                    if (n.b("online")) WakeTasksLink(n)
                    else if (AppState.can("metrics.view", n.s("id"))) Text("Wake it to see the tasks that can wake it.", fontSize = 12.sp, color = muted())
                }
            }
        }
        items(others) { d ->
            TileBox {
                WakeHead(d.s("id"), d.s("name"), false, known = false)
                Text("Without Action Tunnel, so it can't say what woke it.", fontSize = 12.sp, color = muted())
            }
        }
    }
}

@Composable
private fun WakeHead(id: String, name: String, online: Boolean, known: Boolean = true) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Text(name, fontWeight = FontWeight.SemiBold, fontSize = 15.sp, modifier = Modifier.weight(1f))
        if (online) Pill("Awake", good())
        else {
            if (known) Text("Asleep", fontSize = 12.sp, color = muted())
            if (AppState.can("power.wake", id)) TextButton({ wakeNow(id, name) }) { Text("Wake") }
        }
    }
}

/** The services and tasks that can wake a PC, as under Tools › Wake-on-LAN. */
@Composable
fun WakeTasksDialog(n: JSONObject, onDismiss: () -> Unit) {
    val id = n.s("id")
    var list by remember { mutableStateOf<List<JSONObject>?>(null) }
    var error by remember { mutableStateOf("") }
    var ask by remember { mutableStateOf<Pair<JSONObject, String>?>(null) } // source to mode
    var again by remember { mutableStateOf(0) }
    LaunchedEffect(id, again) {
        try { list = AppState.api("GET", "/api/tools/wol", null, id).a("wakeSources").objs(); error = "" }
        catch (e: Exception) { error = e.message ?: "Could not load" }
    }
    AppDialog(onDismissRequest = onDismiss, confirmButton = { TextButton(onDismiss) { Text("Close") } },
        title = { Text("Can wake ${n.s("name")}") }, text = {
            val l = list
            if (l == null || error.isNotEmpty()) Text(error.ifEmpty { "Loading…" }, color = muted())
            else if (l.isEmpty()) Text("No scheduled tasks, timers or services with wake permission were found.", color = muted(), fontSize = 14.sp)
            else LazyColumn(Modifier.heightIn(max = 460.dp)) {
                itemsIndexed(l) { i, w ->
                    Column(Modifier.fillMaxWidth().tableRow(i).padding(8.dp), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                        Text(w.s("name"), fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
                        Text(listOf(w.s("kind"), w.s("state"), w.s("nextRun").let { if (it.isEmpty()) "" else "next run $it" }).filter { it.isNotEmpty() }.joinToString(" · "), fontSize = 11.sp, color = muted())
                        if (w.s("description").isNotEmpty()) Text(w.s("description"), fontSize = 13.sp)
                        if (w.b("canDisable") && AppState.can("devices.config", id)) Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                            TextButton({ ask = w to "wake" }) { Text("Disable wake") }
                            if (w.s("kind") == "task") TextButton({ ask = w to "disable" }) { Text("Disable task") }
                        }
                    }
                }
            }
        })
    ask?.let { (w, mode) ->
        ConfirmDialog(if (mode == "disable") "Disable task" else "Disable wake",
            if (mode == "disable") "Disable the scheduled task ${w.s("name")} completely?"
            else "Stop ${w.s("name")} from waking the PC from sleep? (It will still run normally while the PC is awake.)",
            "Disable", danger = true, onDismiss = { ask = null }) {
            AppState.api("POST", "/api/tools/wol/wake-disable", jobj("id" to w.s("id"), "kind" to w.s("kind"), "mode" to mode), id)
            AppState.toast("Disabled")
            again++
        }
    }
}

@Composable
fun WokeCard(n: JSONObject, w: JSONObject) {
    var history by remember { mutableStateOf(false) }
    TileBox {
        Row(verticalAlignment = Alignment.CenterVertically) {
            WarnIcon(); Spacer(Modifier.width(8.dp))
            Text("${n.s("name")} woke up by itself", fontWeight = FontWeight.SemiBold, fontSize = 14.sp, color = warnC())
        }
        Text(w.s("msg"), fontSize = 13.sp)
        Text(ago(w.l("t")), fontSize = 11.sp, color = muted())
        WakeWinText(w.s("win"))
        WakeTasksLink(n)
        Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            TextButton({ history = true }) { Text("History") }
            TextButton({ dismissWoke(n.s("id"), w.l("t")) }) { Text("Dismiss") }
        }
    }
    if (history) PowerHistoryDialog(n) { history = false }
}

private val resultWord = mapOf("blocked" to "Blocked", "ignored" to "Did not happen", "cancelled" to "Cancelled",
    "failed" to "Failed", "woke" to "Woke by itself")
private val actionWord = mapOf("sleep" to "Sleep", "hibernate" to "Hibernate", "restart" to "Restart",
    "shutdown" to "Shut down", "signout" to "Sign out", "lock" to "Lock", "displayoff" to "Display off", "wake" to "Wake")

@Composable
fun PowerHistoryDialog(n: JSONObject, onDismiss: () -> Unit) {
    var entries by remember { mutableStateOf<List<JSONObject>?>(null) }
    var error by remember { mutableStateOf("") }
    LaunchedEffect(n.s("id")) {
        try { entries = AppState.api("GET", "/api/power/history?node=${n.s("id")}").a("entries").objs() }
        catch (e: Exception) { error = e.message ?: "Could not load" }
    }
    AppDialog(onDismissRequest = onDismiss, confirmButton = { TextButton(onDismiss) { Text("Close") } },
        title = { Text("Power history · ${n.s("name")}") }, text = {
            val l = entries
            if (l == null) Text(error.ifEmpty { "Loading…" }, color = muted())
            else if (l.isEmpty()) Text("Nothing yet: every request has been followed, and every wake-up was asked for.", color = muted(), fontSize = 14.sp)
            else LazyColumn(Modifier.heightIn(max = 460.dp)) {
                itemsIndexed(l) { i, e ->
                    Column(Modifier.fillMaxWidth().tableRow(i).padding(8.dp), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(actionWord[e.s("action")] ?: e.s("action"), fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
                            Spacer(Modifier.width(8.dp))
                            Pill(resultWord[e.s("result")] ?: e.s("result"), if (e.s("result") == "failed") MaterialTheme.colorScheme.error else warnC())
                        }
                        Text(whenStr(e.l("t")), fontSize = 11.sp, color = muted())
                        val hs = e.a("holders").objs()
                        if (hs.isEmpty()) Text(e.s("msg"), fontSize = 13.sp)
                        else hs.forEach { h -> Text("• ${h.s("name")}${if (h.s("reason").isNotEmpty()) " (${h.s("reason")})" else ""}", fontSize = 13.sp) }
                        if (e.s("result") == "woke") { WakeWinText(e.s("win")); WakeTasksLink(n) }
                        if (e.s("by").isNotEmpty()) Text("Asked by ${e.s("by")}", fontSize = 11.sp, color = muted())
                    }
                }
            }
        })
}
