package app.actiontunnel

import android.content.Context
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.SystemUpdate
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONObject
import java.io.File
import kotlinx.coroutines.delay

/** One update in progress: this app ([key] "") or another device (its id). */
class UpdateJob(val key: String, val title: String) {
    var line by mutableStateOf("")
    /** Download progress 0..1, or -1 while there is no figure to show. */
    var progress by mutableStateOf(-1f)
    var busy by mutableStateOf(true)
    var failed by mutableStateOf(false)
    var file by mutableStateOf<File?>(null)
}

/**
 * Updates started from a dialog run here, not in it: the dialog goes away, the app stays
 * usable, and [UpdateDockBar] shows how far each one is. Hiding a row does not stop its
 * update; the result then comes as a short message.
 */
object UpdateJobs {
    val jobs = mutableStateListOf<UpdateJob>()
    private val running = HashMap<String, UpdateJob>()

    /** The job for [key], shown again if it was hidden; null when it is already running. */
    private fun start(key: String, title: String): UpdateJob? {
        running[key]?.let { if (it !in jobs) jobs += it; return null }
        jobs.removeAll { it.key == key }
        return UpdateJob(key, title).also { jobs += it; running[key] = it }
    }

    private fun end(j: UpdateJob, text: String, failed: Boolean) {
        running.remove(j.key)
        j.busy = false; j.failed = failed; j.progress = -1f; j.line = text
        if (j !in jobs) AppState.toast(text)
    }

    /** Downloads this app's update and hands it to Android to install. */
    fun app(context: Context, pkg: JSONObject?) {
        val ctx = context.applicationContext
        val j = start("", "Updating this app") ?: return
        j.line = "Checking the signed release"
        AppState.scope.launchSafe {
            try {
                val p = pkg ?: AppUpdate.check().a("packages").objs().find { it.s("key") == "pkg-android" }
                    ?: throw ApiError(0, "The release has no Android app.")
                j.line = "Downloading…"; j.progress = 0f
                val f = AppUpdate.download(ctx, p) { j.progress = it; j.line = "Downloading ${(it * 100).toInt()}%" }
                j.file = f
                end(j, "Ready. Confirm the update when Android asks.", false)
                AppUpdate.install(ctx, f)
            } catch (e: Exception) { end(j, e.message ?: "The update failed", true) }
        }
    }

    /** Android refused or could not install the downloaded app update. */
    fun appFailed(text: String) {
        val j = jobs.find { it.key == "" }
        if (j != null) { j.failed = true; j.line = text }
        AppState.toast(text)
    }

    /** Tells a device to install the update, then follows it through its restart. */
    fun device(id: String, name: String, from: String, latest: String) {
        val j = start(id, "Updating $name") ?: return
        j.line = "Downloading and checking the signed release"
        AppState.scope.launchSafe {
            var target = latest
            val r = try { AppState.api("POST", "/api/update/apply", JSONObject(), id) }
            catch (e: Exception) { end(j, e.message ?: "The update of $name failed", true); return@launchSafe }
            target = r.s("version", target)
            // the other Cluster Master may be installing first; this one then carries on by itself
            val waiting = r.s("waiting")
            j.line = waiting.ifEmpty { "Installing $target. $name restarts by itself." }
            val until = System.currentTimeMillis() + if (waiting.isEmpty()) 600_000L else 2_700_000L
            while (System.currentTimeMillis() < until) {
                delay(5000)
                try {
                    AppState.refresh()
                    val x = AppState.nodeObj(id)
                    if (x != null && x.s("updating").isEmpty() && x.b("online") && x.s("version") != from) {
                        end(j, "$name now runs ${x.s("version")}", false)
                        return@launchSafe
                    }
                    val u = AppState.api("GET", "/api/update/check", node = id)
                    val last = u.optJSONObject("last")
                    if (u.s("installing").isEmpty() && u.s("waiting").isEmpty() && last?.s("result") == "failed" && last.s("to") == target) {
                        end(j, "The update did not take. ${last.s("message")}", true)
                        return@launchSafe
                    }
                    j.line = u.s("waiting").ifEmpty { "Installing $target. $name restarts by itself." }
                } catch (_: Exception) { j.line = "Waiting for $name to answer" }
            }
            end(j, "$name has not reported $target yet. It may still be installing; check it under Admin › Devices.", true)
        }
    }
}

/** The dock: one row per update, above the navigation like the voice and USB docks. */
@Composable
fun UpdateDockBar() {
    val ctx = LocalContext.current
    UpdateJobs.jobs.forEach { j ->
        Column(
            Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.surface)
                .border(1.dp, if (j.failed) crit() else MaterialTheme.colorScheme.outline)
                .padding(start = 12.dp, end = 4.dp, top = 4.dp, bottom = 4.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Icon(Icons.Outlined.SystemUpdate, null, Modifier.size(18.dp), tint = MaterialTheme.colorScheme.primary)
                Column(Modifier.weight(1f)) {
                    Text(j.title, fontWeight = FontWeight.SemiBold, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Text(j.line, fontSize = 11.sp, color = if (j.failed) crit() else muted(), maxLines = 3, overflow = TextOverflow.Ellipsis)
                }
                val f = j.file
                if (f != null && !j.busy) TextButton({
                    if (f.exists()) AppUpdate.install(ctx, f) else { UpdateJobs.jobs.remove(j); UpdateJobs.app(ctx, null) }
                }) { Text("Install") }
                IconButton({ UpdateJobs.jobs.remove(j) }, Modifier.size(34.dp)) { Icon(Icons.Outlined.Close, "Hide", Modifier.size(18.dp)) }
            }
            if (j.busy) {
                if (j.progress >= 0f) LinearProgressIndicator({ j.progress }, Modifier.fillMaxWidth().padding(end = 8.dp))
                else LinearProgressIndicator(Modifier.fillMaxWidth().padding(end = 8.dp))
            }
        }
    }
}
