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
                    OutlinedButton({ DevCfg.node = holder; AppState.node = holder }) { Icon(Icons.Outlined.Hub, null, Modifier.size(16.dp)); Gap(); Text("Relay holder: ${AppState.nodeName(holder)}") }
                else if (holder == id) Pill("This is the relay holder", MaterialTheme.colorScheme.primary)
            }
        }
        if (!n.b("online")) item { Banner("${n.s("name")} is asleep. Wake it to change its settings.", warnC()) }
        if (err.isNotEmpty()) item { Banner(err, crit()) }
        if (pending.isNotEmpty()) item {
            Card(padding = 12) {
                Text("Waiting for a restart", fontWeight = FontWeight.SemiBold)
                pending.forEach { p -> KV(p.s("label"), "${p.s("before")} → ${p.s("now")}") }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button({ AppState.scope.launchSafe { val r = AppState.api("POST", "/api/node/apply", JSONObject(), id); AppState.toast(r.s("message", "Restarting")); kotlinx.coroutines.delay(8000); ver++ } }) { Text("Restart now") }
                    TextButton({ AppState.scope.launchSafe { AppState.api("POST", "/api/node/apply", jobj("discard" to true), id); ver++ } }) { Text("Discard") }
                }
            }
        }
        if (cfg != null) {
            item { GeneralCard(node) { k, v -> AppState.scope.launchSafe { save(k to v) } } }
            item { FoldersCard(id, node) { ver++ } }
            item { ConnectionCard(node) { pairs -> AppState.scope.launchSafe { save(*pairs.toTypedArray()) } } }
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
            if (path.isNotEmpty()) name = path.trimEnd('/', '\\').substringAfterLast('/').substringAfterLast('\\').take(40)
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
            OutlinedTextField(name, { name = it.filter { c -> c !in "/\\:" }.take(40) }, label = { Text("Name shown in Files") }, singleLine = true, modifier = Modifier.fillMaxWidth())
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
private fun ConnectionCard(node: JSONObject, save: (List<Pair<String, Any?>>) -> Unit) {
    val key = node.s("nodeId")
    var mode by remember(key) { mutableStateOf(node.s("mode", "direct")) }
    var upnp by remember(key) { mutableStateOf(node.b("upnp")) }
    var prov by remember(key) { mutableStateOf(node.s("ddnsProvider")) }
    var domain by remember(key) { mutableStateOf(node.s("ddnsDomain")) }
    var token by remember(key) { mutableStateOf("") }
    var url by remember(key) { mutableStateOf(node.s("ddnsUrl")) }
    Card(padding = 12) {
        Text("Connection", fontWeight = FontWeight.SemiBold)
        SelectField("How phones reach it from outside", mode, listOf("direct" to "Direct, with port mapping", "relay" to "Through the always-on agent",
            "vpn" to "VPN only", "lan" to "Home network only")) { mode = it }
        Toggle("Open the port on the router automatically (UPnP)", upnp) { upnp = it }
        SelectField("Internet name (dynamic DNS)", prov, listOf("" to "Kept up to date by my router (e.g. ASUS)", "duckdns" to "DuckDNS", "url" to "Another service (update address)")) { prov = it }
        OutlinedTextField(domain, { domain = it.trim() }, label = { Text("Name, e.g. myhome.asuscomm.com") }, singleLine = true, modifier = Modifier.fillMaxWidth())
        if (prov == "duckdns") OutlinedTextField(token, { token = it.trim() }, label = { Text(if (node.s("ddnsToken") == "set") "DuckDNS token (saved; type to replace)" else "DuckDNS token") }, singleLine = true, modifier = Modifier.fillMaxWidth())
        if (prov == "url") OutlinedTextField(url, { url = it.trim() }, label = { Text("Update address ({ip} is replaced)") }, singleLine = true, modifier = Modifier.fillMaxWidth())
        Text("Changing how phones connect takes effect after a restart; you'll be asked.", color = muted(), fontSize = 12.sp)
        Button({
            save(listOfNotNull("mode" to mode, "upnp" to upnp, "ddnsProvider" to prov, "ddnsDomain" to domain, "ddnsUrl" to url, if (token.isNotEmpty()) "ddnsToken" to token else null))
        }, Modifier.fillMaxWidth()) { Text("Save connection settings") }
    }
}
