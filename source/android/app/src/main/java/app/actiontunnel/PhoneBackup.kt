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
import androidx.compose.material.icons.outlined.Movie
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.draw.clip
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.clickable
import androidx.compose.foundation.background
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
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
        var msg = "stopped"
        try {
            msg = withContext(Dispatchers.IO) { pass(ctx) }
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (e: Exception) {
            msg = e.message ?: "failed"
        } finally {
            update("lastRun" to System.currentTimeMillis() / 1000, "lastResult" to msg)
            KeepAlive.release()
            withContext(kotlinx.coroutines.NonCancellable + Dispatchers.Main) { running = false; progress = ""; KeepAlive.backup = "" }
        }
        msg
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
            kotlinx.coroutines.currentCoroutineContext().ensureActive()
            withContext(Dispatchers.Main) { progress = "Checking ${i + 1} of ${todo.size}: ${it.name}"; KeepAlive.backup = progress }
            val h = sha256(ctx, it.uri) ?: continue
            if (hashes.has(h)) { done.put(it.key, h); same++; continue }
            val folder = "$dst/${fmt.format(Date(it.taken))}"
            val there = listed.getOrPut(folder) {
                try { AppState.api("GET", "/api/fs/list?loc=${enc(folder)}").a("entries").objs().filter { e -> !e.b("dir") }.associate { e -> e.s("name") to e.l("size") } }
                catch (e: kotlinx.coroutines.CancellationException) { throw e }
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
            } catch (e: kotlinx.coroutines.CancellationException) {
                saveIndex(ctx, idx)
                throw e
            } catch (e: Exception) { failed++; lastErr = e.message ?: "" ; if (failed >= 5) break }
        }
        saveIndex(ctx, idx)
        update("total" to hashes.length())
        return listOfNotNull(
            if (sent > 0) "$sent sent (${bytes(bytesSent.toDouble())})" else null,
            if (same > 0) "$same already there" else null,
            if (failed > 0) "$failed failed: $lastErr" else null).joinToString(" · ").ifEmpty { "Up to date" }
    }

    private suspend fun upload(ctx: Context, conn: SiteConn, uri: Uri, loc: String) {
        ctx.contentResolver.openInputStream(uri)?.use { inp ->
            var off = 0L
            val buf = ByteArray(8 shl 20)
            while (true) {
                kotlinx.coroutines.currentCoroutineContext().ensureActive()
                val n = inp.readNBytesCompat(buf)
                if (n <= 0 && off > 0) break
                val body = buf.copyOf(maxOf(n, 0)).toRequestBody("application/octet-stream".toMediaType())
                conn.rawPut("/api/fs/write?loc=${enc(loc)}&off=$off", body).use { r -> if (!r.isSuccessful) throw ApiError(r.code, r.body?.string()?.let { s -> try { JSONObject(s).s("error") } catch (_: Exception) { s } } ?: "upload failed") }
                off += n
                if (n < buf.size) break
            }
        } ?: throw Exception("cannot read $loc")
    }

    /**
     * 0.7.5 "Free up space": the photos and videos that are safely on the destination. Each one is
     * checked there, byte for byte: the device that keeps it computes its SHA-256, and only a file
     * whose hash matches the phone's is offered for removal. Files newer than [keepDays] stay.
     */
    suspend fun freeable(ctx: Context, keepDays: Int, onProgress: (String) -> Unit): List<Pair<Uri, Long>> = withContext(Dispatchers.IO) {
        val idx = loadIndex(ctx)
        val done = idx.optJSONObject("done") ?: return@withContext emptyList()
        val hashes = idx.optJSONObject("hashes") ?: return@withContext emptyList()
        val ok = idx.optJSONObject("verified") ?: JSONObject().also { idx.put("verified", it) }
        val cutoff = System.currentTimeMillis() - keepDays * 86_400_000L
        val items = scan(ctx, true).filter { done.has(it.key) && it.taken < cutoff }
        val out = mutableListOf<Pair<Uri, Long>>()
        for ((i, it) in items.withIndex()) {
            val h = done.optString(it.key); val loc = hashes.optString(h)
            if (h.isEmpty() || loc.isEmpty()) continue
            withContext(Dispatchers.Main) { onProgress("Checking ${i + 1} of ${items.size} on the destination: ${it.name}") }
            val good = ok.optString(h) == loc || try {
                val r = AppState.api("GET", "/api/fs/hash?loc=${enc(loc)}")
                (r.s("sha256") == h && r.l("size") == it.size).also { m -> if (m) ok.put(h, loc) }
            } catch (_: Exception) { false }
            if (good) out += it.uri to it.size
        }
        saveIndex(ctx, idx)
        out
    }

    /** After the phone removed them: forget their entries, so a later scan does not look for them. */
    fun forget(ctx: Context, uris: List<Uri>) {
        val idx = loadIndex(ctx); val done = idx.optJSONObject("done") ?: return
        val ids = uris.map { it.lastPathSegment }.toSet()
        done.keys().asSequence().toList().filter { k -> k.split(":").getOrNull(1) in ids }.forEach { done.remove(it) }
        saveIndex(ctx, idx)
    }

    /** Forget what was sent (the next pass checks every photo again; nothing is sent twice that is still on the destination). */
    fun reset(ctx: Context) { indexFile(ctx).delete(); update("total" to 0) }
}

class PhoneBackupJob : JobService() {
    private var job: kotlinx.coroutines.Job? = null
    override fun onStartJob(params: JobParameters): Boolean {
        job?.cancel()
        job = AppState.scope.launch {
            val msg = PhoneBackup.run(applicationContext)
            jobFinished(params, msg.contains("failed") || msg.contains("not reachable"))
        }
        return true
    }
    override fun onStopJob(params: JobParameters): Boolean {
        job?.cancel()
        job = null
        return true
    }
}

@Composable
fun PhoneBackupScreen() {
    val ctx = AppState.ctx
    var c by remember { mutableStateOf(PhoneBackup.cfg) }
    var perm by remember { mutableStateOf(PhoneBackup.mediaPermission(ctx)) }
    var roots by remember { mutableStateOf(JSONObject()) }
    var pick by remember { mutableStateOf(false) }
    var browse by remember { mutableStateOf(false) }
    var offer by remember { mutableStateOf<List<Pair<Uri, Long>>?>(null) }
    var checking by remember { mutableStateOf("") }
    var keep by remember { mutableStateOf(PhoneBackup.cfg.optInt("keepDays", 30)) }
    LaunchedEffect(Unit) { try { roots = AppState.api("GET", "/api/fs/roots") } catch (_: Exception) {} }
    Every(2000) { perm = PhoneBackup.mediaPermission(ctx) }
    fun save(vararg p: Pair<String, Any?>) { PhoneBackup.update(*p); c = PhoneBackup.cfg; PhoneBackup.schedule(ctx) }
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text("Copies this phone's photos and videos to a folder in your cluster, sorted by year and month. Each file is sent once. Nothing on the phone is changed or removed unless you choose Free up space below.", fontSize = 14.sp)
        if (!perm) Banner("Action Tunnel needs to read photos and videos for this.", warnC()) {
            androidx.compose.material3.TextButton({ AppState.scope.launchSafe { Act.media?.invoke(); perm = PhoneBackup.mediaPermission(ctx) } }) { Text("Allow") }
        }
        Card(padding = 12) {
            Text("Back up to", fontWeight = FontWeight.SemiBold)
            Text(if (c.s("dst").isEmpty()) "Not chosen yet" else locLabel(c.s("dst")), color = if (c.s("dst").isEmpty()) warnC() else muted(), fontSize = 13.sp)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedButton({ pick = true }) { Text(if (c.s("dst").isEmpty()) "Choose a folder" else "Change") }
                if (c.s("dst").isNotEmpty()) OutlinedButton({ browse = true }) { Text("View backed-up photos") }
            }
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
        // 0.7.5: remove from the phone what is safely in the cluster, after checking each copy there
        if (c.s("dst").isNotEmpty() && c.l("total") > 0) Card(padding = 12) {
            Text("Free up space", fontWeight = FontWeight.SemiBold)
            Text("Removes photos and videos from this phone once their copy in the cluster is confirmed: the device that keeps it checks every file byte for byte (SHA-256) before anything is offered. You confirm the list, then Android asks once more.",
                color = muted(), fontSize = 12.sp)
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                Text("Keep the newest", fontSize = 13.sp)
                listOf(0 to "none", 30 to "30 days", 90 to "90 days").forEach { (d, l) ->
                    androidx.compose.material3.FilterChip(keep == d, { keep = d; PhoneBackup.update("keepDays" to d) }, { Text(l, fontSize = 12.sp) })
                }
            }
            if (checking.isNotEmpty()) Text(checking, color = muted(), fontSize = 12.sp)
            OutlinedButton({
                AppState.scope.launchSafe {
                    checking = "Checking…"
                    try { offer = PhoneBackup.freeable(ctx, keep) { checking = it } } finally { checking = "" }
                }
            }, Modifier.fillMaxWidth(), enabled = checking.isEmpty() && !PhoneBackup.running) { Text("Check and free up space") }
        }
    }
    if (pick) BackupFolderDialog(roots, c.s("dst")) { loc -> pick = false; if (loc != null) save("dst" to loc, "on" to true) }
    if (browse) BackupBrowser(c.s("dst")) { browse = false }
    offer?.let { list ->
        val total = list.sumOf { it.second }
        AppDialog({ offer = null }, title = { Text("Free up space") },
            text = {
                Text(if (list.isEmpty()) "Nothing to remove: no photo or video older than ${keep} days is confirmed on ${locLabel(c.s("dst"))} yet."
                    else "${list.size} photos and videos (${bytes(total.toDouble())}) are on ${locLabel(c.s("dst"))}, and each one was checked there: " +
                        "the copy has exactly the same bytes as the one on this phone.\n\nRemove them from this phone? Android asks you once more. The copies in the cluster stay.")
            },
            confirmButton = {
                if (list.isNotEmpty()) androidx.compose.material3.TextButton({
                    offer = null
                    AppState.scope.launchSafe {
                        val ok = Act.deleteMedia?.invoke(list.map { it.first }) ?: false
                        if (ok) { PhoneBackup.forget(ctx, list.map { it.first }); AppState.toast("Removed ${list.size} files · ${bytes(total.toDouble())} free") }
                        else AppState.toast("Nothing was removed")
                    }
                }) { Text("Remove from phone", color = crit()) }
            },
            dismissButton = { androidx.compose.material3.TextButton({ offer = null }) { Text(if (list.isEmpty()) "OK" else "Keep them") } })
    }
}

/** The backup's destination, folder by folder, with pictures of the photos (0.7.5). */
@Composable
fun BackupBrowser(root: String, onDone: () -> Unit) {
    var path by remember { mutableStateOf(root) }
    var entries by remember { mutableStateOf(listOf<JSONObject>()) }
    var err by remember { mutableStateOf("") }
    var view by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(path) {
        entries = emptyList(); err = ""
        try { entries = AppState.api("GET", "/api/fs/list?loc=${enc(path)}").a("entries").objs()
            .sortedWith(compareByDescending<JSONObject> { it.b("dir") }.thenByDescending { it.s("name") }) }
        catch (e: Exception) { err = e.message ?: "" }
    }
    androidx.compose.ui.window.Dialog(onDone, androidx.compose.ui.window.DialogProperties(usePlatformDefaultWidth = false)) {
        androidx.activity.compose.BackHandler { if (view != null) view = null else if (path != root) path = path.substringBeforeLast('/') else onDone() }
        Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background).statusBarsPadding().padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                if (path != root) androidx.compose.material3.IconButton({ path = path.substringBeforeLast('/') }) { androidx.compose.material3.Icon(androidx.compose.material.icons.Icons.AutoMirrored.Outlined.ArrowBack, "Up") }
                Column(Modifier.weight(1f)) {
                    Text("Backed-up photos", fontWeight = FontWeight.SemiBold, fontSize = 16.sp)
                    Text(locLabel(path), color = muted(), fontSize = 12.sp, maxLines = 1)
                }
                androidx.compose.material3.IconButton(onDone) { androidx.compose.material3.Icon(androidx.compose.material.icons.Icons.Outlined.Close, "Close") }
            }
            if (err.isNotEmpty()) Banner(err, crit())
            androidx.compose.foundation.lazy.grid.LazyVerticalGrid(androidx.compose.foundation.lazy.grid.GridCells.Adaptive(104.dp), Modifier.weight(1f),
                horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                items(entries.size, key = { entries[it].s("name") }) { i ->
                    val e = entries[i]; val loc = path + "/" + e.s("name")
                    Column(Modifier.clip(androidx.compose.foundation.shape.RoundedCornerShape(10.dp)).background(MaterialTheme.colorScheme.surfaceVariant)
                        .clickable { if (e.b("dir")) path = loc else if (isPicture(e.s("name"))) view = loc else Downloads.add(ctx = AppState.ctx, loc = loc, name = e.s("name"), size = e.l("size")) }) {
                        Box(Modifier.fillMaxWidth().aspectRatio(1f), contentAlignment = Alignment.Center) {
                            if (e.b("dir")) androidx.compose.material3.Icon(androidx.compose.material.icons.Icons.Outlined.Folder, null, Modifier.size(40.dp), tint = MaterialTheme.colorScheme.primary)
                            else RemoteThumb(loc, Modifier.fillMaxSize())
                        }
                        Text(e.s("name"), fontSize = 11.sp, maxLines = 1, modifier = Modifier.padding(4.dp))
                    }
                }
            }
            if (entries.isEmpty() && err.isEmpty()) Text("Nothing here yet.", color = muted())
        }
        view?.let { loc ->
            androidx.compose.ui.window.Dialog({ view = null }, androidx.compose.ui.window.DialogProperties(usePlatformDefaultWidth = false)) {
                Box(Modifier.fillMaxSize().background(androidx.compose.ui.graphics.Color.Black).clickable { view = null }, contentAlignment = Alignment.Center) {
                    RemoteThumb(loc, Modifier.fillMaxSize(), full = true)
                }
            }
        }
    }
}

fun isPicture(n: String) = n.substringAfterLast('.', "").lowercase() in setOf("jpg", "jpeg", "png", "webp", "heic", "heif", "gif", "bmp")

/** A picture of a file in the cluster: the device's thumbnail, or the photo itself for [full]. Kept in memory while the app runs. */
object RemoteImages {
    val cache = android.util.LruCache<String, android.graphics.Bitmap>(48)
    suspend fun load(loc: String, full: Boolean): android.graphics.Bitmap? = withContext(Dispatchers.IO) {
        val key = (if (full) "f:" else "t:") + loc
        cache.get(key) ?: try {
            val c = AppState.conn ?: return@withContext null
            c.rawGet(if (full) "/api/fs/read?preview=1&loc=${enc(loc)}" else "/api/fs/thumb?loc=${enc(loc)}").use { r ->
                if (!r.isSuccessful) return@use null
                val bytes = r.body?.bytes() ?: return@use null
                val o = android.graphics.BitmapFactory.Options().apply { inJustDecodeBounds = true }
                android.graphics.BitmapFactory.decodeByteArray(bytes, 0, bytes.size, o)
                var s = 1; val want = if (full) 2048 else 320
                while (maxOf(o.outWidth, o.outHeight) / s > want) s *= 2
                android.graphics.BitmapFactory.decodeByteArray(bytes, 0, bytes.size, android.graphics.BitmapFactory.Options().apply { inSampleSize = s })
            }?.also { cache.put(key, it) }
        } catch (_: Exception) { null }
    }
}

@Composable
fun RemoteThumb(loc: String, modifier: Modifier, full: Boolean = false) {
    var bmp by remember(loc, full) { mutableStateOf(RemoteImages.cache.get((if (full) "f:" else "t:") + loc)) }
    var tried by remember(loc, full) { mutableStateOf(false) }
    LaunchedEffect(loc, full) { if (bmp == null) { bmp = RemoteImages.load(loc, full); tried = true } }
    val b = bmp
    if (b != null) androidx.compose.foundation.Image(b.asImageBitmap(), null, modifier,
        contentScale = if (full) androidx.compose.ui.layout.ContentScale.Fit else androidx.compose.ui.layout.ContentScale.Crop)
    else if (tried) androidx.compose.material3.Icon(androidx.compose.material.icons.Icons.Outlined.Movie, null, Modifier.size(32.dp), tint = muted())
    else androidx.compose.material3.CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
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
