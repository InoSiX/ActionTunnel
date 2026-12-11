package app.actiontunnel

import android.app.Notification
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.Uri
import android.os.IBinder
import android.provider.OpenableColumns
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.CompareArrows
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.app.NotificationCompat
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.RequestBody.Companion.toRequestBody

/** A file going from this phone to the cluster (0.7.5: followed like a download). */
class Up(val id: Long, val name: String, val size: Long, val dest: String) {
    var done by mutableStateOf(0L)
    var status by mutableStateOf("running") // running, done, failed, cancelled
    var error by mutableStateOf("")
    var rate by mutableStateOf(0.0)
    var started = System.currentTimeMillis(); var ended = 0L
    @Volatile var cancel = false
}

object Uploads {
    val list = mutableStateListOf<Up>()
    fun active() = list.filter { it.status == "running" }
}

/**
 * Keeps the app's process alive while the phone sends or receives (0.7.5). Android stops an app
 * in the background after a while; a foreground service with its notification is how a transfer
 * keeps going when the app is left. Each transfer holds it; the last one to end lets it go.
 */
object KeepAlive {
    @Volatile private var holds = 0
    var backup by mutableStateOf("") // what phone backup is doing, for the notification
    fun hold(ctx: Context) {
        synchronized(this) { holds++ }
        try { ctx.startForegroundService(Intent(ctx, TransferService::class.java)) } catch (_: Exception) {
            // started from the background (Android 12+ refuses that): the transfer still runs while it can
        }
    }
    fun release() { synchronized(this) { holds = maxOf(0, holds - 1) } }
    fun held() = holds > 0
}

class TransferService : Service() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    @Volatile private var looping = false
    private var loopJob: kotlinx.coroutines.Job? = null
    override fun onBind(i: Intent?): IBinder? = null

    private fun note(): Notification {
        val ups = Uploads.active()
        val b = NotificationCompat.Builder(this, "downloads").setSmallIcon(R.drawable.ic_stat).setOngoing(true).setOnlyAlertOnce(true)
            .setCategory(NotificationCompat.CATEGORY_PROGRESS)
            .setContentIntent(android.app.PendingIntent.getActivity(this, 5, Intent(this, MainActivity::class.java).putExtra("open", "transfers"), android.app.PendingIntent.FLAG_IMMUTABLE))
        val u = ups.firstOrNull()
        if (u != null) {
            val done = ups.sumOf { it.done }; val size = ups.sumOf { it.size }; val rate = ups.sumOf { it.rate }
            val pct = if (size > 0) (100 * done / size).toInt() else -1
            b.setContentTitle(if (ups.size == 1) "Sending ${u.name}" else "Sending ${ups.size} files")
                .setContentText(listOf(if (pct >= 0) "$pct%" else "", "${bytes(done)}${if (size > 0) " of ${bytes(size)}" else ""}", rateText(rate), leftText(size - done, rate))
                    .filter { it.isNotEmpty() }.joinToString(" · "))
                .setProgress(100, maxOf(pct, 0), pct < 0)
                .addAction(0, "Cancel", android.app.PendingIntent.getService(this, 6, Intent(this, TransferService::class.java).setAction("cancel"),
                    android.app.PendingIntent.FLAG_IMMUTABLE or android.app.PendingIntent.FLAG_UPDATE_CURRENT))
        } else b.setContentTitle("Phone backup").setContentText(KeepAlive.backup.ifEmpty { "Working…" }).setProgress(0, 0, true)
        return b.build()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        startForeground(4, note(), ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)
        if (intent?.action == "cancel") Uploads.active().forEach { it.cancel = true }
        if (!looping) {
            looping = true
            loopJob = scope.launch {
                val nm = getSystemService(android.app.NotificationManager::class.java)
                delay(1500)
                while (KeepAlive.held()) { nm.notify(4, note()); delay(1000) }
                looping = false
                stopForeground(STOP_FOREGROUND_REMOVE); stopSelf()
            }
        }
        return START_NOT_STICKY
    }

    override fun onTimeout(startId: Int, fgsType: Int) {
        looping = false
        loopJob?.cancel()
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf(startId)
    }

    override fun onDestroy() { scope.coroutineContext[kotlinx.coroutines.Job]?.cancel(); super.onDestroy() }
}

/** Sends one file from the phone into a cluster folder, in 8 MB pieces, followed on screen and in the notification. */
suspend fun uploadUri(ctx: Context, uri: Uri, folder: String) = withContext(Dispatchers.IO) {
    val c = AppState.conn ?: return@withContext
    var name = "upload"; var size = -1L
    ctx.contentResolver.query(uri, null, null, null, null)?.use { cur ->
        if (cur.moveToFirst()) { name = cur.getString(cur.getColumnIndexOrThrow(OpenableColumns.DISPLAY_NAME)); size = cur.getLong(cur.getColumnIndexOrThrow(OpenableColumns.SIZE)) }
    }
    val loc = folder.trimEnd('/') + "/" + name
    val u = Up(System.nanoTime(), name, maxOf(size, 0), folder)
    withContext(Dispatchers.Main) { Uploads.list.add(u); KeepAlive.hold(ctx) }
    var status = "running"
    var error = ""
    var rate = 0.0
    var off = 0L
    try {
        ctx.contentResolver.openInputStream(uri)?.use { inp ->
            val buf = ByteArray(8 shl 20)
            while (true) {
                if (u.cancel) { status = "cancelled"; break }
                val t0 = System.currentTimeMillis()
                val n = inp.readNBytesCompat(buf)
                if (n <= 0 && off > 0) break
                val body = buf.copyOf(maxOf(n, 0)).toRequestBody("application/octet-stream".toMediaType())
                c.rawPut("/api/fs/write?loc=${enc(loc)}&off=$off", body).use { r -> if (!r.isSuccessful) throw ApiError(r.code, "Upload failed: " + (r.body?.string() ?: "")) }
                off += n
                val inst = n * 1000.0 / maxOf(1, System.currentTimeMillis() - t0)
                rate = if (rate <= 0) inst else rate * 0.6 + inst * 0.4
                val dNow = off; val rNow = rate
                withContext(Dispatchers.Main) { u.done = dNow; u.rate = rNow }
                if (n < buf.size) break
            }
        }
        if (status == "running") status = "done"
    } catch (e: kotlinx.coroutines.CancellationException) {
        status = "cancelled"
        throw e
    } catch (e: Exception) {
        status = "failed"; error = e.message ?: ""
    } finally {
        val endedAt = System.currentTimeMillis()
        KeepAlive.release()
        withContext(kotlinx.coroutines.NonCancellable + Dispatchers.Main) {
            u.done = off; u.status = status; u.error = error; u.ended = endedAt; u.rate = 0.0
        }
    }
    withContext(Dispatchers.Main) {
        AppState.toast(when (u.status) {
            "done" -> "Uploaded $name · ${bytes(u.done)} in ${tookText(u.ended - u.started)}"
            "cancelled" -> "Stopped sending $name"
            else -> "$name was not sent: ${u.error}"
        })
    }
}

/**
 * 0.7.5: while anything moves, a line under the title bar says what and how fast: downloads to
 * this phone, files it sends, and copies between the cluster's devices. Tap for Transfers.
 */
@Composable
fun TransferStrip() {
    val dls = Downloads.list.filter { it.active }
    val ups = Uploads.active()
    val jobs = Activity.data.a("active").objs()
    if (dls.isEmpty() && ups.isEmpty() && jobs.isEmpty() && PhoneBackup.progress.isEmpty()) return
    val parts = mutableListOf<String>()
    if (dls.isNotEmpty()) {
        val left = dls.filter { it.size > 0 }.sumOf { it.size - it.done }; val r = dls.sumOf { it.rate }
        parts += "↓ ${dls.size} to this phone" + listOf(rateText(r), leftText(left, r)).filter { it.isNotEmpty() }.joinToString(" · ", prefix = " · ").removeSuffix(" · ")
    }
    if (ups.isNotEmpty()) {
        val left = ups.sumOf { it.size - it.done }; val r = ups.sumOf { it.rate }
        parts += "↑ ${ups.size} from this phone" + listOf(rateText(r), leftText(left, r)).filter { it.isNotEmpty() }.joinToString(" · ", prefix = " · ").removeSuffix(" · ")
    }
    if (jobs.isNotEmpty()) {
        val r = jobs.sumOf { it.d("speed") }; val left = jobs.sumOf { maxOf(0.0, it.d("total") - it.d("done")) }.toLong()
        parts += "⇄ ${jobs.size} ${if (jobs.size == 1) "copy" else "copies"} in the cluster" + listOf(rateText(r), leftText(left, r)).filter { it.isNotEmpty() }.joinToString(" · ", prefix = " · ").removeSuffix(" · ")
    }
    if (PhoneBackup.progress.isNotEmpty()) parts += "Backup: " + PhoneBackup.progress
    Row(Modifier.fillMaxWidth().padding(top = 4.dp).clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.primary.copy(alpha = 0.08f))
        .border(1.dp, MaterialTheme.colorScheme.primary.copy(alpha = 0.35f), RoundedCornerShape(12.dp)).clickable { AppState.go("transfers") }
        .padding(horizontal = 10.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
        Icon(Icons.AutoMirrored.Outlined.CompareArrows, null, Modifier.size(18.dp), tint = MaterialTheme.colorScheme.primary)
        Column(Modifier.padding(start = 8.dp)) { parts.forEach { Text(it, fontSize = 12.sp, fontWeight = FontWeight.Medium, maxLines = 1) } }
    }
}
