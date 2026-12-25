package app.actiontunnel

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.json.JSONObject

// after 1.0.3: USB devices for the PC on the screen (or picked on Remote connections). The USB
// devices plugged in to the cluster's other devices are listed and one tap plugs one in to that
// PC. Only the picker is here: the device's data goes the usual USB over IP way (usbip.go on the
// PCs), from the device's PC straight to the target inside the cluster's own connection, never
// through this phone or the screen's WebRTC stream. A phone cannot share its own USB devices.

private val USB_EMOJI = mapOf("securitykey" to "🔑", "gamepad" to "🎮", "storage" to "💾", "smartcard" to "🪪", "serial" to "🔌", "dongle" to "🔐",
    "printer" to "🖨️", "keyboard" to "⌨️", "audio" to "🎧", "camera" to "📷", "input" to "🕹️", "network" to "📶", "phone" to "📱", "other" to "🔧")

// shown at once: drives, controllers and other input, security keys, readers and dongles
private val USB_COMMON = setOf("securitykey", "gamepad", "storage", "smartcard", "dongle", "keyboard", "input")

private class UsbSrc(val node: JSONObject, val data: JSONObject?, val err: String)

// The USB dock: docked above the navigation while something this phone plugged in is still
// connected (a phone is never an end of USB over IP itself).
private fun usbDockPrefs() = AppState.ctx.getSharedPreferences("usbdock", android.content.Context.MODE_PRIVATE)
private fun usbDockSources(): Set<String> = usbDockPrefs().getStringSet("nodes", emptySet()) ?: emptySet()
private fun usbDockNote(node: String) { usbDockPrefs().edit().putStringSet("nodes", usbDockSources() + node).apply() }

private class UsbLink(val node: String, val s: JSONObject)

@Composable
fun UsbDockBar() {
    val scope = rememberCoroutineScope()
    var links by remember { mutableStateOf<List<UsbLink>>(emptyList()) }
    var open by remember { mutableStateOf(false) }
    var gen by remember { mutableIntStateOf(0) }
    LaunchedEffect(gen) {
        while (true) {
            val saved = usbDockSources()
            val ids = AppState.nodes().filter { it.s("id") in saved && it.b("online") && AppState.can("remote.desktop", it.s("id")) }.map { it.s("id") }
            links = ids.map { id -> async { try { AppState.api("GET", "/api/usb/sessions", null, id).a("sessions").objs().filter { it.s("role") == "export" }.map { UsbLink(id, it) } } catch (e: Exception) { emptyList() } } }.awaitAll().flatten()
            delay(6000)
        }
    }
    if (links.isEmpty()) return
    Column(Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.surface).padding(horizontal = 12.dp)) {
        Row(Modifier.fillMaxWidth().clickable { open = !open }.padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
            Text("USB over IP · ${links.size}", Modifier.weight(1f), fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
            Text(if (open) "Hide" else "Show", fontSize = 12.sp, color = MaterialTheme.colorScheme.primary)
        }
        if (open) Column(Modifier.heightIn(max = 220.dp).verticalScroll(rememberScrollState())) {
            links.forEach { l ->
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Text(USB_EMOJI[l.s.s("category")] ?: "🔧", fontSize = 18.sp); Gap(8)
                    Column(Modifier.weight(1f)) {
                        Text(l.s.s("name").ifEmpty { l.s.s("busid") }, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text("${AppState.nodeName(l.node) ?: "PC"} → ${l.s.s("peerName")}", fontSize = 11.sp, color = muted(), maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                    TextButton({ scope.launch {
                        try { AppState.api("DELETE", "/api/usb/share?id=${l.s.s("id")}", null, l.node) } catch (e: Exception) { android.widget.Toast.makeText(AppState.ctx, e.message ?: "Could not unplug it", android.widget.Toast.LENGTH_LONG).show() }
                        gen++
                    } }) { Text("Unplug", color = MaterialTheme.colorScheme.error) }
                }
            }
        }
    }
}

@Composable
fun UsbPicker(target: String, onClose: () -> Unit, say: (String) -> Unit) {
    val tname = AppState.nodeName(target) ?: "the PC"
    val scope = rememberCoroutineScope()
    var tg by remember { mutableStateOf<JSONObject?>(null) }
    var terr by remember { mutableStateOf("") }
    var srcs by remember { mutableStateOf<List<UsbSrc>?>(null) }
    var gen by remember { mutableIntStateOf(0) }
    var busy by remember { mutableStateOf("") }
    // shown inside the list: a toast or the screen's notice would sit behind this dialog
    var note by remember { mutableStateOf("") }
    val tell: (String) -> Unit = { note = it; say(it) }
    val mode = remember { mutableStateMapOf<String, String>() }
    val more = remember { mutableStateMapOf<String, Boolean>() } // the PCs whose other devices are unrolled
    suspend fun load() {
        val others = AppState.nodes().filter { it.s("id") != target && it.b("online") && AppState.can("remote.desktop", it.s("id")) }.sortedBy { it.s("name").lowercase() }
        val t = scope.async { try { AppState.api("GET", "/api/usb", null, target) to "" } catch (e: Exception) { null to (e.message ?: "No answer") } }
        val rs = others.map { n -> scope.async { try { UsbSrc(n, AppState.api("GET", "/api/usb", null, n.s("id")), "") } catch (e: Exception) { UsbSrc(n, null, e.message ?: "No answer") } } }.awaitAll()
        val (td, te) = t.await(); tg = td; terr = te; srcs = rs
    }
    LaunchedEffect(gen) { load(); while (true) { delay(8000); if (busy.isEmpty()) load() } }
    val sup = tg?.optJSONObject("support") ?: JSONObject()
    val canUse = sup.b("canUse")
    val tsess = tg?.a("sessions")?.objs()?.filter { it.s("role") == "import" } ?: emptyList()
    val modes = tg?.a("modes")?.objs()?.takeIf { it.isNotEmpty() }?.map { it.s("id") to it.s("name") } ?: listOf("lossless" to "Lossless", "lowlag" to "Low Lag")
    fun unplug(node: String, id: String) { busy = id; scope.launch {
        try { AppState.api("DELETE", "/api/usb/share?id=$id", null, node); note = "Unplugged" } catch (e: Exception) { tell(e.message ?: "Could not unplug it") }
        busy = ""; gen++
        // each end lets go on its own: look again once both have
        delay(2500); gen++ } }
    AppDialog(onClose, title = { Text("USB devices for $tname") }, confirmButton = { TextButton(onClose) { Text("Close") } }, text = { Column {
        Column(Modifier.weight(1f, fill = false).heightIn(max = 520.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            when {
                srcs == null -> Row(verticalAlignment = Alignment.CenterVertically) { CircularProgressIndicator(Modifier.width(18.dp), strokeWidth = 2.dp); Gap(10); Text("Looking for USB devices…", fontSize = 13.sp, color = muted()) }
                terr.isNotEmpty() -> Text(terr, color = MaterialTheme.colorScheme.error, fontSize = 13.sp)
                !canUse -> Text("$tname cannot use USB devices from elsewhere yet: ${sup.s("useWhy")}", color = MaterialTheme.colorScheme.error, fontSize = 13.sp)
            }
            srcs?.let { list ->
                if (list.isEmpty()) Text("No other device you may control is online.", fontSize = 13.sp, color = muted())
                list.forEach { s ->
                    Text(s.node.s("name"), fontWeight = FontWeight.SemiBold, fontSize = 13.sp, modifier = Modifier.padding(top = 6.dp))
                    val d = s.data
                    val ss = d?.optJSONObject("support") ?: JSONObject()
                    val listed = d?.a("devices")?.objs() ?: emptyList()
                    // a device being shared can drop out of its PC's list for a few seconds (usbipd-win): keep its row
                    val devs = listed + (d?.a("sessions")?.objs() ?: emptyList()).filter { z -> z.s("role") == "export" && z.s("peer") == target && listed.none { it.s("busid") == z.s("busid") } }
                        .map { z -> jobj("busid" to z.s("busid"), "name" to z.s("name").ifEmpty { z.s("busid") }, "category" to z.s("category"), "mode" to z.s("mode"), "inUse" to z.s("peerName")) }
                    if (d == null) Text(s.err, fontSize = 12.sp, color = muted())
                    else if (devs.isEmpty()) Text(d.s("why").ifEmpty { "Nothing plugged in." }, fontSize = 12.sp, color = muted())
                    val nid = s.node.s("id")
                    val (common, rest) = devs.partition { x -> x.s("category") in USB_COMMON || x.s("inUse").isNotEmpty() ||
                        tsess.any { it.s("peer") == nid && it.s("busid") == x.s("busid") } ||
                        d?.a("sessions")?.objs()?.any { it.s("role") == "export" && it.s("busid") == x.s("busid") } == true }
                    val open = more[nid] == true
                    (if (open) common + rest else common).forEachIndexed { at, x ->
                        if (rest.isNotEmpty() && at == common.size) TextButton({ more[nid] = false }) { Text("Hide other devices", fontSize = 12.sp) }
                        val key = s.node.s("id") + "|" + x.s("busid")
                        val imp = tsess.find { it.s("peer") == s.node.s("id") && it.s("busid") == x.s("busid") }
                        val exp = if (imp == null) d?.a("sessions")?.objs()?.find { it.s("role") == "export" && it.s("peer") == target && it.s("busid") == x.s("busid") } else null
                        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                            Text(USB_EMOJI[x.s("category")] ?: "🔧", fontSize = 18.sp); Gap(8)
                            Column(Modifier.weight(1f)) {
                                Text(x.s("name"), fontSize = 13.sp, maxLines = 2, overflow = TextOverflow.Ellipsis)
                                Text(listOf(x.s("catName"), x.s("maker"), if (x.has("vid")) "%04x:%04x".format(x.i("vid"), x.i("pid")) else "", if (imp != null || exp != null) "plugged in to $tname" else x.s("inUse").let { if (it.isNotEmpty()) "in use on $it" else "" })
                                    .filter { it.isNotEmpty() }.joinToString(" · "), fontSize = 11.sp, color = muted(), maxLines = 2, overflow = TextOverflow.Ellipsis)
                                if (x.s("category") == "camera") Text("Webcams may only work at low resolution over USB. For a better picture, use Camera in Voice.", fontSize = 11.sp, color = muted())
                            }
                        }
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End, verticalAlignment = Alignment.CenterVertically) {
                            when {
                                imp != null -> TextButton({ unplug(target, imp.s("id")) }, enabled = busy.isEmpty()) { Text("Unplug", color = MaterialTheme.colorScheme.error) }
                                exp != null -> TextButton({ unplug(s.node.s("id"), exp.s("id")) }, enabled = busy.isEmpty()) { Text("Unplug", color = MaterialTheme.colorScheme.error) }
                                x.s("inUse").isNotEmpty() -> {}
                                x.b("noBusId") || !ss.b("canShare") -> Text(if (x.b("noBusId")) "needs usbipd-win" else "can't share", fontSize = 11.sp, color = muted())
                                else -> {
                                    val m = mode[key] ?: x.s("mode")
                                    var open by remember(key) { mutableStateOf(false) }
                                    Column {
                                        TextButton({ open = true }) { Text(modes.find { it.first == m }?.second ?: m, fontSize = 12.sp) }
                                        DropdownMenu(open, { open = false }) { modes.forEach { (id, nm) -> DropdownMenuItem({ Text(nm) }, { mode[key] = id; open = false }) } }
                                    }
                                    OutlinedButton({
                                        busy = key; scope.launch {
                                            try { AppState.api("POST", "/api/usb/share", jobj("busid" to x.s("busid"), "target" to target, "mode" to m), s.node.s("id")); usbDockNote(s.node.s("id")); tell("${x.s("name")} is plugged in to $tname") }
                                            catch (e: Exception) { tell(e.message ?: "Could not plug it in") }
                                            busy = ""; gen++
                                        }
                                    }, enabled = canUse && busy.isEmpty()) { Text(if (busy == key) "…" else "Plug in") }
                                }
                            }
                        }
                    }
                    if (rest.isNotEmpty() && !open) TextButton({ more[nid] = true }) { Text("More devices (${rest.size})", fontSize = 12.sp) }
                    HorizontalDivider()
                }
            }
            Text("The device's data goes from the PC it is plugged in to straight to $tname over USB over IP, encrypted inside the cluster's own connection, not through this phone. Lossless for drives, keys and printers; Low Lag for controllers, keyboards, mice and audio.",
                fontSize = 11.sp, color = muted())
        }
        // under the list, outside the scrolling, so it shows wherever the list is scrolled to
        if (note.isNotEmpty()) Text(note, Modifier.padding(top = 8.dp), fontSize = 13.sp, color = if (note.contains("plugged in to") || note == "Unplugged") MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.error)
    } })
}
