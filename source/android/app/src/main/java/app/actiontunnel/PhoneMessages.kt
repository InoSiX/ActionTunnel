package app.actiontunnel

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONObject

private const val CONVERSATIONS = 50
private const val MESSAGES = 100

/**
 * The messages of a phone backup, a page at a time: conversations 50 to a page, a
 * conversation's messages 100 to a page, newest first. The list's page and place are kept
 * while a conversation is open, so going back lands where it was opened from.
 */
@Composable
fun PhoneMessages(dst: String, ver: Int, thread: JSONObject?, onThread: (JSONObject) -> Unit) {
    var list by remember { mutableStateOf<List<JSONObject>?>(null) }
    var total by remember { mutableIntStateOf(0) }
    var page by remember { mutableIntStateOf(0) }
    var q by remember { mutableStateOf("") }
    var file by remember { mutableStateOf("") }
    var shown by remember { mutableStateOf("") }
    var snaps by remember { mutableStateOf(listOf<JSONObject>()) }
    var err by remember { mutableStateOf("") }
    var pickSnap by remember { mutableStateOf(false) }
    val listAt = remember { LazyListState() }
    suspend fun items(extra: String): JSONObject = AppState.api("GET", "/api/phonebackup/items?loc=${enc(dst)}&kind=sms" +
        (if (file.isNotEmpty()) "&file=${enc(file)}" else "") + extra)

    LaunchedEffect(file, q, page, ver) {
        list = null; err = ""
        try {
            val r = items("&n=$CONVERSATIONS&off=${page * CONVERSATIONS}" + if (q.isNotBlank()) "&q=${enc(q)}" else "")
            total = r.optInt("total"); snaps = r.a("snapshots").objs(); shown = r.s("file"); list = r.a("items").objs()
            listAt.scrollToItem(0)
        } catch (e: kotlinx.coroutines.CancellationException) { throw e } catch (e: Exception) { err = e.message ?: ""; list = emptyList() }
    }

    // the open conversation; page 0 is its newest messages (the server counts from the oldest)
    val tk = thread?.s("address") ?: ""
    var tpage by remember(tk) { mutableIntStateOf(0) }
    var count by remember(tk, file) { mutableIntStateOf(thread?.optInt("count") ?: 0) }
    var msgs by remember(tk) { mutableStateOf<List<JSONObject>?>(null) }
    var fromTop by remember(tk) { mutableStateOf(false) }
    val msgAt = remember(tk) { LazyListState() }
    LaunchedEffect(tk, tpage, count, file, ver) {
        if (tk.isEmpty()) return@LaunchedEffect
        msgs = null; err = ""
        try {
            val end = maxOf(0, count - tpage * MESSAGES); val off = maxOf(0, end - MESSAGES)
            val r = items("&thread=${enc(tk)}&off=$off&n=${if (end > off) end - off else MESSAGES}")
            snaps = r.a("snapshots").objs(); shown = r.s("file")
            if (r.optInt("total") != count) { tpage = 0; count = r.optInt("total") } // another copy: ask again
            else {
                val l = r.a("items").objs(); msgs = l
                if (l.isNotEmpty()) msgAt.scrollToItem(if (fromTop) 0 else l.size - 1)
            }
        } catch (e: kotlinx.coroutines.CancellationException) { throw e } catch (e: Exception) { err = e.message ?: ""; msgs = emptyList() }
    }

    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (thread == null) OutlinedTextField(q, { q = it; page = 0 }, Modifier.fillMaxWidth(), singleLine = true, placeholder = { Text("Search") })
        if (shown.isNotEmpty()) Row(verticalAlignment = Alignment.CenterVertically) {
            Text("From $shown", fontSize = 12.sp, color = muted(), modifier = Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (snaps.size > 1) TextButton({ pickSnap = true }) { Text("Older copies (${snaps.size - 1})", fontSize = 12.sp) }
        }
        if (err.isNotEmpty()) Banner(err, crit())
        val l = if (thread == null) list else msgs
        when {
            l == null -> Text("Loading…", color = muted())
            l.isEmpty() -> Empty(if (snaps.isEmpty()) "Not in this backup. Turn it on under What to back up on the phone." else "Nothing here.")
            thread == null -> LazyColumn(Modifier.weight(1f).fillMaxWidth(), listAt) {
                items(l.size) { i -> Row(Modifier.fillMaxWidth().tableRow(i)) { Conversation(l[i], onThread) } }
            }
            else -> LazyColumn(Modifier.weight(1f).fillMaxWidth(), msgAt, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                items(l.size) { i -> Bubble(l[i]) }
            }
        }
        if (l != null && thread == null) {
            val from = page * CONVERSATIONS
            Pager("‹ Previous", page > 0, { page-- }, "${from + 1}–${from + l.size} of $total", "Next ›", from + l.size < total) { page++ }
        } else if (l != null) {
            val end = count - tpage * MESSAGES
            Pager("‹ Older", end - l.size > 0, { fromTop = false; tpage++ }, "${end - l.size + 1}–$end of $count", "Newer ›", tpage > 0) { fromTop = true; tpage-- }
        }
    }
    if (pickSnap) AppDialog({ pickSnap = false }, title = { Text("Copy to show") }, text = {
        Column(Modifier.verticalScroll(rememberScrollState())) {
            snaps.forEach { s -> CheckRow(s.s("name"), s.s("name") == shown) { file = s.s("name"); page = 0; pickSnap = false } }
        }
    }, confirmButton = { TextButton({ pickSnap = false }) { Text("Close") } })
}

/** The two page buttons under a list; nothing when it all fits on one page. */
@Composable
private fun Pager(left: String, hasLeft: Boolean, onLeft: () -> Unit, label: String, right: String, hasRight: Boolean, onRight: () -> Unit) {
    if (!hasLeft && !hasRight) return
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        TextButton(onLeft, enabled = hasLeft) { Text(left, fontSize = 13.sp) }
        Text(label, fontSize = 12.sp, color = muted(), modifier = Modifier.weight(1f), textAlign = androidx.compose.ui.text.style.TextAlign.Center)
        TextButton(onRight, enabled = hasRight) { Text(right, fontSize = 13.sp) }
    }
}

@Composable
private fun Conversation(e: JSONObject, onThread: (JSONObject) -> Unit) {
    Row(Modifier.fillMaxWidth().clickable { onThread(e) }.padding(vertical = 8.dp, horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(e.s("name").ifEmpty { e.s("address") }, fontWeight = FontWeight.SemiBold, fontSize = 15.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text((if (e.b("out")) "You: " else "") + e.s("last"), fontSize = 13.sp, color = muted(), maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        Column(horizontalAlignment = Alignment.End) { Text(ago(e.l("date")), fontSize = 11.sp, color = muted()); Text("${e.optInt("count")}", fontSize = 11.sp, color = muted()) }
    }
}

/** One message in a rounded box: theirs on the left, yours on the right. */
@Composable
private fun Bubble(e: JSONObject) {
    val out = e.b("out")
    val shape = RoundedCornerShape(14.dp)
    val tint = if (out) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface
    Row(Modifier.fillMaxWidth(), horizontalArrangement = if (out) Arrangement.End else Arrangement.Start) {
        Column(Modifier.widthIn(max = 300.dp).clip(shape).background(tint.copy(alpha = if (out) 0.20f else 0.08f))
            .border(1.dp, tint.copy(alpha = if (out) 0.55f else 0.25f), shape).padding(horizontal = 12.dp, vertical = 8.dp)) {
            if (e.s("body").isNotEmpty()) Text(e.s("body"), fontSize = 14.sp)
            e.a("media").strs().forEach { Text("[$it]", fontSize = 12.sp, color = muted()) }
            Text(whenStr(e.l("date")), fontSize = 10.sp, color = muted())
        }
    }
}
