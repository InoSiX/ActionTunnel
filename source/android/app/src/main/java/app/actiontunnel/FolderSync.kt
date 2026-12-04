package app.actiontunnel

import androidx.compose.material.icons.outlined.Pause
import androidx.compose.material.icons.outlined.PlayArrow

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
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
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONArray
import org.json.JSONObject

/** The device that runs folder syncs: the "storage" role holder, else the Cluster Master (0.7.5). */
fun syncRunner(): String? = AppState.site.a("svcRoles").objs().firstOrNull { it.s("role") == "storage" }?.s("holder")?.ifEmpty { null }
    ?: AppState.nodes().firstOrNull { it.b("relay") }?.s("id")

/** Folder sync (0.7.5): folders on several devices kept the same, both ways; the newest change wins. */
@Composable
fun FolderSyncScreen() {
    var list by remember { mutableStateOf(listOf<JSONObject>()) }
    var err by remember { mutableStateOf("") }
    var add by remember { mutableStateOf(false) }
    Every(3000) {
        try { list = AppState.api("GET", "/api/foldersync", null, syncRunner()).a("syncs").objs(); err = "" }
        catch (e: Exception) { err = e.message ?: "" }
    }
    if (add) FolderSyncAddDialog { add = false }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        item {
            Text("Two or more folders on your devices kept the same, both ways. When a file changed in several places, the newest change wins; " +
                "replaced and deleted files are kept in each folder's .at-sync-trash.", color = muted(), fontSize = 13.sp)
        }
        if (AppState.canAny("files.transfer")) item { IconLabelButton(Icons.Outlined.Add, "Sync folders", Modifier.fillMaxWidth(), primary = true) { add = true } }
        if (err.isNotEmpty()) item { Banner(err, crit()) }
        if (list.isEmpty() && err.isEmpty()) item { Empty("No folders are synced yet.") }
        items(list, key = { it.s("id") }) { x ->
            val st = x.optJSONObject("status") ?: JSONObject()
            Card(padding = 14) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text(x.s("name"), fontWeight = FontWeight.SemiBold)
                        Text("Every ${x.optInt("every")} min · ${if (x.b("deletes")) "deletions mirrored" else "deletions not mirrored"}${if (x.optBoolean("subfolders", true)) "" else " · no subfolders"}${if (x.b("paused")) " · paused" else ""}", color = muted(), fontSize = 12.sp)
                    }
                    // 0.7.8: pause or resume from the row
                    if (x.s("owner") == AppState.me.s("user") || AppState.me.b("master")) androidx.compose.material3.IconButton({
                        AppState.scope.launchSafe { AppState.api("POST", "/api/foldersync/pause?id=" + enc(x.s("id")) + "&on=" + (if (x.b("paused")) 0 else 1), JSONObject()); AppState.toast(if (x.b("paused")) "Resumed" else "Paused") }
                    }) { androidx.compose.material3.Icon(if (x.b("paused")) androidx.compose.material.icons.Icons.Outlined.PlayArrow else androidx.compose.material.icons.Icons.Outlined.Pause, if (x.b("paused")) "Resume" else "Pause") }
                    if (st.b("running")) Pill(st.s("current", "Running…"))
                    else OutlinedButton({ AppState.scope.launchSafe { AppState.api("POST", "/api/foldersync/run?id=" + enc(x.s("id")), JSONObject(), syncRunner()); AppState.toast("Syncing…") } }) { Text("Sync now") }
                }
                x.a("locs").strs().forEachIndexed { i, l -> Text((if (i > 0) "⇄ " else "   ") + locLabel(l), fontSize = 13.sp) }
                Text(when {
                    st.s("error").isNotEmpty() -> st.s("error")
                    st.l("last") > 0 -> "Last round ${ago(st.l("last"))}: ${st.optInt("copied")} copied, ${st.optInt("deleted")} removed" +
                        (if (st.optInt("conflicts") > 0) ", ${st.optInt("conflicts")} changed in several places (newest kept)" else "") + " · ${st.optInt("files")} files in sync"
                    else -> "Not run yet"
                }, color = if (st.s("error").isNotEmpty()) crit() else muted(), fontSize = 12.sp)
                if (x.s("owner") == AppState.me.s("user") || AppState.me.b("master")) TextButton({
                    AppState.scope.launchSafe { if (AppState.confirmBiometric("Stop syncing ${x.s("name")}")) { AppState.api("DELETE", "/api/foldersync?id=" + enc(x.s("id"))); AppState.toast("Removed; the files stay") } }
                }) { Text("Remove", color = crit()) }
            }
        }
    }
}

@Composable
fun FolderSyncAddDialog(onDone: () -> Unit) {
    var roots by remember { mutableStateOf(JSONObject()) }
    LaunchedEffect(Unit) { try { roots = AppState.api("GET", "/api/fs/roots") } catch (_: Exception) {} }
    val choices = roots.a("nodes").objs().flatMap { n -> n.a("folders").strs().map { f -> "n/${n.s("id")}/$f" to "${n.s("name")} › $f" } } +
        roots.a("storage").objs().filter { it.b("rw") }.map { s -> "s/${s.s("id")}" to s.s("name") }
    var name by remember { mutableStateOf("") }
    var base by remember { mutableStateOf(listOf("", "")) }
    var sub by remember { mutableStateOf(listOf("", "")) }
    var every by remember { mutableStateOf("15") }
    var deletes by remember { mutableStateOf(true) }
    var subs by remember { mutableStateOf(true) }
    var err by remember { mutableStateOf("") }
    AppDialog(onDone, title = { Text("Sync folders") },
        text = {
            Column(Modifier.heightIn(max = 520.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedTextField(name, { name = it }, Modifier.fillMaxWidth(), label = { Text("Name") }, singleLine = true)
                base.indices.forEach { i ->
                    var open by remember { mutableStateOf(false) }
                    Text("Folder ${i + 1}", fontWeight = FontWeight.Medium)
                    OutlinedButton({ open = true }, Modifier.fillMaxWidth()) { Text(choices.find { it.first == base[i] }?.second ?: "Choose a device and shared folder") }
                    DropdownMenu(open, { open = false }, Modifier.menuBorder()) {
                        choices.forEach { (k, l) -> DropdownMenuItem(text = { Text(l) }, onClick = { base = base.toMutableList().also { it[i] = k }; open = false }) }
                    }
                    OutlinedTextField(sub[i], { v -> sub = sub.toMutableList().also { it[i] = v } }, Modifier.fillMaxWidth(), label = { Text("Subfolder in it (optional)") }, singleLine = true)
                }
                if (base.size < 4) TextButton({ base = base + ""; sub = sub + "" }) { Text("Add another folder") }
                OutlinedTextField(every, { every = it.filter { c -> c.isDigit() } }, Modifier.fillMaxWidth(), label = { Text("Check every (minutes)") }, singleLine = true)
                CheckRow("Mirror deletions (into .at-sync-trash)", deletes) { deletes = !deletes }
                CheckRow("Include subfolders", subs) { subs = !subs }
                if (err.isNotEmpty()) Text(err, color = crit(), fontSize = 13.sp)
            }
        },
        confirmButton = {
            TextButton({
                val locs = base.indices.filter { base[it].isNotEmpty() }.map { i -> listOf(base[i], sub[i].trim('/', ' ')).filter { it.isNotEmpty() }.joinToString("/") }
                if (locs.size < 2) { err = "Choose at least two folders"; return@TextButton }
                AppState.scope.launchSafe {
                    try {
                        AppState.api("POST", "/api/foldersync", jobj("name" to name, "locs" to JSONArray(locs), "every" to (every.toIntOrNull() ?: 15), "deletes" to deletes, "flat" to !subs))
                        AppState.toast("Syncing started"); onDone()
                    } catch (e: Exception) { err = e.message ?: "" }
                }
            }) { Text("Start syncing") }
        },
        dismissButton = { TextButton(onDone) { Text("Cancel") } })
}
