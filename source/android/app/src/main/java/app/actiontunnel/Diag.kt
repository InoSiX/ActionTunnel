package app.actiontunnel

// Diagnostics (1.0.7): what went wrong while the app ran (failed requests, players that gave up,
// voice errors, messages shown), to copy or save as a .txt. As web/diag.js does for the pages.

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

object Diag {
    private val lines = ArrayDeque<String>()
    private val secrets = listOf(
        Regex("""(https?://[^\s"'<>?#]+)[?#][^\s"'<>)]*""") to "$1?…",
        Regex("""(/api/[^\s"'<>?#]*)\?[^\s"'<>)]*""") to "$1?…",
        Regex("""\b[A-Fa-f0-9]{24,}\b""") to "…",
        Regex("""(?i)\b(token|sid|ticket|password|key)=[^&\s"']+""") to "$1=…",
    )

    private fun clean(s: String) = secrets.fold(s) { t, (re, to) -> re.replace(t, to) }.take(600)

    @Synchronized
    fun log(kind: String, msg: String) {
        val time = java.text.SimpleDateFormat("HH:mm:ss.SSS", java.util.Locale.US).format(java.util.Date())
        lines.addLast("$time [$kind] ${clean(msg)}")
        while (lines.size > 400) lines.removeFirst()
    }

    /** Why the app showed the sign-in screen. Kept across restarts, and told to the cluster at the next password sign-in. */
    fun signOut(why: String) {
        log("signout", why)
        val line = java.text.SimpleDateFormat("yyyy-MM-dd HH:mm:ss", java.util.Locale.US).format(java.util.Date()) + " " + clean(why)
        Store.putStr("signouts", (Store.str("signouts").lines().filter { it.isNotEmpty() } + line).takeLast(20).joinToString("\n"))
        // header values are plain ASCII
        Store.putStr("signout.unsent", line.map { if (it in ' '..'~') it else '?' }.joinToString(""))
    }

    @Synchronized
    fun section(): String = "\n=== Sign-outs ===\n" + Store.str("signouts").ifEmpty { "(none recorded)" } +
        "\n\n=== What the app recorded ===\n" +
        (if (lines.isEmpty()) "(no errors recorded)" else lines.joinToString("\n")) + "\n"

    fun report(ctx: Context, activity: String, extra: String = ""): String = buildString {
        appendLine("Action Tunnel Diagnostics Report")
        appendLine("Generated: ${java.util.Date()}")
        appendLine("Activity: $activity")
        appendLine("Interface: Action Tunnel Android App")
        val pkg = try { ctx.packageManager.getPackageInfo(ctx.packageName, 0).versionName ?: "unknown" } catch (_: Exception) { "unknown" }
        appendLine("App Version: $pkg")
        appendLine("Android: ${Build.VERSION.RELEASE} (SDK ${Build.VERSION.SDK_INT})")
        appendLine("Device: ${Build.MANUFACTURER} ${Build.MODEL}")
        appendLine("Voice: ${NativeVoice.status}${if (NativeVoice.err.isNotEmpty()) " (${clean(NativeVoice.err)})" else ""}")
        if (extra.isNotEmpty()) appendLine(clean(extra))
        append(section())
    }
}

/** The report, to read, copy, or save as a .txt wherever the phone keeps files. */
@Composable
fun DiagDialog(activity: String, extra: String = "", onDismiss: () -> Unit) {
    val ctx = LocalContext.current
    val text = remember { Diag.report(ctx, activity, extra) }
    var note by remember { mutableStateOf("") }
    val save = rememberLauncherForActivityResult(ActivityResultContracts.CreateDocument("text/plain")) { uri ->
        if (uri != null) note = try {
            ctx.contentResolver.openOutputStream(uri)!!.use { it.write(text.toByteArray()) }
            "Saved"
        } catch (e: Exception) { "Save failed: ${e.message}" }
    }
    AppDialog(onDismissRequest = onDismiss, title = { Text("Diagnostics") },
        text = {
            Column(Modifier.heightIn(max = 380.dp).verticalScroll(rememberScrollState())) {
                if (note.isNotEmpty()) Text(note, fontSize = 13.sp)
                SelectionContainer { Text(text, fontSize = 11.sp, fontFamily = FontFamily.Monospace) }
            }
        },
        confirmButton = {
            Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                TextButton({
                    (ctx.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager).setPrimaryClip(ClipData.newPlainText("Action Tunnel Diagnostics", text))
                    note = "Copied"
                }) { Text("Copy") }
                TextButton({ save.launch("actiontunnel-diagnostics-${java.text.SimpleDateFormat("yyyy-MM-dd-HHmm", java.util.Locale.US).format(java.util.Date())}.txt") }) { Text("Save as .txt") }
            }
        },
        dismissButton = { TextButton(onDismiss) { Text("Close") } })
}
