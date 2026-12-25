package app.actiontunnel

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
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
import androidx.compose.ui.graphics.Color
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import org.json.JSONObject

// Device settings, from any device of the site. Every request carries the chosen
// device's ID: the device the app is connected to (usually the relay holder) passes it
// on, signed for the account, and that device checks "Configure devices" itself.
// Settings of the whole site (VPN, push, relay order) are records that every device
// keeps a copy of, so a change made here reaches all of them.

object DevCfg { var node by mutableStateOf("") }

fun relayHolderId(): String = AppState.nodes().find { it.b("relay") }?.s("id") ?: ""

/** Opens the settings of a device (the relay holder when [id] is empty). */
fun openDeviceSettings(id: String = "") { DevCfg.node = id.ifEmpty { relayHolderId() }; AppState.go("more", "devices") }

@Composable
fun DeviceSettingsScreen() {
    val nodes = AppState.nodes().filter { AppState.can("devices.config", it.s("id")) }
    if (nodes.isEmpty()) { Empty("Your account can't change device settings. Ask the master for \"Configure devices\"."); return }
    if (DevCfg.node.isEmpty() || nodes.none { it.s("id") == DevCfg.node }) DevCfg.node = relayHolderId().takeIf { id -> nodes.any { it.s("id") == id } } ?: nodes.first().s("id")
    val id = DevCfg.node
    val n = nodes.find { it.s("id") == id } ?: return
    var cfg by remember(id) { mutableStateOf<JSONObject?>(null) }
    var err by remember(id) { mutableStateOf("") }
    var pending by remember(id) { mutableStateOf<List<JSONObject>>(emptyList()) }
    var ver by remember { mutableStateOf(0) }
    LaunchedEffect(id, ver) {
        try {
            cfg = AppState.api("GET", "/api/node/settings", node = id); err = ""
            pending = try { AppState.api("GET", "/api/node/pending", node = id).a("pending").objs() } catch (_: Exception) { emptyList() }
        } catch (e: Exception) { err = e.message ?: ""; cfg = null }
    }
    suspend fun save(vararg kv: Pair<String, Any?>) {
        val r = AppState.api("POST", "/api/node/settings", jobj(*kv), id)
        AppState.toast(if (r.b("restartNeeded")) "Saved. ${n.s("name")} needs a restart for some of it." else "Saved on ${n.s("name")}")
        AppState.refresh(); ver++
    }
    // the device chips at the top choose the device
    LaunchedEffect(Unit) { AppState.node = id }
    LaunchedEffect(AppState.node) { if (AppState.node != DevCfg.node && nodes.any { it.s("id") == AppState.node }) DevCfg.node = AppState.node }
    val node = cfg?.o("node") ?: JSONObject()
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        item {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) { NodeChips { x -> nodes.any { it.s("id") == x.s("id") } } }
            }
        }
        item {
            val holder = relayHolderId()
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (holder.isNotEmpty() && holder != id && nodes.any { it.s("id") == holder })
                    OutlinedButton({ DevCfg.node = holder; AppState.node = holder }) { Icon(Icons.Outlined.Hub, null, Modifier.size(16.dp)); Gap(); Text("Cluster Master: ${AppState.nodeName(holder)}") }
                else if (holder == id) Pill("This is the Cluster Master", MaterialTheme.colorScheme.primary)
            }
        }
        if (!n.b("online")) item { Banner("${n.s("name")} is asleep. Wake it to change its settings.", warnC()) }
        if (err.isNotEmpty()) item { Banner(err, crit()) }
        if (pending.isNotEmpty()) item {
            Card(padding = 12) {
                Text("Waiting for a restart", fontWeight = FontWeight.SemiBold)
                Rows {
                    pending.forEach { p -> KV(p.s("label"), "${p.s("before")} → ${p.s("now")}") }
                }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button({ AppState.scope.launchSafe { val r = AppState.api("POST", "/api/node/apply", JSONObject(), id); AppState.toast(r.s("message", "Restarting")); kotlinx.coroutines.delay(8000); ver++ } }) { Text("Restart now") }
                    TextButton({ AppState.scope.launchSafe { AppState.api("POST", "/api/node/apply", jobj("discard" to true), id); ver++ } }) { Text("Discard") }
                }
            }
        }
        if (cfg != null) {
            item { GeneralCard(node) { k, v -> AppState.scope.launchSafe { save(k to v) } } }
            item { FoldersCard(id, node) { ver++ } }
            item { ConnectionCard(node, cfg?.optString("autoType", "desktop") ?: "desktop") { pairs -> AppState.scope.launchSafe { save(*pairs.toTypedArray()) } } }
            item { SiteCard() }
            item { ReachCard(id, n) }
            item { AdvancedCard(node) { pairs -> AppState.scope.launchSafe { save(*pairs.toTypedArray()) } } }
            item {
                Card(padding = 12) {
                    Toggle("Install updates automatically", node.b("autoUpdate")) { AppState.scope.launchSafe { save("autoUpdate" to it) } }
                    Text("Once a day ${n.s("name")} checks for a new signed release and installs it. Everyone stays signed in.", color = muted(), fontSize = 12.sp)
                }
            }
        } else if (err.isEmpty()) item { Empty("Loading ${n.s("name")}'s settings…") }
    }
}

@Composable
private fun GeneralCard(node: JSONObject, save: (String, Any) -> Unit) {
    var name by remember(node.s("nodeId")) { mutableStateOf(node.s("name")) }
    var desc by remember(node.s("nodeId")) { mutableStateOf(node.s("desc")) }
    Card(padding = 12) {
        Text("Name and description", fontWeight = FontWeight.SemiBold)
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedTextField(name, { name = it.take(40) }, label = { Text("Device name") }, singleLine = true, modifier = Modifier.weight(1f))
            FieldButton("Save", name.isNotBlank() && name != node.s("name")) { save("name", name.trim()) }
        }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedTextField(desc, { desc = it.take(200) }, label = { Text("Description (shown under ⓘ)") }, singleLine = true, modifier = Modifier.weight(1f))
            FieldButton("Save", desc != node.s("desc")) { save("desc", desc.trim()) }
        }
    }
}

@Composable
private fun FoldersCard(id: String, node: JSONObject, changed: () -> Unit) {
    var add by remember { mutableStateOf(false) }
    var del by remember { mutableStateOf("") }
    var edit by remember { mutableStateOf<JSONObject?>(null) }
    val folders = node.a("folders").objs()
    val name = AppState.nodeName(id)
    Card(padding = 12) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("Shared folders", fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
            TextButton({ add = true }) { Text("Add folder") }
        }
        Text("These folders of $name show in Files for accounts allowed to use them.", color = muted(), fontSize = 12.sp)
        if (folders.isEmpty()) Text("Nothing is shared yet.", color = muted(), fontSize = 13.sp)
        folders.forEach { f ->
            Row(verticalAlignment = Alignment.CenterVertically) {
                Icon(Icons.Outlined.Folder, null, Modifier.size(20.dp), tint = MaterialTheme.colorScheme.primary); Gap(10)
                Column(Modifier.weight(1f)) {
                    Text(f.s("name"), fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    val nEx = f.a("exclude").length()
                    Text(f.s("path") + when { f.b("noSub") -> " · without subfolders"; nEx > 0 -> " · $nEx subfolder${if (nEx > 1) "s" else ""} excluded"; else -> "" }, color = muted(), fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                IconButton({ edit = f }) { Icon(Icons.Outlined.Edit, "Edit ${f.s("name")}") }
                IconButton({ del = f.s("name") }) { Icon(Icons.Outlined.Delete, "Stop sharing ${f.s("name")}", tint = crit()) }
            }
        }
    }
    if (add) AddFolderDialog(id, { add = false }) { changed() }
    edit?.let { f -> EditFolderDialog(id, f, { edit = null }) { changed() } }
    if (del.isNotEmpty()) ConfirmDialog("Stop sharing $del?", "The folder and its files stay on $name. They just won't show in Files any more.", "Stop sharing", true, { del = "" }) {
        AppState.api("DELETE", "/api/folders?name=" + enc(del), null, id); AppState.refresh(); changed()
    }
}

/** Picks a folder on the device by browsing it, then shares it under a name. */
@Composable
private fun AddFolderDialog(id: String, onDismiss: () -> Unit, onDone: () -> Unit) {
    var path by remember { mutableStateOf("") }
    var name by remember { mutableStateOf("") }
    var sub by remember { mutableStateOf(true) }
    var dirs by remember { mutableStateOf<List<JSONObject>>(emptyList()) }
    var parent by remember { mutableStateOf("") }
    var err by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    suspend fun browse(p: String) {
        try {
            val r = AppState.api("GET", "/api/browse?path=" + enc(p), null, id)
            path = r.s("path"); parent = r.s("parent"); dirs = r.a("dirs").objs(); err = ""
            if (path.isNotEmpty()) name = shareName(path)
        } catch (e: Exception) { err = e.message ?: "" }
    }
    LaunchedEffect(Unit) { browse("") }
    AppDialog(onDismissRequest = onDismiss, title = { Text("Share a folder of ${AppState.nodeName(id)}") }, text = {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                if (path.isNotEmpty()) IconButton({ AppState.scope.launchSafe { browse(parent) } }) { Icon(Icons.AutoMirrored.Outlined.ArrowBack, "Up") }
                Text(path.ifEmpty { "Choose a drive or folder" }, Modifier.weight(1f), fontSize = 13.sp, color = muted(), maxLines = 2)
            }
            LazyColumn(Modifier.fillMaxWidth().heightIn(max = 240.dp)) {
                items(dirs) { d ->
                    Row(Modifier.fillMaxWidth().clickable { AppState.scope.launchSafe { browse(d.s("path")) } }.padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                        Icon(Icons.Outlined.Folder, null, Modifier.size(18.dp), tint = MaterialTheme.colorScheme.primary); Gap(8)
                        Text(d.s("name"), fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
                if (dirs.isEmpty() && path.isNotEmpty()) item { Text("No folders inside.", color = muted(), fontSize = 12.sp) }
            }
            OutlinedTextField(name, { name = it.filter { c -> c !in "/\\:*?\"<>|" }.take(40) }, label = { Text("Name shown in Files") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.clickable { sub = !sub }) { Checkbox(sub, { sub = it }); Text("Include subfolders", fontSize = 14.sp) }
            if (err.isNotEmpty()) Text(err, color = crit(), fontSize = 12.sp)
        }
    }, confirmButton = {
        Button({
            busy = true
            AppState.scope.launchSafe {
                try { AppState.api("POST", "/api/folders", jobj("name" to name.trim(), "path" to path, "subfolders" to sub), id); AppState.refresh(); onDone(); onDismiss() }
                catch (e: Exception) { err = e.message ?: "" } finally { busy = false }
            }
        }, enabled = !busy && path.isNotEmpty() && name.isNotBlank()) { Text("Share this folder") }
    }, dismissButton = { TextButton(onDismiss) { Text("Cancel") } })
}

/** A default name for a shared folder: its last part, "C drive" for a drive root (0.6.2: "C:" was refused). */
fun shareName(path: String): String {
    val t = path.trimEnd('/', '\\')
    if (t.length == 2 && t[1] == ':') return "${t[0].uppercaseChar()} drive"
    if (t.isEmpty()) return "Root"
    return t.substringAfterLast('/').substringAfterLast('\\').filter { it !in "/\\:*?\"<>|" }.take(40).ifEmpty { "Folder" }
}

/** Path relative to a shared folder, slash-separated ("" for the folder itself). */
private fun relTo(base: String, p: String): String =
    if (p.length > base.length) p.substring(base.length).trimStart('/', '\\').replace('\\', '/') else ""

private fun isExcluded(ex: List<String>, rel: String): Boolean {
    val l = rel.lowercase()
    return rel.isNotEmpty() && ex.any { val e = it.lowercase(); l == e || l.startsWith("$e/") }
}

/**
 * Edits a shared folder: its path, whether subfolders are included, and which subfolders
 * inherit the sharing (ticked) or are left out with everything inside them (unticked).
 * The name stays, because account access refers to it.
 */
@Composable
private fun EditFolderDialog(id: String, f: JSONObject, onDismiss: () -> Unit, onDone: () -> Unit) {
    var path by remember { mutableStateOf(f.s("path")) }
    var base by remember { mutableStateOf(f.s("path")) }
    var sub by remember { mutableStateOf(!f.b("noSub")) }
    var ex by remember { mutableStateOf(f.a("exclude").let { a -> (0 until a.length()).map { a.optString(it) }.filter { it.isNotEmpty() } }) }
    var cur by remember { mutableStateOf(f.s("path")) }
    var parent by remember { mutableStateOf("") }
    var dirs by remember { mutableStateOf<List<JSONObject>>(emptyList()) }
    var err by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    suspend fun browse(p: String) {
        try {
            val r = AppState.api("GET", "/api/browse?path=" + enc(p), null, id)
            cur = r.s("path"); parent = r.s("parent"); dirs = r.a("dirs").objs(); err = ""
        } catch (e: Exception) { dirs = emptyList(); err = e.message ?: "" }
    }
    LaunchedEffect(base) { browse(base) }
    AppDialog(onDismissRequest = onDismiss, title = { Text("Edit ${f.s("name")}") }, text = {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedTextField(path, { path = it }, label = { Text("Folder on ${AppState.nodeName(id)}") }, singleLine = true, modifier = Modifier.fillMaxWidth(),
                trailingIcon = { if (path.trim() != base && path.isNotBlank()) TextButton({ base = path.trim(); ex = emptyList() }) { Text("Go") } })
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.clickable { sub = !sub }) { Checkbox(sub, { sub = it }); Text("Include subfolders", fontSize = 14.sp) }
            if (sub) {
                Text("Inherited subfolders", fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
                Text("Ticked subfolders inherit this folder's sharing. Untick one to leave it, and everything inside it, out.", color = muted(), fontSize = 12.sp)
                if (ex.isNotEmpty()) Column {
                    Text("Excluded", fontSize = 12.sp, color = muted())
                    ex.forEach { e ->
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(e, Modifier.weight(1f), fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            TextButton({ ex = ex - e }) { Text("Share again") }
                        }
                    }
                }
                val rel = relTo(base, cur)
                Row(verticalAlignment = Alignment.CenterVertically) {
                    if (rel.isNotEmpty()) IconButton({ AppState.scope.launchSafe { browse(parent) } }) { Icon(Icons.AutoMirrored.Outlined.ArrowBack, "Up") }
                    Text(f.s("name") + if (rel.isNotEmpty()) " / " + rel.replace("/", " / ") else "", Modifier.weight(1f), fontSize = 13.sp, color = muted(), maxLines = 2)
                }
                LazyColumn(Modifier.fillMaxWidth().heightIn(max = 240.dp)) {
                    items(dirs) { d ->
                        val r = relTo(base, d.s("path"))
                        val on = !isExcluded(ex, r)
                        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                            Checkbox(on, { tick ->
                                ex = if (tick) ex.filter { !it.equals(r, true) }
                                else (ex.filter { !it.lowercase().startsWith(r.lowercase() + "/") } + r).sortedBy { it.lowercase() }
                            })
                            Text(d.s("name"), Modifier.weight(1f), fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, color = if (on) MaterialTheme.colorScheme.onSurface else muted())
                            if (on) TextButton({ AppState.scope.launchSafe { browse(d.s("path")) } }) { Text("Open") }
                            else Text("Not shared", fontSize = 12.sp, color = muted())
                        }
                    }
                    if (dirs.isEmpty() && err.isEmpty()) item { Text("No subfolders here.", color = muted(), fontSize = 12.sp) }
                }
            }
            if (err.isNotEmpty()) Text(err, color = crit(), fontSize = 12.sp)
        }
    }, confirmButton = {
        Button({
            busy = true
            AppState.scope.launchSafe {
                try {
                    AppState.api("PUT", "/api/folders", jobj("name" to f.s("name"), "path" to path.trim(), "subfolders" to sub, "exclude" to org.json.JSONArray(if (path.trim() == base) ex else emptyList<String>())), id)
                    AppState.refresh(); onDone(); onDismiss()
                } catch (e: Exception) { err = e.message ?: "" } finally { busy = false }
            }
        }, enabled = !busy && path.isNotBlank()) { Text("Save") }
    }, dismissButton = { TextButton(onDismiss) { Text("Cancel") } })
}

@Composable
private fun ConnectionCard(node: JSONObject, autoType: String, save: (List<Pair<String, Any?>>) -> Unit) {
    val key = node.s("nodeId")
    var mode by remember(key) { mutableStateOf(node.s("mode", "direct")) }
    var upnp by remember(key) { mutableStateOf(node.b("upnp")) }
    var prov by remember(key) { mutableStateOf(node.s("ddnsProvider")) }
    var domain by remember(key) { mutableStateOf(node.s("ddnsDomain")) }
    var token by remember(key) { mutableStateOf("") }
    var ddnsUser by remember(key) { mutableStateOf(node.s("ddnsUser")) }
    var url by remember(key) { mutableStateOf(node.s("ddnsUrl")) }
    var laptop by remember(key) { mutableStateOf(node.b("laptop")) }
    var devType by remember(key) { mutableStateOf(node.s("deviceType")) }
    var scheme by remember(key) { mutableStateOf(node.s("webUiScheme")) }
    Card(padding = 12) {
        Text("Connection", fontWeight = FontWeight.SemiBold)
        SelectField("How other devices reach it away from home", mode, listOf("direct" to "Direct, with port mapping", "relay" to "Through the Cluster Master",
            "vpn" to "VPN only", "lan" to "Home network only")) { mode = it }
        Text(when (mode) {
            "direct" -> "Phones and PCs away from home connect straight to this device: the router passes its port to it (opened by UPnP or forwarded by hand)."
            "relay" -> "Away from home, connections arrive at the Cluster Master, which passes them on over the home network. This device opens nothing to the internet."
            "vpn" -> "This device answers only on the Action Tunnel VPN (and the adapters you pick): turn on the VPN to reach it from outside."
            else -> "Only devices on the same network connect directly. Away from home they still reach it through the Cluster Master, if there is one."
        }, color = muted(), fontSize = 12.sp)
        Toggle("Open the port on the router automatically (UPnP)", upnp) { upnp = it }
        // 0.8.7: device type; a laptop holds the Cluster Master role only when no other device is on
        val typeNames = mapOf("nas" to "NAS", "server" to "Server", "desktop" to "Desktop", "laptop" to "Laptop")
        SelectField("Device type", devType, listOf("" to "Automatic: ${typeNames[autoType] ?: "Desktop"}") + typeNames.toList()) { devType = it }
        Text("A laptop holds the Cluster Master role only when no other device is on. Set NAS, server or desktop if it was detected wrong.", color = muted(), fontSize = 12.sp)
        Toggle("This is a laptop: often away from home, reached at its own address", laptop) { laptop = it }
        if (AppState.nodeObj(key)?.s("os") == "synology" || node.s("webUiScheme").isNotEmpty() || isNasNode(key))
            SelectField("DSM opens with", scheme, listOf("" to "As DSM is set up", "https" to "HTTPS (5001)", "http" to "HTTP (5000)")) { scheme = it }
        Text("This device's own internet name: only for a device away from home. Leave it empty to use the cluster's (Cluster card above).", color = muted(), fontSize = 12.sp)
        OutlinedTextField(domain, { domain = it.trim() }, label = { Text("Its own name (optional)") }, singleLine = true, modifier = Modifier.fillMaxWidth())
        DdnsFields(prov, { prov = it }, ddnsUser, { ddnsUser = it }, token, { token = it }, node.s("ddnsToken") == "set", null, {}, false, url, { url = it })
        Text("Changing how devices connect takes effect after a restart; you'll be asked.", color = muted(), fontSize = 12.sp)
        Button({
            save(listOfNotNull("mode" to mode, "upnp" to upnp, "laptop" to laptop, "deviceType" to devType, "webUiScheme" to scheme, "ddnsProvider" to prov, "ddnsDomain" to domain, "ddnsUrl" to url, "ddnsUser" to ddnsUser, if (token.isNotEmpty()) "ddnsToken" to token else null))
        }, Modifier.fillMaxWidth()) { Text("Save connection settings") }
    }
}


/** Router port mapping, public address and dynamic DNS of the device, as its own Settings › Connection shows them (0.6.2). */
@Composable
private fun ReachCard(id: String, n: JSONObject) {
    var r by remember(id) { mutableStateOf<JSONObject?>(null) }
    var err by remember(id) { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var diag by remember { mutableStateOf(false) }
    var sdiag by remember { mutableStateOf(false) }
    LaunchedEffect(id) { try { r = AppState.api("GET", "/api/tools/reach", node = id); err = "" } catch (e: Exception) { err = e.message ?: "" } }
    if (diag) NodeDiagDialog(id) { diag = false }
    if (sdiag) SiteDiagDialog(id) { sdiag = false }
    var dnsFix by remember { mutableStateOf(false) }
    if (dnsFix) DnsFixDialog(id) { dnsFix = false }
    Card(padding = 12) {
        Text("Reachability", fontWeight = FontWeight.SemiBold)
        r?.let { x ->
            if (x.s("netWarning").isNotEmpty()) Banner(x.s("netWarning"), warnC())
            Rows {
                KV("Public address", x.s("publicIp").ifEmpty { x.s("routerIp").ifEmpty { "unknown" } })
                KV("Router port mapping", when { x.b("mapped") -> "Open on port ${x.i("port", 0)}"; x.b("upnp") -> "Not mapped: ${x.s("mapError").ifEmpty { x.s("routerError") }}"; else -> "Off" },
                    if (x.b("mapped")) good() else if (x.b("upnp")) warnC() else Color.Unspecified)
                if (x.s("ddns").isNotEmpty()) KV("Dynamic DNS", x.s("ddns") + if (x.s("ddnsError").isNotEmpty()) " · ${x.s("ddnsError")}" else "", if (x.s("ddnsError").isNotEmpty()) crit() else Color.Unspecified)
                KV("Cluster Master", AppState.nodeName(x.s("relayHolder")))
            }
        }
        if (err.isNotEmpty()) Text(err, color = crit(), fontSize = 12.sp)
        androidx.compose.foundation.layout.FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedButton({ diag = true }) { Text("Check connection") }
            if (AppState.can("net.diag", id)) OutlinedButton({ sdiag = true }) { Text("Full diagnosis") }
            if (AppState.can("devices.config", id)) TextButton({ busy = true; AppState.scope.launchSafe {
                try { r = AppState.api("POST", "/api/tools/reach/reset", JSONObject(), id); err = "" } catch (e: Exception) { err = e.message ?: "" } finally { busy = false } } }, enabled = !busy) {
                Text(if (busy) "Checking…" else "Check again")
            }
        }
        if (AppState.can("net.diag", id)) OutlinedButton({ dnsFix = true }) { Text("DNS and certificate troubleshooter") }
    }
}

/** Every other setting of the device (the same as its own web interface), for the master and device admins (0.6.2). */
@Composable
private fun AdvancedCard(node: JSONObject, save: (List<Pair<String, Any?>>) -> Unit) {
    val key = node.s("nodeId")
    var open by remember { mutableStateOf(false) }
    // key, label, kind: i = number, s = text, b = switch
    val fields = listOf(
        Triple("port", "Port (restart)", "i"), Triple("publicPort", "Outside port on the router (0 = same)", "i"),
        Triple("publicIpUrl", "Public IP lookup address", "s"), Triple("homeNet", "Home network (e.g. 192.168.1.0/24)", "s"),
        Triple("webUi", "Its own web interface address", "s"), Triple("rclonePath", "rclone path", "s"),
        Triple("sampleSec", "Metrics sample interval (s)", "i"), Triple("historyDays", "Metrics history (days)", "i"),
        Triple("logDays", "Keep logs (days)", "i"),
        Triple("warnSec", "Warning before power actions (s)", "i"), Triple("wakePort", "Wake-on-LAN port", "i"),
        Triple("wakeRepeat", "Wake-on-LAN packets sent", "i"), Triple("chunkKb", "Transfer chunk size (KB)", "i"),
        Triple("bwLimitKb", "Transfer speed limit (KB/s, 0 = none)", "i"),
        Triple("keepAwake", "Keep awake during transfers", "b"), Triple("notifyConnect", "Notify when someone connects", "b"),
        Triple("pushGateway", "Host the push gateway", "b"), Triple("fwPrivateOnly", "Windows: accept connections on Private networks only", "b"),
        Triple("noWake", "Wake-on-LAN turned off", "b"))
    val vals = remember(key) { androidx.compose.runtime.mutableStateMapOf<String, String>().apply {
        fields.forEach { (k, _, t) -> put(k, if (t == "b") node.optBoolean(k).toString() else node.opt(k)?.takeIf { it != JSONObject.NULL }?.toString() ?: "") }
        put("updateChannel", node.s("updateChannel", "stable")); put("logLevel", node.s("logLevel", "normal"))
    } }
    Card(padding = 12) {
        Row(Modifier.fillMaxWidth().clickable { open = !open }, verticalAlignment = Alignment.CenterVertically) {
            Text("All other settings", fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f)); Text(if (open) "Hide" else "Show", color = MaterialTheme.colorScheme.primary)
        }
        if (open) {
            fields.forEach { (k, label, t) ->
                if (t == "b") Toggle(label, vals[k] == "true") { vals[k] = it.toString() }
                else OutlinedTextField(vals[k] ?: "", { v -> vals[k] = if (t == "i") v.filter { it.isDigit() } else v }, label = { Text(label) }, singleLine = true, modifier = Modifier.fillMaxWidth())
            }
            SelectField("Update channel", vals["updateChannel"] ?: "stable", listOf("stable" to "Stable", "beta" to "Beta")) { vals["updateChannel"] = it }
            SelectField("Logging", vals["logLevel"] ?: "normal", listOf("normal" to "Normal", "debug" to "Detailed")) { vals["logLevel"] = it }
            Button({
                save(fields.map { (k, _, t) -> k to when (t) { "b" -> vals[k] == "true"; "i" -> vals[k]?.toIntOrNull() ?: 0; else -> vals[k]?.trim() ?: "" } } +
                    listOf("updateChannel" to vals["updateChannel"], "logLevel" to vals["logLevel"]))
            }, Modifier.fillMaxWidth()) { Text("Save these settings") }
        }
    }
}

/** Check connection (0.6.2): the relay holder tries every address of the device and says what fails. */
@Composable
fun NodeDiagDialog(id: String, onDone: () -> Unit) {
    val ctx = androidx.compose.ui.platform.LocalContext.current
    var r by remember { mutableStateOf<JSONObject?>(null) }
    var err by remember { mutableStateOf("") }
    LaunchedEffect(id) {
        val holder = relayHolderId()
        r = try { AppState.api("GET", "/api/diag/node?id=$id", node = holder.takeIf { it.isNotEmpty() && it != id }) }
            catch (_: Exception) { try { AppState.api("GET", "/api/diag/node?id=$id") } catch (e: Exception) { err = e.message ?: ""; null } }
    }
    AppDialog(onDone, confirmButton = { TextButton(onDone) { Text("Close") } }, dismissButton = {
        TextButton({
            val cb = ctx.getSystemService(android.content.ClipboardManager::class.java)
            cb.setPrimaryClip(android.content.ClipData.newPlainText("Connection check", r?.toString(2) ?: err)); AppState.toast("Copied")
        }, enabled = r != null) { Text("Copy details") }
    }, title = { Text("Connection to ${AppState.nodeName(id)}") }, text = {
        Column(Modifier.heightIn(max = 460.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            val x = r
            when {
                err.isNotEmpty() -> Text(err, color = crit())
                x == null -> Text("Trying every address…", color = muted())
                else -> {
                    x.a("advice").strs().forEach { Text(it, fontSize = 13.sp, color = if (it.startsWith("Everything") || it.contains("reachable")) good() else warnC()) }
                    Text("Tried by ${x.s("checkedBy")}", fontWeight = FontWeight.Medium, fontSize = 13.sp)
                    x.a("probes").objs().forEach { p ->
                        Column {
                            Text(p.s("addr"), fontSize = 12.sp, fontFamily = androidx.compose.ui.text.font.FontFamily.Monospace)
                            Text(p.s("result"), fontSize = 12.sp, color = if (p.b("ok")) good() else warnC())
                        }
                    }
                    Rows {
                        KV("Connection", "${x.s("mode")}, port ${x.i("port", 0)}" + if (x.i("outsidePort", 0) != x.i("port", 0)) " (outside ${x.i("outsidePort", 0)})" else "")
                        KV("Port mapping", when (x.s("upnp")) { "ok" -> "Mapped"; "" -> "Not used"; else -> x.s("upnp") })
                        KV("Internet name", x.s("ddns").ifEmpty { "none" })
                        KV("Signs of life", if (x.b("seen")) "Seen just now" else "Not seen")
                    }
                }
            }
        }
    })
}


/** Full diagnosis (0.6.4): every online device tries the target from where it sits, so a
 *  relay holder on the same home network as the target cannot hide a broken way in from
 *  the internet. Reached from the phone, which — on mobile data — is the off-network vantage. */
@Composable
fun SiteDiagDialog(id: String, onDone: () -> Unit) {
    val ctx = androidx.compose.ui.platform.LocalContext.current
    var r by remember { mutableStateOf<JSONObject?>(null) }
    var err by remember { mutableStateOf("") }
    LaunchedEffect(id) {
        r = try { AppState.api("GET", "/api/diag/site?id=$id") } catch (e: Exception) { err = e.message ?: ""; null }
    }
    fun kindLabel(k: String) = when (k) { "lan" -> "home"; "ddns" -> "DNS"; "public" -> "public"; else -> k }
    fun isPositive(a: String) = a.contains("reachable from the internet") || a.contains("answers as it should") || a.contains("working") || a.contains("by design")
    AppDialog(onDone, confirmButton = { TextButton(onDone) { Text("Close") } }, dismissButton = {
        TextButton({
            val cb = ctx.getSystemService(android.content.ClipboardManager::class.java)
            cb.setPrimaryClip(android.content.ClipData.newPlainText("Full diagnosis", r?.toString(2) ?: err)); AppState.toast("Copied")
        }, enabled = r != null) { Text("Copy details") }
    }, title = { Text("Full diagnosis · ${AppState.nodeName(id)}") }, text = {
        Column(Modifier.heightIn(max = 480.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            val x = r
            when {
                err.isNotEmpty() -> Text(err, color = crit())
                x == null -> Text("Asking every online device to try ${AppState.nodeName(id)}… up to 15 seconds.", color = muted())
                else -> {
                    x.a("advice").strs().forEach { Text(it, fontSize = 13.sp, color = if (isPositive(it)) good() else warnC()) }
                    Text("Seen from each online device", fontWeight = FontWeight.Medium, fontSize = 13.sp)
                    val vs = x.a("vantages").objs()
                    if (vs.isEmpty()) Text("No other device is online to test from.", color = muted(), fontSize = 12.sp)
                    vs.forEach { v ->
                        Column {
                            Text(v.s("node") + if (v.b("isHolder")) " · Relay" else "", fontSize = 13.sp, fontWeight = FontWeight.Medium)
                            when {
                                v.b("self") -> Text("the device itself (cannot test itself)", fontSize = 12.sp, color = muted())
                                v.b("sameLan") -> Text("same home network", fontSize = 12.sp, color = warnC())
                                else -> Text("off the home network", fontSize = 12.sp, color = good())
                            }
                            v.a("probes").objs().forEach { p ->
                                Text("${kindLabel(p.s("kind"))}: ${p.s("result")}", fontSize = 12.sp, color = if (p.b("ok")) good() else warnC())
                            }
                        }
                    }
                    Rows {
                        KV("Public IP", x.s("publicIp").ifEmpty { "unknown" } + if (x.i("outsidePort", 0) != 0) " · outside ${x.i("outsidePort", 0)}" else "")
                        KV("Internet name", x.s("ddns").ifEmpty { "none" } + if (x.s("ddnsResolved").isNotEmpty()) " → ${x.s("ddnsResolved")}" + (if (x.b("ddnsStale")) " (stale)" else " (matches)") else "")
                        KV("Port mapping", when (x.s("upnp")) { "ok" -> "Mapped"; "" -> "Not used"; else -> x.s("upnp") } + if (x.b("doubleNat")) " · double NAT" else "")
                    }
                }
            }
        }
    })
}

fun isNasNode(id: String) = AppState.nodeObj(id)?.let { it.s("os") == "synology" || it.s("webUi").contains(":500") } == true

/** The whole site's settings (0.6.3): its internet name, and which devices hold the relay first. */
@Composable
private fun SiteCard() {
    val st = AppState.site.optJSONObject("settings") ?: return
    val nodes = AppState.nodes()
    val holderOwn = nodes.find { it.b("relay") }?.s("ownDdns") ?: ""
    var ddns by remember { mutableStateOf(st.s("ddns").ifEmpty { holderOwn }) }
    var prov by remember { mutableStateOf(st.s("ddnsProvider")) }
    var token by remember { mutableStateOf("") }
    var url by remember { mutableStateOf(st.s("ddnsUrl")) }
    var ddnsUser by remember { mutableStateOf(st.s("ddnsUser")) }
    var ddnsKey by remember { mutableStateOf("") }
    val order = st.a("relayOrder").strs()
    var pref by remember { mutableStateOf(order.getOrNull(0) ?: "") }
    var fb by remember { mutableStateOf(order.getOrNull(1) ?: "") }
    var busy by remember { mutableStateOf(false) }
    val op = st.optJSONObject("outPorts") ?: JSONObject()
    var outVoice by remember { mutableStateOf(op.optInt("voice").takeIf { it > 0 }?.toString() ?: "") }
    var outVpn by remember { mutableStateOf(op.optInt("vpn").takeIf { it > 0 }?.toString() ?: "") }
    var outTurn by remember { mutableStateOf(op.optInt("turn").takeIf { it > 0 }?.toString() ?: "") }
    val opts = nodes.map { it.s("id") to it.s("name") }
    Card(padding = 12) {
        Text("Cluster", fontWeight = FontWeight.SemiBold)
        Text("One internet name for the home, used by every device and phone away from home. Whichever device is the Cluster Master keeps it up to date.", color = muted(), fontSize = 12.sp)
        OutlinedTextField(ddns, { ddns = it.trim() }, label = { Text("Cluster's internet name, e.g. myhome.asuscomm.com") }, singleLine = true, modifier = Modifier.fillMaxWidth())
        DdnsFields(prov, { prov = it }, ddnsUser, { ddnsUser = it }, token, { token = it }, st.s("ddnsToken") == "set", ddnsKey, { ddnsKey = it }, st.s("ddnsKey") == "set", url, { url = it })
        SelectField("Preferred Cluster Master", pref, listOf("" to "Automatic (agent first)") + opts) { pref = it }
        SelectField("Fallback Cluster Master", fb, listOf("" to "Automatic") + opts) { fb = it }
        Text("Outside ports: only when you forwarded a port on the router to a different number. Away from home, devices use the internet name with these numbers. Empty = the same number.", color = muted(), fontSize = 12.sp)
        val num = { v: String -> v.filter { it.isDigit() }.take(5) }
        OutlinedTextField(outVoice, { outVoice = num(it) }, label = { Text("Voice, TCP (inside 64738)") }, singleLine = true, modifier = Modifier.fillMaxWidth())
        OutlinedTextField(outVpn, { outVpn = num(it) }, label = { Text("VPN, UDP and TCP (inside 47112)") }, singleLine = true, modifier = Modifier.fillMaxWidth())
        OutlinedTextField(outTurn, { outTurn = num(it) }, label = { Text("Remote screen relay, UDP") }, singleLine = true, modifier = Modifier.fillMaxWidth())
        Button({
            busy = true
            AppState.scope.launchSafe {
                try {
                    val body = jobj("ddns" to ddns, "ddnsProvider" to prov, "ddnsUrl" to url, "relayOrder" to org.json.JSONArray(listOf(pref, fb).filter { it.isNotEmpty() }.distinct()))
                    if (token.isNotEmpty()) body.put("ddnsToken", token)
                    if (ddnsKey.isNotEmpty()) body.put("ddnsKey", ddnsKey)
                    body.put("ddnsUser", ddnsUser)
                    body.put("outPorts", jobj("voice" to (outVoice.toIntOrNull() ?: 0), "vpn" to (outVpn.toIntOrNull() ?: 0), "turn" to (outTurn.toIntOrNull() ?: 0)))
                    AppState.api("POST", "/api/site/settings", body); AppState.toast("Cluster settings saved"); AppState.refresh()
                } finally { busy = false }
            }
        }, Modifier.fillMaxWidth(), enabled = !busy && AppState.can("devices.config")) { Text("Save cluster settings") }
    }
}


/** A free dynamic DNS service (the server's ddns_providers.go; the web page's DDNS_PROVS). */
data class DdnsProv(val id: String, val name: String, val signup: String, val login: String, val keys: String, val user: String?, val tok: String, val key: String?, val txt: Boolean, val where: String)

val DDNS_PROVS = listOf(
    DdnsProv("duckdns", "Duck DNS", "https://www.duckdns.org/", "https://www.duckdns.org/", "", null, "Token", null, true, "The token is at the top of your duckdns.org page."),
    DdnsProv("desec", "deSEC", "https://desec.io/signup", "https://desec.io/login", "https://desec.io/tokens", null, "Token", null, true, "Free names under dedyn.io; the token is shown when the account is made."),
    DdnsProv("dynu", "Dynu", "https://www.dynu.com/en-US/ControlPanel/CreateAccount", "https://www.dynu.com/en-US/ControlPanel", "https://www.dynu.com/en-US/ControlPanel/APICredentials", "Dynu user name", "Dynu password (or IP update password)", "API key (for the certificate)", true, "Add the name under DDNS Services; the API key is under API Credentials."),
    DdnsProv("dynv6", "dynv6", "https://dynv6.com/users/sign_up", "https://dynv6.com/users/sign_in", "https://dynv6.com/keys", null, "HTTP token", null, true, "Create a zone, then copy an HTTP token from Keys."),
    DdnsProv("ipv64", "IPv64", "https://ipv64.net/account", "https://ipv64.net/account", "https://ipv64.net/dyndns", null, "Domain update token", "Account API key (for the certificate)", true, "The update token is on the DynDNS page, the API key under Account."),
    DdnsProv("freemyip", "FreeMyIP", "https://freemyip.com/", "https://freemyip.com/", "", null, "Token", null, true, "Claim a name on freemyip.com; no account needed."),
    DdnsProv("cloudflare", "Cloudflare (your own domain)", "https://dash.cloudflare.com/sign-up", "https://dash.cloudflare.com/login", "https://dash.cloudflare.com/profile/api-tokens", null, "API token (Zone › DNS › Edit)", null, true, "Make an API token with the Edit zone DNS template."),
    DdnsProv("noip", "No-IP", "https://www.noip.com/sign-up", "https://www.noip.com/login", "https://my.noip.com/dynamic-dns", "No-IP user name or email", "Password", null, false, "Free names must be confirmed every 30 days. Certificates use port 443 or 80."),
    DdnsProv("freedns", "FreeDNS (afraid.org)", "https://freedns.afraid.org/signup/", "https://freedns.afraid.org/zc.php?step=1", "https://freedns.afraid.org/dynamic/v2/", null, "Update token (or the v2 update link)", null, false, "Copy the v2 update link from Dynamic DNS. Certificates use port 443 or 80."),
    DdnsProv("ydns", "YDNS", "https://ydns.io/signup", "https://ydns.io/login", "https://ydns.io/user/api", "API user name", "API secret", null, false, "The API user name and secret are on the API page. Certificates use port 443 or 80."),
)

/** The "Kept up to date by" picker and the boxes and links of the chosen service. key == null: no certificate key box. */
@Composable
fun DdnsFields(prov: String, setProv: (String) -> Unit, user: String, setUser: (String) -> Unit, token: String, setToken: (String) -> Unit, tokenSaved: Boolean,
               key: String?, setKey: (String) -> Unit, keySaved: Boolean, url: String, setUrl: (String) -> Unit) {
    val ctx = androidx.compose.ui.platform.LocalContext.current
    val saved = { l: String, set: Boolean -> if (set) "$l (saved; type to replace)" else l }
    SelectField("Kept up to date by", prov, listOf("" to "My router (e.g. ASUS) or another service") + DDNS_PROVS.map { it.id to it.name } + listOf("url" to "Custom update address")) { setProv(it) }
    val p = DDNS_PROVS.find { it.id == prov }
    if (p != null) {
        if (p.user != null) OutlinedTextField(user, { setUser(it.trim()) }, label = { Text(p.user) }, singleLine = true, modifier = Modifier.fillMaxWidth())
        OutlinedTextField(token, { setToken(it.trim()) }, label = { Text(saved(p.tok, tokenSaved)) }, singleLine = true, modifier = Modifier.fillMaxWidth())
        if (p.key != null && key != null) OutlinedTextField(key, { setKey(it.trim()) }, label = { Text(saved(p.key, keySaved)) }, singleLine = true, modifier = Modifier.fillMaxWidth())
        Text(p.where + if (p.txt && key != null) " The HTTPS certificate can come through this sign-in (Cluster › HTTPS certificate on the web page)." else "", color = muted(), fontSize = 12.sp)
        val open = { u: String -> runCatching { ctx.startActivity(android.content.Intent(android.content.Intent.ACTION_VIEW, android.net.Uri.parse(u)).addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK)) } }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (p.signup == p.login) OutlinedButton({ open(p.signup) }) { Text("Open ${p.name.substringBefore(" (")}") }
            else { OutlinedButton({ open(p.signup) }) { Text("Sign up") }; OutlinedButton({ open(p.login) }) { Text("Sign in") } }
            if (p.keys.isNotEmpty()) TextButton({ open(p.keys) }) { Text("Keys") }
        }
    }
    if (prov == "url") OutlinedTextField(url, { setUrl(it.trim()) }, label = { Text("Update address ({ip} is replaced)") }, singleLine = true, modifier = Modifier.fillMaxWidth())
}
