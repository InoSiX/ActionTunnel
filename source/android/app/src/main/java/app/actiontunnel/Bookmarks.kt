package app.actiontunnel

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.launch
import org.json.JSONObject

/**
 * A video's bookmarks and the loops over them, for the Files player and the media rooms. A bookmark
 * with an end is a loop with a tick box; the ticked loops play one after the other, earliest first,
 * and start over after the last (the same rules as views-watch.js). Times are in seconds.
 */
class Bookmarks(private val pos: () -> Double, private val dur: () -> Double, private val seek: (Double) -> Unit) {
    var marks by mutableStateOf<List<JSONObject>?>(null)
    val loopOn = mutableStateListOf<String>()
    private var cur: JSONObject? = null
    private var last = -1.0
    private var jump = -1.0
    private var jumpUntil = 0L

    private fun loops() = marks.orEmpty().filter { it.d("end") > it.d("t") && it.s("id") in loopOn }
        .sortedWith(compareBy<JSONObject>({ it.d("t") }, { it.d("end") }, { it.s("id") }))

    fun reset() { marks = null; loopOn.clear(); cur = null }

    /** The bookmarks as the device gave them last. */
    fun take(list: List<JSONObject>) {
        marks = list
        loopOn.removeAll { id -> list.none { it.s("id") == id && it.d("end") > it.d("t") } }
        cur = cur?.let { c -> list.firstOrNull { it.s("id") == c.s("id") && it.d("end") > it.d("t") } }
        if (loopOn.isEmpty()) cur = null
    }

    /** Ticking the first box starts that loop; ticking another only puts it in the queue. */
    fun tick(m: JSONObject, on: Boolean) {
        val idle = loops().isEmpty() && cur == null
        if (!on) { loopOn.remove(m.s("id")); if (loopOn.isEmpty()) cur = null; return }
        loopOn.add(m.s("id"))
        if (!idle) return
        cur = m; last = -1.0
        val p = pos()
        if (p < m.d("t") || p >= m.d("end")) to(m)
    }

    /** Gone to a bookmark: a ticked one is the loop that plays now. */
    fun from(m: JSONObject) { if (m.s("id") in loopOn) cur = m; last = -1.0 }

    private fun to(m: JSONObject) {
        cur = m; last = -1.0; jump = m.d("t"); jumpUntil = android.os.SystemClock.elapsedRealtime() + 4000
        seek(m.d("t"))
    }

    /** Looks where the playback is (a few times a second, while it plays) and jumps at a loop's end. */
    fun look() {
        if (loopOn.isEmpty()) return
        val p = pos()
        if (jump >= 0) {
            if (kotlin.math.abs(p - jump) > 1.5 && android.os.SystemClock.elapsedRealtime() < jumpUntil) return
            jump = -1.0; last = p; return
        }
        val was = last; last = p
        if (was < 0 || p - was <= 0 || p - was > 3) return // only playing on counts, not a jump by hand
        val len = dur()
        fun stop(m: JSONObject) = if (len > 0) minOf(m.d("end"), len - 0.3) else m.d("end")
        fun passed(m: JSONObject) = was < stop(m) && p >= stop(m)
        val all = loops()
        val c = cur
        // inside the loop being played only its own end counts; elsewhere the end of any ticked loop
        val done = (if (c != null && p >= c.d("t") - 0.5 && was < stop(c)) c.takeIf { passed(it) } else all.firstOrNull { passed(it) }) ?: return
        val next = all.firstOrNull { it.d("t") > done.d("t") || (it.d("t") == done.d("t") && (it.d("end") > done.d("end") || (it.d("end") == done.d("end") && it.s("id") > done.s("id")))) }
            ?: all.firstOrNull() ?: return
        to(next)
    }
}

/** "1:02:03", "2:05" or "95" in seconds; null when it is none of these. */
private fun secs(t: String): Double? = if (!Regex("\\s*(\\d+:){0,2}\\d+(\\.\\d+)?\\s*").matches(t)) null
    else t.trim().split(":").fold(0.0) { n, x -> n * 60 + x.toDouble() }

/** Bookmarks: a time and a note, kept next to the video, so everyone who can open it sees the same ones. */
@Composable
fun BookmarksDialog(loc: String, bm: Bookmarks, now: Double, canMove: Boolean, onGo: (Double) -> Unit, refused: () -> Unit = {}, onDismiss: () -> Unit) {
    var err by remember { mutableStateOf("") }
    var note by remember { mutableStateOf("") }
    var edit by remember { mutableStateOf<JSONObject?>(null) }
    val t0 = remember { now }
    fun post(vararg body: Pair<String, Any?>, done: (List<JSONObject>) -> Unit = {}) {
        AppState.scope.launch {
            try {
                val got = AppState.api("POST", "/api/watch/marks", jobj("loc" to loc, *body)).a("marks").objs()
                err = ""; bm.take(got); done(got)
            } catch (e: Exception) { err = e.message ?: "It did not work" }
        }
    }
    // a device on an older version saves the bookmark but drops the end
    fun kept(id: String, got: List<JSONObject>) {
        if (got.none { it.s("id") == id && it.d("end") > 0 }) err = "The device that has this video needs an update to keep loop ends"
    }
    LaunchedEffect(loc) { try { bm.take(AppState.api("GET", "/api/watch/marks?loc=" + enc(loc)).a("marks").objs()) } catch (e: Exception) { err = e.message ?: ""; bm.take(emptyList()) } }

    edit?.let { m ->
        val was = remember(m) { if (m.d("end") > 0) Rooms.fmt(m.d("end")) else "" }
        var text by remember(m) { mutableStateOf(m.s("note")) }
        var end by remember(m) { mutableStateOf(was) }
        AppDialog(onDismissRequest = { edit = null }, title = { Text("Edit the bookmark at ${Rooms.fmt(m.d("t"))}") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(text, { text = it }, Modifier.fillMaxWidth(), label = { Text("Note") }, minLines = 3, maxLines = 5)
                    OutlinedTextField(end, { end = it }, Modifier.fillMaxWidth(), label = { Text("End, e.g. 1:25 (optional)") }, singleLine = true)
                    if (err.isNotEmpty()) Text(err, color = crit(), fontSize = 13.sp)
                }
            },
            confirmButton = {
                TextButton({
                    val v = if (end.isBlank()) 0.0 else secs(end)
                    if (end == was) { post("op" to "edit", "id" to m.s("id"), "note" to text); edit = null }
                    else if (v == null) err = "Type the end as minutes:seconds, such as 1:25"
                    else { post("op" to "edit", "id" to m.s("id"), "note" to text, "end" to v) { if (v > 0) kept(m.s("id"), it) }; edit = null }
                }) { Text("Save") }
            },
            dismissButton = { TextButton({ edit = null }) { Text("Cancel") } })
        return
    }

    AppDialog(onDismissRequest = onDismiss, title = { Text("Bookmarks") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                // 0.8.2: the note across the dialog, room for a few lines, and Add under it
                OutlinedTextField(note, { note = it }, Modifier.fillMaxWidth().heightIn(min = 96.dp), placeholder = { Text("A note (optional)") }, minLines = 3, maxLines = 5)
                Button({ post("op" to "add", "t" to t0, "note" to note) { note = "" } }, Modifier.fillMaxWidth()) { Text("Add at ${Rooms.fmt(t0)}") }
                if (err.isNotEmpty()) Text(err, color = crit(), fontSize = 13.sp)
                val l = bm.marks
                Box(Modifier.heightIn(max = 300.dp)) {
                    when {
                        l == null -> CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                        l.isEmpty() -> Text("No bookmarks yet.", fontSize = 13.sp, color = muted())
                        else -> LazyColumn(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            items(l.sortedBy { it.d("t") }, key = { it.s("id") }) { m ->
                                val loop = m.d("end") > m.d("t")
                                Column(Modifier.fillMaxWidth()) {
                                    Row(verticalAlignment = Alignment.CenterVertically) {
                                        TextButton({ if (canMove) { bm.from(m); onGo(m.d("t")); onDismiss() } else refused() }) { Text(Rooms.fmt(m.d("t")) + if (loop) " – " + Rooms.fmt(m.d("end")) else "") }
                                        // a long note scrolls in its own space
                                        Box(Modifier.weight(1f).heightIn(max = 44.dp).verticalScroll(rememberScrollState())) {
                                            Text(m.s("note").ifEmpty { "No note" }, fontSize = 14.sp, color = if (m.s("note").isEmpty()) muted() else MaterialTheme.colorScheme.onSurface)
                                        }
                                    }
                                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                                        if (loop) {
                                            Checkbox(m.s("id") in bm.loopOn, { bm.tick(m, it) }, enabled = canMove)
                                            Text("Loop", fontSize = 13.sp)
                                        } else TextButton({ post("op" to "edit", "id" to m.s("id"), "end" to now) { kept(m.s("id"), it) } }, enabled = now > m.d("t")) { Text("Set end") }
                                        Box(Modifier.weight(1f))
                                        IconButton({ err = ""; edit = m }) { Icon(Icons.Outlined.Edit, "Edit", Modifier.size(18.dp)) }
                                        IconButton({ post("op" to "del", "id" to m.s("id")) }) { Icon(Icons.Outlined.Delete, "Delete", Modifier.size(18.dp)) }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        },
        confirmButton = { TextButton(onDismiss) { Text("Close") } })
}
