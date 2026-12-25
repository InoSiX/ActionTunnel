package app.actiontunnel

// Activities on the phone (0.7.1): the cluster's chat and Website backup, as in the web
// and Windows apps (0.7.0 had them only there). Voice (Mumble) is in the web interface.

import android.content.ContentValues
import android.net.Uri
import android.os.Environment
import android.provider.MediaStore
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.border
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AttachFile
import androidx.compose.material.icons.outlined.Download
import androidx.compose.material.icons.outlined.InsertDriveFile
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONObject
import java.net.URLEncoder


@Composable
fun ActivitiesScreen() {
    var tab by remember { mutableStateOf("chat") }
    val canChat = AppState.allows("chat.use")
    val canMedia = AppState.canAny("files.read") && AppState.allows("watch.use")
    if (!canChat && !canMedia) { Text("Your account does not include chat or Watch Together.", Modifier.padding(16.dp), color = muted()); return }
    var diag by remember { mutableStateOf(false) }
    if (diag) DiagDialog("Activities: ${if (canMedia && (tab == "media" || !canChat)) "Watch Together" else "Chat"}") { diag = false }
    Column(Modifier.fillMaxSize()) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            if (canMedia && canChat) {
                FilterChip(tab == "chat", { tab = "chat" }, { Text("Chat") })
                FilterChip(tab == "media", { tab = "media" }, { Text("Watch Together") })
            }
            Spacer(Modifier.weight(1f))
            TextButton({ diag = true }) { Text("Diagnostics") }
        }
        when {
            canMedia && (tab == "media" || !canChat) -> Box(Modifier.weight(1f).fillMaxWidth()) { RoomsScreen() }
            else -> ChatScreen()
        }
    }
}

// ---------- Chat ----------

@OptIn(ExperimentalFoundationApi::class)
@Composable
fun ChatScreen() {
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    val master = relayHolderId()
    val msgs = remember { mutableStateListOf<JSONObject>() }
    var seq by remember { mutableStateOf(0L) }
    var cur by remember { mutableStateOf(Store.str("chatCur", "#general")) }
    var chans by remember { mutableStateOf(listOf<JSONObject>()) }
    var me by remember { mutableStateOf("") }
    var text by remember { mutableStateOf("") }
    var err by remember { mutableStateOf("") }
    var showJP by remember { mutableStateOf(Store.bool("chatJP", false)) } // joined/left lines: hidden unless asked for
    val list = rememberLazyListState()
    val pick = rememberLauncherForActivityResult(ActivityResultContracts.GetContent()) { uri: Uri? ->
        if (uri != null) scope.launch {
            try {
                val name = ctx.contentResolver.query(uri, null, null, null, null)?.use { c ->
                    val ni = c.getColumnIndex(android.provider.OpenableColumns.DISPLAY_NAME)
                    if (c.moveToFirst() && ni >= 0 && !c.isNull(ni)) c.getString(ni) else null
                } ?: "file"
                AppState.toast("Sending $name…")
                withContext(Dispatchers.IO) {
                    val len = try { ctx.contentResolver.openAssetFileDescriptor(uri, "r")?.use { it.length } ?: -1L } catch (_: Exception) { -1L }
                    val mt = "application/octet-stream".toMediaType()
                    val body = object : okhttp3.RequestBody() {
                        override fun contentType() = mt
                        override fun contentLength() = if (len >= 0) len else -1L
                        override fun writeTo(sink: okio.BufferedSink) {
                            val inp = ctx.contentResolver.openInputStream(uri) ?: throw java.io.IOException("Cannot read $name")
                            inp.use { src ->
                                val buf = ByteArray(64 shl 10)
                                while (true) {
                                    val n = src.read(buf)
                                    if (n < 0) break
                                    sink.write(buf, 0, n)
                                }
                            }
                        }
                    }
                    val c = AppState.conn ?: throw ApiError(0, "Not connected")
                    c.rawPost("/api/chat/file?chan=${enc(cur)}&name=${enc(name)}", body, master).use { r ->
                        if (!r.isSuccessful) throw ApiError(r.code, try { JSONObject(r.body?.string() ?: "{}").s("error", "Could not send it") } catch (_: Exception) { "Could not send it" })
                    }
                }
            } catch (e: OutOfMemoryError) { AppState.toast("That file is too large to send from the phone") } catch (e: Exception) { AppState.toast(e.message ?: "Could not send it") }
        }
    }
    LaunchedEffect(cur) {
        Store.putStr("chatCur", cur)
        var fails = 0
        while (true) {
            try {
                val r = AppState.api("GET", "/api/chat?since=$seq&wait=${if (seq > 0) 1 else 0}&chans=${enc(cur)}", null, master)
                val fresh0 = r.a("msgs").objs().filter { it.l("seq") > seq }
                // 0.7.7: a line deleted by the master goes from everyone's view
                val gone = fresh0.filter { it.s("kind") == "delete" }.mapNotNull { it.s("text").toLongOrNull() }.toSet()
                val fresh = fresh0.filter { it.s("kind") != "delete" && it.l("seq") !in gone }
                if (gone.isNotEmpty()) msgs.removeAll { it.l("seq") in gone }
                msgs.addAll(fresh); if (msgs.size > 2000) repeat(msgs.size - 2000) { msgs.removeAt(0) }
                seq = r.l("seq"); chans = r.a("channels").objs(); me = r.s("me"); err = ""; fails = 0
                if (fresh.isNotEmpty()) { val n = msgs.count { it.s("chan") == cur }; if (n > 0) list.animateScrollToItem(n - 1) }
            } catch (e: Exception) { err = e.message ?: ""; fails++; delay(minOf(15000L, 2000L * fails)) }
        }
    }
    val shown = msgs.filter { it.s("chan") == cur && (showJP || it.s("kind") !in listOf("join", "part")) }
    // 0.7.7: the master (or an account that manages users) deletes a message with a long press
    val canDelete = AppState.me.b("master") || AppState.can("users.manage", "*")
    var delMsg by remember { mutableStateOf<JSONObject?>(null) }
    delMsg?.let { d ->
        ConfirmDialog("Delete ${d.s("nick")}'s message for everyone?", d.s("text").take(140).ifEmpty { d.optJSONObject("file")?.s("name") ?: "" }, "Delete", danger = true, onDismiss = { delMsg = null }) {
            try { AppState.api("DELETE", "/api/chat?seq=${d.l("seq")}", null, master); msgs.removeAll { it.l("seq") == d.l("seq") } }
            catch (e: Exception) { AppState.toast(e.message ?: "") } finally { delMsg = null }
        }
    }
    Column(Modifier.fillMaxSize().padding(horizontal = 12.dp)) {
        Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
            (listOf(cur) + chans.map { it.s("name") }).distinct().forEach { c -> FilterChip(c == cur, { cur = c }, { Text(c) }) }
            Spacer(Modifier.width(8.dp))
            Text("Joins/leaves", fontSize = 12.sp, color = muted()); Switch(showJP, { showJP = it; Store.putBool("chatJP", it) })
        }
        if (err.isNotEmpty() && msgs.isEmpty()) Text(err, color = crit(), fontSize = 13.sp)
        // 0.7.5: the conversation sits in a frame, and every message in a box of its own
        LazyColumn(Modifier.weight(1f).fillMaxWidth().clip(RoundedCornerShape(14.dp)).border(1.dp, MaterialTheme.colorScheme.outline, RoundedCornerShape(14.dp))
            .background(MaterialTheme.colorScheme.background), state = list, verticalArrangement = Arrangement.spacedBy(6.dp), contentPadding = PaddingValues(8.dp)) {
            items(shown, key = { it.l("seq") }) { m ->
                val time = android.text.format.DateFormat.getTimeFormat(ctx).format(java.util.Date(m.l("t") * 1000))
                when (m.s("kind")) {
                    "join", "part", "topic" -> Text("$time · ${m.s("nick")} " + when (m.s("kind")) { "join" -> "joined"; "part" -> "left"; else -> "set the topic: ${m.s("text")}" }, fontSize = 12.sp, color = muted())
                    "file" -> {
                        val f = m.optJSONObject("file") ?: JSONObject()
                        Column {
                            Text("${m.s("nick")}  ·  $time", fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                            Row(Modifier.clip(RoundedCornerShape(10.dp)).background(MaterialTheme.colorScheme.surface).border(1.dp, MaterialTheme.colorScheme.outline, RoundedCornerShape(10.dp)).combinedClickable(onClick = { scope.launch { saveChatFile(ctx, master, f) } }, onLongClick = if (canDelete) ({ delMsg = m }) else null).padding(10.dp),
                                verticalAlignment = Alignment.CenterVertically) {
                                Icon(Icons.Outlined.InsertDriveFile, null, Modifier.size(22.dp), tint = MaterialTheme.colorScheme.primary)
                                Column(Modifier.padding(horizontal = 8.dp)) { Text(f.s("name"), fontWeight = FontWeight.SemiBold, fontSize = 14.sp); Text(bytesText(f.l("size")) + " · tap to save", fontSize = 12.sp, color = muted()) }
                                Icon(Icons.Outlined.Download, null, Modifier.size(18.dp))
                            }
                        }
                    }
                    else -> Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp))
                        .then(if (canDelete) Modifier.combinedClickable(onClick = {}, onLongClick = { delMsg = m }) else Modifier)
                        .background(if (m.s("nick") == me) MaterialTheme.colorScheme.primary.copy(alpha = 0.08f) else MaterialTheme.colorScheme.surface)
                        .border(1.dp, if (m.s("nick") == me) MaterialTheme.colorScheme.primary.copy(alpha = 0.5f) else MaterialTheme.colorScheme.outline, RoundedCornerShape(10.dp))
                        .padding(horizontal = 10.dp, vertical = 6.dp)) {
                        Text("${m.s("nick")}${if (m.s("nick") == me) " (you)" else ""}  ·  $time", fontSize = 12.sp, fontWeight = FontWeight.SemiBold, color = if (m.s("nick") == me) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface)
                        Text(linked((if (m.s("kind") == "action") "* ${m.s("nick")} " else "") + m.s("text")), fontSize = 15.sp)
                    }
                }
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp), modifier = Modifier.padding(top = 6.dp, bottom = 6.dp + TAB_LINE)) { // clear of the Apps tab
            IconButton({ pick.launch("*/*") }) { Icon(Icons.Outlined.AttachFile, "Send a file") }
            OutlinedTextField(text, { text = it }, Modifier.weight(1f), placeholder = { Text("Message $cur") }, maxLines = 4)
            Button({
                val t = text.trim(); if (t.isEmpty()) return@Button; text = ""
                scope.launch {
                    try {
                        val r = AppState.api("POST", "/api/chat", jobj("chan" to cur, "text" to t), master)
                        if (r.s("chan").isNotEmpty()) cur = r.s("chan")
                    } catch (e: Exception) { AppState.toast(e.message ?: ""); text = t }
                }
            }) { Text("Send") }
        }
    }
}

fun bytesText(n: Long): String {
    var v = n.toDouble(); val u = listOf("B", "KB", "MB", "GB", "TB"); var i = 0
    while (v >= 1024 && i < u.size - 1) { v /= 1024; i++ }
    return if (i == 0) "$n B" else String.format("%.1f %s", v, u[i])
}

/** A chat file into Downloads/Action Tunnel. */
suspend fun saveChatFile(ctx: android.content.Context, master: String, f: JSONObject) {
    try {
        AppState.toast("Saving ${f.s("name")}…")
        withContext(Dispatchers.IO) {
            val c = AppState.conn ?: throw ApiError(0, "Not connected")
            c.rawGet("/api/chat/file?id=${enc(f.s("id"))}&node=${enc(master)}").use { r ->
                if (!r.isSuccessful) throw ApiError(r.code, "This file is no longer kept (files stay 14 days)")
                val cv = ContentValues().apply {
                    put(MediaStore.Downloads.DISPLAY_NAME, f.s("name"))
                    put(MediaStore.Downloads.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS + "/Action Tunnel")
                }
                val uri = ctx.contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, cv) ?: throw ApiError(0, "Cannot save to Downloads")
                ctx.contentResolver.openOutputStream(uri)?.use { o -> r.body!!.byteStream().copyTo(o, 1 shl 20) }
            }
        }
        AppState.toast("Saved in Downloads › Action Tunnel")
    } catch (e: Exception) { AppState.toast(e.message ?: "Could not save it") }
}

// ---------- Website backup ----------

@Composable
fun WebsitesScreen() {
    var sites by remember { mutableStateOf(listOf<JSONObject>()) }
    var jobs by remember { mutableStateOf(listOf<JSONObject>()) }
    var copies by remember { mutableStateOf(listOf<JSONObject>()) }
    var err by remember { mutableStateOf("") }
    val scope = rememberCoroutineScope()
    // shown once, before the first website download from this phone; nothing is blocked
    val notice = remember { AppState.ctx.getSharedPreferences("at_web", android.content.Context.MODE_PRIVATE) }
    var ask by remember { mutableStateOf<(suspend () -> Unit)?>(null) }
    ask?.let { start ->
        ConfirmDialog("Before you download from websites",
            "Action Tunnel is a tool that saves what you point it at. You choose what to download, and you are responsible for having the right to do it, including under copyright law and the website's own terms.\n\nDownloading some content may be against those terms or illegal where you are. The makers of Action Tunnel accept no liability for how it is used.",
            "I understand", onDismiss = { ask = null }) { notice.edit().putBoolean("notice", true).apply(); scope.launch { start() } }
    }
    Every(4000) {
        try {
            sites = AppState.api("GET", "/api/websites").a("websites").objs()
            jobs = try { AppState.api("GET", "/api/jobs").a("jobs").objs() } catch (_: Exception) { jobs }
            copies = try { AppState.api("GET", "/api/webcopies").a("copies").objs() } catch (_: Exception) { copies }
            err = ""
        } catch (e: Exception) { err = e.message ?: "" }
    }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        item { Text("Whole websites saved so they open without the internet. Add a website in the web interface or the Windows app; here you can start a download and follow it.", fontSize = 13.sp, color = muted()) }
        if (err.isNotEmpty()) item { Text(err, color = crit()) }
        if (sites.isEmpty() && err.isEmpty()) item { Text("No websites saved yet.", color = muted()) }
        items(sites, key = { it.s("id") }) { w ->
            val x = w.optJSONObject("site") ?: JSONObject()
            val j = jobs.filter { it.s("mode") == "website" && it.s("website") == w.s("id") }.maxByOrNull { it.l("created") }
            Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surface).padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) { Text(x.s("name"), fontWeight = FontWeight.SemiBold); Text(x.s("url"), fontSize = 12.sp, color = muted(), maxLines = 1) }
                    val running = j != null && j.l("finished") == 0L
                    if (AppState.canAny("files.transfer")) OutlinedButton({
                        val start: suspend () -> Unit = {
                            try {
                                AppState.api("POST", "/api/jobs", jobj("mode" to "website", "src" to org.json.JSONArray(listOf(x.s("url"))), "dst" to x.s("dst"), "depth" to x.optInt("depth", 3),
                                    "maxPages" to x.optInt("maxPages", 500), "maxMb" to x.optInt("maxMb", 4096), "subs" to x.optBoolean("subs"), "noVideos" to x.optBoolean("noVideos"), "allQualities" to x.optBoolean("allQualities"), "allComments" to x.optBoolean("allComments"), "direct" to x.optBoolean("direct"), "noAdblock" to x.optBoolean("noAdblock"), "website" to w.s("id"), "exec" to x.s("exec"), "wake" to true,
                                    "name" to "Website " + x.s("name")))
                                AppState.toast("Saving ${x.s("name")}…")
                            } catch (e: Exception) { AppState.toast(e.message ?: "") }
                        }
                        if (notice.getBoolean("notice", false)) scope.launch { start() } else ask = start
                    }, enabled = !running) { Text(if (running) "Saving…" else "Save now") }
                }
                if (j != null) {
                    val st = j.s("status")
                    if (j.l("finished") == 0L) {
                        if (j.l("done") > 0 && j.l("total") > 0) LinearProgressIndicator({ (j.d("done") / j.d("total")).toFloat().coerceIn(0f, 0.99f) }, Modifier.fillMaxWidth())
                        else LinearProgressIndicator(Modifier.fillMaxWidth())
                        Text("${j.optInt("filesDone")} saved of ${j.optInt("files")} found · ${bytesText(j.l("done"))}" + (if (j.l("total") > j.l("done")) " of about ${bytesText(j.l("total"))}" else "") + (if (j.d("speed") > 0) " · ${bytesText(j.d("speed").toLong())}/s" else ""), fontSize = 12.sp)
                    } else Text(when (st) { "done" -> "Saved · ${j.optInt("filesDone")} files · ${bytesText(j.l("done"))}"; "failed" -> "Failed: ${j.s("error")}"; else -> st }, fontSize = 12.sp, color = if (st == "failed") crit() else muted())
                    val rs = j.optJSONObject("reasons")
                    if (rs != null && rs.length() > 0) Text("Skipped: " + rs.keys().asSequence().map { "${rs.optInt(it)} $it" }.joinToString(", "), fontSize = 12.sp, color = muted())
                }
            }
        }
        if (copies.isNotEmpty()) {
            item { Text("Saved copies", style = MaterialTheme.typography.titleMedium) }
            items(copies, key = { it.s("id") }) { c ->
                val x = c.optJSONObject("copy") ?: JSONObject()
                // 0.7.5: a picture of the saved first page, and the copy opens here, in the app
                var link by remember(c.s("id")) { mutableStateOf(WebCopies.links[c.s("id")] ?: "") }
                LaunchedEffect(c.s("id")) { if (link.isEmpty()) link = WebCopies.link(c.s("id")) }
                fun open() = scope.launch {
                    val u = link.ifEmpty { WebCopies.link(c.s("id")) }
                    if (u.isEmpty()) AppState.toast("${x.s("title")} could not be opened") else WebPage.show(x.s("title"), u)
                }
                Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surface)
                    .border(1.dp, MaterialTheme.colorScheme.outline, RoundedCornerShape(12.dp)).clickable { open() }) {
                    Box(Modifier.fillMaxWidth().height(150.dp).background(MaterialTheme.colorScheme.surfaceVariant)) {
                        if (link.isNotEmpty()) WebThumb(link, Modifier.fillMaxSize())
                        Box(Modifier.fillMaxSize().clickable { open() }) // the picture is not interactive: a tap opens the copy
                    }
                    Column(Modifier.padding(12.dp)) {
                        Text(x.s("title"), fontWeight = FontWeight.SemiBold, maxLines = 2); Text(x.s("url"), fontSize = 12.sp, color = muted(), maxLines = 1)
                        Text("${x.optInt("files")} files · ${bytesText(x.l("bytes"))} · tap to open", fontSize = 12.sp, color = muted())
                    }
                }
            }
        }
    }
}

/** Viewer links for saved websites, asked once per session (they last 12 hours). */
object WebCopies {
    val links = mutableMapOf<String, String>()
    suspend fun link(id: String): String = links[id] ?: try {
        AppState.api("POST", "/api/webcopies/open", jobj("id" to id)).s("url").also { if (it.isNotEmpty()) links[id] = it }
    } catch (_: Exception) { "" }
}
