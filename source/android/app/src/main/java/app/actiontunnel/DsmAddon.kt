package app.actiontunnel

import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONObject

// The Synology DSM addon's screen, under the shared addon title bar (AddonPage).

@Composable
fun DsmAddon(a: AddonCtx) = AddonPage(a) { DsmBody(a) }

/** The NAS itself, as a device of the cluster: the addon's host, or the only Synology there is. */
private fun nasNode(c: JSONObject): JSONObject? =
    AppState.nodeObj(c.s("host"))?.takeIf { isNas(it) } ?: AppState.nodes().filter { isNas(it) }.singleOrNull()

/** Every button on this screen is the same size; two share a row. */
@Composable
private fun DsmButton(label: String, modifier: Modifier, enabled: Boolean = true, danger: Boolean = false, onClick: () -> Unit) {
    OutlinedButton(onClick, modifier.height(48.dp), enabled = enabled, contentPadding = PaddingValues(horizontal = 8.dp)) {
        Text(label, maxLines = 1, overflow = TextOverflow.Ellipsis, color = if (danger && enabled) crit() else androidx.compose.ui.graphics.Color.Unspecified)
    }
}

@Composable
private fun DsmBody(a: AddonCtx) {
    val c = a.c; val view = a.view
    val host = AppState.nodeObj(c.s("host"))
    val nas = nasNode(c)
    val hostUp = host == null || host.b("online")
    val nasUp = nas == null || nas.b("online")
    val status = if (!hostUp || !nasUp) "asleep" else view.s("status", "…")
    val up = status == "connected"
    val control = a.can
    var ask by remember(c.s("id")) { mutableStateOf<JSONObject?>(null) } // an action waiting for its yes
    var app by remember(c.s("id")) { mutableStateOf<JSONObject?>(null) }
    var sleep by remember(c.s("id")) { mutableStateOf(false) }
    var code by remember(c.s("id")) { mutableStateOf(false) }

    suspend fun send(action: String, items: List<String> = emptyList(), args: JSONObject = JSONObject()) {
        AppState.api("POST", "/api/connector/action", jobj("id" to c.s("id"), "action" to action, "items" to AppState.jsonArr(items), "args" to args), c.s("host"))
        a.reload()
    }

    val actions = view.a("actions").objs()
    val items = if (up) view.a("items").objs() else emptyList()
    val (running, stopped) = items.partition { it.s("state") == "running" }

    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        item {
            Card {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text("Hosted by ${c.s("hostName")}", color = muted(), fontSize = 12.sp)
                        if (view.s("version").isNotEmpty()) Text(view.s("version"), color = muted(), fontSize = 12.sp)
                    }
                    if (nas?.o("waking")?.s("state") == "waking") WakingPill(nas)
                    else Pill(if (status == "otp") "Code needed" else cap(status), if (up) good() else if (status == "asleep" || status == "otp") warnC() else crit())
                }
                if (status != "asleep" && view.s("error").isNotEmpty()) Text(view.s("error"), color = if (status == "otp") warnC() else crit(), fontSize = 13.sp)
                if (status == "otp" && AppState.can("connectors.config")) DsmButton("Enter the 2-step code", Modifier.fillMaxWidth()) { code = true }
                if (status == "error") Text("Fix its address or password in the web interface (Addons).", color = muted(), fontSize = 12.sp)
                if (up) view.a("tiles").objs().filter { it.s("label") != "Apps running" }.chunked(2).forEach { row ->
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) { row.forEach { Tile(it.s("label"), it.s("value"), Modifier.weight(1f)) } }
                }
                if (up && control && actions.any { it.s("id") == "webui" }) DsmButton("Open DSM", Modifier.fillMaxWidth()) { WebPage.addon(c) }
            }
        }
        // everything that turns the NAS on or off, together
        val canWake = nas != null && AppState.can("power.wake", nas.s("id"))
        if (control || canWake) item {
            Card(padding = 12) {
                Text("Power", style = MaterialTheme.typography.titleSmall)
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    DsmButton("Wake", Modifier.weight(1f), enabled = canWake && !nasUp) { nas?.let { wakeNow(it.s("id"), it.s("name")) } }
                    DsmButton("Sleep", Modifier.weight(1f), enabled = control && up) { sleep = true }
                }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    listOf("reboot" to "Restart", "shutdown" to "Shut down").forEach { (id, label) ->
                        val a = actions.find { it.s("id") == id }
                        DsmButton(label, Modifier.weight(1f), enabled = control && up && a != null, danger = true) { ask = a }
                    }
                }
            }
        }
        if (items.isNotEmpty()) {
            item { AppList("dsm.running", "Apps running", "${running.size} of ${items.size}", running, control) { app = it } }
            if (stopped.isNotEmpty()) item { AppList("dsm.stopped", "Not running", "${stopped.size}", stopped, control) { app = it } }
        }
    }

    ask?.let { a ->
        ConfirmDialog(a.s("label"), a.s("confirm"), a.s("label"), danger = true, onDismiss = { ask = null }) {
            send(a.s("id")); AppState.toast("Done"); ask = null
        }
    }
    app?.let { it2 ->
        val name = it2.o("cells").s("name")
        val act = it2.a("actions").strs().firstOrNull()
        if (act != null) ConfirmDialog(name, if (act == "pkgStop") "Stop this package?" else "Start this package?", if (act == "pkgStop") "Stop" else "Start",
            danger = act == "pkgStop", onDismiss = { app = null }) {
            send(act, listOf(it2.s("id"))); AppState.toast("Done"); app = null
        }
    }
    if (code) FormDialog("2-step code", listOf(Field("code", "Code from the authenticator app")), "Connect",
        "DSM then remembers Action Tunnel on ${c.s("hostName")} and does not ask again.", onDismiss = { code = false }) { v ->
        send("dsmCode", args = jobj("code" to v["code"], "remember" to "1")); AppState.toast("Connected"); code = false
    }
    if (sleep) DriveSleepDialog(c, { sleep = false }) { send("hibernate", args = jobj("minutes" to it)) }
}

/** One bordered, roll-up list of packages with what each one uses. */
@Composable
private fun AppList(key: String, title: String, count: String, apps: List<JSONObject>, control: Boolean, onPick: (JSONObject) -> Unit) {
    Column(Modifier.fillMaxWidth().border(1.dp, MaterialTheme.colorScheme.outline, RoundedCornerShape(16.dp)).padding(12.dp)) {
        Fold(key, title, count) {
            apps.forEach { a ->
                val x = a.o("cells")
                HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                Column(Modifier.fillMaxWidth().clickable(enabled = control) { onPick(a) }.padding(vertical = 4.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(x.s("name"), Modifier.weight(1f), fontWeight = FontWeight.SemiBold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                        Text(x.s("version"), color = muted(), fontSize = 11.sp, maxLines = 1)
                    }
                    val use = listOf("CPU" to x.s("cpu"), "RAM" to x.s("mem"), "Disk" to x.s("disk")).filter { it.second.isNotEmpty() }
                    if (use.isNotEmpty()) Text(use.joinToString("   ") { "${it.first} ${it.second}" }, color = muted(), fontSize = 12.sp)
                }
            }
            if (apps.any { it.o("cells").s("cpu").isNotEmpty() }) Text("DSM does not report network use per app.", color = muted(), fontSize = 11.sp)
        }
    }
}

/** A Synology NAS can't be put to sleep on command: "Sleep" sets when its drives spin down. */
@Composable
private fun DriveSleepDialog(c: JSONObject, onDismiss: () -> Unit, save: suspend (String) -> Unit) {
    var cur by remember { mutableStateOf<Int?>(null) }
    LaunchedEffect(c.s("id")) {
        try {
            cur = AppState.api("GET", "/api/connector/detail?id=" + enc(c.s("id")) + "&item=hibernation", null, c.s("host")).o("data").i("minutes")
        } catch (e: Exception) { AppState.toast(e.message ?: "Could not read the drive sleep setting"); onDismiss() }
    }
    val now = cur ?: return
    val opts = listOf(0 to "Never", 10 to "After 10 minutes idle", 20 to "After 20 minutes idle", 30 to "After 30 minutes idle",
        60 to "After 1 hour idle", 120 to "After 2 hours idle", 180 to "After 3 hours idle", 300 to "After 5 hours idle").toMutableList()
    if (opts.none { it.first == now }) opts += now to "After $now minutes idle"
    FormDialog("Sleep · ${c.s("name")}", listOf(Field("minutes", "Let the drives sleep", "select", "$now", opts.map { "${it.first}" to it.second })), "Save",
        "A Synology NAS can't be put to sleep on command. DSM can let its drives sleep once nothing has used them for a while. To turn the NAS off, use Shut down.",
        onDismiss = onDismiss) { v ->
        val m = v["minutes"] ?: "$now"
        save(m); AppState.toast(if (m == "0") "Drive sleep is off" else "Drives sleep when idle"); onDismiss()
    }
}
