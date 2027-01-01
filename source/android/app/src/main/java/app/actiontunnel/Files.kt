@file:OptIn(ExperimentalMaterial3Api::class)

package app.actiontunnel

import androidx.compose.ui.res.vectorResource
import android.app.Notification
import android.app.Service
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.Uri
import android.os.Environment
import android.os.IBinder
import android.provider.MediaStore
import android.provider.OpenableColumns
import androidx.activity.compose.BackHandler
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.basicMarquee
import androidx.compose.foundation.border
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.draggable
import androidx.compose.foundation.gestures.rememberDraggableState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.outlined.AccountTree
import androidx.compose.material.icons.outlined.Bedtime
import androidx.compose.material.icons.outlined.Bolt
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Cloud
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.DeveloperBoard
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.PhoneAndroid
import androidx.compose.material.icons.outlined.Storage
import androidx.compose.material3.LocalContentColor
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.CreateNewFolder
import androidx.compose.material.icons.outlined.PieChart
import androidx.compose.material.icons.outlined.Inventory2
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Download
import androidx.compose.material.icons.outlined.PlayArrow
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Upload
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.app.NotificationCompat
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import androidx.compose.material.icons.outlined.Groups
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.RequestBody.Companion.toRequestBody
import androidx.compose.material.icons.outlined.FilterList
import androidx.compose.material3.OutlinedTextField
import org.json.JSONObject
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.net.URLEncoder

fun enc(s: String): String = URLEncoder.encode(s, "UTF-8").replace("+", "%20")

/** 0.9.8: NAS system folders (Synology @eaDir/@tmp/#recycle, QNAP .@__thumb, Windows $RECYCLE.BIN)
 *  are hidden wherever NAS folders are browsed, unless "Hide NAS system folders" is cleared. On by default. */
object SysDirs {
    private val names = setOf("#recycle", "#snapshot", ".@__thumb", ".@__qini", ".@upload_cache", "\$RECYCLE.BIN", "System Volume Information",
        "lost+found", ".TemporaryItems", ".AppleDouble", ".Trashes", ".fseventsd", ".Spotlight-V100", ".streams")
    private val prefs get() = AppState.ctx.getSharedPreferences("at_files", android.content.Context.MODE_PRIVATE)
    private var cur by mutableStateOf<Boolean?>(null)
    var hide: Boolean
        get() = cur ?: prefs.getBoolean("hide_sys", true).also { cur = it }
        set(v) { cur = v; prefs.edit().putBoolean("hide_sys", v).apply() }
    /** after 1.0.5: "@…" folders are a NAS's own; the box only shows while a NAS is browsed */
    fun isNasLoc(loc: String): Boolean {
        val p = loc.split("/")
        return when (p[0]) {
            "n" -> isNasNode(p.getOrElse(1) { "" })
            "s" -> FilesState.roots.a("storage").objs().none { it.s("id") == p.getOrElse(1) { "" } && it.s("type") == "cloud" }
            else -> false
        }
    }
    fun isSys(name: String, nas: Boolean) = (nas && name.startsWith("@")) || name in names
    fun isSysEntry(e: JSONObject, nas: Boolean) = e.b("dir") && isSys(e.s("name"), nas)
    /** keeps an entry unless it is a hidden system folder */
    fun ok(e: JSONObject, nas: Boolean) = !(hide && isSysEntry(e, nas))
}

/** One side of the Files split: a device (or storage), then a published folder, then its files. */
class Pane {
    var dev by mutableStateOf("")       // "n/<node>" or "s/<storage>"; "" = none chosen
    var loc by mutableStateOf("")       // full location; "" = the device's folder list
    var picking by mutableStateOf(false)
    val entries = mutableStateListOf<JSONObject>()
    var cached by mutableStateOf(0L)
    var err by mutableStateOf("")
    var loading by mutableStateOf(false)
    /** filter on file names (0.6.2); folders always stay, so you can still go into them */
    var filter by mutableStateOf("")
    var filtering by mutableStateOf(false)
    fun shown(): List<IndexedValue<JSONObject>> {
        val f = filter.trim()
        val nas = SysDirs.isNasLoc(loc)
        if (f.isEmpty()) return entries.withIndex().filter { (_, e) -> SysDirs.ok(e, nas) }
        val rx = if (f.any { it == '*' || it == '?' })
            Regex(f.split('*').joinToString(".*") { it.split('?').joinToString(".") { q -> Regex.escape(q) } }, RegexOption.IGNORE_CASE) else null
        // with * or ?, the whole name or the name without its extension: *room finds Backroom.mp4
        fun hit(n: String) = if (rx != null) rx.matches(n) || rx.matches(n.substringBeforeLast('.')) else n.contains(f, ignoreCase = true)
        // folders stay, unless the pattern names some of them
        val byName = rx != null && entries.any { it.b("dir") && hit(it.s("name")) }
        return entries.withIndex().filter { (_, e) -> SysDirs.ok(e, nas) }.filter { (_, e) -> if (e.b("dir") && !byName) true else hit(e.s("name")) }
    }
}

object FilesState {
    var roots by mutableStateOf(JSONObject())
    /** the archive being looked into (0.6.6) */
    var archive by mutableStateOf("")
    val src = Pane()
    val dst = Pane()
    val sel = mutableStateListOf<String>()
    /** fraction of the height given to Source; shifts to Destination after OK */
    var split by mutableStateOf(0.68f)
    var confirmed by mutableStateOf(false)
    var focus by mutableStateOf("src")
    var withSub by mutableStateOf(true)
    var sleepAfter by mutableStateOf(true)
    // kept for other screens that refer to the current folder
    val loc get() = src.loc
}

data class Dev(val key: String, val name: String, val icon: ImageVector, val online: Boolean, val folders: List<String>)

/** Icon for a device by what it is: PC, Raspberry Pi, NAS, phone or cloud. */
fun devIcon(os: String, kind: String = "", storageType: String = ""): ImageVector = when {
    storageType == "cloud" -> Icons.Outlined.Cloud
    storageType.isNotEmpty() -> Icons.Outlined.Storage
    os == "synology" -> Icons.Outlined.Storage
    os == "raspberrypi" -> Icons.Outlined.DeveloperBoard
    os == "android" || kind == "android" -> Icons.Outlined.PhoneAndroid
    os == "linux" && kind == "agent" -> Icons.Outlined.Dns
    else -> Icons.Outlined.Computer
}

fun devices(): List<Dev> {
    val out = mutableListOf<Dev>()
    FilesState.roots.a("nodes").objs().forEach { n ->
        val os = AppState.nodeObj(n.s("id"))?.s("os") ?: ""
        out += Dev("n/${n.s("id")}", n.s("name"), devIcon(os, n.s("kind")), n.b("online"), n.a("folders").strs())
    }
    FilesState.roots.a("storage").objs().forEach { s ->
        val free = s.l("free")
        out += Dev("s/${s.s("id")}", s.s("name") + if (free > 0) " · ${bytes(free)} free" else "", devIcon("", "", s.s("type")), true, emptyList())
    }
    // this phone: folders picked on it (source) and Downloads › Action Tunnel (destination)
    out += Dev(PHONE_KEY, "This phone", Icons.Outlined.PhoneAndroid, true, PhoneFolders.list().map { it.first })
    // the account's other phones: files are delivered when their app is open
    val me = AppState.me.s("device")
    FilesState.roots.a("phones").objs().filter { it.s("id") != me }.forEach { p ->
        out += Dev("i/${p.s("id")}", p.s("name"), Icons.Outlined.PhoneAndroid, true, emptyList())
    }
    return out
}

fun devOf(key: String) = devices().find { it.key == key }

fun locLabel(loc: String): String {
    if (loc.isEmpty()) return ""
    if (isPhoneLoc(loc)) { val p = loc.split("/"); return (listOf("This phone", if (p.getOrNull(2) == PhoneFolders.ALL) "Phone storage" else PhoneFolders.list().getOrNull(p.getOrNull(2)?.toIntOrNull() ?: -1)?.first ?: "") + p.drop(3)).filter { it.isNotEmpty() }.joinToString(" / ") }
    if (isInbox(loc)) return devOf(loc)?.name ?: "Phone"
    val p = loc.split("/")
    return if (p[0] == "n") (listOf(AppState.nodeName(p[1])) + p.drop(2)).joinToString(" / ")
    else (listOf(AppState.site.a("storage").objs().find { it.s("id") == p[1] }?.s("name") ?: p[1]) + p.drop(2)).joinToString(" / ")
}

fun rootOf(loc: String): String { val p = loc.split("/"); return p.take(if (p[0] == "n" || p[0] == "p") 3 else 2).joinToString("/") }

/** The path below the published folder (or storage root), for the path row. */
fun subPath(loc: String): String {
    if (isPhoneLoc(loc) || isInbox(loc)) return locLabel(loc)
    val p = loc.split("/")
    return p.drop(if (p[0] == "n") 2 else 1).let { l -> if (p[0] == "s") listOf(devOf(p.take(2).joinToString("/"))?.name ?: "") + l else l }.joinToString(" / ")
}

fun loadPane(p: Pane) = AppState.scope.launchSafe {
    if (p.loc.isEmpty()) return@launchSafe
    p.err = ""; p.loading = true
    if (p === FilesState.src) FilesState.sel.clear()
    try {
        if (isPhoneLoc(p.loc)) { val l = listPhone(AppState.ctx, p.loc); p.entries.clear(); p.entries.addAll(l); p.cached = 0; return@launchSafe }
        if (isInbox(p.loc)) { p.entries.clear(); p.cached = 0; return@launchSafe }
        val r = AppState.api("GET", "/api/fs/list?files=1&loc=" + enc(p.loc))
        p.entries.clear(); p.entries.addAll(r.a("entries").objs()); p.cached = if (r.b("cached")) r.l("indexAt") else 0
        if (r.b("updating")) laterSizes(p, p.loc)
    } catch (e: Exception) { p.entries.clear(); p.err = e.message ?: "" } finally { p.loading = false }
}

/** Folder sizes are shown as saved at once; while the device checks them, ask again. */
private fun laterSizes(p: Pane, loc: String) = AppState.scope.launchSafe {
    repeat(40) {
        delay(1500)
        if (p.loc != loc || p.loading) return@launchSafe
        val r = try { AppState.api("GET", "/api/fs/list?files=1&loc=" + enc(loc)) } catch (e: Exception) { return@launchSafe }
        if (p.loc != loc || p.loading) return@launchSafe
        val fresh = r.a("entries").objs()
        val sizes = { l: List<JSONObject> -> l.map { it.s("name") to it.d("tree") } }
        if (sizes(fresh) != sizes(p.entries)) { p.entries.clear(); p.entries.addAll(fresh) }
        if (!r.b("updating")) return@launchSafe
    }
}

fun openDev(p: Pane, d: Dev) {
    p.dev = d.key; p.picking = false; p.entries.clear(); p.err = ""
    p.loc = when {
        d.key.startsWith("s/") || d.key.startsWith("i/") -> d.key
        d.key == PHONE_KEY && p === FilesState.dst && d.folders.isEmpty() && !PhoneFolders.allAccess(AppState.ctx) -> d.key // destination: Downloads › Action Tunnel
        d.key == PHONE_KEY && d.folders.size == 1 -> d.key + "/0"
        d.key == PHONE_KEY -> ""
        d.folders.size == 1 -> d.key + "/" + d.folders[0]
        else -> ""
    }
    loadPane(p)
}

/** Back inside a pane: parent folder, then the folder list, then the device list. */
fun paneCanUp(p: Pane) = p.picking.not() && p.dev.isNotEmpty()
fun paneUp(p: Pane): Boolean {
    if (!paneCanUp(p)) return false
    val parts = p.loc.split("/")
    val min = if (parts[0] == "n" || parts[0] == "p") 3 else 2
    val d = devOf(p.dev)
    when {
        p.loc.isNotEmpty() && parts.size > min -> { p.loc = parts.dropLast(1).joinToString("/"); loadPane(p) }
        p.loc.isNotEmpty() && (parts[0] == "n" || parts[0] == "p") && ((d?.folders?.size ?: 0) > 1 || (parts[0] == "p" && (p === FilesState.dst || PhoneFolders.allAccess(AppState.ctx)) && p.loc != "")) -> { p.loc = ""; p.entries.clear() }
        else -> p.picking = true
    }
    return true
}

@Composable
fun FilesScreen() {
    val ctx = LocalContext.current
    val st = FilesState
    val scope = rememberCoroutineScope()
    val split = remember { Animatable(st.split) }
    LaunchedEffect(Unit) {
        try {
            st.roots = AppState.api("GET", "/api/fs/roots?files=1")
            val l = devices()
            if (st.src.dev.isEmpty() || devOf(st.src.dev) == null) l.firstOrNull { it.online }?.let { openDev(st.src, it) } ?: run { st.src.picking = true }
            else if (st.src.loc.isNotEmpty()) loadPane(st.src)
            if (st.dst.dev.isEmpty() || devOf(st.dst.dev) == null) l.firstOrNull { it.key != st.src.dev }?.let { openDev(st.dst, it) } ?: run { st.dst.picking = true }
            else if (st.dst.loc.isNotEmpty()) loadPane(st.dst)
        } catch (e: Exception) { st.src.err = e.message ?: "" }
    }
    fun setSplit(v: Float, animate: Boolean) = scope.launch { st.split = v; if (animate) split.animateTo(v, tween(350)) else split.snapTo(v) }
    // back steps out of the focused pane first, then leaves the tab
    val focused = if (st.focus == "dst") st.dst else st.src
    BackHandler(enabled = paneCanUp(focused)) { paneUp(focused) }
    val upload = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        if (uris.isNotEmpty() && st.dst.loc.isNotEmpty()) AppState.scope.launchSafe { uris.forEach { uploadUri(ctx, it, st.dst.loc) }; loadPane(st.dst) }
    }
    var dialog by remember { mutableStateOf("") }
    BoxWithConstraints(Modifier.fillMaxSize().padding(horizontal = 10.dp)) {
        val h = constraints.maxHeight.toFloat()
        Column(Modifier.fillMaxSize()) {
            PaneView("Source", st.src, true, Modifier.weight(split.value), onUp = { st.focus = "src" },
                tools = {
                    // what fills this folder (0.6.6)
                    if (st.src.loc.startsWith("n/") && st.src.loc.split("/").size >= 3) SmallIcon(Icons.Outlined.PieChart, "Disk usage") { dialog = "usage" }
                }) {
                if (st.sel.isNotEmpty()) SourceBar(ctx, onOk = { st.confirmed = true; st.focus = "dst"; setSplit(0.34f, true) }, onRename = { dialog = "rename" }, onDelete = { dialog = "delete" })
            }
            // drag handle: always adjustable
            Box(Modifier.fillMaxWidth().height(18.dp).draggable(rememberDraggableState { d -> setSplit((split.value + d / h).coerceIn(0.14f, 0.86f), false) }, Orientation.Vertical),
                contentAlignment = Alignment.Center) {
                Box(Modifier.width(44.dp).height(4.dp).clip(RoundedCornerShape(50)).background(MaterialTheme.colorScheme.outline))
            }
            PaneView("Destination", st.dst, false, Modifier.weight(1f - split.value), onUp = { st.focus = "dst" },
                tools = {
                    if (st.dst.loc.isNotEmpty() && !isPhoneLoc(st.dst.loc) && !isInbox(st.dst.loc)) {
                        SmallIcon(Icons.Outlined.CreateNewFolder, "New folder") { dialog = "mkdir" }
                        SmallIcon(Icons.Outlined.Upload, "Upload from this phone") { upload.launch(arrayOf("*/*")) }
                    }
                }) {
                if (st.sel.isNotEmpty() && st.dst.loc.isNotEmpty()) DestBar { setSplit(0.68f, true); st.confirmed = false; st.focus = "src" }
            }
        }
    }
    RemoteOpen.last?.let { r -> RemoteOpenDialog(r) { RemoteOpen.last = null } }
    if (st.archive.isNotEmpty()) ArchiveDialog(st.archive, st.dst.loc.ifEmpty { st.src.loc }) { st.archive = "" }
    when (dialog) {
        "usage" -> UsageDialog(st.src.loc, locLabel(st.src.loc)) { dialog = "" }
        "mkdir" -> FormDialog("New folder", listOf(Field("name", "Folder name")), "Create", onDismiss = { dialog = "" }) { v ->
            AppState.api("POST", "/api/fs/op", jobj("op" to "mkdir", "loc" to st.dst.loc, "name" to v["name"])); loadPane(st.dst)
        }
        "rename" -> {
            // the extension has its own box, so selecting all of the name leaves it alone
            val old = st.sel.firstOrNull() ?: ""
            val isDir = st.src.entries.any { it.s("name") == old && it.b("dir") }
            val m = if (isDir) null else Regex("^(.+?)\\.(tar\\.(?:gz|bz2|xz|zst)|[^.\\s]{1,16})$", RegexOption.IGNORE_CASE).find(old)
            val fields = listOf(Field("name", "New name", "text", m?.groupValues?.get(1) ?: old)) +
                (if (m != null) listOf(Field("ext", "Extension", "text", m.groupValues[2])) else emptyList())
            FormDialog("Rename", fields, "Rename", onDismiss = { dialog = "" }) { v ->
                val base = v["name"].orEmpty()
                val ext = v["ext"].orEmpty().trim().trimStart('.')
                if (base.isBlank()) throw IllegalArgumentException("Type a name")
                val name = if (ext.isEmpty()) base else "$base.$ext"
                if (name != old) {
                    AppState.api("POST", "/api/fs/op", jobj("op" to "rename", "loc" to st.src.loc.trimEnd('/') + "/" + old, "name" to name)); loadPane(st.src)
                }
            }
        }
        "delete" -> ConfirmDialog("Delete ${st.sel.size} item${if (st.sel.size == 1) "" else "s"}?", st.sel.take(5).joinToString("\n") + if (st.sel.size > 5) "\n…" else "", "Delete", true, onDismiss = { dialog = "" }) {
            if (!AppState.confirmBiometric("Delete ${st.sel.size} item(s)")) return@ConfirmDialog
            st.sel.toList().forEach { AppState.api("POST", "/api/fs/op", jobj("op" to "delete", "loc" to st.src.loc.trimEnd('/') + "/" + it)) }
            loadPane(st.src)
        }
    }
}

@Composable
fun SmallIcon(icon: ImageVector, desc: String, tint: Color = Color.Unspecified, onClick: () -> Unit) =
    IconButton(onClick, Modifier.size(34.dp)) { Icon(icon, desc, Modifier.size(19.dp), tint = if (tint == Color.Unspecified) LocalContentColor.current else tint) }

@OptIn(ExperimentalFoundationApi::class)
@Composable
fun PaneView(title: String, p: Pane, source: Boolean, modifier: Modifier, onUp: () -> Unit, tools: @Composable RowScope.() -> Unit = {}, bottom: @Composable ColumnScope.() -> Unit) {
    val d = devOf(p.dev)
    Column(modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp)).background(MaterialTheme.colorScheme.surface)
        .border(1.dp, if (FilesState.focus == (if (source) "src" else "dst")) MaterialTheme.colorScheme.primary.copy(alpha = 0.6f) else MaterialTheme.colorScheme.outline, RoundedCornerShape(14.dp))
        .padding(horizontal = 8.dp, vertical = 6.dp)) {
        // the box title doubles as the device picker
        Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).clickable { onUp(); p.picking = !p.picking }.padding(horizontal = 4.dp, vertical = 2.dp),
            verticalAlignment = Alignment.CenterVertically) {
            Text(title.uppercase(), fontSize = 10.sp, letterSpacing = 0.8.sp, color = muted(), fontWeight = FontWeight.SemiBold)
            Spacer(Modifier.width(8.dp))
            if (d != null) {
                Icon(d.icon, null, Modifier.size(18.dp), tint = MaterialTheme.colorScheme.primary)
                Spacer(Modifier.width(6.dp))
                Text(d.name, Modifier.weight(1f).basicMarquee(), maxLines = 1, fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
                if (!d.online) Text("asleep", fontSize = 11.sp, color = warnC(), modifier = Modifier.padding(end = 4.dp))
            } else Text("Choose a device", Modifier.weight(1f), color = muted(), fontSize = 15.sp)
            Icon(if (p.picking) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore, "Choose device", Modifier.size(20.dp), tint = muted())
        }
        when {
            p.picking || d == null -> LazyColumn(Modifier.weight(1f)) {
                items(devices(), key = { it.key }) { x ->
                    Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable { onUp(); openDev(p, x) }.padding(horizontal = 6.dp, vertical = 9.dp),
                        verticalAlignment = Alignment.CenterVertically) {
                        Icon(x.icon, null, Modifier.size(20.dp), tint = if (x.key == p.dev) MaterialTheme.colorScheme.primary else muted())
                        Spacer(Modifier.width(10.dp))
                        Text(x.name, Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis, fontSize = 14.sp, fontWeight = if (x.key == p.dev) FontWeight.SemiBold else FontWeight.Normal)
                        Dot(x.online)
                    }
                }
            }
            (p.dev == PHONE_KEY && p.loc == PHONE_KEY) || isInbox(p.loc) -> Column(Modifier.weight(1f).padding(8.dp)) {
                Text(if (isInbox(p.loc)) "Files sent here are downloaded by ${d.name} the next time Action Tunnel is open on it, into Downloads › Action Tunnel."
                    else "Files copied here are saved in Downloads › Action Tunnel on this phone.", fontSize = 13.sp, color = muted())
            }
            p.loc.isEmpty() -> LazyColumn(Modifier.weight(1f)) {
                if (p.dev == PHONE_KEY) item {
                    val ctx = LocalContext.current
                    var all by remember { mutableStateOf(PhoneFolders.allAccess(ctx)) }
                    // back from Android's settings page: check again
                    androidx.lifecycle.compose.LifecycleResumeEffect(Unit) { all = PhoneFolders.allAccess(ctx); onPauseOrDispose { } }
                    Column {
                        if (!source) Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable { onUp(); p.loc = PHONE_KEY; loadPane(p) }.padding(horizontal = 6.dp, vertical = 9.dp), verticalAlignment = Alignment.CenterVertically) {
                            Icon(Icons.Outlined.Download, null, Modifier.size(20.dp), tint = MaterialTheme.colorScheme.primary); Spacer(Modifier.width(10.dp))
                            Text("Downloads › Action Tunnel", fontSize = 14.sp)
                        }
                        if (all) Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable { onUp(); p.loc = PHONE_KEY + "/" + PhoneFolders.ALL; loadPane(p) }.padding(horizontal = 6.dp, vertical = 9.dp), verticalAlignment = Alignment.CenterVertically) {
                            Icon(Icons.Outlined.PhoneAndroid, null, Modifier.size(20.dp), tint = MaterialTheme.colorScheme.primary); Spacer(Modifier.width(10.dp))
                            Text("Phone storage (all files)", fontSize = 14.sp)
                        } else Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable { PhoneFolders.askAllAccess(ctx) }.padding(horizontal = 6.dp, vertical = 9.dp), verticalAlignment = Alignment.CenterVertically) {
                            Icon(Icons.Outlined.Storage, null, Modifier.size(20.dp), tint = MaterialTheme.colorScheme.primary); Spacer(Modifier.width(10.dp))
                            Column { Text("Allow access to all files…", fontSize = 14.sp, color = MaterialTheme.colorScheme.primary)
                                Text("Browse the whole phone, not one folder at a time", fontSize = 11.sp, color = muted()) }
                        }
                    }
                }
                if (p.dev == PHONE_KEY) item {
                    val ctx = LocalContext.current
                    val pick = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocumentTree()) { u -> if (u != null) { PhoneFolders.add(ctx, u); p.loc = PHONE_KEY + "/" + (PhoneFolders.list().size - 1); loadPane(p) } }
                    Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable { pick.launch(null) }.padding(horizontal = 6.dp, vertical = 9.dp), verticalAlignment = Alignment.CenterVertically) {
                        Icon(Icons.Outlined.CreateNewFolder, null, Modifier.size(20.dp), tint = MaterialTheme.colorScheme.primary)
                        Spacer(Modifier.width(10.dp))
                        Text("Choose a folder on this phone…", fontSize = 14.sp, color = MaterialTheme.colorScheme.primary)
                    }
                }
                items(d.folders.withIndex().toList(), key = { it.index.toString() + it.value }) { (i, f) ->
                    Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable { onUp(); p.loc = p.dev + "/" + (if (p.dev == PHONE_KEY) i.toString() else f); loadPane(p) }.padding(horizontal = 6.dp, vertical = 9.dp),
                        verticalAlignment = Alignment.CenterVertically) {
                        Icon(Icons.Outlined.Folder, null, Modifier.size(20.dp), tint = MaterialTheme.colorScheme.primary)
                        Spacer(Modifier.width(10.dp))
                        Text(f, maxLines = 1, overflow = TextOverflow.Ellipsis, fontSize = 14.sp)
                    }
                }
                if (d.folders.isEmpty() && p.dev != PHONE_KEY) item { Text("No shared folders on this device yet", color = muted(), fontSize = 13.sp, modifier = Modifier.padding(8.dp)) }
            }
            else -> {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    SmallIcon(Icons.AutoMirrored.Outlined.ArrowBack, "Up") { onUp(); paneUp(p) }
                    Text(subPath(p.loc), Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.StartEllipsis, fontSize = 12.sp, color = muted())
                    tools()
                    SmallIcon(Icons.Outlined.FilterList, "Filter files", if (p.filter.isNotBlank()) MaterialTheme.colorScheme.primary else Color.Unspecified) { p.filtering = !p.filtering; if (!p.filtering) p.filter = "" }
                    SmallIcon(Icons.Outlined.Refresh, "Refresh") { loadPane(p) }
                }
                if (p.filtering) OutlinedTextField(p.filter, { p.filter = it }, Modifier.fillMaxWidth().padding(horizontal = 4.dp), singleLine = true,
                    placeholder = { Text("Filter files, e.g. .mkv or *2024*.jpg", fontSize = 13.sp) }, textStyle = androidx.compose.ui.text.TextStyle(fontSize = 14.sp),
                    trailingIcon = { if (p.filter.isNotEmpty()) SmallIcon(Icons.Outlined.Close, "Clear the filter") { p.filter = "" } })
                // the saved index of a sleeping device, and "Update index" (0.6.3; asleep: wake it first, then stay on or go back to sleep)
                val nodeId = if (p.dev.startsWith("n/")) p.dev.removePrefix("n/") else ""
                var ixAsk by remember { mutableStateOf(false) }
                if (nodeId.isNotEmpty()) Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(start = 6.dp)) {
                    Text(if (p.cached > 0) "Asleep · saved index from ${ago(p.cached)}" else "", fontSize = 11.sp, color = warnC(), modifier = Modifier.weight(1f))
                    TextButton({ if (d.online) refreshIndex(nodeId, false, false) { loadPane(p) } else ixAsk = true },
                        contentPadding = PaddingValues(horizontal = 8.dp, vertical = 0.dp), modifier = Modifier.height(28.dp)) { Text("Update index", fontSize = 11.sp) }
                }
                if (ixAsk) AppDialog(onDismissRequest = { ixAsk = false }, title = { Text("Update the index of ${d.name}") }, text = {
                    Text("${d.name} is asleep. Wake it to read its folders again.", fontSize = 14.sp)
                }, confirmButton = { Column(horizontalAlignment = Alignment.End) {
                    Button({ ixAsk = false; refreshIndex(nodeId, true, false) { loadPane(p) } }) { Text("Wake › Index › Stay on") }
                    OutlinedButton({ ixAsk = false; refreshIndex(nodeId, true, true) { loadPane(p) } }) { Text("Wake › Index › Sleep") }
                } }, dismissButton = { TextButton({ ixAsk = false }) { Text("Cancel") } })
                if (p.err.isNotEmpty()) Text(p.err, fontSize = 12.sp, color = crit(), modifier = Modifier.padding(6.dp))
                val nas = SysDirs.isNasLoc(p.loc)
                val sysN = p.entries.count { SysDirs.isSysEntry(it, nas) }
                if (nas && sysN > 0) Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.clickable { SysDirs.hide = !SysDirs.hide }.padding(end = 6.dp)) {
                    Checkbox(SysDirs.hide, { SysDirs.hide = it }, Modifier.size(36.dp))
                    Text("Hide NAS system folders ($sysN)", fontSize = 12.sp, color = muted())
                }
                LazyColumn(Modifier.weight(1f)) {
                    // names are not unique everywhere (Google Drive allows two files of the same name in
                    // one folder), so the position is part of the key
                    val shown = p.shown()
                    // a sleeping device's files come from the index the Cluster Master saved, which takes a moment
                    if (p.loading) item {
                        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(8.dp)) {
                            CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp)
                            Text(if (p.dev.startsWith("n/") && !d.online) "${d.name} is asleep. Getting its saved file list from the Cluster Master…" else "Loading…",
                                color = muted(), fontSize = 13.sp, modifier = Modifier.padding(start = 8.dp))
                        }
                    }
                    itemsIndexed(shown, key = { _, (i, e) -> "$i/" + e.s("name") }) { row, (_, e) -> Box(Modifier.tableRow(row)) { EntryRow(p, e, source, onUp) } }
                    if (p.entries.isEmpty() && p.err.isEmpty() && !p.loading) item { Text("Empty", color = muted(), fontSize = 13.sp, modifier = Modifier.padding(8.dp)) }
                    else if (shown.none { !it.value.b("dir") } && p.entries.any { !it.b("dir") } && p.filter.isNotBlank()) item {
                        Text("No files match \"${p.filter.trim()}\" here (${p.entries.count { !it.b("dir") }} hidden)", color = muted(), fontSize = 12.sp, modifier = Modifier.padding(8.dp)) }
                }
            }
        }
        bottom()
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
fun EntryRow(p: Pane, e: JSONObject, source: Boolean, onFocus: () -> Unit) {
    val name = e.s("name"); val dir = e.b("dir")
    val sel = FilesState.sel
    val on = source && name in sel
    fun toggle() { if (name in sel) sel.remove(name) else sel.add(name); onFocus() }
    fun open() { onFocus(); p.loc = p.loc.trimEnd('/') + "/" + name; loadPane(p) }
    // 0.8.2: in the source pane a tap ticks the box and a double tap opens (a folder, or a picture,
    // video, music, text or PDF from a device, in the app); a long press offers another app on the phone
    val ctx = LocalContext.current
    val loc = p.loc.trimEnd('/') + "/" + name
    val remote = !dir && !p.loc.startsWith(PHONE_KEY) && p.loc.count { it == '/' } >= 2 && AppState.canAny("files.download")
    val view = remote && FileView.viewable(name)
    var menu by remember { mutableStateOf(false) }
    // the folder's files as listed, so the viewer and player can step through them
    fun folder() = p.shown().map { it.value }.filter { !it.b("dir") }.map { (p.loc.trimEnd('/') + "/" + it.s("name")) to it.s("name") }
    fun go() { if (dir) open() else if (view) { onFocus(); FileView.open(loc, name, folder()) } }
    Box {
    Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp))
        .background(if (on) MaterialTheme.colorScheme.primary.copy(alpha = 0.14f) else Color.Transparent)
        .combinedClickable(onClick = { if (source) toggle() else go() }, onDoubleClick = if (source && (dir || view)) ({ go() }) else null,
            onLongClick = { if (remote) menu = true else if (source) toggle() })
        .padding(horizontal = 4.dp, vertical = 5.dp), verticalAlignment = Alignment.CenterVertically) {
        if (source) androidx.compose.material3.Checkbox(on, { toggle() }, Modifier.size(32.dp))
        Box(Modifier.size(28.dp), contentAlignment = Alignment.Center) {
            Icon(if (dir) Icons.Outlined.Folder else FileView.icon(name), null,
                Modifier.size(19.dp), tint = if (dir) MaterialTheme.colorScheme.primary else muted())
        }
        Spacer(Modifier.width(6.dp))
        Column(Modifier.weight(1f)) {
            if (dir) Text(name, maxLines = 1, overflow = TextOverflow.Ellipsis, fontSize = 14.sp)
            else Text(name, Modifier.basicMarquee(), maxLines = 1, fontSize = 14.sp)
            if (!dir) Text("${bytes(e.d("size"))} · ${whenStr(e.l("mod")).substringBefore(",")}", color = muted(), fontSize = 11.sp, maxLines = 1)
            else if (e.d("tree") > 0) Text(bytes(e.d("tree")), color = muted(), fontSize = 11.sp, maxLines = 1) // 0.9.1: folder size from the index
        }
    }
    androidx.compose.material3.DropdownMenu(menu, { menu = false }) {
        if (view) androidx.compose.material3.DropdownMenuItem({ Text("View") }, { menu = false; onFocus(); FileView.open(loc, name, folder()) })
        androidx.compose.material3.DropdownMenuItem({ Text("Open in another app…") }, { menu = false; AppState.scope.launchSafe { FileView.openExternal(ctx, loc, name) } })
        if (source) androidx.compose.material3.DropdownMenuItem({ Text(if (on) "Unselect" else "Select") }, { menu = false; toggle() })
    }
    }
}

@Composable
fun SourceBar(ctx: android.content.Context, onOk: () -> Unit, onRename: () -> Unit, onDelete: () -> Unit) {
    val st = FilesState
    val items = st.src.entries.filter { it.s("name") in st.sel }
    Row(Modifier.fillMaxWidth().padding(top = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        SmallIcon(Icons.Outlined.Close, "Clear selection") { st.sel.clear() }
        Text("${st.sel.size} · ${bytes(items.sumOf { if (it.b("dir")) it.d("tree") else it.d("size") })}", Modifier.weight(1f), fontSize = 13.sp, fontWeight = FontWeight.SemiBold, maxLines = 1)
        if (st.src.cached == 0L && !isPhoneLoc(st.src.loc)) {
            if (items.any { !it.b("dir") } && AppState.canAny("files.download")) SmallIcon(Icons.Outlined.Download, "Download to this phone") {
                items.filter { !it.b("dir") }.forEach { Downloads.add(ctx, st.src.loc.trimEnd('/') + "/" + it.s("name"), it.s("name"), it.l("size")) }
                AppState.toast("Downloading to this phone"); st.sel.clear()
            }
            val one = items.singleOrNull()
            val pc = st.src.loc.split("/").let { if (it[0] == "n") AppState.nodeObj(it[1]) else null }
            if (one != null && !one.b("dir") && pc != null && pc.s("os") == "windows" && pc.b("online") && AppState.can("procs.control", pc.s("id")))
                SmallIcon(ImageVector.vectorResource(R.drawable.ic_pop_out), "Open on ${pc.s("name")}") {
                    AppState.scope.launchSafe {
                        AppState.toast("Opening ${one.s("name")} on ${pc.s("name")}…")
                        val r = AppState.api("POST", "/api/fs/open", jobj("loc" to st.src.loc.trimEnd('/') + "/" + one.s("name")))
                        RemoteOpen.last = r.put("pc", pc.s("id")).put("pcName", pc.s("name"))
                    }
                }
            // 0.7.6: videos and music play in the app (PlayerActivity)
            if (one != null && !one.b("dir") && MediaPlay.playable(one.s("name")) && AppState.canAny("files.download"))
                SmallIcon(Icons.Outlined.PlayArrow, "Play") { MediaPlay.play(st.src.loc.trimEnd('/') + "/" + one.s("name"), one.s("name"),
                    st.src.shown().map { it.value }.filter { !it.b("dir") }.map { (st.src.loc.trimEnd('/') + "/" + it.s("name")) to it.s("name") }) }
            // 0.8.2: a room for this file (watch together), opened natively
            if (one != null && !one.b("dir") && Rooms.media(one.s("name")) && st.src.loc.startsWith("n/") && AppState.canAny("files.read"))
                SmallIcon(Icons.Outlined.Groups, "Watch together") { val loc = st.src.loc.trimEnd('/') + "/" + one.s("name"); AppState.scope.launch { try { Rooms.open(Rooms.create(loc)) } catch (e: Exception) { AppState.toast(e.message ?: "The room could not be made") } } }
            if (one != null && !one.b("dir") && isArchive(one.s("name"))) SmallIcon(Icons.Outlined.Inventory2, "Open archive") { FilesState.archive = st.src.loc.trimEnd('/') + "/" + one.s("name") }
            if (st.sel.size == 1) SmallIcon(Icons.Outlined.Edit, "Rename", onClick = onRename)
            SmallIcon(Icons.Outlined.Delete, "Delete", crit(), onDelete)
        }
        if (!st.confirmed) Button(onOk, Modifier.height(34.dp), contentPadding = PaddingValues(horizontal = 16.dp)) { Text("OK", fontSize = 13.sp) }
    }
}

@Composable
fun DestBar(onDone: () -> Unit) {
    val st = FilesState
    val hasDir = st.src.entries.any { it.s("name") in st.sel && it.b("dir") }
    val asleep = st.src.cached > 0 || devOf(st.dst.dev)?.online == false
    Row(Modifier.fillMaxWidth().padding(top = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        if (hasDir) IconToggle(Icons.Outlined.AccountTree, "Include subfolders", st.withSub) { st.withSub = it }
        Text("${st.sel.size} → ${subPath(st.dst.loc).substringAfterLast(" / ")}", Modifier.weight(1f).padding(horizontal = 6.dp), fontSize = 12.sp, color = muted(), maxLines = 1, overflow = TextOverflow.Ellipsis)
        val ctx = LocalContext.current
        val allowed = AppState.canAny("files.transfer") || isPhoneLoc(st.src.loc) || st.dst.loc == PHONE_KEY
        fun go(sleepAfter: Boolean, move: Boolean = false) {
            AppState.scope.launchSafe {
                val names = st.sel.toList()
                val srcs = names.map { st.src.loc.trimEnd('/') + "/" + it }
                when {
                    isPhoneLoc(st.src.loc) && (isPhoneLoc(st.dst.loc) || isInbox(st.dst.loc)) -> AppState.toast("Phones can't copy straight to each other. Put the files in a PC or NAS folder first.")
                    isPhoneLoc(st.src.loc) -> {
                        AppState.toast("Uploading ${names.size} item${if (names.size == 1) "" else "s"} from this phone…")
                        st.sel.clear(); onDone()
                        uploadFromPhone(ctx, st.src.loc, names, st.dst.loc); loadPane(st.dst)
                    }
                    st.dst.loc == PHONE_KEY -> {
                        var n = 0; for (x in srcs) n += Inbox.queue(ctx, x, 0)
                        AppState.toast("Downloading $n file${if (n == 1) "" else "s"} to Downloads › Action Tunnel"); st.sel.clear(); onDone()
                    }
                    isPhoneLoc(st.dst.loc) -> {
                        var n = 0; for (x in srcs) n += Inbox.queue(ctx, x, 0, st.dst.loc)
                        AppState.toast("Downloading $n file${if (n == 1) "" else "s"} to ${locLabel(st.dst.loc)}"); st.sel.clear(); onDone()
                    }
                    isInbox(st.dst.loc) -> {
                        val r = AppState.api("POST", "/api/inbox", jobj("device" to st.dst.loc.removePrefix("i/"), "items" to AppState.jsonArr(srcs)))
                        AppState.toast("Sent to ${r.s("phone")}: it downloads them when its app is open"); st.sel.clear(); onDone()
                    }
                    else -> {
                        val j = AppState.api("POST", "/api/jobs", jobj("src" to AppState.jsonArr(srcs), "dst" to st.dst.loc, "mode" to if (move) "move" else "copy",
                            "verify" to true, "wake" to true, "sleepAfter" to sleepAfter, "topOnly" to !st.withSub))
                        if (move) AppState.toast("Moving on ${j.s("nodeName")}: the originals are removed after each verified copy") else AppState.toast(if (asleep) "Waking, then copying on ${j.s("nodeName")}${if (sleepAfter) "; it goes back to sleep when done" else ""}" else "Copying on ${j.s("nodeName")}")
                        st.sel.clear(); onDone()
                    }
                }
            }
        }
        // 0.7.6: the same order as everywhere else, at the right: Cancel, Move, Copy
        val canMove = allowed && !isPhoneLoc(st.src.loc) && !isPhoneLoc(st.dst.loc) && st.dst.loc != PHONE_KEY && !isInbox(st.dst.loc)
        TextButton({ st.sel.clear(); onDone() }, Modifier.height(34.dp), contentPadding = PaddingValues(horizontal = 8.dp)) { Text("Cancel", fontSize = 12.sp) }
        if (canMove) {
            OutlinedButton({ go(asleep, move = true) }, Modifier.height(34.dp), contentPadding = PaddingValues(horizontal = 10.dp)) { Text("Move", fontSize = 12.sp) }
            Spacer(Modifier.width(6.dp))
        }
        // a sleeping device is involved (0.6.3): wake it and copy, or wake, copy and put it back to sleep
        if (allowed && asleep) {
            OutlinedButton({ go(false) }, Modifier.height(34.dp), contentPadding = PaddingValues(horizontal = 10.dp)) {
                Icon(Icons.Outlined.Bolt, null, Modifier.size(15.dp)); Spacer(Modifier.width(4.dp)); Text("Wake › Copy", fontSize = 12.sp)
            }
            Spacer(Modifier.width(6.dp))
            Button({ go(true) }, Modifier.height(34.dp), contentPadding = PaddingValues(horizontal = 10.dp)) {
                Text("Wake › Copy › Sleep", fontSize = 12.sp)
            }
        } else if (allowed) Button({ go(false) }, Modifier.height(34.dp), contentPadding = PaddingValues(horizontal = 14.dp)) {
            Icon(Icons.Outlined.ContentCopy, null, Modifier.size(16.dp)); Spacer(Modifier.width(6.dp)); Text("Copy", fontSize = 13.sp)
        }
    }
}

@Composable
fun IconToggle(icon: ImageVector, desc: String, on: Boolean, onChange: (Boolean) -> Unit) =
    IconButton({ onChange(!on); AppState.toast("$desc: ${if (!on) "on" else "off"}") }, Modifier.size(34.dp).clip(RoundedCornerShape(50))
        .background(if (on) MaterialTheme.colorScheme.primary.copy(alpha = 0.16f) else Color.Transparent)) {
        Icon(icon, desc, Modifier.size(18.dp), tint = if (on) MaterialTheme.colorScheme.primary else muted())
    }

// uploadUri: in Transfers.kt since 0.7.5 (followed in the notification, keeps the app alive)

fun java.io.InputStream.readNBytesCompat(buf: ByteArray): Int {
    var total = 0
    while (total < buf.size) { val n = read(buf, total, buf.size - total); if (n < 0) break; total += n }
    return total
}

// ---------- downloads to the phone (foreground service, resumable) ----------

/** [dest]: a phone folder ("p/local/<n>/<path>") to save into; empty means Downloads › Action Tunnel. */
class Dl(val id: Long, val siteId: String, val loc: String, val name: String, val size: Long, val dest: String = "") {
    var done by mutableStateOf(0L)
    var status by mutableStateOf("queued") // queued, running, waiting, done, failed, cancelled
    var error by mutableStateOf("")
    // 0.7.5: what the notification and the Transfers screen show
    var rate by mutableStateOf(0.0) // bytes per second, smoothed
    var started = 0L; var ended = 0L; var sent = 0L // bytes moved in this session (not the resumed part)
    @Volatile var cancel = false
    var fileUri: Uri? = null; var folderUri: Uri? = null
    val active get() = status == "queued" || status == "running" || status == "waiting"
    val note get() = 3000 + (id % 100_000).toInt()
}

object Downloads {
    private val main = android.os.Handler(android.os.Looper.getMainLooper())
    private fun onMain(f: () -> Unit) { if (android.os.Looper.myLooper() == android.os.Looper.getMainLooper()) f() else main.post(f) }
    val list = mutableStateListOf<Dl>()
    fun add(ctx: Context, loc: String, name: String, size: Long, dest: String = "") {
        val d = Dl(System.nanoTime(), Store.current, loc, name, size, dest)
        onMain {
            list.add(d)
            try { ctx.startForegroundService(Intent(ctx, DownloadService::class.java)) } catch (_: Exception) {}
        }
    }
    /** A download from an API address instead of a file location (Deployment packages). */
    fun addRaw(ctx: Context, apiPath: String, name: String) = add(ctx, apiPath, name, 0)
    fun cancel(ctx: Context, id: Long) {
        onMain {
            val d = list.find { it.id == id } ?: return@onMain
            d.cancel = true
            if (d.status == "queued" || d.status == "waiting") { d.status = "cancelled"; d.error = "" }
            try { ctx.startService(Intent(ctx, DownloadService::class.java).setAction("cancel").putExtra("id", id)) } catch (_: Exception) {}
        }
    }
}

/** "1.2 MB/s", "3 min left": the words the notifications and the Transfers screen share. */
fun rateText(bps: Double) = if (bps <= 0) "" else bytes(bps) + "/s"
fun leftText(left: Long, bps: Double): String {
    if (bps <= 0 || left <= 0) return ""
    val s = (left / bps).toLong()
    return when { s < 60 -> "$s s left"; s < 3600 -> "${s / 60} min left"; else -> "${s / 3600} h ${s % 3600 / 60} min left" }
}
fun tookText(ms: Long): String { val s = maxOf(1, ms / 1000); return when { s < 60 -> "$s s"; s < 3600 -> "${s / 60} min ${s % 60} s"; else -> "${s / 3600} h ${s % 3600 / 60} min" } }

class DownloadService : Service() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    @Volatile private var running = false
    private var workJob: kotlinx.coroutines.Job? = null
    override fun onBind(i: Intent?): IBinder? = null
    private val nm get() = getSystemService(android.app.NotificationManager::class.java)
    private suspend fun ui(f: () -> Unit) = withContext(kotlinx.coroutines.NonCancellable + Dispatchers.Main.immediate) { f() }

    private fun pi(i: Intent, code: Int) = android.app.PendingIntent.getService(this, code, i, android.app.PendingIntent.FLAG_IMMUTABLE or android.app.PendingIntent.FLAG_UPDATE_CURRENT)
    private fun appPi(code: Int) = android.app.PendingIntent.getActivity(this, code,
        Intent(this, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP).putExtra("open", "transfers"), android.app.PendingIntent.FLAG_IMMUTABLE)

    /** While it runs: the file, how far, how fast, how long still, and Cancel. */
    private fun progressNote(d: Dl?): Notification {
        val b = NotificationCompat.Builder(this, "downloads").setSmallIcon(R.drawable.ic_stat).setOngoing(true).setOnlyAlertOnce(true)
            .setContentIntent(appPi(1)).setCategory(NotificationCompat.CATEGORY_PROGRESS)
        if (d == null) return b.setContentTitle("Action Tunnel download").setContentText("Starting…").build()
        val pct = if (d.size > 0) (100 * d.done / d.size).toInt() else -1
        val more = Downloads.list.count { it.active } - 1
        val line = listOf(if (pct >= 0) "$pct%" else "", "${bytes(d.done)}${if (d.size > 0) " of ${bytes(d.size)}" else ""}", rateText(d.rate),
            if (d.size > 0) leftText(d.size - d.done, d.rate) else "").filter { it.isNotEmpty() }.joinToString(" · ")
        b.setContentTitle(if (d.status == "waiting") "Waiting for the network · ${d.name}" else "Downloading ${d.name}").setContentText(line)
            .setStyle(NotificationCompat.BigTextStyle().bigText(line + (if (d.status == "waiting") "\n" + d.error else "") + "\nFrom ${locLabel(d.loc)}"))
            .setProgress(100, maxOf(pct, 0), pct < 0)
            .addAction(0, "Cancel", pi(Intent(this, DownloadService::class.java).setAction("cancel").putExtra("id", d.id), d.note))
        if (more > 0) b.setSubText("$more more waiting")
        return b.build()
    }

    /** When it ends: stays until swiped away. Open folder, the average speed and how long it took. */
    private fun endNote(d: Dl) {
        val took = maxOf(1L, d.ended - d.started)
        val b = NotificationCompat.Builder(this, "downloads").setSmallIcon(R.drawable.ic_stat).setOngoing(false).setAutoCancel(false)
        when (d.status) {
            "done" -> {
                val avg = d.sent * 1000.0 / took
                b.setContentTitle("Downloaded ${d.name}")
                    .setContentText("${bytes(d.done)} in ${tookText(took)} · average ${rateText(avg)}")
                    .setStyle(NotificationCompat.BigTextStyle().bigText("${bytes(d.done)} in ${tookText(took)} · average ${rateText(avg)}\nFrom ${locLabel(d.loc)}\nSaved in ${if (d.dest.isEmpty()) "Downloads › Action Tunnel" else locLabel(d.dest)}"))
                folderIntent(d)?.let { b.addAction(0, "Open folder", android.app.PendingIntent.getActivity(this, d.note, it, android.app.PendingIntent.FLAG_IMMUTABLE)) }
                fileIntent(d)?.let { val p = android.app.PendingIntent.getActivity(this, d.note + 1, it, android.app.PendingIntent.FLAG_IMMUTABLE); b.addAction(0, "Open", p); b.setContentIntent(p) }
            }
            "failed" -> b.setContentTitle("Download failed · ${d.name}").setContentText(d.error).setContentIntent(appPi(2))
            else -> { nm.cancel(d.note); return }
        }
        nm.notify(d.note, b.build())
    }

    private fun folderIntent(d: Dl): Intent? = (if (d.folderUri != null)
        Intent(Intent.ACTION_VIEW).setDataAndType(d.folderUri, android.provider.DocumentsContract.Document.MIME_TYPE_DIR)
            .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
    else Intent(android.app.DownloadManager.ACTION_VIEW_DOWNLOADS)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        .takeIf { it.resolveActivity(packageManager) != null } ?: Intent(android.app.DownloadManager.ACTION_VIEW_DOWNLOADS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)

    private fun fileIntent(d: Dl): Intent? = d.fileUri?.let { u ->
        val mime = android.webkit.MimeTypeMap.getSingleton().getMimeTypeFromExtension(d.name.substringAfterLast('.', "").lowercase()) ?: "*/*"
        Intent(Intent.ACTION_VIEW).setDataAndType(u, mime).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        startForeground(2, progressNote(Downloads.list.firstOrNull { it.status == "running" }), ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
        if (intent?.action == "cancel") {
            val id = intent.getLongExtra("id", 0)
            Downloads.list.find { it.id == id }?.let { d -> d.cancel = true; if (d.status != "running") { d.status = "cancelled"; nm.cancel(d.note) } }
        }
        if (!running) {
            running = true
            workJob = scope.launch { try { work() } finally { running = false; stopForeground(STOP_FOREGROUND_REMOVE); stopSelf() } }
        }
        return START_NOT_STICKY
    }

    override fun onTimeout(startId: Int, fgsType: Int) {
        running = false
        workJob?.cancel()
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf(startId)
    }

    private class Cancelled : Exception("cancelled")

    private suspend fun work() {
        while (true) {
            val d = withContext(Dispatchers.Main) { Downloads.list.firstOrNull { (it.status == "queued" || it.status == "waiting") && !it.cancel } } ?: break
            val site = Store.sites.find { it.id == d.siteId } ?: run { ui { d.status = "failed"; d.error = "cluster removed" }; null } ?: continue
            val conn = if (AppState.conn?.site?.id == site.id) AppState.conn!! else SiteConn(site)
            val part = File(getExternalFilesDir("partial"), sha256Hex(d.loc.toByteArray()).take(24))
            var attempts = 0
            if (d.started == 0L) d.started = System.currentTimeMillis()
            var active = true
            var curRate = 0.0
            while (active) {
                try {
                    ui { d.status = "running" }
                    if (conn.addr.isEmpty()) conn.connect()
                    val from = if (part.exists()) part.length() else 0L
                    var have = 0L
                    conn.rawGet(if (d.loc.startsWith("/api/")) d.loc else "/api/fs/read?loc=${enc(d.loc)}", from).use { r ->
                        if (!r.isSuccessful && r.code != 206) throw ApiError(r.code, r.body?.string() ?: "HTTP ${r.code}")
                        val append = r.code == 206
                        FileOutputStream(part, append).use { out ->
                            val inp = r.body!!.byteStream(); val buf = ByteArray(256 shl 10)
                            have = if (append) from else 0L
                            var last = 0L; var lastHave = have
                            while (true) {
                                if (d.cancel) throw Cancelled()
                                val n = inp.read(buf); if (n < 0) break
                                out.write(buf, 0, n); have += n; d.sent += n
                                val now = System.currentTimeMillis()
                                if (now - last >= 1000) {
                                    if (last > 0) { val inst = (have - lastHave) * 1000.0 / (now - last); curRate = if (curRate <= 0) inst else curRate * 0.7 + inst * 0.3 }
                                    last = now; lastHave = have
                                    val hNow = have; val rNow = curRate
                                    ui { d.done = hNow; d.rate = rNow; nm.notify(2, progressNote(d)) }
                                }
                            }
                        }
                    }
                    if (d.dest.isNotEmpty()) saveTo(part, d) else publish(part, d)
                    part.delete()
                    val hDone = have
                    ui { d.done = hDone; d.status = "done" }
                    active = false
                } catch (e: kotlinx.coroutines.CancellationException) {
                    ui { if (d.status == "running") { d.status = "queued"; d.rate = 0.0 } }
                    throw e
                } catch (e: Cancelled) {
                    part.delete(); ui { d.status = "cancelled"; d.error = "" }; active = false
                } catch (e: ApiError) {
                    if (e.code in 400..499) { ui { d.status = "failed"; d.error = e.message ?: "" }; active = false } else active = retry(d, ++attempts, e)
                } catch (e: IOException) {
                    // network lost: keep the partial file and continue from it
                    conn.addr = ""
                    if (d.cancel) { part.delete(); ui { d.status = "cancelled" }; active = false } else active = retry(d, ++attempts, e)
                }
            }
            val endedAt = System.currentTimeMillis()
            ui { d.ended = endedAt; d.rate = 0.0; endNote(d) }
        }
    }

    private suspend fun retry(d: Dl, attempts: Int, e: Exception): Boolean {
        if (attempts > 30) { ui { d.status = "failed"; d.error = e.message ?: "network" }; return false }
        ui { d.status = "waiting"; d.error = "Waiting for the network… (${e.message})"; nm.notify(2, progressNote(d)) }
        delay(minOf(60_000L, 2000L * attempts))
        return true
    }

    /** Into a phone folder the user picked (or anywhere, with all-files access). An existing file of that name is replaced. */
    private fun saveTo(f: File, d: Dl) {
        val root = d.dest.split("/").take(3).joinToString("/"); val sub = d.dest.split("/").drop(3).joinToString("/")
        val dir = phoneDir(this, root, sub) ?: throw ApiError(404, "The phone folder is no longer available")
        dir.findFile(d.name)?.delete()
        val mime = android.webkit.MimeTypeMap.getSingleton().getMimeTypeFromExtension(d.name.substringAfterLast('.', "").lowercase()) ?: "application/octet-stream"
        val out = dir.createFile(mime, d.name) ?: throw IOException("cannot create ${d.name} in that folder")
        contentResolver.openOutputStream(out.uri)?.use { o -> f.inputStream().use { it.copyTo(o, 1 shl 20) } }
        d.fileUri = out.uri; d.folderUri = dir.uri
    }

    private fun publish(f: File, d: Dl) {
        val cv = ContentValues().apply {
            put(MediaStore.Downloads.DISPLAY_NAME, d.name)
            put(MediaStore.Downloads.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS + "/Action Tunnel")
            put(MediaStore.Downloads.IS_PENDING, 1)
        }
        val uri = contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, cv) ?: throw IOException("cannot save to Downloads")
        contentResolver.openOutputStream(uri)?.use { out -> f.inputStream().use { it.copyTo(out, 1 shl 20) } }
        cv.clear(); cv.put(MediaStore.Downloads.IS_PENDING, 0)
        contentResolver.update(uri, cv, null, null)
        d.fileUri = uri
    }

    override fun onDestroy() { scope.coroutineContext[kotlinx.coroutines.Job]?.cancel(); super.onDestroy() }
}

// ---------- Transfers ----------

@Composable
fun TransfersScreen() {
    var tab by remember { mutableStateOf("active") }
    var jobs by remember { mutableStateOf<List<JSONObject>>(emptyList()) }
    var choose by remember { mutableStateOf<JSONObject?>(null) }
    Every(3000) { jobs = AppState.api("GET", "/api/jobs").a("jobs").objs() }
    // a copy that finished in the last five minutes stays under Active too, so a quick one is not missed (0.6.2)
    val now = System.currentTimeMillis() / 1000
    val list = jobs.filter { if (tab == "done") it.l("finished") > 0 else it.l("finished") == 0L || now - it.l("finished") < 300 }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = androidx.compose.foundation.layout.PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        item {
            val att = jobs.count { it.s("status") == "attention" }
            Tabs(listOf("active" to "Active · ${jobs.count { it.l("finished") == 0L }}${if (att > 0) " · $att !" else ""}", "done" to "Done · ${jobs.count { it.l("finished") > 0 }}", "phone" to "Phone"), tab) { tab = it }
        }
        if (tab == "phone") {
            items(Uploads.list.reversed(), key = { "u" + it.id }) { u ->
                Card(padding = 14) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(u.name, fontWeight = FontWeight.SemiBold)
                            Text("This phone → ${locLabel(u.dest)}", color = muted(), fontSize = 12.sp)
                        }
                        if (u.status == "running") TextButton({ u.cancel = true }) { Text("Cancel", color = crit()) }
                    }
                    if (u.status == "running" || u.status == "done" && xferWatched("up:${u.id}"))
                        XferScene("up:${u.id}", u.done, u.size, u.rate, u.status == "running", u.status == "done")
                    Bar(if (u.size > 0) u.done.toDouble() / u.size else 0.0, 2.0)
                    Text(transferLine(u.status, u.done, u.size, u.rate, u.started, u.ended, u.error), color = muted(), fontSize = 12.sp)
                }
            }
            items(Downloads.list.reversed(), key = { it.id }) { d ->
                Card(padding = 14) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(d.name, fontWeight = FontWeight.SemiBold)
                            Text("${locLabel(d.loc)} → this phone", color = muted(), fontSize = 12.sp)
                        }
                        if (d.active) TextButton({ Downloads.cancel(AppState.ctx, d.id) }) { Text("Cancel", color = crit()) }
                    }
                    if (d.active || d.status == "done" && xferWatched("dl:${d.id}"))
                        XferScene("dl:${d.id}", d.done, d.size, d.rate, d.status == "running", d.status == "done")
                    Bar(if (d.size > 0) d.done.toDouble() / d.size else 0.0, 2.0)
                    Text(transferLine(d.status, d.done, d.size, d.rate, d.started, d.ended, d.error, d.sent), color = muted(), fontSize = 12.sp)
                }
            }
            if (Downloads.list.isEmpty() && Uploads.list.isEmpty()) item { Empty("Downloads to this phone appear here. They resume from the partial file after a dropped connection and are saved in Downloads › Action Tunnel.") }
        } else {
            if (tab == "done" && list.isNotEmpty()) item {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("Removed after 30 days, oldest first.", Modifier.weight(1f), color = muted(), fontSize = 12.sp)
                    TextButton({ AppState.scope.launchSafe {
                        // each device keeps its own jobs, so each one holding finished transfers is asked
                        list.map { it.s("node") }.distinct().forEach { AppState.api("POST", "/api/jobs/action", jobj("node" to it, "action" to "clear")) }
                        AppState.toast("Cleared")
                        jobs = AppState.api("GET", "/api/jobs").a("jobs").objs()
                    } }) { Text("Clear", color = crit()) }
                }
            }
            items(list, key = { it.s("id") }) { j -> JobCard(j) { choose = j } }
            if (list.isEmpty()) item { Empty(if (tab == "done") "Finished copies will show up here." else "Nothing is copying right now. Start a copy from Files.") }
        }
    }
    choose?.let { j ->
        FormDialog("Choose the new path", listOf(Field("path", "New location", "text", j.o("attention").s("item"))), "Use this path", "The item is missing. Enter where it is now.", onDismiss = { choose = null }) { v ->
            AppState.api("POST", "/api/jobs/action", jobj("id" to j.s("id"), "node" to j.s("node"), "action" to "choose", "path" to v["path"]))
        }
    }
}

@Composable
fun JobCard(j: JSONObject, onChoose: () -> Unit) {
    val st = j.s("status"); val total = j.d("total"); val done = j.d("done")
    fun act(a: String) = AppState.scope.launchSafe {
        if (a == "cancel" && !AppState.confirmBiometric("Cancel ${j.s("name")}")) return@launchSafe
        AppState.api("POST", "/api/jobs/action", jobj("id" to j.s("id"), "node" to j.s("node"), "action" to a))
    }
    Card(padding = 14) {
        if (st == "attention") {
            Banner(j.o("attention").s("msg"), warnC())
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                j.o("attention").a("options").strs().forEach { o ->
                    OutlinedButton({ if (o == "choose") onChoose() else act(o) }) { Text(mapOf("choose" to "Choose path", "skip" to "Skip item", "cancel" to "Cancel", "retry" to "Try again")[o] ?: o) }
                }
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(j.s("name"), fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text("${j.a("src").strs().joinToString { locLabel(it) }.take(60)} → ${locLabel(j.s("dst"))}", color = muted(), fontSize = 12.sp, maxLines = 2)
            }
            Pill(cap(st), when (st) { "done" -> good(); "failed" -> crit(); "attention", "paused" -> warnC(); else -> MaterialTheme.colorScheme.primary })
        }
        val moving = j.l("finished") == 0L && st != "paused" && st != "waiting"
        val key = "job:" + j.s("id")
        if (st == "done" && xferWatched(key) || j.l("finished") == 0L && st != "queued" && st != "attention")
            XferScene(key, done.toLong(), total.toLong(), if (moving) j.d("speed") else 0.0, moving, st == "done")
        Bar(if (total > 0) done / total else 0.0, 2.0)
        Text(buildString {
            // a website backup finds files as it goes: its total is an estimate, and it is not at 100% before it is done
            val site = j.s("mode") == "website" && j.l("finished") == 0L
            val p = if (total > 0) (100 * done / total).toInt() else 0
            append("${if (site) p.coerceAtMost(99) else p}% · ${bytes(done)} of ${if (site && j.b("totalEst")) "about " else ""}${bytes(total)}")
            if (st == "running" && j.d("speed") > 0) append(" · ${bytes(j.d("speed"))}/s · ${dur(((total - done) / j.d("speed")).toLong())} left")
            if (j.b("resumed")) append(" · resumed from partial file")
        }, color = muted(), fontSize = 12.sp)
        if (j.s("error").isNotEmpty()) Text(j.s("error"), color = crit(), fontSize = 12.sp)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (j.l("finished") > 0) { TextButton({ act("rerun") }) { Text("Run again") }; TextButton({ act("remove") }) { Text("Remove") } }
            else { if (st == "paused") TextButton({ act("resume") }) { Text("Resume") } else TextButton({ act("pause") }) { Text("Pause") }; TextButton({ act("cancel") }) { Text("Cancel", color = crit()) } }
        }
    }
}

// ---------- a file opened on a PC ----------

object RemoteOpen { var last by mutableStateOf<JSONObject?>(null) }

/** What opened on the PC, with a way to close it again. */
@Composable
fun RemoteOpenDialog(r: JSONObject, onDone: () -> Unit) {
    val pc = r.s("pcName"); val pid = r.i("pid"); val app = r.s("name")
    var closing by remember { mutableStateOf(false) }
    AppDialog(onDismissRequest = onDone, title = { Text("Opened on $pc") }, text = {
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Rows {
                KV("File", r.s("file"))
            }
            if (pid > 0) {
                Rows {
                    KV("App", app)
                    if (r.s("title").isNotEmpty()) KV("Window", r.s("title"))
                    KV("Process ID", pid.toString())
                }
                if (!r.b("new")) Text("$app was already running, so the file opened in it. Closing it closes everything open in $app.", color = warnC(), fontSize = 12.sp)
                if (r.b("exited")) Text("It has already finished.", color = muted(), fontSize = 12.sp)
            } else Text("Windows didn't say which app opened it. Close it from More › Tasks if you need to.", color = muted(), fontSize = 13.sp)
        }
    }, confirmButton = {
        if (pid > 0 && !r.b("exited")) Button({
            closing = true
            AppState.scope.launchSafe {
                try { AppState.api("POST", "/api/processes/action", jobj("pid" to pid, "action" to "kill"), r.s("pc")); AppState.toast("Closed $app on $pc") } finally { closing = false; onDone() }
            }
        }, enabled = !closing, colors = androidx.compose.material3.ButtonDefaults.buttonColors(containerColor = crit())) { Text("Close $app") }
        else TextButton(onDone) { Text("OK") }
    }, dismissButton = { if (pid > 0 && !r.b("exited")) TextButton(onDone) { Text("Leave it open") } })
}


/** Rebuilds a device's folder index now (0.6.3). Asleep: the Cluster Master wakes it, indexes it and with [sleepAfter] puts it back to sleep, with or without this app. */
fun refreshIndex(id: String, wake: Boolean, sleepAfter: Boolean, done: () -> Unit) = AppState.scope.launchSafe {
    val name = AppState.nodeName(id)
    if (wake) {
        val r = AppState.api("POST", "/api/waketask", jobj("id" to id, "kind" to "index", "sleep" to sleepAfter))
        AppState.toast(r.s("message", "Waking $name to index it"))
        return@launchSafe
    }
    AppState.toast("Indexing $name…")
    val r = AppState.api("POST", "/api/index/refresh", JSONObject(), id)
    AppState.toast("$name indexed: ${r.i("entries", 0)} items")
    done()
}

/** One line about a transfer: how far and how fast while it runs, the average and the time once it ended. */
fun transferLine(status: String, done: Long, size: Long, rate: Double, started: Long, ended: Long, error: String, sent: Long = done): String = when (status) {
    "done" -> "Done · ${bytes(done)} in ${tookText(ended - started)} · average ${rateText(sent * 1000.0 / maxOf(1, ended - started))}"
    "running" -> listOf("${bytes(done)}${if (size > 0) " of ${bytes(size)}" else ""}", rateText(rate), if (size > 0) leftText(size - done, rate) else "").filter { it.isNotEmpty() }.joinToString(" · ")
    "cancelled" -> "Cancelled"
    else -> cap(status) + (if (error.isNotEmpty()) " · $error" else "")
}
