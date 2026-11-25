package app.actiontunnel

import android.content.Context
import android.content.Intent
import android.os.Build
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import java.io.File
import java.io.PrintWriter
import java.io.StringWriter

/**
 * Keeps a record of every force close. The app writes the error and where it happened to
 * its own storage just before Android closes it. The next time it opens, it offers to show
 * the record, share it or send it to the site. The last 20 records are kept.
 */
object CrashLog {
    private lateinit var dir: File
    /** the newest record not seen yet, shown once after the restart */
    var pending by mutableStateOf<File?>(null)

    fun install(c: Context) {
        dir = File(c.filesDir, "crashes").apply { mkdirs() }
        pending = dir.listFiles()?.filter { it.name.endsWith(".new") }?.maxByOrNull { it.lastModified() }
        val prev = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { t, e ->
            try { write(t, e) } catch (_: Throwable) {}
            prev?.uncaughtException(t, e)
        }
    }

    private fun write(t: Thread, e: Throwable) {
        val sw = StringWriter()
        e.printStackTrace(PrintWriter(sw))
        val text = buildString {
            appendLine("Action Tunnel $BuildConfigVersion closed unexpectedly")
            appendLine("When: ${java.text.SimpleDateFormat("yyyy-MM-dd HH:mm:ss Z", java.util.Locale.US).format(java.util.Date())}")
            appendLine("Phone: ${Build.MANUFACTURER} ${Build.MODEL}, Android ${Build.VERSION.RELEASE} (API ${Build.VERSION.SDK_INT})")
            appendLine("Thread: ${t.name}")
            runCatching { appendLine("Screen: ${AppState.screen} › ${AppState.tab}${if (AppState.sub.isNotEmpty()) " › " + AppState.sub else ""}") }
            appendLine()
            append(sw.toString())
        }
        File(dir, "crash-${System.currentTimeMillis()}.txt.new").writeText(text)
        dir.listFiles()?.sortedByDescending { it.lastModified() }?.drop(20)?.forEach { it.delete() }
    }

    fun list(): List<File> = if (::dir.isInitialized) dir.listFiles()?.sortedByDescending { it.lastModified() } ?: emptyList() else emptyList()

    /** Marks the record seen (it stays in the list). */
    fun seen(f: File) {
        if (f.name.endsWith(".new")) f.renameTo(File(f.parentFile, f.name.removeSuffix(".new")))
        pending = null
    }

    fun clear() { list().forEach { it.delete() }; pending = null }

    fun share(c: Context, f: File) {
        val i = Intent(Intent.ACTION_SEND).setType("text/plain")
            .putExtra(Intent.EXTRA_SUBJECT, "Action Tunnel crash report")
            .putExtra(Intent.EXTRA_TEXT, f.readText())
        c.startActivity(Intent.createChooser(i, "Share the crash report").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
    }

    /** Sends the report to the device the app is connected to; it shows in that device's log. */
    suspend fun send(f: File) {
        AppState.api("POST", "/api/client/crash", jobj("app" to "android", "version" to BuildConfigVersion, "report" to f.readText().take(60_000)))
        AppState.toast("Sent to ${AppState.nodeName(AppState.conn?.nodeId ?: "")}")
    }
}

/** Shown once after a force close. */
@Composable
fun CrashDialog(f: File, onDone: () -> Unit) {
    val ctx = androidx.compose.ui.platform.LocalContext.current
    AppDialog(onDismissRequest = onDone, title = { Text("Action Tunnel closed unexpectedly") }, text = {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("Sorry about that. Here's what happened. Sending it to your cluster helps us fix it.", fontSize = 14.sp)
            SelectionContainer {
                Text(f.readText(), fontFamily = FontFamily.Monospace, fontSize = 10.sp, lineHeight = 13.sp,
                    modifier = Modifier.heightIn(max = 260.dp).verticalScroll(rememberScrollState()))
            }
        }
    }, confirmButton = {
        Button({ AppState.scope.launchSafe { CrashLog.send(f) }; onDone() }) { Text("Send to cluster") }
    }, dismissButton = {
        Column {
            TextButton({ CrashLog.share(ctx, f); onDone() }) { Text("Share") }
            TextButton(onDone) { Text("Not now") }
        }
    })
}
