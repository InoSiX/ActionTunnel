package app.actiontunnel

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * The device this app talks to says what changed (GET /api/events), instead of the app asking
 * every few seconds. While [on] the screens' timers slow down to a rare safety net; an older
 * device has no such address and they keep their pace.
 */
object Live {
    var on by mutableStateOf(false)
        private set

    /** Listens while the caller runs (the app on screen). */
    suspend fun listen(ctx: android.content.Context) {
        try {
            while (currentCoroutineContext().isActive) {
                try { if (AppState.conn != null) once(ctx) }
                catch (e: kotlinx.coroutines.CancellationException) { throw e }
                catch (_: Exception) {}
                on = false
                delay(5_000)
            }
        } finally { on = false }
    }

    private suspend fun once(ctx: android.content.Context) = withContext(Dispatchers.IO) {
        val conn = AppState.conn ?: return@withContext
        val r = conn.rawGet("/api/events")
        // leaving the screen closes the stream, which ends the blocked read
        val closer = currentCoroutineContext().job.invokeOnCompletion { try { r.close() } catch (_: Exception) {} }
        val watch = launch {
            var was = AppState.conn
            while (isActive) { delay(1_000); if (AppState.conn !== was) { r.close(); break } }
        }
        try {
            if (!r.isSuccessful || r.header("Content-Type")?.startsWith("text/event-stream") != true) {
                if (r.code == 404) delay(10 * 60_000L) // an older version
                return@withContext
            }
            val src = r.body!!.source()
            src.timeout().timeout(90, java.util.concurrent.TimeUnit.SECONDS) // it speaks every minute
            while (isActive) {
                val line = src.readUtf8Line() ?: break
                if (!line.startsWith("data:")) continue
                on = true
                val changed = org.json.JSONObject(line.substringAfter(":")).optJSONArray("changed")?.strs() ?: continue
                launch(Dispatchers.Main) {
                    try {
                        if ("site" in changed) AppState.refresh()
                        if ("notes" in changed) Notes.poll()
                        if ("activity" in changed) Activity.poll()
                        if ("prompts" in changed) PowerPrompts.fetch()
                    } catch (e: kotlinx.coroutines.CancellationException) { throw e } catch (_: Exception) {}
                }
            }
        } finally {
            watch.cancel()
            closer.dispose()
            r.close()
        }
    }
}
