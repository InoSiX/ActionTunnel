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
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.Surface
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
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

    var adding by remember { mutableStateOf(false) }
    var text by remember { mutableStateOf("") }
    var end by remember { mutableStateOf("") }
    var endWas by remember { mutableStateOf("") }
    fun close() { adding = false; edit = null; err = "" }
    fun save() {
        val m = edit
        if (m == null) { post("op" to "add", "t" to t0, "note" to text); close(); return }
        val v = if (end.isBlank()) 0.0 else secs(end)
        if (end == endWas) post("op" to "edit", "id" to m.s("id"), "note" to text)
        else if (v == null) { err = "Type the end as minutes:seconds, such as 1:25"; return }
        else post("op" to "edit", "id" to m.s("id"), "note" to text, "end" to v) { if (v > 0) kept(m.s("id"), it) }
        close()
    }

    // wider than an ordinary dialog and tight in height, for a phone held sideways
    Dialog(onDismissRequest = { if (adding || edit != null) close() else onDismiss() }, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        val shape = RoundedCornerShape(20.dp)
        Surface(Modifier.padding(12.dp).widthIn(max = 760.dp).fillMaxWidth()
            .border(1.5.dp, MaterialTheme.colorScheme.primary.copy(alpha = if (Theme.dark) 0.55f else 0.45f), shape),
            shape = shape, color = MaterialTheme.colorScheme.surface) {
            BoxWithConstraints {
                val wide = maxWidth >= 480.dp
                Column(Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) {
                    val writing = adding || edit != null
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(edit?.let { "Bookmark at ${Rooms.fmt(it.d("t"))}" } ?: if (adding) "New bookmark at ${Rooms.fmt(t0)}" else "Bookmarks",
                            fontSize = 15.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
                        if (!writing) Button({ adding = true; text = ""; err = "" }) { Text("Add at ${Rooms.fmt(t0)}", fontSize = 12.sp) }
                        IconButton({ if (writing) close() else onDismiss() }) { Icon(Icons.Outlined.Close, if (writing) "Cancel" else "Close", Modifier.size(20.dp)) }
                    }
                    if (err.isNotEmpty()) Text(err, color = crit(), fontSize = 12.sp)
                    if (writing) {
                        // the note is typed only here; scrolls when the keyboard leaves little room
                        Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            val small = LocalTextStyle.current.copy(fontSize = 13.sp)
                            OutlinedTextField(text, { text = it }, Modifier.fillMaxWidth(), textStyle = small, placeholder = { Text("A note (optional)", fontSize = 13.sp) }, maxLines = 3)
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                if (edit != null) OutlinedTextField(end, { end = it }, Modifier.weight(1f), textStyle = small, placeholder = { Text("End, e.g. 1:25 (optional)", fontSize = 13.sp) }, singleLine = true)
                                else Spacer(Modifier.weight(1f))
                                Button(::save) { Text("Save", fontSize = 12.sp) }
                            }
                        }
                    } else {
                        val l = bm.marks
                        Box(Modifier.weight(1f, fill = false).heightIn(max = 360.dp)) {
                            when {
                                l == null -> CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                                l.isEmpty() -> Text("No bookmarks yet.", fontSize = 12.sp, color = muted(), modifier = Modifier.padding(vertical = 8.dp))
                                else -> LazyColumn {
                                    items(l.sortedBy { it.d("t") }, key = { it.s("id") }) { m ->
                                        val loop = m.d("end") > m.d("t")
                                        val time: @Composable () -> Unit = {
                                            TextButton({ if (canMove) { bm.from(m); onGo(m.d("t")); onDismiss() } else refused() }, if (wide) Modifier.width(132.dp) else Modifier) {
                                                Text(Rooms.fmt(m.d("t")) + if (loop) " – " + Rooms.fmt(m.d("end")) else "", fontSize = 12.sp, maxLines = 1)
                                            }
                                        }
                                        val words: @Composable (Modifier) -> Unit = { mod ->
                                            // a long note scrolls in its own space
                                            Box(mod.heightIn(max = 36.dp).verticalScroll(rememberScrollState())) {
                                                Text(m.s("note").ifEmpty { "No note" }, fontSize = 12.sp, lineHeight = 16.sp, color = if (m.s("note").isEmpty()) muted() else MaterialTheme.colorScheme.onSurface)
                                            }
                                        }
                                        val looping: @Composable () -> Unit = {
                                            if (loop) Row(verticalAlignment = Alignment.CenterVertically) {
                                                Checkbox(m.s("id") in bm.loopOn, { bm.tick(m, it) }, enabled = canMove)
                                                Text("Loop", fontSize = 12.sp)
                                            } else TextButton({ post("op" to "edit", "id" to m.s("id"), "end" to now) { kept(m.s("id"), it) } }, enabled = now > m.d("t")) { Text("Set end", fontSize = 12.sp) }
                                        }
                                        val buttons: @Composable () -> Unit = {
                                            IconButton({ err = ""; edit = m; text = m.s("note"); endWas = if (m.d("end") > 0) Rooms.fmt(m.d("end")) else ""; end = endWas }) { Icon(Icons.Outlined.Edit, "Edit", Modifier.size(18.dp)) }
                                            IconButton({ post("op" to "del", "id" to m.s("id")) }) { Icon(Icons.Outlined.Delete, "Delete", Modifier.size(18.dp)) }
                                        }
                                        if (wide) Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                            time(); words(Modifier.weight(1f))
                                            Box(Modifier.width(88.dp), contentAlignment = Alignment.Center) { looping() }
                                            Row { buttons() }
                                        } else Column(Modifier.fillMaxWidth()) {
                                            Row(verticalAlignment = Alignment.CenterVertically) { time(); words(Modifier.weight(1f)) }
                                            Row(verticalAlignment = Alignment.CenterVertically) { looping(); Spacer(Modifier.weight(1f)); buttons() }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
