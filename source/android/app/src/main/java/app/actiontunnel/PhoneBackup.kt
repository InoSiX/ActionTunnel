package app.actiontunnel

import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.ComponentName
import android.content.ContentUris
import android.content.Context
import android.net.Uri
import android.os.Build
import android.provider.MediaStore
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.security.MessageDigest
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

/**
 * Phone backup (0.7.4): photos and videos from this phone to a folder in the cluster, sorted by
 * year and month. Android's job scheduler runs it every few hours on Wi-Fi (and, if chosen, only
 * while charging); "Back up now" runs it at once. Files are recognised by their SHA-256, kept in
 * a small index on the phone, so a photo is sent once even if it is renamed or copied. A file
 * already on the destination with the same name and size counts as backed up; one with the same
 * name and another size is saved beside it, never over it.
 */
object PhoneBackup {
    private const val JOB = 7404
    private val lock = Mutex()
    var running by mutableStateOf(false)
    var progress by mutableStateOf("")

    var cfg: JSONObject
        get() = try { JSONObject(Store.str("phoneBackup", "{}")) } catch (_: Exception) { JSONObject() }
        set(v) = Store.putStr("phoneBackup", v.toString())

    fun update(vararg p: Pair<String, Any?>) { val c = cfg; p.forEach { c.put(it.first, it.second ?: JSONObject.NULL) }; cfg = c }

    private fun indexFile(ctx: Context) = File(ctx.filesDir, "phone-backup-index.json")
    private fun loadIndex(ctx: Context): JSONObject = try { JSONObject(indexFile(ctx).readText()) } catch (_: Exception) { JSONObject() }
    private fun saveIndex(ctx: Context, j: JSONObject) { val f = indexFile(ctx); val t = File(f.path + ".tmp"); t.writeText(j.toString()); t.renameTo(f) }

    fun mediaPermission(ctx: Context): Boolean {
        val perms = if (Build.VERSION.SDK_INT >= 33) listOf(android.Manifest.permission.READ_MEDIA_IMAGES, android.Manifest.permission.READ_MEDIA_VIDEO)
            else listOf(android.Manifest.permission.READ_EXTERNAL_STORAGE)
        return PhoneFolders.allAccess(ctx) || perms.all { androidx.core.content.ContextCompat.checkSelfPermission(ctx, it) == android.content.pm.PackageManager.PERMISSION_GRANTED }
    }

    /** Puts the periodic job in place, or removes it, to match the settings. */
    fun schedule(ctx: Context) {
        val js = ctx.getSystemService(JobScheduler::class.java) ?: return
        val c = cfg
        if (!c.b("on") || c.s("dst").isEmpty()) { js.cancel(JOB); return }
        val ji = JobInfo.Builder(JOB, ComponentName(ctx, PhoneBackupJob::class.java))
            .setPeriodic(c.l("hours", 6).coerceIn(1, 48) * 3600_000L)
            .setRequiredNetworkType(if (c.b("anyNetwork")) JobInfo.NETWORK_TYPE_ANY else JobInfo.NETWORK_TYPE_UNMETERED)
            .setRequiresCharging(c.b("charging"))
            .setRequiresBatteryNotLow(true)
            .setPersisted(true)
            .build()
        js.schedule(ji)
    }

    private data class Item(val uri: Uri, val name: String, val size: Long, val taken: Long, val mod: Long, val key: String)

    private fun scan(ctx: Context, videos: Boolean): List<Item> {
        val out = mutableListOf<Item>()
        val sources = mutableListOf("img" to MediaStore.Images.Media.EXTERNAL_CONTENT_URI)
        if (videos) sources += "vid" to MediaStore.Video.Media.EXTERNAL_CONTENT_URI
        for ((k, base) in sources) {
            val cols = arrayOf(MediaStore.MediaColumns._ID, MediaStore.MediaColumns.DISPLAY_NAME, MediaStore.MediaColumns.SIZE,
                MediaStore.MediaColumns.DATE_TAKEN, MediaStore.MediaColumns.DATE_MODIFIED)
            ctx.contentResolver.query(base, cols, null, null, MediaStore.MediaColumns.DATE_MODIFIED + " DESC")?.use { cur ->
                while (cur.moveToNext()) {
                    val id = cur.getLong(0); val size = cur.getLong(2)
                    if (size <= 0) continue
                    val mod = cur.getLong(4)
                    val taken = cur.getLong(3).takeIf { it > 0 } ?: (mod * 1000)
                    out += Item(ContentUris.withAppendedId(base, id), cur.getString(1) ?: "$id", size, taken, mod, "$k:$id:$mod:$size")
                }
            }
        }
        return out
    }

    private fun sha256(ctx: Context, u: Uri): String? = try {
        val md = MessageDigest.getInstance("SHA-256")
        ctx.contentResolver.openInputStream(u)?.use { inp -> val b = ByteArray(1 shl 16); while (true) { val n = inp.read(b); if (n < 0) break; md.update(b, 0, n) } }
        md.digest().joinToString("") { "%02x".format(it) }
    } catch (_: Exception) { null }

    /** One pass. Returns a summary for the screen and the notification. */
    suspend fun run(ctx: Context): String = lock.withLock {
        withContext(Dispatchers.Main) { running = true; progress = "Looking for new photos…"; KeepAlive.hold(ctx) }
        try { withContext(Dispatchers.IO) { pass(ctx) } } catch (e: Exception) { e.message ?: "failed" }
            .also { msg -> update("lastRun" to System.currentTimeMillis() / 1000, "lastResult" to msg); KeepAlive.release(); withContext(Dispatchers.Main) { running = false; progress = ""; KeepAlive.backup = "" } }
    }

    private suspend fun pass(ctx: Context): String {
        val c = cfg
        val dst = c.s("dst").trimEnd('/')
        if (dst.isEmpty()) return "No destination chosen yet"
        if (!mediaPermission(ctx)) return "Action Tunnel may not read photos and videos: open Phone backup in the app to allow it"
        val conn = AppState.conn ?: return "Not signed in to a cluster"
        if (conn.addr.isEmpty() && !conn.connect()) return "The cluster is not reachable from here"
        val idx = loadIndex(ctx)
        val done = idx.optJSONObject("done") ?: JSONObject().also { idx.put("done", it) }
        val hashes = idx.optJSONObject("hashes") ?: JSONObject().also { idx.put("hashes", it) }
        val todo = scan(ctx, c.optBoolean("videos", true)).filter { !done.has(it.key) }
        if (todo.isEmpty()) return "Up to date"
        val fmt = SimpleDateFormat("yyyy/MM", Locale.US)
        val listed = mutableMapOf<String, Map<String, Long>>()
        var sent = 0; var same = 0; var bytesSent = 0L; var failed = 0; var lastErr = ""
        for ((i, it) in todo.withIndex()) {
            withContext(Dispatchers.Main) { progress = "Checking ${i + 1} of ${todo.size}: ${it.name}"; KeepAlive.backup = progress }
            val h = sha256(ctx, it.uri) ?: continue
            if (hashes.has(h)) { done.put(it.key, h); same++; continue }
            val folder = "$dst/${fmt.format(Date(it.taken))}"
            val there = listed.getOrPut(folder) {
                try { AppState.api("GET", "/api/fs/list?loc=${enc(folder)}").a("entries").objs().filter { e -> !e.b("dir") }.associate { e -> e.s("name") to e.l("size") } }
                catch (_: Exception) { emptyMap() }
            }
            var name = it.name
            if (there[name] == it.size) { done.put(it.key, h); hashes.put(h, "$folder/$name"); same++; continue }
            if (there.containsKey(name)) name = name.substringBeforeLast('.') + "-" + h.take(8) + (if ('.' in name) "." + name.substringAfterLast('.') else "")
            try {
                withContext(Dispatchers.Main) { progress = "Sending ${i + 1} of ${todo.size}: ${it.name}"; KeepAlive.backup = progress }
                upload(ctx, conn, it.uri, "$folder/$name")
                done.put(it.key, h); hashes.put(h, "$folder/$name"); sent++; bytesSent += it.size
                listed[folder] = there + (name to it.size)
                if (sent % 10 == 0) saveIndex(ctx, idx)
            } catch (e: Exception) { failed++; lastErr = e.message ?: "" ; if (failed >= 5) break }
        }
        saveIndex(ctx, idx)
        update("total" to hashes.length())
        return listOfNotNull(
            if (sent > 0) "$sent sent (${bytes(bytesSent.toDouble())})" else null,
            if (same > 0) "$same already there" else null,
            if (failed > 0) "$failed failed: $lastErr" else null).joinToString(" · ").ifEmpty { "Up to date" }
    }

    private fun upload(ctx: Context, conn: SiteConn, uri: Uri, loc: String) {
        ctx.contentResolver.openInputStream(uri)?.use { inp ->
            var off = 0L
            val buf = ByteArray(8 shl 20)
            while (true) {
                val n = inp.readNBytesCompat(buf)
                if (n <= 0 && off > 0) break
                val body = buf.copyOf(maxOf(n, 0)).toRequestBody("application/octet-stream".toMediaType())
                conn.rawPut("/api/fs/write?loc=${enc(loc)}&off=$off", body).use { r -> if (!r.isSuccessful) throw ApiError(r.code, r.body?.string()?.let { s -> try { JSONObject(s).s("error") } catch (_: Exception) { s } } ?: "upload failed") }
                off += n
                if (n < buf.size) break
            }
        } ?: throw Exception("cannot read $loc")
    }

    /** Forget what was sent (the next pass checks every photo again; nothing is sent twice that is still on the destination). */
    fun reset(ctx: Context) { indexFile(ctx).delete(); update("total" to 0) }
}

class PhoneBackupJob : JobService() {
    override fun onStartJob(params: JobParameters): Boolean {
        AppState.scope.launch {
            val msg = PhoneBackup.run(applicationContext)
            jobFinished(params, msg.contains("failed") || msg.contains("not reachable"))
        }
        return true
    }
    override fun onStopJob(params: JobParameters) = true
}

@Composable
fun PhoneBackupScreen() {
    val ctx = AppState.ctx
    var c by remember { mutableStateOf(PhoneBackup.cfg) }
    var perm by remember { mutableStateOf(PhoneBackup.mediaPermission(ctx)) }
    var roots by remember { mutableStateOf(JSONObject()) }
    var pick by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { try { roots = AppState.api("GET", "/api/fs/roots") } catch (_: Exception) {} }
    Every(2000) { perm = PhoneBackup.mediaPermission(ctx) }
    fun save(vararg p: Pair<String, Any?>) { PhoneBackup.update(*p); c = PhoneBackup.cfg; PhoneBackup.schedule(ctx) }
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text("Copies this phone's photos and videos to a folder in your cluster, sorted by year and month. Each file is sent once; nothing on the phone is changed or deleted.", fontSize = 14.sp)
        if (!perm) Banner("Action Tunnel needs to read photos and videos for this.", warnC()) {
            androidx.compose.material3.TextButton({ AppState.scope.launchSafe { Act.media?.invoke(); perm = PhoneBackup.mediaPermission(ctx) } }) { Text("Allow") }
        }
        Card(padding = 12) {
            Text("Back up to", fontWeight = FontWeight.SemiBold)
            Text(if (c.s("dst").isEmpty()) "Not chosen yet" else locLabel(c.s("dst")), color = if (c.s("dst").isEmpty()) warnC() else muted(), fontSize = 13.sp)
            OutlinedButton({ pick = true }) { Text(if (c.s("dst").isEmpty()) "Choose a folder" else "Change") }
        }
        Card(padding = 12) {
            CheckRow("Back up automatically", c.b("on")) { if (c.s("dst").isEmpty()) pick = true else save("on" to !c.b("on")) }
            CheckRow("Videos too", c.optBoolean("videos", true)) { save("videos" to !c.optBoolean("videos", true)) }
            CheckRow("Only while charging", c.b("charging")) { save("charging" to !c.b("charging")) }
            CheckRow("Also on mobile data (uses your data plan)", c.b("anyNetwork")) { save("anyNetwork" to !c.b("anyNetwork")) }
            Text("Android runs it about every ${c.l("hours", 6)} hours when these conditions are met, and never when the battery is low.", color = muted(), fontSize = 12.sp)
        }
        Card(padding = 12) {
            Column {
                Text(if (PhoneBackup.running) PhoneBackup.progress else if (c.l("lastRun") > 0) "Last run ${ago(c.l("lastRun"))}" else "Not run yet", fontWeight = FontWeight.SemiBold, fontSize = 14.sp)
                if (!PhoneBackup.running && c.s("lastResult").isNotEmpty()) Text(c.s("lastResult"), color = muted(), fontSize = 12.sp)
                if (c.l("total") > 0) Text("${c.l("total")} files backed up from this phone", color = muted(), fontSize = 12.sp)
            }
            // 0.7.5: across the whole box, at its bottom
            Button({ AppState.scope.launchSafe { PhoneBackup.run(ctx); c = PhoneBackup.cfg } }, Modifier.fillMaxWidth().height(48.dp),
                enabled = !PhoneBackup.running && perm && c.s("dst").isNotEmpty()) { Text(if (PhoneBackup.running) "Backing up…" else "Back up now") }
        }
    }
    if (pick) BackupFolderDialog(roots, c.s("dst")) { loc -> pick = false; if (loc != null) save("dst" to loc, "on" to true) }
}

/** A published folder on a device, or a storage, plus a subfolder ("Phone backup/<this phone>" by default). */
@Composable
fun BackupFolderDialog(roots: JSONObject, cur: String, onDone: (String?) -> Unit) {
    val choices = roots.a("nodes").objs().flatMap { n -> n.a("folders").strs().map { f -> "n/${n.s("id")}/$f" to "${n.s("name")} › $f" } } +
        roots.a("storage").objs().filter { it.b("rw") }.map { s -> "s/${s.s("id")}" to s.s("name") }
    // 0.7.5: the phone's own name (Settings › About phone), not only its model number
    val phone = phoneName().ifEmpty { AppState.me.s("deviceName").ifEmpty { Build.MODEL } }.replace('/', '-')
    var base by remember { mutableStateOf(choices.firstOrNull { cur.startsWith(it.first + "/") }?.first ?: choices.firstOrNull()?.first ?: "") }
    var sub by remember { mutableStateOf(choices.firstOrNull { cur.startsWith(it.first + "/") }?.let { cur.removePrefix(it.first + "/") } ?: "Phone backup/$phone") }
    AppDialog(onDismissRequest = { onDone(null) }, title = { Text("Back up to") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                if (choices.isEmpty()) Text("No shared folder you may write to was found. Share a folder on a PC or NAS first (Admin › Storage, or the device's settings).", color = muted())
                choices.forEach { (k, l) -> CheckRow(l, k == base) { base = k } }
                OutlinedTextField(sub, { sub = it }, Modifier.fillMaxWidth(), label = { Text("Subfolder") }, singleLine = true)
            }
        },
        confirmButton = { androidx.compose.material3.TextButton({ onDone(base + "/" + sub.trim('/')) }, enabled = base.isNotEmpty()) { Text("Use this folder") } },
        dismissButton = { androidx.compose.material3.TextButton({ onDone(null) }) { Text("Cancel") } })
}
