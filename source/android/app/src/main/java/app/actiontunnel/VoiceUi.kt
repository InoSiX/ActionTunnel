package app.actiontunnel

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Chat
import androidx.compose.material.icons.automirrored.outlined.VolumeOff
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.ChevronRight
import androidx.compose.material.icons.outlined.FiberManualRecord
import androidx.compose.material.icons.outlined.Headset
import androidx.compose.material.icons.outlined.HeadsetOff
import androidx.compose.material.icons.outlined.Mic
import androidx.compose.material.icons.outlined.MicOff
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Star
import androidx.compose.material3.Button
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Slider
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONObject

private val TALK = Color(0xFF3FB950)

/** Channels open or folded on the Voice screen (kept while the app runs). */
private val folded = mutableStateMapOf<Long, Boolean>()

/**
 * The Voice screen (0.8.7), laid out like Mumla: the server's channels as a tree with the
 * people in each (lit while talking, with their mute, deafen and other marks), the chat, and
 * along the bottom the talk button with Mute and Deafen. Tap a channel to join it, its ⋮ for
 * more (message it, add a channel, remove it); tap a person for their volume, mute here,
 * private message and, where the server allows, moving, muting or removing them.
 */
@Composable
fun VoiceScreen() {
    val v = NativeVoice
    @Suppress("UNUSED_VARIABLE") val t = v.tick
    var tab by remember { mutableStateOf("channels") }
    LaunchedEffect(Unit) { if (v.status == "off") v.start("screen"); VoiceNotify.clear() }
    LaunchedEffect(tab, v.log.size) { if (tab == "chat") v.unread = 0 }
    Column(Modifier.fillMaxSize().padding(horizontal = 12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(when {
                    v.connected -> v.chanName(0).ifEmpty { "Cluster voice" }
                    v.status == "off" -> "Not connected"
                    else -> "Connecting…"
                }, fontWeight = FontWeight.SemiBold, fontSize = 15.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (v.connected) Text("In ${v.chanName(v.myChannel()).ifEmpty { "Root" }} · ${v.users.size} online", fontSize = 12.sp, color = muted())
            }
            IconButton({ AppState.go("more", "voice/settings") }) { Icon(Icons.Outlined.Settings, "Voice settings") }
            if (v.status != "off") TextButton({ v.stop() }) { Text("Leave", color = crit()) }
        }
        if (v.err.isNotEmpty()) Banner(v.err, warnC())
        if (v.status == "off") {
            Button({ v.start("screen") }) { Text("Connect") }
            return@Column
        }
        if (!v.connected) { Text("Connecting to your cluster's voice…", color = muted()); return@Column }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            FilterChip(tab == "channels", { tab = "channels" }, { Text("Channels") })
            FilterChip(tab == "chat", { tab = "chat" }, { Text(if (v.unread > 0 && tab != "chat") "Chat (${v.unread})" else "Chat") },
                leadingIcon = { Icon(Icons.AutoMirrored.Outlined.Chat, null, Modifier.size(16.dp)) })
        }
        Box(Modifier.weight(1f).fillMaxWidth()) {
            if (tab == "channels") ChannelTree(Modifier.fillMaxSize()) { tab = "chat" } else VoiceChat(Modifier.fillMaxSize())
        }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp), modifier = Modifier.padding(bottom = 8.dp)) {
            IconButton({ v.toggleMute() }) { Icon(if (v.muted) Icons.Outlined.MicOff else Icons.Outlined.Mic, if (v.muted) "Unmute" else "Mute", tint = if (v.muted) crit() else MaterialTheme.colorScheme.onSurface) }
            IconButton({ v.toggleDeaf() }) { Icon(if (v.deaf) Icons.Outlined.HeadsetOff else Icons.Outlined.Headset, if (v.deaf) "Undeafen" else "Deafen", tint = if (v.deaf) crit() else MaterialTheme.colorScheme.onSurface) }
            TalkButton(Modifier.weight(1f))
        }
    }
}

private sealed class Row_ { abstract val depth: Int }
private class ChanRow(override val depth: Int, val c: JSONObject, val count: Int, val kids: Boolean) : Row_()
private class UserRow(override val depth: Int, val u: JSONObject) : Row_()

@Composable
private fun ChannelTree(modifier: Modifier, openChat: () -> Unit) {
    val v = NativeVoice
    val now = System.currentTimeMillis()
    @Suppress("UNUSED_VARIABLE") val pt = VoicePeople.tick
    var chanMenu by remember { mutableStateOf<Long?>(null) }
    var sheet by remember { mutableStateOf(0L) }
    chanMenu?.let { id -> ChannelMenu(id, openChat) { chanMenu = null } }
    if (sheet != 0L) VoiceUserSheet(sheet, openChat) { sheet = 0L }
    val rows = remember(v.tick, v.chans.size, v.users.size, folded.toMap()) {
        val out = ArrayList<Row_>()
        fun count(id: Long): Int = v.users.values.count { it.optLong("channel") == id } +
            v.chans.values.filter { it.optLong("id") != id && it.optLong("parent", -1) == id }.sumOf { count(it.optLong("id")) }
        fun walk(id: Long, depth: Int) {
            val c = v.chans[id] ?: return
            val here = v.users.values.filter { it.optLong("channel") == id }.sortedBy { it.s("name").lowercase() }
            val subs = v.chans.values.filter { it.optLong("id") != 0L && it.optLong("id") != id && it.optLong("parent", -1) == id }
                .sortedWith(compareBy({ it.optInt("position") }, { it.s("name").lowercase() }))
            out.add(ChanRow(depth, c, count(id), here.isNotEmpty() || subs.isNotEmpty()))
            if (folded[id] == true) return
            here.forEach { out.add(UserRow(depth + 1, it)) }
            subs.forEach { walk(it.optLong("id"), depth + 1) }
        }
        walk(0, 0); out
    }
    LazyColumn(modifier) {
        items(rows) { r ->
            when (r) {
                is ChanRow -> {
                    val id = r.c.optLong("id"); val mine = id == v.myChannel()
                    Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp))
                        .background(if (mine) MaterialTheme.colorScheme.primary.copy(alpha = 0.10f) else Color.Transparent)
                        .clickable { if (!mine) v.join(id) }
                        .padding(start = (r.depth * 16).dp), verticalAlignment = Alignment.CenterVertically) {
                        Box(Modifier.size(32.dp).clickable(enabled = r.kids) { folded[id] = folded[id] != true }, contentAlignment = Alignment.Center) {
                            if (r.kids) Icon(if (folded[id] == true) Icons.Outlined.ChevronRight else Icons.Outlined.ExpandMore, if (folded[id] == true) "Open" else "Fold", Modifier.size(18.dp), tint = muted())
                        }
                        Text(if (id == 0L) r.c.s("name").ifEmpty { "Root" } else r.c.s("name"), fontWeight = FontWeight.SemiBold, fontSize = 14.sp,
                            color = if (mine) MaterialTheme.colorScheme.primary else Color.Unspecified, maxLines = 1, overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false))
                        if (r.c.b("temporary")) Text("  temporary", fontSize = 11.sp, color = muted())
                        Spacer(Modifier.weight(1f))
                        if (r.count > 0) Text("${r.count}", fontSize = 12.sp, color = muted(), modifier = Modifier.padding(horizontal = 4.dp))
                        IconButton({ v.askPerms(id); chanMenu = id }, Modifier.size(36.dp)) { Icon(Icons.Outlined.MoreVert, "Channel options", Modifier.size(18.dp)) }
                    }
                }
                is UserRow -> UserLine(r.u, r.depth, now) { sheet = r.u.optLong("session") }
            }
        }
    }
}

@Composable
private fun UserLine(u: JSONObject, depth: Int, now: Long, onTap: () -> Unit) {
    val v = NativeVoice
    val s = u.optLong("session")
    val talk = (v.talking[s] ?: 0L) > now || (s == v.me && v.speaking)
    val p = VoicePeople.get(u.s("name"))
    val deafened = u.b("selfDeaf") || u.b("deaf")
    val mute = u.b("selfMute") || u.b("mute") || u.b("suppress")
    val name = u.s("name").substringBefore("@"); val dev = u.s("name").substringAfter("@", "")
    Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable(onClick = onTap)
        .background(if (talk) TALK.copy(alpha = 0.15f) else Color.Transparent)
        .padding(start = (depth * 16 + 8).dp, end = 8.dp, top = 6.dp, bottom = 6.dp), verticalAlignment = Alignment.CenterVertically) {
        Icon(when { deafened -> Icons.Outlined.HeadsetOff; mute -> Icons.Outlined.MicOff; else -> Icons.Outlined.Mic }, if (talk) "talking" else null, Modifier.size(18.dp),
            tint = when { talk -> TALK; u.b("mute") || u.b("deaf") -> crit(); mute || deafened -> muted().copy(alpha = 0.6f); else -> muted() })
        Spacer(Modifier.width(10.dp))
        Text(name + if (s == v.me) " (you)" else "", fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis,
            fontWeight = if (s == v.me) FontWeight.SemiBold else FontWeight.Normal)
        if (dev.isNotEmpty()) Text("  $dev", fontSize = 11.sp, color = muted(), maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
        Spacer(Modifier.weight(1f))
        if (u.b("prioritySpeaker")) Icon(Icons.Outlined.Star, "Priority speaker", Modifier.size(14.dp), tint = warnC())
        if (u.b("recording")) Icon(Icons.Outlined.FiberManualRecord, "Recording", Modifier.size(14.dp), tint = crit())
        if (p.mute) Icon(Icons.AutoMirrored.Outlined.VolumeOff, "Muted on this phone", Modifier.size(14.dp), tint = muted())
        else if (p.vol != 1f) Text("${(p.vol * 100).toInt()}%", fontSize = 11.sp, color = muted())
        if (u.b("mute") || u.b("deaf")) Text(if (u.b("deaf")) " server-deafened" else " server-muted", fontSize = 11.sp, color = crit())
    }
}

/** A channel's options: join, message it, add a channel inside, remove it. */
@Composable
private fun ChannelMenu(id: Long, openChat: () -> Unit, close: () -> Unit) {
    val v = NativeVoice
    val c = v.chans[id] ?: run { close(); return }
    var add by remember { mutableStateOf(false) }
    var rm by remember { mutableStateOf(false) }
    val name = if (id == 0L) c.s("name").ifEmpty { "Root" } else c.s("name")
    if (add) {
        FormDialog("New channel in $name", listOf(Field("name", "Name")), "Create",
            text = if (v.can(id, VP_MAKE_CHANNEL)) "" else "A temporary channel: it goes away when nobody is in it.",
            onDismiss = { add = false; close() }) { f ->
            val n = f["name"]?.trim().orEmpty()
            if (n.isEmpty()) throw Exception("Give the channel a name")
            v.makeChannel(n, id)
        }
        return
    }
    if (rm) {
        ConfirmDialog("Remove $name?", "The channel and those inside it are removed. People in them move to the channel above.", "Remove", danger = true,
            onDismiss = { rm = false; close() }) { v.removeChannel(id) }
        return
    }
    val here = v.users.values.count { it.optLong("channel") == id }
    AppDialog(onDismissRequest = close, title = { Text(name) }, text = {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(listOfNotNull("$here here", "temporary".takeIf { c.b("temporary") },
                c.optLong("maxUsers").takeIf { it > 0 }?.let { "room for $it" }).joinToString(" · "), fontSize = 13.sp, color = muted())
            val desc = c.s("description").let { if (it.isNotEmpty()) androidx.core.text.HtmlCompat.fromHtml(it, 0).toString().trim() else "" }
            if (desc.isNotEmpty()) Text(desc, fontSize = 13.sp)
            if (id != v.myChannel()) MenuItem("Join this channel") { v.join(id); close() }
            if (v.can(id, VP_TEXT)) MenuItem("Send a message to this channel") { v.target = VoiceTarget(chan = id, name = name); openChat(); close() }
            if (v.can(id, VP_MAKE_TEMP) || v.can(id, VP_MAKE_CHANNEL)) MenuItem("Add a channel inside") { add = true }
            if (id != 0L && v.can(id, VP_WRITE)) MenuItem("Remove this channel", crit()) { rm = true }
        }
    }, confirmButton = { TextButton(close) { Text("Close") } })
}

@Composable
private fun MenuItem(text: String, color: Color = Color.Unspecified, onClick: () -> Unit) {
    Text(text, fontSize = 15.sp, color = color, modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable(onClick = onClick).padding(vertical = 10.dp, horizontal = 4.dp))
}

/**
 * A person's sheet: their state and comment; volume and mute on this phone, ignore their
 * messages, private message; and what the server lets us do (mute, deafen, move, remove).
 */
@Composable
fun VoiceUserSheet(session: Long, openChat: (() -> Unit)? = null, close: () -> Unit) {
    val v = NativeVoice
    @Suppress("UNUSED_VARIABLE") val t = v.tick
    val u = v.users[session] ?: run { close(); return }
    val full = u.s("name"); val name = full.substringBefore("@"); val dev = full.substringAfter("@", "")
    val ch = u.optLong("channel")
    LaunchedEffect(ch) { v.askPerms(ch) }
    var moving by remember { mutableStateOf(false) }
    var kicking by remember { mutableStateOf(false) }
    if (moving) { MovePicker(session, ch) { moving = false }; return }
    if (kicking) {
        FormDialog("Remove $name from voice?", listOf(Field("why", "Reason (they see it)")), "Remove", danger = true, onDismiss = { kicking = false; close() }) { f ->
            v.kick(session, f["why"].orEmpty())
        }
        return
    }
    val self = session == v.me
    var p by remember(full) { mutableStateOf(VoicePeople.get(full)) }
    AppDialog(onDismissRequest = close, title = {
        Column {
            Text(name + if (self) " (you)" else "")
            Text(listOfNotNull(dev.takeIf { it.isNotEmpty() }, "in ${v.chanName(ch).ifEmpty { "Root" }}").joinToString(" · "), fontSize = 13.sp, color = muted())
        }
    }, text = {
        Column(Modifier.heightIn(max = 520.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            val marks = listOfNotNull(
                "deafened".takeIf { u.b("selfDeaf") }, "muted".takeIf { u.b("selfMute") && !u.b("selfDeaf") },
                "muted by the server".takeIf { u.b("mute") }, "deafened by the server".takeIf { u.b("deaf") },
                "suppressed".takeIf { u.b("suppress") }, "priority speaker".takeIf { u.b("prioritySpeaker") },
                "recording".takeIf { u.b("recording") }, "registered".takeIf { u.b("registered") })
            if (marks.isNotEmpty()) Text(marks.joinToString(" · "), fontSize = 13.sp, color = muted())
            val comment = u.s("comment").let { if (it.isNotEmpty()) androidx.core.text.HtmlCompat.fromHtml(it, 0).toString().trim() else "" }
            if (comment.isNotEmpty()) Text(comment, fontSize = 13.sp, modifier = Modifier.clip(RoundedCornerShape(8.dp)).background(MaterialTheme.colorScheme.surfaceVariant).padding(8.dp))
            if (self) {
                MenuItem(if (v.muted) "Unmute myself" else "Mute myself") { v.toggleMute() }
                MenuItem(if (v.deaf) "Undeafen myself" else "Deafen myself") { v.toggleDeaf() }
            } else {
                Text("Volume on this phone: ${(p.vol * 100).toInt()}%", fontSize = 14.sp, fontWeight = FontWeight.Medium)
                Slider(p.vol, { p = p.copy(vol = (it * 20).toInt() / 20f) }, valueRange = 0f..2f, onValueChangeFinished = { VoicePeople.put(full, p) })
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("Mute on this phone", fontSize = 14.sp, modifier = Modifier.weight(1f))
                    Switch(p.mute, { p = p.copy(mute = it); VoicePeople.put(full, p) })
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("Ignore their messages", fontSize = 14.sp, modifier = Modifier.weight(1f))
                    Switch(p.ignore, { p = p.copy(ignore = it); VoicePeople.put(full, p) })
                }
                if (openChat != null) MenuItem("Send a private message") { v.target = VoiceTarget(session = session, name = name); openChat(); close() }
            }
            val canMute = v.can(ch, VP_MUTE_DEAFEN); val canMove = v.can(ch, VP_MOVE); val canKick = v.can(ch, VP_KICK) && !self
            if (canMute || canMove || canKick) {
                Text("Moderation", fontSize = 12.sp, color = muted(), modifier = Modifier.padding(top = 6.dp))
                if (canMute) {
                    MenuItem(if (u.b("mute")) "Unmute for everyone" else "Mute for everyone") { v.serverMute(session, !u.b("mute")) }
                    MenuItem(if (u.b("deaf")) "Undeafen for everyone" else "Deafen for everyone") { v.serverDeaf(session, !u.b("deaf")) }
                }
                if (canMove) MenuItem("Move to another channel…") { moving = true }
                if (canKick) MenuItem("Remove from voice…", crit()) { kicking = true }
            }
        }
    }, confirmButton = { TextButton(close) { Text("Close") } })
}

/** Where to move someone: every channel but the one they are in. */
@Composable
private fun MovePicker(session: Long, from: Long, close: () -> Unit) {
    val v = NativeVoice
    val list = remember(v.chans.size) {
        val out = ArrayList<Pair<Long, String>>()
        fun walk(id: Long, depth: Int) {
            val c = v.chans[id] ?: return
            out.add(id to "    ".repeat(depth) + (if (id == 0L) c.s("name").ifEmpty { "Root" } else c.s("name")))
            v.chans.values.filter { it.optLong("id") != 0L && it.optLong("id") != id && it.optLong("parent", -1) == id }
                .sortedWith(compareBy({ it.optInt("position") }, { it.s("name").lowercase() })).forEach { walk(it.optLong("id"), depth + 1) }
        }
        walk(0, 0); out
    }
    AppDialog(onDismissRequest = close, title = { Text("Move ${v.userName(session).substringBefore("@")} to") }, text = {
        LazyColumn(Modifier.heightIn(max = 420.dp)) {
            items(list) { (id, label) ->
                Text(label, fontSize = 15.sp, color = if (id == from) muted() else Color.Unspecified,
                    modifier = Modifier.fillMaxWidth().clickable(enabled = id != from) { v.move(session, id); close() }.padding(vertical = 10.dp))
            }
        }
    }, confirmButton = { TextButton(close) { Text("Cancel") } })
}

/** The chat: channel messages, private messages and what happened, with the box to write in. */
@Composable
private fun VoiceChat(modifier: Modifier) {
    val v = NativeVoice
    var text by remember { mutableStateOf("") }
    val list = rememberLazyListState()
    LaunchedEffect(v.log.size) { if (v.log.isNotEmpty()) list.scrollToItem(v.log.size - 1) }
    val tf = remember { java.text.DateFormat.getTimeInstance(java.text.DateFormat.SHORT) }
    Column(modifier) {
        LazyColumn(Modifier.weight(1f).fillMaxWidth(), state = list, verticalArrangement = Arrangement.spacedBy(4.dp)) {
            items(v.log.toList()) { m ->
                if (m.sys) Text(m.text, fontSize = 12.sp, color = muted(), modifier = Modifier.padding(vertical = 2.dp))
                else Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp))
                    .background(if (m.private) MaterialTheme.colorScheme.tertiary.copy(alpha = 0.12f) else MaterialTheme.colorScheme.surfaceVariant.copy(alpha = if (m.mine) 0.4f else 0.8f))
                    .clickable(enabled = !m.mine && m.from.isNotEmpty()) {
                        v.users.entries.firstOrNull { it.value.s("name") == m.from }?.let { (s, u) -> v.target = VoiceTarget(session = s, name = u.s("name").substringBefore("@")) }
                    }
                    .padding(horizontal = 10.dp, vertical = 6.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        val who = m.from.substringBefore("@").ifEmpty { "Server" }
                        Text(when {
                            m.private && m.mine -> "You → ${m.to} (private)"
                            m.private -> "$who (private)"
                            m.to.isNotEmpty() -> "$who → ${m.to}"
                            else -> who
                        }, fontWeight = FontWeight.SemiBold, fontSize = 12.sp, modifier = Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(tf.format(java.util.Date(m.at)), fontSize = 11.sp, color = muted())
                    }
                    Text(m.text, fontSize = 14.sp)
                }
            }
            if (v.log.isEmpty()) item { Text("No messages yet.", fontSize = 13.sp, color = muted(), modifier = Modifier.padding(8.dp)) }
        }
        val tg = v.target
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(top = 4.dp)) {
            val to = when {
                tg.session != 0L -> "To ${tg.name} (private)"
                tg.chan >= 0 && tg.chan != v.myChannel() -> "To ${tg.name.ifEmpty { v.chanName(tg.chan) }}"
                else -> "To ${v.chanName(v.myChannel()).ifEmpty { "Root" }} (your channel)"
            }
            Text(to, fontSize = 12.sp, color = if (tg.session != 0L) MaterialTheme.colorScheme.tertiary else muted(), modifier = Modifier.weight(1f))
            if (tg != VoiceTarget()) IconButton({ v.target = VoiceTarget() }, Modifier.size(28.dp)) { Icon(Icons.Outlined.Close, "Back to my channel", Modifier.size(16.dp)) }
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            OutlinedTextField(text, { text = it.take(2000) }, Modifier.weight(1f), maxLines = 4,
                placeholder = { Text("Message", fontSize = 13.sp) })
            TextButton({ val x = text.trim(); if (x.isNotEmpty()) { v.say(x); text = "" } }) { Text("Send") }
        }
    }
}
