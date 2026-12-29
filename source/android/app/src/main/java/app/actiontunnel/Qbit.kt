package app.actiontunnel

import android.util.Base64
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.basicMarquee
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Pause
import androidx.compose.material.icons.outlined.PlayArrow
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.automirrored.outlined.Sort
import androidx.compose.material.icons.outlined.Speed
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.ArrowUpward
import androidx.compose.material3.HorizontalDivider
import androidx.compose.runtime.LaunchedEffect
import androidx.activity.compose.BackHandler
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.FloatingActionButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.material.icons.outlined.KeyboardDoubleArrowRight
import androidx.compose.material.icons.outlined.Sync
import androidx.compose.material.icons.outlined.Campaign
import androidx.compose.material.icons.outlined.Category
import androidx.compose.material.icons.outlined.VerticalAlignTop
import androidx.compose.foundation.clickable
import org.json.JSONObject

// The qBittorrent connector, laid out like qBittorrent's own Web UI: speeds and free
// space at the top, filters by state and category, a searchable, sortable list, and the
// usual actions on one torrent or several (long-press to select). The device that
// hosts the connector talks to qBittorrent; the phone never needs its password.

private val STATE_FILTERS = listOf("all" to "All", "Downloading" to "Downloading", "Seeding" to "Seeding", "Completed" to "Completed",
    "Paused" to "Paused", "Active" to "Active", "Error" to "Errored")
private val SORTS = listOf("progress" to "Progress", "name" to "Name", "added" to "Date added", "size" to "Size", "dl" to "Download speed",
    "ul" to "Upload speed", "ratio" to "Ratio", "eta" to "Time left")

fun eta(sec: Long): String = if (sec <= 0 || sec >= 8640000) "∞" else dur(sec)

@OptIn(ExperimentalFoundationApi::class, ExperimentalLayoutApi::class)
@Composable
private fun QbitMain(a: AddonCtx) {
    val c = a.c; val view = a.view
    val host = a.host
    val can = a.can
    val raw = a.raw
    var filter by remember { mutableStateOf("all") }
    var cat by remember { mutableStateOf<String?>(null) }
    var q by remember { mutableStateOf("") }
    var searching by remember { mutableStateOf(false) }
    var sort by remember { mutableStateOf(Store.str("qbit.sort", "progress")) }
    var desc by remember { mutableStateOf(Store.bool("qbit.desc", false)) }
    var menu by remember { mutableStateOf(false) }
    var storage by remember { mutableStateOf(Store.bool("qbit.storage", false)) }
    val sel = remember { mutableStateListOf<String>() }
    var detail by remember { mutableStateOf<String?>(null) }
    var add by remember { mutableStateOf(false) }
    var settings by remember { mutableStateOf(false) }
    var remove by remember { mutableStateOf<List<String>?>(null) }

    fun act(action: String, items: List<String> = emptyList(), args: JSONObject = JSONObject(), done: String = "") = a.act(action, items, args, done)
    fun count(k: String, l: List<JSONObject>) = when (k) { "all" -> l.size; "Completed" -> l.count { it.o("raw").d("progress") >= 1.0 }
        "Active" -> l.count { it.o("raw").l("dl") > 0 || it.o("raw").l("ul") > 0 }; else -> l.count { it.s("state") == k } }

    val all = view.a("items").objs()
    val list = all.filter { t ->
        val r = t.o("raw"); val st = t.s("state")
        (when (filter) {
            "all" -> true
            "Completed" -> r.d("progress") >= 1.0
            "Active" -> r.l("dl") > 0 || r.l("ul") > 0
            else -> st == filter
        }) && (cat == null || r.s("category") == cat) && (q.isEmpty() || t.o("cells").s("name").contains(q, true))
    }.let { l ->
        val cmp: Comparator<JSONObject> = when (sort) {
            "name" -> compareBy { it.o("cells").s("name").lowercase() }
            "added" -> compareBy { it.o("raw").l("added") }
            "size" -> compareBy { it.o("raw").l("size") }
            "dl" -> compareBy { it.o("raw").l("dl") }
            "ul" -> compareBy { it.o("raw").l("ul") }
            "ratio" -> compareBy { it.o("raw").d("ratio") }
            "eta" -> compareBy { it.o("raw").l("eta").let { e -> if (e <= 0) Long.MAX_VALUE else e } }
            else -> compareBy { it.o("raw").d("progress") }
        }
        if (desc) l.sortedWith(cmp.reversed()) else l.sortedWith(cmp)
    }

    var volumes by remember(host) { mutableStateOf<List<JSONObject>>(emptyList()) }
    Every(30000, host) { try { volumes = volumesOf(AppState.api("GET", "/api/metrics", null, host).a("disks").objs()) } catch (_: Exception) { } }
    // the volumes that downloading or seeding torrents are on
    fun inState(st: String) = all.filter { it.s("state") == st }.mapNotNull { volumeFor(it.o("raw").s("savePath"), volumes) }.toSet()
    val downloading = inState("Downloading")
    val seeding = inState("Seeding")
    val cats = raw.a("categories").strs()

    AddonPage(a, center = { QbitRates(raw) }, actions = {
        IconButton({ searching = !searching; if (!searching) q = "" }, Modifier.size(42.dp)) {
            Icon(Icons.Outlined.Search, "Search", tint = if (searching) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface) }
        Box {
            IconButton({ menu = true }, Modifier.size(42.dp)) {
                Icon(Icons.AutoMirrored.Outlined.Sort, "Filter and sort", tint = if (filter != "all" || cat != null) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface) }
            DropdownMenu(menu, { menu = false }, Modifier.menuBorder()) {
                @Composable fun head(t: String) = Text(t, Modifier.padding(horizontal = 12.dp, vertical = 4.dp), fontSize = 11.sp, fontWeight = FontWeight.Bold, color = muted())
                @Composable fun pick(t: String, on: Boolean, f: () -> Unit) = DropdownMenuItem(text = { Text(t, fontWeight = if (on) FontWeight.Bold else FontWeight.Normal) },
                    trailingIcon = if (on) ({ Icon(Icons.Outlined.Check, "Chosen", Modifier.size(18.dp), tint = MaterialTheme.colorScheme.primary) }) else null, onClick = { f(); menu = false })
                head("SHOW")
                STATE_FILTERS.forEach { (k, l) -> pick("$l (${count(k, all)})", filter == k) { filter = k } }
                if (cats.isNotEmpty()) {
                    HorizontalDivider(); head("CATEGORY")
                    pick("Any category", cat == null) { cat = null }
                    pick("None", cat == "") { cat = "" }
                    cats.forEach { k -> pick(k, cat == k) { cat = k } }
                }
                HorizontalDivider(); head("SORT BY")
                SORTS.forEach { (k, l) -> pick(if (k == sort) "$l ${if (desc) "↓" else "↑"}" else l, k == sort) {
                    if (k == sort) desc = !desc else { sort = k; desc = k in listOf("added", "size", "dl", "ul", "ratio") }
                    Store.putStr("qbit.sort", sort); Store.putBool("qbit.desc", desc)
                } }
            }
        }
    }) {
        // back closes the search or the selection before it leaves the addon
        BackHandler(searching || sel.isNotEmpty()) { if (sel.isNotEmpty()) sel.clear() else { searching = false; q = "" } }
        if (searching) OutlinedTextField(q, { q = it }, label = { Text("Search by name") }, singleLine = true,
            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp),
            trailingIcon = { if (q.isNotEmpty()) IconButton({ q = "" }) { Icon(Icons.Outlined.Close, "Clear") } })
        LazyColumn(Modifier.weight(1f).fillMaxWidth(), contentPadding = PaddingValues(start = 12.dp, end = 12.dp, top = 6.dp, bottom = 8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            // the volumes of the device that runs the addon, rolled up; the ones torrents use are highlighted
            item {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    val using = volumes.filter { it.s("name") in downloading || it.s("name") in seeding }.joinToString { volumeName(it) }
                    Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).background(MaterialTheme.colorScheme.surface)
                        .clickable(enabled = volumes.isNotEmpty()) { storage = !storage; Store.putBool("qbit.storage", storage) }.padding(horizontal = 10.dp, vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically) {
                        Text("Storage", fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                        Gap(8)
                        FitText(if (volumes.isEmpty()) "${bytes(raw.l("free"))} free" else if (using.isNotEmpty()) "In use: $using" else "${bytes(volumes.sumOf { it.d("free") })} free",
                            Modifier.weight(1f), size = 12.sp, min = 9.sp, weight = FontWeight.Normal, color = if (using.isNotEmpty()) MaterialTheme.colorScheme.primary else muted())
                        if (volumes.isNotEmpty()) Icon(if (storage) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore, if (storage) "Roll up" else "Show storage", Modifier.size(20.dp), tint = muted())
                    }
                    if (storage && volumes.isNotEmpty()) FlowRow(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp), maxItemsInEachRow = 2) {
                        volumes.forEach { v -> val n = v.s("name"); VolumeChip(v, if (n in downloading) "downloading" else if (n in seeding) "seeding" else "", Modifier.weight(1f)) }
                    }
                }
            }
            // a filter hides torrents: say which, one tap to show all again
            if (filter != "all" || cat != null) item {
                val shown = listOfNotNull(if (filter != "all") STATE_FILTERS.first { it.first == filter }.second else null, cat?.ifEmpty { "No category" })
                Row(Modifier.clip(RoundedCornerShape(8.dp)).clickable { filter = "all"; cat = null }.background(MaterialTheme.colorScheme.primary.copy(alpha = 0.12f))
                    .padding(horizontal = 10.dp, vertical = 5.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text("Showing ${shown.joinToString(" · ")} (${list.size} of ${all.size})", fontSize = 12.sp)
                    Gap(6); Icon(Icons.Outlined.Close, "Show all", Modifier.size(14.dp))
                }
            }
            // bulk bar
            if (sel.isNotEmpty()) item {
                Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.primary.copy(alpha = 0.12f)).padding(horizontal = 4.dp),
                    verticalAlignment = Alignment.CenterVertically) {
                    IconButton({ sel.clear() }) { Icon(Icons.Outlined.Close, "Clear selection") }
                    Text("${sel.size} selected", Modifier.weight(1f), fontWeight = FontWeight.SemiBold)
                    IconButton({ act("resume", sel.toList(), done = "Resumed ${sel.size}"); sel.clear() }) { Icon(Icons.Outlined.PlayArrow, "Resume") }
                    IconButton({ act("pause", sel.toList(), done = "Paused ${sel.size}"); sel.clear() }) { Icon(Icons.Outlined.Pause, "Pause") }
                    IconButton({ remove = sel.toList() }) { Icon(Icons.Outlined.Delete, "Remove", tint = crit()) }
                }
            }
            if (list.isEmpty()) item { Empty(if (all.isEmpty()) "No torrents yet. Tap + to add a magnet link or a .torrent file." else "Nothing matches these filters.") }
            items(list, key = { it.s("id") }) { t ->
                val r = t.o("raw"); val id = t.s("id"); val st = t.s("state"); val picked = id in sel
                val color = when (st) { "Downloading" -> good(); "Seeding" -> MaterialTheme.colorScheme.primary; "Error" -> crit(); "Paused" -> muted(); else -> warnC() }
                Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp))
                    .background(if (picked) MaterialTheme.colorScheme.primary.copy(alpha = 0.14f) else MaterialTheme.colorScheme.surface)
                    .combinedClickable(onClick = { if (sel.isNotEmpty()) { if (picked) sel.remove(id) else sel.add(id) } else detail = id },
                        onLongClick = { if (can) { if (picked) sel.remove(id) else sel.add(id) } })
                    .padding(horizontal = 10.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    // progress ring; tapping it pauses or resumes
                    val track = MaterialTheme.colorScheme.outlineVariant
                    Box(Modifier.size(40.dp).clip(CircleShape).then(if (can && sel.isEmpty()) Modifier.clickable { act(if (st == "Paused") "resume" else "pause", listOf(id)) } else Modifier),
                        contentAlignment = Alignment.Center) {
                        Canvas(Modifier.size(36.dp)) {
                            val w = 3.5.dp.toPx(); val o = Offset(w / 2, w / 2); val s = Size(size.width - w, size.height - w)
                            drawArc(track, 0f, 360f, false, o, s, style = Stroke(w))
                            drawArc(color, -90f, (360 * r.d("progress").coerceIn(0.0, 1.0)).toFloat(), false, o, s, style = Stroke(w))
                        }
                        Icon(if (picked) Icons.Outlined.CheckCircle else if (st == "Paused") Icons.Outlined.PlayArrow else Icons.Outlined.Pause,
                            if (st == "Paused") "Resume" else "Pause", Modifier.size(18.dp), tint = if (picked) MaterialTheme.colorScheme.primary else muted())
                    }
                    Column(Modifier.weight(1f)) {
                        Text(t.o("cells").s("name"), Modifier.basicMarquee(Int.MAX_VALUE), fontWeight = FontWeight.SemiBold, maxLines = 1, fontSize = 14.sp)
                        val pc = r.d("progress") * 100
                        val parts = listOfNotNull(
                            if (pc >= 100) st else "$st ${"%.1f".format(pc)}%",
                            if (r.l("dl") > 0) "↓ ${rate(r.d("dl"))}" else null,
                            if (r.l("ul") > 0) "↑ ${rate(r.d("ul"))}" else null,
                            if (st == "Downloading") "${eta(r.l("eta"))} left" else null,
                            bytes(r.l("size")), "Ratio ${"%.2f".format(r.d("ratio"))}", r.s("category").ifEmpty { null })
                        Text(parts.joinToString(" · "), Modifier.basicMarquee(Int.MAX_VALUE), color = color, fontSize = 12.sp, maxLines = 1)
                    }
                }
            }
        }
        if (can) Row(Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.surface).padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            ToolButton(Icons.Outlined.PlayArrow, "Resume all") { act("resumeAll", done = "Resumed all") }
            ToolButton(Icons.Outlined.Pause, "Pause all") { act("pauseAll", done = "Paused all") }
            // a ring in the text colour, so the button stands out
            Box(Modifier.weight(1f), contentAlignment = Alignment.Center) {
                FloatingActionButton({ add = true }, Modifier.size(50.dp).border(2.dp, MaterialTheme.colorScheme.onSurface, FloatingActionButtonDefaults.shape),
                    containerColor = MaterialTheme.colorScheme.primary) { Icon(Icons.Outlined.Add, "Add a torrent") }
            }
            ToolButton(Icons.Outlined.Speed, "Alt speed", if (raw.b("altSpeed")) warnC() else MaterialTheme.colorScheme.onSurface) {
                act("altSpeed", done = if (raw.b("altSpeed")) "Normal speed" else "Alternative speed on") }
            ToolButton(Icons.Outlined.Settings, "Settings") { settings = true }
        }
    }

    detail?.let { id -> all.find { it.s("id") == id }?.let { t -> TorrentDialog(t, c.s("id"), host, raw.a("categories").strs(), can, { detail = null }, { a, args -> act(a, listOf(id), args) }, { remove = listOf(id); detail = null }) } ?: run { detail = null } }
    if (add) AddTorrentDialog(a, all, { add = false }) { args -> act("addTorrents", emptyList(), args, "Added") }
    if (settings) SettingsDialog(raw, { settings = false }) { args -> act("limits", emptyList(), args, "Speed limits saved") }
    remove?.let { ids ->
        var data by remember { mutableStateOf(false) }
        AppDialog(onDismissRequest = { remove = null }, title = { Text(if (ids.size == 1) "Remove this torrent?" else "Remove ${ids.size} torrents?") }, text = {
            Column {
                Text(if (ids.size == 1) all.find { it.s("id") == ids[0] }?.o("cells")?.s("name") ?: "" else "They're removed from qBittorrent.", fontSize = 14.sp)
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.combinedClickable(onClick = { data = !data })) {
                    Checkbox(data, { data = it }); Text("Also delete the downloaded files", fontSize = 14.sp, color = if (data) crit() else Color.Unspecified)
                }
            }
        }, confirmButton = {
            Button({
                val d = data; remove = null; sel.clear()
                AppState.scope.launchSafe { if (d && !AppState.confirmBiometric("Delete the files of ${ids.size} torrent(s)")) return@launchSafe; act(if (d) "deleteData" else "delete", ids, done = "Removed") }
            }, colors = ButtonDefaults.buttonColors(containerColor = crit())) { Text("Remove") }
        }, dismissButton = { TextButton({ remove = null }) { Text("Cancel") } })
    }
}

/** Download and upload speed, in the middle of the title bar. */
@Composable
private fun QbitRates(raw: JSONObject) = Column(horizontalAlignment = Alignment.CenterHorizontally) {
    FitText("↓ ${rate(raw.d("dl"))}", size = 12.sp, min = 9.sp, color = good())
    FitText("↑ ${rate(raw.d("ul"))}", size = 12.sp, min = 9.sp, color = MaterialTheme.colorScheme.primary)
}

// as on the desktop screen: where the host has /volumeN folders (a Synology NAS, with its USB
// and eSATA volumes) only those count; boot partitions never do
private fun volumesOf(disks: List<JSONObject>): List<JSONObject> {
    val d = disks.filter { it.d("total") > 0 && !Regex("^/boot(/|$)").containsMatchIn(it.s("name")) }
    return d.filter { Regex("^/volume(USB|SATA)?\\d").containsMatchIn(it.s("name")) }.ifEmpty { d }.sortedBy { it.s("name") }
}

/** The name of the volume a folder is on: the longest mount that holds it. */
private fun volumeFor(path: String, volumes: List<JSONObject>): String? {
    fun norm(p: String) = p.replace('\\', '/').trimEnd('/').let { if (Regex("^[A-Za-z]:").containsMatchIn(it)) it.lowercase() else it }
    val p = norm(path) + "/"
    return volumes.filter { p.startsWith(norm(it.s("name")) + "/") }.maxByOrNull { norm(it.s("name")).length }?.s("name")
}

private fun volumeName(v: JSONObject): String =
    v.s("name").let { n -> if (n.startsWith("/volume")) n.drop(1).substringBefore('/') else n.trimEnd('\\').ifEmpty { "/" } }

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun VolumeChip(v: JSONObject, use: String, modifier: Modifier) {
    val saving = use.isNotEmpty()
    val total = v.d("total"); val used = total - v.d("free"); val p = used / total
    val name = volumeName(v)
    val arc = if (p > 0.95) crit() else if (p > 0.85) warnC() else MaterialTheme.colorScheme.primary
    val track = MaterialTheme.colorScheme.outlineVariant
    val shape = RoundedCornerShape(12.dp)
    Row(modifier.clip(shape).background(if (saving) MaterialTheme.colorScheme.primary.copy(alpha = 0.18f) else MaterialTheme.colorScheme.surface)
        .then(if (saving) Modifier.border(2.dp, MaterialTheme.colorScheme.primary, shape) else Modifier).padding(8.dp),
        verticalAlignment = Alignment.CenterVertically) {
        Canvas(Modifier.size(24.dp)) {
            val w = 4.dp.toPx(); val o = Offset(w / 2, w / 2); val s = Size(size.width - w, size.height - w)
            drawArc(track, 0f, 360f, false, o, s, style = Stroke(w))
            drawArc(arc, -90f, (360 * p).toFloat(), false, o, s, style = Stroke(w))
        }
        Gap(8)
        Column {
            Text(if (saving) "$name · $use" else name, Modifier.basicMarquee(Int.MAX_VALUE), fontSize = 12.sp, fontWeight = FontWeight.SemiBold, maxLines = 1)
            Text("${bytes(used)} of ${bytes(total)}", Modifier.basicMarquee(Int.MAX_VALUE), fontSize = 11.sp, color = muted(), maxLines = 1)
        }
    }
}

@Composable
private fun androidx.compose.foundation.layout.RowScope.ToolButton(icon: androidx.compose.ui.graphics.vector.ImageVector, label: String,
    tint: Color = MaterialTheme.colorScheme.onSurface, onClick: () -> Unit) =
    Column(Modifier.weight(1f).clip(RoundedCornerShape(10.dp)).clickable(onClick = onClick).padding(vertical = 6.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Icon(icon, null, Modifier.size(22.dp), tint = tint)
        Text(label, fontSize = 10.sp, color = muted(), maxLines = 1)
    }

@Composable
private fun TorrentDialog(t: JSONObject, cid: String, host: String, cats: List<String>, can: Boolean, onDismiss: () -> Unit, act: (String, JSONObject) -> Unit, onRemove: () -> Unit) {
    val r = t.o("raw"); val st = t.s("state")
    var catOpen by remember { mutableStateOf(false) }
    var limOpen by remember { mutableStateOf(false) }
    // the tabs of qBittorrent's own Web UI (0.6.6)
    var tab by remember { mutableStateOf("summary") }
    var data by remember { mutableStateOf<Any?>(null) }
    var err by remember { mutableStateOf("") }
    Every(10_000, tab) {
        if (tab == "summary") return@Every
        try { data = AppState.api("GET", "/api/connector/detail?id=${enc(cid)}&item=${enc(t.s("id"))}&tab=$tab", null, host).opt("data"); err = "" } catch (e: Exception) { err = e.message ?: "" }
    }
    AppDialog(onDismissRequest = onDismiss, title = { Text(t.o("cells").s("name"), fontSize = 17.sp, maxLines = 3, overflow = TextOverflow.Ellipsis) }, text = {
        Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                listOf("summary" to "Summary", "general" to "General", "trackers" to "Trackers", "peers" to "Peers", "content" to "Content", "http" to "HTTP sources").forEach { (k, l) ->
                    FilterChip(tab == k, { if (tab != k) { tab = k; data = null } }, { Text(l, fontSize = 12.sp) })
                }
            }
            if (tab != "summary") { TorrentTab(tab, data, err, can) { ids, prio -> act("filePrio", jobj("ids" to ids, "priority" to prio)) }; return@Column }
            Bar(r.d("progress"), 2.0)
            KV("State", st)
            KV("Progress", "%.1f%% of %s".format(r.d("progress") * 100, bytes(r.l("size"))))
            KV("Downloaded", bytes(r.l("downloaded")))
            KV("Uploaded", bytes(r.l("uploaded")))
            KV("Speed", "↓ ${rate(r.d("dl"))}   ↑ ${rate(r.d("ul"))}")
            if (st == "Downloading") KV("Time left", eta(r.l("eta")))
            KV("Seeds", "${r.i("seeds")} (${r.i("seedsAll")} in swarm)")
            KV("Peers", "${r.i("leechs")} (${r.i("leechsAll")} in swarm)")
            KV("Ratio", "%.2f".format(r.d("ratio")))
            if (r.d("avail") >= 0 && r.d("progress") < 1) KV("Availability", "%.2f".format(r.d("avail")))
            KV("Category", r.s("category").ifEmpty { "None" })
            if (r.s("tags").isNotEmpty()) KV("Tags", r.s("tags"))
            KV("Added", whenStr(r.l("added")))
            if (r.l("done") > 0) KV("Completed", whenStr(r.l("done")))
            KV("Saved in", r.s("savePath"))
            if (r.l("dlLimit") > 0 || r.l("ulLimit") > 0) KV("Limits", "↓ ${if (r.l("dlLimit") > 0) bytes(r.l("dlLimit")) + "/s" else "none"}  ↑ ${if (r.l("ulLimit") > 0) bytes(r.l("ulLimit")) + "/s" else "none"}")
            if (can) {
                // actions as a compact grid of icons with small labels (0.6.2): no sideways scrolling
                Spacer(Modifier.size(4.dp))
                Row(Modifier.fillMaxWidth()) {
                    QAct(if (st == "Paused") Icons.Outlined.PlayArrow else Icons.Outlined.Pause, if (st == "Paused") "Resume" else "Pause") { act(if (st == "Paused") "resume" else "pause", JSONObject()) }
                    QAct(Icons.Outlined.KeyboardDoubleArrowRight, "Force start") { act("forceStart", JSONObject()) }
                    QAct(Icons.Outlined.Sync, "Recheck") { act("recheck", JSONObject()) }
                    QAct(Icons.Outlined.Campaign, "Reannounce") { act("reannounce", JSONObject()) }
                }
                Row(Modifier.fillMaxWidth()) {
                    Box(Modifier.weight(1f)) {
                        QActBox(Icons.Outlined.Category, "Category") { catOpen = true }
                        DropdownMenu(catOpen, { catOpen = false }, Modifier.menuBorder()) {
                            (listOf("") + cats).forEach { k -> DropdownMenuItem(text = { Text(k.ifEmpty { "None" }) }, onClick = { catOpen = false; act("category", jobj("category" to k)) }) }
                        }
                    }
                    QAct(Icons.Outlined.Speed, "Speed limit") { limOpen = true }
                    QAct(Icons.Outlined.VerticalAlignTop, "Move to top") { act("topPrio", JSONObject()) }
                    QAct(Icons.Outlined.Delete, "Remove", crit()) { onRemove() }
                }
            }
        }
    }, confirmButton = { TextButton(onDismiss) { Text("Close") } })
    if (limOpen) FormDialog("Speed limit", listOf(Field("down", "Download (KB/s, 0 = none)", "number", (r.l("dlLimit").coerceAtLeast(0) / 1024).toString()),
        Field("up", "Upload (KB/s, 0 = none)", "number", (r.l("ulLimit").coerceAtLeast(0) / 1024).toString())), "Save", onDismiss = { limOpen = false }) { v ->
        act("limit", jobj("down" to v["down"], "up" to v["up"]))
    }
}

@Composable
private fun AddTorrentDialog(a: AddonCtx, torrents: List<JSONObject>, onDismiss: () -> Unit, add: (JSONObject) -> Unit) {
    val cats = a.raw.a("categories").strs()
    var picking by remember { mutableStateOf(false) }
    val ctx = LocalContext.current
    var link by remember { mutableStateOf("") }
    var cat by remember { mutableStateOf("") }
    var path by remember { mutableStateOf("") }
    var paused by remember { mutableStateOf(false) }
    var file by remember { mutableStateOf<Pair<String, String>?>(null) } // name, base64
    val pick = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) try {
            val b = ctx.contentResolver.openInputStream(uri)!!.use { it.readBytes() }
            if (b.size > 10 shl 20) AppState.toast("That file is too big to be a .torrent file") else {
                var nm = "file.torrent"
                ctx.contentResolver.query(uri, null, null, null, null)?.use { c -> if (c.moveToFirst()) nm = c.getString(c.getColumnIndexOrThrow(android.provider.OpenableColumns.DISPLAY_NAME)) }
                file = nm to Base64.encodeToString(b, Base64.NO_WRAP)
            }
        } catch (e: Exception) { AppState.toast("Couldn't read that file: ${e.message}") }
    }
    AppDialog(onDismissRequest = onDismiss, title = {
        Row(verticalAlignment = Alignment.CenterVertically) {
            FitText("Add a torrent", Modifier.weight(1f), size = 20.sp, min = 14.sp, weight = FontWeight.Normal)
            Row(Modifier.clip(RoundedCornerShape(8.dp)).clickable { paused = !paused }, verticalAlignment = Alignment.CenterVertically) {
                Checkbox(paused, { paused = it })
                Text("Add paused", fontSize = 13.sp, maxLines = 1, softWrap = false, modifier = Modifier.padding(end = 4.dp))
            }
        }
    }, text = {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (file == null) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    OutlinedTextField(link, { link = it }, label = { Text("Magnet link or URL") }, modifier = Modifier.weight(1f), maxLines = 3,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri))
                    IconButton({
                        val clip = (ctx.getSystemService(android.content.Context.CLIPBOARD_SERVICE) as android.content.ClipboardManager).primaryClip
                        clip?.getItemAt(0)?.coerceToText(ctx)?.toString()?.let { link = it.trim() }
                    }) { Icon(Icons.Outlined.ContentPaste, "Paste") }
                }
                Text("or", color = muted(), fontSize = 12.sp, modifier = Modifier.align(Alignment.CenterHorizontally))
                OutlinedButton({ pick.launch(arrayOf("application/x-bittorrent", "application/octet-stream", "*/*")) }, Modifier.fillMaxWidth()) { Text("Choose a .torrent file") }
            } else Row(verticalAlignment = Alignment.CenterVertically) {
                Text(file!!.first, Modifier.weight(1f), fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                IconButton({ file = null }) { Icon(Icons.Outlined.Close, "Remove the file") }
            }
            if (cats.isNotEmpty()) SelectField("Category", cat, listOf("" to "None") + cats.map { it to it }) { cat = it }
            // where the download goes: picked, not typed; blank is qBittorrent's own choice
            Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).border(1.dp, MaterialTheme.colorScheme.outline, RoundedCornerShape(12.dp))
                .clickable { picking = true }.padding(horizontal = 12.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                Icon(Icons.Outlined.Folder, null, Modifier.size(20.dp), tint = MaterialTheme.colorScheme.primary)
                Column(Modifier.weight(1f).padding(start = 10.dp)) {
                    Text("Save to folder", fontSize = 11.sp, color = muted())
                    Text(path.ifEmpty { "Default" + a.raw.s("savePath").let { if (it.isEmpty()) "" else " ($it)" } }, fontSize = 14.sp)
                }
            }
        }
    }, confirmButton = {
        Button({
            val f = file
            add(jobj("files" to if (f != null) AppState.jsonArr(listOf(f.second)).toString() else "", "urls" to if (f == null) link.trim() else "",
                "category" to cat, "savepath" to path.trim(), "paused" to paused.toString()))
            onDismiss()
        }, enabled = file != null || link.isNotBlank()) { Text("Add") }
    }, dismissButton = { TextButton(onDismiss) { Text("Cancel") } })
    if (picking) FolderPicker(a, torrents, path, { picking = false }) { path = it; picking = false }
}

/**
 * The folder a new torrent is saved to, in qBittorrent's own paths: the folders it already
 * uses, and browsing (qBittorrent 5 and later lists folders). A path can still be typed.
 */
@Composable
private fun FolderPicker(a: AddonCtx, torrents: List<JSONObject>, current: String, onDismiss: () -> Unit, pick: (String) -> Unit) {
    val def = a.raw.s("savePath")
    var at by remember { mutableStateOf(current.ifEmpty { def }) }
    var typed by remember { mutableStateOf(current) }
    var dirs by remember { mutableStateOf<List<String>?>(null) } // null: can't browse
    var cats by remember { mutableStateOf<List<String>>(emptyList()) }
    var loading by remember { mutableStateOf(true) }
    LaunchedEffect(at) {
        loading = true
        try {
            val d = AppState.api("GET", "/api/connector/detail?id=${enc(a.id)}&item=${enc(at)}&tab=dirs", null, a.host).o("data")
            dirs = if (d.b("browse")) d.a("dirs").strs() else null
            cats = d.a("known").strs()
        } catch (_: Exception) { dirs = null }
        loading = false
    }
    val known = (listOf(def) + cats + torrents.map { it.o("raw").s("savePath") }).map { trimDir(it) }.filter { it.isNotEmpty() }.distinct().sorted()
    @Composable fun row(text: String, icon: androidx.compose.ui.graphics.vector.ImageVector, on: () -> Unit) =
        Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable(onClick = on).padding(vertical = 9.dp, horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            Icon(icon, null, Modifier.size(18.dp), tint = MaterialTheme.colorScheme.primary)
            Text(text, Modifier.padding(start = 10.dp), fontSize = 14.sp)
        }
    AppDialog(onDismissRequest = onDismiss, title = { Text("Save to folder") }, text = {
        Column(Modifier.verticalScroll(rememberScrollState())) {
            row("Default folder" + if (def.isEmpty()) "" else " ($def)", Icons.Outlined.CheckCircle) { pick("") }
            if (known.isNotEmpty()) {
                Text("Folders qBittorrent already uses", Modifier.padding(top = 8.dp), fontSize = 12.sp, color = muted())
                known.forEach { p -> row(p, Icons.Outlined.Folder) { pick(p) } }
            }
            val l = dirs
            if (l != null && at.isNotEmpty()) {
                HorizontalDivider(Modifier.padding(vertical = 6.dp))
                Text(at, fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                Button({ pick(trimDir(at)) }, Modifier.fillMaxWidth().padding(vertical = 4.dp)) { Text("Use this folder") }
                parentDir(at)?.let { p -> row("Up", Icons.Outlined.ArrowUpward) { at = p } }
                if (loading) Text("Loading…", color = muted(), fontSize = 12.sp)
                else l.forEach { p -> row(trimDir(p).replace('\\', '/').substringAfterLast('/'), Icons.Outlined.Folder) { at = p } }
            } else if (!loading) Text("This qBittorrent can't list its folders (that needs version 5 or later).", Modifier.padding(top = 6.dp), fontSize = 12.sp, color = muted())
            OutlinedTextField(typed, { typed = it }, label = { Text("Or type a folder path") }, singleLine = true, modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
                trailingIcon = { if (typed.isNotBlank()) IconButton({ pick(typed.trim()) }) { Icon(Icons.Outlined.Check, "Use this path") } })
        }
    }, confirmButton = { TextButton(onDismiss) { Text("Cancel") } })
}

/** A folder path without its trailing slash (a bare root keeps it). */
private fun trimDir(p: String) = p.trimEnd('/', '\\').let { if (it.isEmpty() || it.endsWith(":")) p else it }

/** The folder above, in Windows or Unix form; null at the top. */
private fun parentDir(p: String): String? {
    val t = p.trimEnd('/', '\\')
    val i = t.lastIndexOfAny(charArrayOf('/', '\\'))
    if (i < 0) return null
    val up = t.substring(0, i)
    return if (up.isEmpty() || up.endsWith(":")) t.substring(0, i + 1) else up
}

@Composable
private fun SettingsDialog(raw: JSONObject, onDismiss: () -> Unit, save: (JSONObject) -> Unit) =
    FormDialog("qBittorrent settings", listOf(Field("down", "Download (KB/s, 0 = none)", "number", (raw.l("dlLimit") / 1024).toString()),
        Field("up", "Upload (KB/s, 0 = none)", "number", (raw.l("ulLimit") / 1024).toString())), "Save",
        "Speed limits for all torrents. Alt speed switches to qBittorrent's alternative limits.", onDismiss = onDismiss) { v -> save(jobj("down" to v["down"], "up" to v["up"])) }


@Composable
private fun androidx.compose.foundation.layout.RowScope.QAct(icon: androidx.compose.ui.graphics.vector.ImageVector, label: String,
    tint: androidx.compose.ui.graphics.Color = MaterialTheme.colorScheme.primary, onClick: () -> Unit) =
    Box(Modifier.weight(1f)) { QActBox(icon, label, tint, onClick) }

@Composable
private fun QActBox(icon: androidx.compose.ui.graphics.vector.ImageVector, label: String,
    tint: androidx.compose.ui.graphics.Color = MaterialTheme.colorScheme.primary, onClick: () -> Unit) {
    Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).clickable(onClick = onClick).padding(vertical = 6.dp),
        horizontalAlignment = Alignment.CenterHorizontally) {
        Icon(icon, null, Modifier.size(22.dp), tint = tint)
        Text(label, fontSize = 10.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, color = if (tint == crit()) tint else MaterialTheme.colorScheme.onSurface)
    }
}

/** One tab of a torrent's details, as qBittorrent's Web API gives it (0.6.6). */
@Composable
private fun TorrentTab(tab: String, data: Any?, err: String, can: Boolean, prio: (String, String) -> Unit) {
    if (err.isNotEmpty()) { Text(err, color = warnC(), fontSize = 13.sp); return }
    if (data == null) { Text("Loading…", color = muted(), fontSize = 13.sp); return }
    val arr = data as? org.json.JSONArray
    val obj = data as? JSONObject
    fun ts(v: Long) = if (v > 0) whenStr(v) else "–"
    Rows {
        when (tab) {
            "general" -> obj?.let { g ->
                KV("Time active", dur(g.l("time_elapsed"))); KV("ETA", eta(g.l("eta"))); KV("Connections", "${g.i("nb_connections")} (${g.i("nb_connections_limit")} max)")
                KV("Downloaded", "${bytes(g.l("total_downloaded"))} (${bytes(g.l("total_downloaded_session"))} this session)")
                KV("Uploaded", "${bytes(g.l("total_uploaded"))} (${bytes(g.l("total_uploaded_session"))} this session)")
                KV("Seeds", "${g.i("seeds")} (${g.i("seeds_total")} total)"); KV("Peers", "${g.i("peers")} (${g.i("peers_total")} total)")
                KV("Wasted", bytes(g.l("total_wasted"))); KV("Share ratio", "%.2f".format(g.d("share_ratio"))); KV("Reannounce in", dur(g.l("reannounce")))
                KV("Last seen complete", ts(g.l("last_seen"))); KV("Download speed", "${rate(g.d("dl_speed"))} (${rate(g.d("dl_speed_avg"))} average)")
                KV("Upload speed", "${rate(g.d("up_speed"))} (${rate(g.d("up_speed_avg"))} average)"); KV("Total size", bytes(g.l("total_size")))
                KV("Pieces", "${g.i("pieces_num")} × ${bytes(g.l("piece_size"))} (have ${g.i("pieces_have")})"); KV("Added on", ts(g.l("addition_date")))
                KV("Completed on", ts(g.l("completion_date"))); KV("Created by", g.s("created_by")); KV("Created on", ts(g.l("creation_date")))
                KV("Save path", g.s("save_path")); if (g.s("comment").isNotEmpty()) KV("Comment", g.s("comment"))
            }
            "trackers" -> arr?.objs()?.forEach { x ->
                Column(Modifier.padding(vertical = 4.dp)) {
                    Text(x.s("url"), fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                    Text(listOf(listOf("Disabled", "Not contacted", "Working", "Updating", "Not working").getOrElse(x.i("status")) { "?" },
                        if (x.i("num_peers") >= 0) "peers ${x.i("num_peers")} · seeds ${x.i("num_seeds")} · leeches ${x.i("num_leeches")}" else "", x.s("msg")).filter { it.isNotEmpty() }.joinToString(" · "),
                        fontSize = 12.sp, color = if (x.i("status") == 2) good() else if (x.i("status") == 4) crit() else muted())
                }
            }
            "peers" -> if (arr == null || arr.length() == 0) Text("No peers connected right now.", color = muted(), fontSize = 13.sp) else arr.objs().forEach { p ->
                Column(Modifier.padding(vertical = 4.dp)) {
                    Text("${p.s("addr")} · ${p.s("country")}", fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                    Text("${p.s("client")} · ${p.s("connection")} · ${"%.0f".format(p.d("progress") * 100)}% · ↓ ${rate(p.d("dl_speed"))} ↑ ${rate(p.d("up_speed"))}", fontSize = 12.sp, color = muted())
                }
            }
            "content" -> arr?.objs()?.forEachIndexed { i, f ->
                var open by remember { mutableStateOf(false) }
                val names = mapOf(0 to "Do not download", 1 to "Normal", 6 to "High", 7 to "Maximum")
                Column(Modifier.padding(vertical = 4.dp)) {
                    Text(f.s("name"), fontSize = 12.sp, fontWeight = FontWeight.SemiBold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    Bar(f.d("progress"))
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text("${bytes(f.l("size"))} · ${"%.1f".format(f.d("progress") * 100)}%", fontSize = 12.sp, color = muted(), modifier = Modifier.weight(1f))
                        Box {
                            Text(names[f.i("priority")] ?: "${f.i("priority")}", fontSize = 12.sp, color = if (can) MaterialTheme.colorScheme.primary else muted(),
                                modifier = Modifier.clip(RoundedCornerShape(6.dp)).clickable(enabled = can) { open = true }.padding(4.dp))
                            DropdownMenu(open, { open = false }, Modifier.menuBorder()) {
                                names.forEach { (k, l) -> DropdownMenuItem(text = { Text(l) }, onClick = { open = false; prio(if (f.has("index")) f.i("index").toString() else i.toString(), k.toString()) }) }
                            }
                        }
                    }
                }
            }
            "http" -> if (arr == null || arr.length() == 0) Text("No HTTP sources (web seeds).", color = muted(), fontSize = 13.sp) else arr.objs().forEach { Text(it.s("url"), fontSize = 12.sp) }
        }
    }
}

/** qBittorrent's screen, full screen like every addon; the speeds sit in the title bar. */
@Composable
fun QbitAddon(a: AddonCtx) {
    if (!a.connected || !a.view.has("raw")) AddonPage(a) { GenericAddonBody(a) } else QbitMain(a)
}
