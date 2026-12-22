package app.actiontunnel

import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.os.BatteryManager
import android.os.Build
import android.os.Environment
import android.os.StatFs
import android.provider.CallLog
import android.provider.ContactsContract
import android.provider.MediaStore
import android.provider.Telephony
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.Chat
import androidx.compose.material.icons.automirrored.outlined.MenuBook
import androidx.compose.material.icons.outlined.Apps
import androidx.compose.material.icons.outlined.Call
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Contacts
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.MusicNote
import androidx.compose.material.icons.outlined.Movie
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Smartphone
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONObject
import java.io.File

/**
 * 0.9.3: phone backups to look at, laid out like a phone manager: the phone (name, maker,
 * model, Android version, battery, memory), a capacity bar of what fills it, and each kind
 * with how many the backup holds; picking one lists them. Works for this phone's backup and
 * for any other phone of the account (the master sees every account's).
 *
 * The phone writes "Phone info.json" at the top of its backup folder after each run
 * ([PhoneInfo.publish]) and tells the cluster where the backup is; the cluster reads the
 * backup where it is kept (GET /api/phonebackup/summary and /items).
 */
object PhoneInfo {
    private fun Context.count(uri: android.net.Uri): Int =
        try { contentResolver.query(uri, arrayOf("_id"), null, null, null)?.use { it.count } ?: -1 } catch (_: Exception) { -1 }

    /** How many files of a kind and how much room they take on the phone. */
    private fun Context.media(uri: android.net.Uri, sel: String? = null): Pair<Int, Long> = try {
        contentResolver.query(uri, arrayOf(MediaStore.MediaColumns.SIZE), sel, null, null)?.use { c ->
            var n = 0; var sz = 0L
            while (c.moveToNext()) { n++; sz += c.getLong(0) }
            n to sz
        } ?: (0 to 0L)
    } catch (_: Exception) { 0 to 0L }

    private fun cpuMaxGhz(): Double = try {
        File("/sys/devices/system/cpu").listFiles { f -> f.name.matches(Regex("cpu\\d+")) }?.mapNotNull { f ->
            File(f, "cpufreq/cpuinfo_max_freq").takeIf { it.canRead() }?.readText()?.trim()?.toLongOrNull()
        }?.maxOrNull()?.let { it / 1_000_000.0 } ?: 0.0
    } catch (_: Exception) { 0.0 }

    /** What the phone is; with [full], also what fills it and how many of each (a few seconds). */
    fun collect(ctx: Context, full: Boolean): JSONObject {
        val o = JSONObject()
        o.put("name", phoneName().ifEmpty { Build.MODEL }).put("manufacturer", Build.MANUFACTURER).put("brand", Build.BRAND).put("model", Build.MODEL)
            .put("device", Build.DEVICE).put("android", Build.VERSION.RELEASE).put("sdk", Build.VERSION.SDK_INT).put("patch", Build.VERSION.SECURITY_PATCH)
            .put("cpu", (if (Build.VERSION.SDK_INT >= 31) Build.SOC_MODEL.takeIf { it.isNotBlank() && it != Build.UNKNOWN } else null) ?: Build.HARDWARE)
            .put("cores", Runtime.getRuntime().availableProcessors()).put("ghz", cpuMaxGhz())
            .put("app", BuildConfigVersion).put("at", System.currentTimeMillis() / 1000)
        ctx.registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED))?.let { b ->
            val lvl = b.getIntExtra(BatteryManager.EXTRA_LEVEL, -1); val scale = b.getIntExtra(BatteryManager.EXTRA_SCALE, 100)
            val st = b.getIntExtra(BatteryManager.EXTRA_STATUS, -1)
            o.put("battery", if (lvl >= 0 && scale > 0) lvl * 100 / scale else -1)
                .put("charging", st == BatteryManager.BATTERY_STATUS_CHARGING || st == BatteryManager.BATTERY_STATUS_FULL)
        }
        (ctx.getSystemService(Context.ACTIVITY_SERVICE) as? android.app.ActivityManager)?.let { am ->
            val mi = android.app.ActivityManager.MemoryInfo(); am.getMemoryInfo(mi)
            o.put("memTotal", mi.totalMem).put("memFree", mi.availMem)
        }
        val stg = JSONObject()
        try { val s = StatFs(Environment.getDataDirectory().path); stg.put("total", s.totalBytes).put("free", s.availableBytes) } catch (_: Exception) {}
        o.put("storage", stg)
        if (!full) return o
        val counts = JSONObject()
        val (np, sp) = ctx.media(MediaStore.Images.Media.EXTERNAL_CONTENT_URI)
        val (nv, sv) = ctx.media(MediaStore.Video.Media.EXTERNAL_CONTENT_URI)
        val (nm, sm) = ctx.media(MediaStore.Audio.Media.EXTERNAL_CONTENT_URI)
        val (nd, sd) = ctx.media(MediaStore.Files.getContentUri("external"), "${MediaStore.Files.FileColumns.MEDIA_TYPE}=${MediaStore.Files.FileColumns.MEDIA_TYPE_NONE} AND ${MediaStore.MediaColumns.SIZE}>0")
        val apps = try { PhoneData.apps(ctx) } catch (_: Exception) { emptyList() }
        val sa = apps.sumOf { a -> a.files.sumOf { it.length() } }
        counts.put("photos", np).put("videos", nv).put("music", nm).put("docs", nd).put("apps", apps.size)
        if (BackupKind.CONTACTS.allowed(ctx)) counts.put("contacts", ctx.count(ContactsContract.Contacts.CONTENT_URI))
        if (BackupKind.CALLS.allowed(ctx)) counts.put("calls", ctx.count(CallLog.Calls.CONTENT_URI))
        if (BackupKind.SMS.allowed(ctx)) counts.put("sms", maxOf(0, ctx.count(Telephony.Sms.CONTENT_URI)) + maxOf(0, ctx.count(Telephony.Mms.CONTENT_URI)))
        o.put("counts", counts)
        val used = stg.optLong("total") - stg.optLong("free")
        stg.put("used", used).put("photos", sp).put("videos", sv).put("music", sm).put("docs", sd).put("apps", sa)
            .put("other", maxOf(0L, used - sp - sv - sm - sd - sa))
        return o
    }

    /** After a backup run: the info file at the top of the backup, and where the backup is. */
    suspend fun publish(ctx: Context, conn: SiteConn, dst: String) {
        val info = withContext(Dispatchers.IO) { collect(ctx, true) }
        val f = File(ctx.cacheDir, "phone-info.json")
        try {
            f.writeText(info.toString(2))
            withContext(Dispatchers.IO) {
                conn.rawPut("/api/fs/write?loc=${enc("$dst/Phone info.json")}&off=0", f.readBytes().toRequestBody("application/octet-stream".toMediaType())).close()
            }
        } finally { f.delete() }
        try { AppState.api("POST", "/api/phonebackup/report", jobj("dst" to dst, "name" to info.s("name"), "model" to "${Build.MANUFACTURER} ${Build.MODEL}".trim())) } catch (_: Exception) {}
    }
}

// ---------- the look ----------

/** The kinds on the left of the screenshot the layout follows, with their colors in the capacity bar. */
data class PbKind(val key: String, val label: String, val icon: ImageVector, val color: Color, val group: String)

val PB_KINDS = listOf(
    PbKind("contacts", "Contacts", Icons.Outlined.Contacts, Color(0xFF5B8DEF), "Info"),
    PbKind("calls", "Call logs", Icons.Outlined.Call, Color(0xFF26A69A), "Info"),
    PbKind("sms", "Messages", Icons.AutoMirrored.Outlined.Chat, Color(0xFF7E57C2), "Info"),
    PbKind("music", "Music", Icons.Outlined.MusicNote, Color(0xFF5CB85C), "Media"),
    PbKind("videos", "Videos", Icons.Outlined.Movie, Color(0xFFE8B05F), "Media"),
    PbKind("photos", "Photos", Icons.Outlined.Image, Color(0xFFE8705F), "Media"),
    PbKind("docs", "Documents", Icons.AutoMirrored.Outlined.MenuBook, Color(0xFFD9534F), "Media"),
    PbKind("apps", "User apps", Icons.Outlined.Apps, Color(0xFF2F4B7C), "Apps"),
)
val PB_OTHER = Color(0xFF8899AA)

/** The phone's name, maker, model and so on, as in the screenshot's top half. */
@Composable
fun PhoneSummary(info: JSONObject, onRefresh: (() -> Unit)? = null) {
    Row(verticalAlignment = Alignment.Top, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
        Box(Modifier.width(56.dp).height(96.dp).clip(RoundedCornerShape(10.dp)).background(MaterialTheme.colorScheme.surfaceVariant), contentAlignment = Alignment.Center) {
            Icon(Icons.Outlined.Smartphone, null, Modifier.size(40.dp), tint = MaterialTheme.colorScheme.primary)
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(info.s("name").ifEmpty { "Phone" }, fontWeight = FontWeight.Bold, fontSize = 18.sp, modifier = Modifier.weight(1f))
                if (onRefresh != null) IconButton(onRefresh) { Icon(Icons.Outlined.Refresh, "Refresh") }
            }
            val rows = listOfNotNull(
                "Manufacturer" to info.s("manufacturer"), "Brand" to info.s("brand"), "Model" to info.s("model"),
                "Android" to info.s("android").let { if (it.isEmpty()) "" else "Android $it" },
                "Battery" to info.optInt("battery", -1).let { if (it < 0) "" else "$it%" + if (info.b("charging")) " (charging)" else "" },
                "CPU" to info.s("cpu").let { c -> listOf(c, info.optInt("cores").takeIf { it > 0 }?.let { "$it cores" }, info.d("ghz").takeIf { it > 0 }?.let { "%.2f GHz".format(it) }).filter { !it.isNullOrEmpty() }.joinToString(" · ") },
                "Memory" to info.l("memTotal").let { if (it <= 0) "" else bytes(it) },
                "Backed up" to info.l("at").let { if (it <= 0) "" else ago(it) },
            ).filter { it.second.isNotEmpty() }
            rows.forEach { (k, v) ->
                Row { Text(k, fontSize = 12.sp, color = muted(), maxLines = 1, modifier = Modifier.width(with(androidx.compose.ui.platform.LocalDensity.current) { 92.sp.toDp() })); Text(v, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis) }
            }
        }
    }
}

/** What fills the phone, as one bar with a legend. */
@Composable
fun CapacityBar(info: JSONObject) {
    val st = info.o("storage")
    val total = st.l("total"); if (total <= 0) return
    val used = st.l("used").takeIf { it > 0 } ?: (total - st.l("free"))
    val parts = listOf("apps", "photos", "music", "videos", "docs").mapNotNull { k -> PB_KINDS.find { it.key == k }?.let { it to st.l(k) } }.filter { it.second > 0 }
    val other = if (st.has("other")) st.l("other") else used
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Row { Text("Capacity", fontWeight = FontWeight.SemiBold, fontSize = 13.sp, modifier = Modifier.weight(1f)); Text("Used ${bytes(used)} / ${bytes(total)}", fontSize = 12.sp, color = muted()) }
        Row(Modifier.fillMaxWidth().height(14.dp).clip(RoundedCornerShape(4.dp)).background(MaterialTheme.colorScheme.surfaceVariant)) {
            parts.forEach { (k, v) -> Box(Modifier.weight(maxOf(v.toFloat() / total, 0.002f)).fillMaxHeight().background(k.color)) }
            if (other > 0) Box(Modifier.weight(maxOf(other.toFloat() / total, 0.002f)).fillMaxHeight().background(PB_OTHER))
            val free = total - used
            if (free > 0) Box(Modifier.weight(free.toFloat() / total).fillMaxHeight())
        }
        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            parts.forEach { (k, v) -> Legend(k.color, if (k.key == "apps") "Apps" else k.label, v) }
            if (other > 0) Legend(PB_OTHER, "Other", other)
            Legend(MaterialTheme.colorScheme.surfaceVariant, "Free", total - used)
        }
    }
}

@Composable
private fun Legend(c: Color, label: String, v: Long) = Row(verticalAlignment = Alignment.CenterVertically) {
    Box(Modifier.size(10.dp).background(c)); Spacer(Modifier.width(4.dp)); Text("$label: ${bytes(v)}", fontSize = 12.sp)
}

/** How many of a kind: in the backup when known, else on the phone. */
fun pbCount(sum: JSONObject?, info: JSONObject, k: String): Int {
    val n = sum?.o("kinds")?.optJSONObject(k)?.optInt("count", -1) ?: -1
    return if (n >= 0) n else info.o("counts").optInt(k, -1)
}

/** The list of kinds with their counts, grouped Info / Media / Apps. */
@Composable
fun KindList(sum: JSONObject?, info: JSONObject, onPick: (String) -> Unit) {
    Column {
        PB_KINDS.groupBy { it.group }.forEach { (g, ks) ->
            Text(g, fontSize = 12.sp, color = muted(), modifier = Modifier.padding(top = 8.dp, bottom = 2.dp))
            ks.forEach { k ->
                val n = pbCount(sum, info, k.key)
                Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable { onPick(k.key) }.padding(vertical = 10.dp, horizontal = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                    Icon(k.icon, null, Modifier.size(22.dp), tint = k.color); Spacer(Modifier.width(12.dp))
                    Text(k.label + if (n >= 0) " ($n)" else "", fontSize = 15.sp, modifier = Modifier.weight(1f))
                    Text("›", color = muted())
                }
            }
        }
    }
}

// ---------- the viewer ----------

/** One phone's backup, full screen: home (summary, capacity, kinds), then a kind's list. */
@Composable
fun PhoneBackupViewer(dst: String, title: String, start: String = "home", onDone: () -> Unit) {
    var sum by remember { mutableStateOf<JSONObject?>(null) }
    var err by remember { mutableStateOf("") }
    var kind by remember { mutableStateOf(start) }
    var thread by remember { mutableStateOf<JSONObject?>(null) }
    var ver by remember { mutableIntStateOf(0) }
    var restore by remember { mutableStateOf(false) }
    LaunchedEffect(dst, ver) {
        err = ""
        try { sum = AppState.api("GET", "/api/phonebackup/summary?loc=${enc(dst)}" + if (ver > 0) "&fresh=1" else "") } catch (e: Exception) { err = e.message ?: "" }
    }
    Dialog(onDone, DialogProperties(usePlatformDefaultWidth = false)) {
        androidx.activity.compose.BackHandler { if (thread != null) thread = null else if (kind != "home") kind = "home" else onDone() }
        Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background).statusBarsPadding().padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                if (kind != "home") IconButton({ if (thread != null) thread = null else kind = "home" }) { Icon(Icons.AutoMirrored.Outlined.ArrowBack, "Back") }
                Column(Modifier.weight(1f)) {
                    Text(if (kind == "home") title else (PB_KINDS.find { it.key == kind }?.label ?: kind) + (thread?.let { " · " + it.s("name").ifEmpty { it.s("address") } } ?: ""),
                        fontWeight = FontWeight.SemiBold, fontSize = 16.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Text(locLabel(dst), color = muted(), fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                IconButton({ ver++ }) { Icon(Icons.Outlined.Refresh, "Refresh") }
                IconButton(onDone) { Icon(Icons.Outlined.Close, "Close") }
            }
            if (err.isNotEmpty()) Banner(err, crit())
            val info = sum?.optJSONObject("info") ?: JSONObject()
            if (kind == "home") Column(Modifier.weight(1f).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                if (sum == null && err.isEmpty()) Text("Reading the backup…", color = muted())
                if (info.length() > 0) { Card(padding = 12) { PhoneSummary(info) }; Card(padding = 12) { CapacityBar(info) } }
                else if (sum != null) Text("This backup was made before 0.9.3, so the phone's details are not in it yet. They appear after its next backup.", color = muted(), fontSize = 12.sp)
                Card(padding = 8) { KindList(sum, info) { kind = it } }
                // 0.9.4: put this backup back on this phone (or on a new phone)
                if (sum != null) Card(padding = 12) {
                    Text("Restore", fontWeight = FontWeight.SemiBold)
                    Text(if (PhoneRestore.running) PhoneRestore.progress else "Put contacts, messages, call log, apps, photos, videos, music and documents from this backup back on this phone. Nothing on the phone is replaced.",
                        color = muted(), fontSize = 12.sp)
                    androidx.compose.material3.OutlinedButton({ restore = true }, Modifier.fillMaxWidth()) { Text(if (PhoneRestore.running) "Restoring…" else "Restore to this phone") }
                }
            } else Box(Modifier.weight(1f)) { KindItems(dst, kind, ver, thread) { thread = it } }
        }
        if (restore) RestoreDialog(dst, title) { restore = false }
    }
}

/** One kind's list: contacts, conversations (and a conversation), calls, apps, pictures or files. */
@Composable
fun KindItems(dst: String, kind: String, ver: Int, thread: JSONObject?, onThread: (JSONObject) -> Unit) {
    var items by remember(kind) { mutableStateOf<List<JSONObject>?>(null) }
    var total by remember(kind) { mutableIntStateOf(0) }
    var snaps by remember(kind) { mutableStateOf(listOf<JSONObject>()) }
    var file by remember(kind) { mutableStateOf("") }
    var shown by remember(kind) { mutableStateOf("") }
    var q by remember(kind) { mutableStateOf("") }
    var err by remember(kind) { mutableStateOf("") }
    var view by remember { mutableStateOf<String?>(null) }
    var pickSnap by remember { mutableStateOf(false) }
    val tk = thread?.s("address") ?: ""
    LaunchedEffect(kind, file, tk, q, ver) {
        items = null; err = ""
        try {
            val r = AppState.api("GET", "/api/phonebackup/items?loc=${enc(dst)}&kind=$kind&n=1000" + (if (file.isNotEmpty()) "&file=${enc(file)}" else "") +
                (if (tk.isNotEmpty()) "&thread=${enc(tk)}" else "") + (if (q.isNotBlank()) "&q=${enc(q)}" else ""))
            items = r.a("items").objs(); total = r.optInt("total"); snaps = r.a("snapshots").objs(); shown = r.s("file")
        } catch (e: Exception) { err = e.message ?: ""; items = emptyList() }
    }
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (thread == null) OutlinedTextField(q, { q = it }, Modifier.fillMaxWidth(), singleLine = true, placeholder = { Text("Search") })
        if (snaps.size > 1 || shown.isNotEmpty()) Row(verticalAlignment = Alignment.CenterVertically) {
            Text("From " + shown, fontSize = 12.sp, color = muted(), modifier = Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (snaps.size > 1) TextButton({ pickSnap = true }) { Text("Older copies (${snaps.size - 1})", fontSize = 12.sp) }
        }
        if (err.isNotEmpty()) Banner(err, crit())
        val l = items
        when {
            l == null -> Text("Loading…", color = muted())
            l.isEmpty() -> Empty(if (kind in setOf("contacts", "sms", "calls", "apps") && snaps.isEmpty()) "Not in this backup. Turn it on under What to back up on the phone." else "Nothing here.")
            kind == "photos" || kind == "videos" -> LazyVerticalGrid(GridCells.Adaptive(104.dp), Modifier.fillMaxSize(), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                items(l.size, key = { l[it].s("path") }) { i ->
                    val e = l[i]; val loc = dst + "/" + e.s("path")
                    Box(Modifier.fillMaxWidth().aspectRatio(1f).clip(RoundedCornerShape(8.dp)).background(MaterialTheme.colorScheme.surfaceVariant)
                        .clickable { if (isPicture(e.s("name"))) view = loc else Downloads.add(ctx = AppState.ctx, loc = loc, name = e.s("name"), size = e.l("size")) }, contentAlignment = Alignment.Center) {
                        RemoteThumb(loc, Modifier.fillMaxSize())
                    }
                }
            }
            else -> LazyColumn(Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                items(l.size) { i -> Box(Modifier.fillMaxWidth().tableRow(i)) { ItemRow(dst, kind, l[i], thread != null, onThread) } }
                if (total > l.size) item { Text("Showing ${l.size} of $total. Search to find the rest.", fontSize = 12.sp, color = muted(), modifier = Modifier.padding(8.dp)) }
            }
        }
    }
    view?.let { loc ->
        Dialog({ view = null }, DialogProperties(usePlatformDefaultWidth = false)) {
            Box(Modifier.fillMaxSize().background(Color.Black).clickable { view = null }, contentAlignment = Alignment.Center) { RemoteThumb(loc, Modifier.fillMaxSize(), full = true) }
        }
    }
    if (pickSnap) AppDialog({ pickSnap = false }, title = { Text("Copy to show") }, text = {
        Column(Modifier.verticalScroll(rememberScrollState())) {
            snaps.forEach { s -> CheckRow(s.s("name"), s.s("name") == shown) { file = s.s("name"); pickSnap = false } }
        }
    }, confirmButton = { TextButton({ pickSnap = false }) { Text("Close") } })
}

@Composable
private fun ItemRow(dst: String, kind: String, e: JSONObject, inThread: Boolean, onThread: (JSONObject) -> Unit) {
    val pad = Modifier.fillMaxWidth().padding(vertical = 8.dp, horizontal = 4.dp)
    when (kind) {
        "contacts" -> Column(pad) {
            Text(e.s("name"), fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
            (e.a("tel").objs() + e.a("email").objs()).forEach { t -> Text(t.s("value") + (if (t.s("type").isNotEmpty()) "  ·  " + t.s("type") else ""), fontSize = 13.sp, color = muted()) }
            if (e.s("org").isNotEmpty()) Text(e.s("org"), fontSize = 12.sp, color = muted())
        }
        "calls" -> Row(pad, verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(e.s("name").ifEmpty { e.s("number") }.ifEmpty { "Private number" }, fontSize = 15.sp, color = if (e.s("type") == "missed") crit() else MaterialTheme.colorScheme.onSurface)
                Text(cap(e.s("type")) + (if (e.s("name") != e.s("number") && e.s("number").isNotEmpty()) " · " + e.s("number") else "") + (if (e.l("duration") > 0) " · " + dur(e.l("duration")) else ""), fontSize = 12.sp, color = muted())
            }
            Text(whenStr(e.l("date")), fontSize = 12.sp, color = muted())
        }
        "sms" -> if (inThread) {
            val out = e.b("out")
            Row(Modifier.fillMaxWidth().padding(vertical = 3.dp), horizontalArrangement = if (out) Arrangement.End else Arrangement.Start) {
                Column(Modifier.widthIn(max = 300.dp).clip(RoundedCornerShape(12.dp))
                    .background(if (out) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceVariant).padding(10.dp)) {
                    if (e.s("body").isNotEmpty()) Text(e.s("body"), fontSize = 14.sp)
                    e.a("media").strs().forEach { Text("[$it]", fontSize = 12.sp, color = muted()) }
                    Text(whenStr(e.l("date")), fontSize = 10.sp, color = muted())
                }
            }
        } else Row(pad.clickable { onThread(e) }, verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(e.s("name").ifEmpty { e.s("address") }, fontWeight = FontWeight.SemiBold, fontSize = 15.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text((if (e.b("out")) "You: " else "") + e.s("last"), fontSize = 13.sp, color = muted(), maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            Column(horizontalAlignment = Alignment.End) { Text(ago(e.l("date")), fontSize = 11.sp, color = muted()); Text("${e.optInt("count")}", fontSize = 11.sp, color = muted()) }
        }
        "apps" -> Column(pad) {
            Text(e.s("name"), fontWeight = FontWeight.SemiBold, fontSize = 15.sp)
            Text(listOf(e.s("version"), e.s("package")).filter { it.isNotEmpty() }.joinToString(" · "), fontSize = 12.sp, color = muted())
            val saved = e.a("saved").strs()
            Text(if (saved.isEmpty()) "Only in the list (no installer saved)" else "Installer saved: " + saved.joinToString(", ") + " (" + bytes(e.l("apkBytes")) + ")", fontSize = 12.sp, color = muted())
        }
        else -> Row(pad.clickable { Downloads.add(ctx = AppState.ctx, loc = dst + "/" + e.s("path"), name = e.s("name"), size = e.l("size")) }, verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(e.s("name"), fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(e.s("path").substringBeforeLast('/', ""), fontSize = 11.sp, color = muted(), maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            Text(bytes(e.l("size")), fontSize = 12.sp, color = muted())
        }
    }
}

/** The account's phone backups (every account's for the master), to open one. */
@Composable
fun OtherPhoneBackups(exceptDst: String, onOpen: (JSONObject) -> Unit) {
    var list by remember { mutableStateOf(listOf<JSONObject>()) }
    LaunchedEffect(Unit) { try { list = AppState.api("GET", "/api/phonebackups").a("backups").objs().filter { it.s("dst") != exceptDst } } catch (_: Exception) {} }
    if (list.isEmpty()) return
    Card(padding = 12) {
        Text("Other phones' backups", fontWeight = FontWeight.SemiBold)
        list.forEach { b ->
            Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable { onOpen(b) }.padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                Icon(Icons.Outlined.Smartphone, null, Modifier.size(22.dp), tint = MaterialTheme.colorScheme.primary); Spacer(Modifier.width(10.dp))
                Column(Modifier.weight(1f)) {
                    Text(b.s("name") + if (!b.b("mine")) " · " + b.s("owner") else "", fontSize = 15.sp)
                    Text(listOf(b.s("model"), "backed up " + ago(b.l("at"))).filter { it.isNotEmpty() }.joinToString(" · "), fontSize = 12.sp, color = muted())
                }
                Text("›", color = muted())
            }
        }
    }
}
