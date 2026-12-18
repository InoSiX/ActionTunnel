package app.actiontunnel

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.PushPin
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONObject

/**
 * Universal clipboard in the app (0.7.5): the account's last 100 items, from the title bar.
 * Android lets an app read the clipboard only while it is on screen, so sending is a tap here
 * ("Send my clipboard") or Share › Action Tunnel from any app.
 */
@Composable
fun ClipboardScreen() {
    val ctx = LocalContext.current
    var items by remember { mutableStateOf(listOf<JSONObject>()) }
    var text by remember { mutableStateOf("") }
    var err by remember { mutableStateOf("") }
    var open by remember { mutableStateOf(setOf<String>()) }
    // 0.9.9: a spinner until the first answer, so opening the clipboard never looks empty or stuck
    var loaded by remember { mutableStateOf(false) }
    // 0.9.9: "Copy what arrives" puts new items from your other devices on this phone's clipboard
    // while this screen is open; on by default
    var auto by remember { mutableStateOf(Store.bool("clipCopyArrives", true)) }
    var lastSeq by remember { mutableStateOf(-1L) }
    val host = clipHolder().ifEmpty { null }
    fun from() = "Phone · ${phoneName()}"
    fun copy(t: String, note: String = "Copied") {
        val cb = ctx.getSystemService(android.content.ClipboardManager::class.java)
        cb.setPrimaryClip(android.content.ClipData.newPlainText("Action Tunnel", t)); AppState.toast(note)
    }
    suspend fun load() {
        try {
            val got = AppState.api("GET", "/api/clip?since=-1", null, host).a("items").objs()
            val top = got.maxOfOrNull { it.l("seq") } ?: 0L
            if (lastSeq >= 0 && auto) {
                val me = AppState.me.s("device")
                got.filter { it.l("seq") > lastSeq && it.s("fromId") != me && it.s("from") != from() }
                    .maxByOrNull { it.l("seq") }
                    ?.let { copy(if (it.s("kind") == "code") it.s("text").trim() else it.s("text"), "Copied from ${it.s("from")}") }
            }
            lastSeq = maxOf(lastSeq, top); items = got; err = ""
        } catch (e: Exception) { err = e.message ?: "The clipboard did not answer" }
        loaded = true
    }
    Every(3000) { load() }
    fun send(t: String) = AppState.scope.launchSafe {
        if (t.isBlank()) { AppState.toast("Nothing to send"); return@launchSafe }
        AppState.api("POST", "/api/clip", jobj("text" to t, "from" to from(), "fromId" to AppState.me.s("device")), host)
        AppState.toast("Sent to your devices"); load()
    }
    val now = System.currentTimeMillis() / 1000
    val list = items.filter { it.l("exp") == 0L || it.l("exp") > now }
        .sortedWith(compareByDescending<JSONObject> { it.b("pin") }.thenByDescending { it.l("seq") })
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        item {
            Card(padding = 12) {
                OutlinedTextField(text, { text = it }, Modifier.fillMaxWidth(), label = { Text("Type or paste, then Send") }, maxLines = 5)
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    IconLabelButton(Icons.AutoMirrored.Outlined.Send, "Send", Modifier.weight(1f), primary = true) { send(text); text = "" }
                    IconLabelButton(Icons.Outlined.ContentPaste, "Send my clipboard", Modifier.weight(1.4f)) {
                        val cb = ctx.getSystemService(android.content.ClipboardManager::class.java)
                        send(cb.primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.coerceToText(ctx)?.toString().orEmpty())
                    }
                }
                Toggle("Copy what arrives from my other devices", auto) { auto = it; Store.putBool("clipCopyArrives", it) }
            }
        }
        if (!loaded) item {
            Row(Modifier.fillMaxWidth().padding(24.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.Center) {
                CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp); Text("  Loading your clipboard…", color = muted())
            }
        }
        if (err.isNotEmpty()) item { Banner(err, crit()) }
        if (loaded && list.isEmpty() && err.isEmpty()) item { Empty("Nothing yet. Send something from here, Share › Action Tunnel in any app, or a Windows PC (Ctrl+Alt+C).") }
        items(list, key = { it.s("id") }) { i ->
            val id = i.s("id"); val full = id in open
            Card(Modifier.clickable { copy(if (i.s("kind") == "code") i.s("text").trim() else i.s("text")) }, padding = 12) {
                Row(verticalAlignment = Alignment.Top) {
                    Column(Modifier.weight(1f)) {
                        if (i.s("kind") == "code") {
                            Text(i.s("text").trim(), fontFamily = FontFamily.Monospace, fontSize = 22.sp, fontWeight = FontWeight.SemiBold)
                            Text("Disappears in ${maxOf(0, i.l("exp") - now)} s", color = warnC(), fontSize = 12.sp)
                        } else Text(i.s("text"), maxLines = if (full) Int.MAX_VALUE else 4, overflow = TextOverflow.Ellipsis,
                            color = if (i.s("kind") == "link") MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface)
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text("${i.s("from")} · ${ago(i.l("t"))}", color = muted(), fontSize = 12.sp, modifier = Modifier.weight(1f, fill = false))
                            if (i.s("text").length > 200 || i.s("text").count { it == '\n' } > 3)
                                TextButton({ open = if (full) open - id else open + id }) { Text(if (full) "less" else "more", fontSize = 12.sp) }
                        }
                    }
                    IconButton({ copy(if (i.s("kind") == "code") i.s("text").trim() else i.s("text")) }) { Icon(Icons.Outlined.ContentCopy, "Copy", Modifier.size(20.dp)) }
                    IconButton({ AppState.scope.launchSafe { AppState.api("POST", "/api/clip/pin", jobj("id" to id, "pin" to !i.b("pin")), host); load() } }) {
                        Icon(Icons.Outlined.PushPin, if (i.b("pin")) "Unpin" else "Pin", Modifier.size(20.dp), tint = if (i.b("pin")) MaterialTheme.colorScheme.primary else muted())
                    }
                    IconButton({ AppState.scope.launchSafe { AppState.api("DELETE", "/api/clip?id=" + java.net.URLEncoder.encode(id, "UTF-8"), null, host); load() } }) {
                        Icon(Icons.Outlined.Close, "Remove", Modifier.size(20.dp))
                    }
                }
            }
        }
        if (list.isNotEmpty()) item { Text("${list.size} of 100 · tap an item to copy it", color = muted(), fontSize = 12.sp) }
    }
}
