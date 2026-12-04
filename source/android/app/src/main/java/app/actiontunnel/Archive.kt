package app.actiontunnel

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.material3.Checkbox
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONArray
import org.json.JSONObject

// Inside a compressed file (0.6.6): its contents, what to take out, and where it goes (any
// device or storage). The device that holds the archive extracts it and sends the files.

/** 0.7.7: RAR volumes too (name.part2.rar, name.r00): any of them opens the whole set. */
fun isArchive(n: String) = Regex("""\.(zip|tar|tgz|tbz2?|gz|7z|rar|r\d{2,3})$""", RegexOption.IGNORE_CASE).containsMatchIn(n)

@Composable
fun ArchiveDialog(loc: String, dstDefault: String, onDismiss: () -> Unit) {
    val name = loc.substringAfterLast('/')
    val stem = name.replace(Regex("""\.part\d+\.rar$""", RegexOption.IGNORE_CASE), "").replace(Regex("""\.(tar\.(gz|bz2)|tgz|tbz2?|zip|tar|gz|7z|rar|r\d{2,3})$""", RegexOption.IGNORE_CASE), "")
    var ents by remember { mutableStateOf<List<JSONObject>>(emptyList()) }
    var total by remember { mutableStateOf(0L) }
    var err by remember { mutableStateOf("") }
    val sel = remember { mutableStateListOf<String>() }
    val roots = remember {
        val r = FilesState.roots
        r.a("nodes").objs().flatMap { n -> n.a("folders").strs().map { f -> "n/${n.s("id")}/$f" to "${n.s("name")} / $f" } } +
            r.a("storage").objs().map { s -> "s/${s.s("id")}" to s.s("name") }
    }
    val defRoot = dstDefault.split("/").let { p -> p.take(if (p.firstOrNull() == "n") 3 else 2).joinToString("/") }
    var root by remember { mutableStateOf(roots.firstOrNull { it.first == defRoot }?.first ?: roots.firstOrNull()?.first ?: "") }
    var sub by remember { mutableStateOf(dstDefault.split("/").drop(if (dstDefault.startsWith("n/")) 3 else 2).joinToString("/")) }
    var newFolder by remember { mutableStateOf(true) }
    var conflict by remember { mutableStateOf("skip") }
    var pick by remember { mutableStateOf(false) }
    var conf by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    LaunchedEffect(loc) {
        try { val r = AppState.api("GET", "/api/fs/archive?loc=" + enc(loc)); ents = r.a("entries").objs(); total = r.l("total") } catch (e: Exception) { err = e.message ?: "" }
    }
    fun covered(n: String) = sel.any { n == it || n.startsWith("$it/") }
    AppDialog(onDismissRequest = onDismiss, title = { Text(name, maxLines = 2, overflow = TextOverflow.Ellipsis) }, text = {
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            if (err.isNotEmpty()) Text(err, color = crit(), fontSize = 13.sp)
            else if (ents.isEmpty()) Text("Reading the archive…", color = muted())
            else {
                val chosen = ents.filter { !it.b("dir") && (sel.isEmpty() || covered(it.s("name"))) }
                Text("${ents.count { !it.b("dir") }} files · ${mb(total.toDouble())} · " + if (sel.isEmpty()) "nothing ticked: everything" else "${chosen.size} chosen", fontSize = 12.sp, color = muted())
                // 0.7.7: everything or nothing in one tap (the top-level entries cover all the rest)
                val tops = ents.map { it.s("name") }.filter { '/' !in it }
                val all = tops.isNotEmpty() && tops.all { it in sel }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    androidx.compose.material3.TriStateCheckbox(if (all) androidx.compose.ui.state.ToggleableState.On else if (sel.isEmpty()) androidx.compose.ui.state.ToggleableState.Off else androidx.compose.ui.state.ToggleableState.Indeterminate,
                        { sel.clear(); if (!all) sel.addAll(tops) })
                    Text(if (all) "Untick all" else "Tick all", fontSize = 13.sp)
                }
                LazyColumn(Modifier.heightIn(max = 260.dp)) {
                    itemsIndexed(ents) { _, e ->
                        val n = e.s("name"); val depth = n.count { it == '/' }; val on = covered(n)
                        Row(Modifier.fillMaxWidth().padding(start = (depth * 12).dp), verticalAlignment = Alignment.CenterVertically) {
                            Checkbox(on, { c -> if (c) { sel.removeAll { it.startsWith("$n/") }; sel.add(n) } else sel.remove(n) }, enabled = !on || n in sel)
                            Text((if (e.b("dir")) "▸ " else "") + n.substringAfterLast('/'), Modifier.weight(1f), fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            if (!e.b("dir")) Text(mb(e.l("size").toDouble()), fontSize = 11.sp, color = muted())
                        }
                    }
                }
            }
            SmallTitle("Extract to")
            Box {
                Text(roots.firstOrNull { it.first == root }?.second ?: "Choose…", Modifier.fillMaxWidth().clickable { pick = true }.padding(vertical = 8.dp), fontWeight = FontWeight.SemiBold)
                DropdownMenu(pick, { pick = false }, Modifier.menuBorder()) { roots.forEach { (k, l) -> DropdownMenuItem(text = { Text(l) }, onClick = { root = k; pick = false }) } }
            }
            OutlinedTextField(sub, { sub = it }, label = { Text("Folder in it (empty = its top)") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            Row(verticalAlignment = Alignment.CenterVertically) { Checkbox(newFolder, { newFolder = it }); Text("Into a new folder named $stem", fontSize = 13.sp) }
            Box {
                Text("When a file exists: " + mapOf("skip" to "skip it", "overwrite" to "replace it", "keepboth" to "keep both", "newer" to "replace if newer")[conflict], Modifier.clickable { conf = true }.padding(vertical = 6.dp), fontSize = 13.sp)
                DropdownMenu(conf, { conf = false }, Modifier.menuBorder()) {
                    listOf("skip" to "Skip it", "overwrite" to "Replace it", "keepboth" to "Keep both", "newer" to "Replace if the archive's is newer").forEach { (k, l) -> DropdownMenuItem(text = { Text(l) }, onClick = { conflict = k; conf = false }) }
                }
            }
            Text("${locLabel(loc.split("/").take(3).joinToString("/"))} does the work and sends the files there.", fontSize = 11.sp, color = muted())
        }
    }, confirmButton = {
        TextButton({
            if (busy || root.isEmpty()) return@TextButton
            busy = true
            val dst = listOf(root, sub.trim('/', ' '), if (newFolder) stem else "").filter { it.isNotEmpty() }.joinToString("/")
            AppState.scope.launchSafe {
                try {
                    AppState.api("POST", "/api/jobs", jobj("mode" to "extract", "src" to JSONArray(listOf(loc)), "dst" to dst, "entries" to JSONArray(sel.toList()), "conflict" to conflict, "wake" to true))
                    AppState.toast("Extracting. Follow it in Transfers."); onDismiss()
                } catch (e: Exception) { AppState.toast(e.message ?: "Failed"); busy = false }
            }
        }, enabled = err.isEmpty() && ents.isNotEmpty() && !busy) { Text("Extract") }
    }, dismissButton = { TextButton(onDismiss) { Text("Cancel") } })
}
