@file:OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)

package app.actiontunnel

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.automirrored.outlined.VolumeUp
import androidx.compose.material.icons.outlined.Link
import androidx.compose.material.icons.outlined.PersonAdd
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.OutlinedButton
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
import androidx.compose.material.icons.automirrored.outlined.ExitToApp
import androidx.compose.material.icons.automirrored.outlined.VolumeOff
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.FiberManualRecord
import androidx.compose.material.icons.outlined.Headset
import androidx.compose.material.icons.outlined.HeadsetOff
import androidx.compose.material.icons.outlined.Mic
import androidx.compose.material.icons.outlined.MicOff
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Star
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.FilledTonalButton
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



/**
 * The Voice screen (0.8.7), laid out like the Windows app's: the server's name with Invite and
 * Leave; the channel list (tap a channel to join it, hold it for more; each person's dot lights
 * while they talk; tap a person for volume, mute here, private message or moderation); the
 * messages and the box to write in; and along the bottom the talk button, Open microphone,
 * settings, Mute and Deafen.
 */
@Composable
fun VoiceScreen() {
    val v = NativeVoice
    @Suppress("UNUSED_VARIABLE") val t = v.tick
    var invite by remember { mutableStateOf(false) }
    if (invite) GuestLinksDialog { invite = false }
    LaunchedEffect(Unit) { if (v.status == "off") v.start("screen"); VoiceNotify.clear(); v.unread = 0 }
    LaunchedEffect(v.log.size) { v.unread = 0 }
    Column(Modifier.fillMaxSize().padding(horizontal = 12.dp).padding(bottom = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (!v.connected) {
            Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp)).border(1.dp, MaterialTheme.colorScheme.outlineVariant, RoundedCornerShape(14.dp)).padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text("Mumble voice chat", fontWeight = FontWeight.SemiBold, fontSize = 17.sp)
                Text("The Cluster Master hosts the cluster's own voice server: join it with one tap, nothing to set up. Voice keeps going with the screen locked.", fontSize = 13.sp, color = muted())
                if (v.status == "off") Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button({ v.start("screen") }) { Icon(Icons.Outlined.Mic, null, Modifier.size(16.dp)); Spacer(Modifier.width(6.dp)); Text("Join cluster voice") }
                    OutlinedButton({ AppState.go("more", "voice/settings") }) { Text("Settings") }
                } else Text("Connecting…", fontSize = 13.sp, color = muted())
                if (v.err.isNotEmpty()) Text(v.err, fontSize = 13.sp, color = crit())
                if (v.lastDrop.isNotEmpty()) Text("Last dropped at ${v.lastDrop}", fontSize = 11.sp, color = muted())
            }
            return@Column
        }
        Column(Modifier.weight(1f).fillMaxWidth().clip(RoundedCornerShape(14.dp)).border(1.dp, MaterialTheme.colorScheme.outlineVariant, RoundedCornerShape(14.dp))) {
            // the channel list
            Column(Modifier.fillMaxWidth().weight(0.45f).padding(10.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text("Cluster voice · ${v.chanName(0).ifEmpty { "Action Tunnel" }}", fontWeight = FontWeight.SemiBold, fontSize = 13.sp, modifier = Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis)
                    FilledTonalButton({ invite = true }, contentPadding = PaddingValues(horizontal = 10.dp), modifier = Modifier.height(34.dp)) {
                        Icon(Icons.Outlined.PersonAdd, null, Modifier.size(16.dp)); Spacer(Modifier.width(4.dp)); Text("Invite", fontSize = 13.sp)
                    }
                    OutlinedButton({ v.stop() }, contentPadding = PaddingValues(horizontal = 10.dp), modifier = Modifier.height(34.dp),
                        colors = ButtonDefaults.outlinedButtonColors(contentColor = crit())) {
                        Icon(Icons.AutoMirrored.Outlined.ExitToApp, null, Modifier.size(16.dp)); Spacer(Modifier.width(4.dp)); Text("Leave", fontSize = 13.sp)
                    }
                }
                ChannelTree(Modifier.fillMaxWidth().weight(1f))
            }
            HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
            // the messages and the box to write in
            VoiceChat(Modifier.fillMaxWidth().weight(0.55f))
            HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
            // the controls: one row (the way of talking is in Settings)
            Row(Modifier.fillMaxWidth().padding(8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                TalkButton(Modifier.weight(1f))
                IconButton({ AppState.go("more", "voice/settings") }, Modifier.size(36.dp)) { Icon(Icons.Outlined.Settings, "Voice settings", Modifier.size(20.dp)) }
                ToggleBtn(v.muted, "Unmute", "Mute") { v.toggleMute() }
                ToggleBtn(v.deaf, "Undeafen", "Deafen") { v.toggleDeaf() }
            }
        }
        if (v.err.isNotEmpty()) Text(v.err, fontSize = 12.sp, color = crit())
        if (v.lastDrop.isNotEmpty()) Text("Last dropped at ${v.lastDrop}", fontSize = 11.sp, color = muted())
    }
}

/** Mute and Deafen: filled while on, like the Windows app's buttons. */
@Composable
private fun ToggleBtn(on: Boolean, onText: String, offText: String, click: () -> Unit) {
    if (on) Button(click, contentPadding = PaddingValues(horizontal = 14.dp), modifier = Modifier.height(36.dp)) { Text(onText, fontSize = 13.sp) }
    else OutlinedButton(click, contentPadding = PaddingValues(horizontal = 14.dp), modifier = Modifier.height(36.dp)) { Text(offText, fontSize = 13.sp) }
}

private sealed class Row_ { abstract val depth: Int }
private class ChanRow(override val depth: Int, val c: JSONObject) : Row_()
private class UserRow(override val depth: Int, val u: JSONObject) : Row_()

@Composable
private fun ChannelTree(modifier: Modifier) {
    val v = NativeVoice
    val now = System.currentTimeMillis()
    @Suppress("UNUSED_VARIABLE") val pt = VoicePeople.tick
    var chanMenu by remember { mutableStateOf<Long?>(null) }
    var sheet by remember { mutableStateOf(0L) }
    chanMenu?.let { id -> ChannelMenu(id, {}) { chanMenu = null } }
    if (sheet != 0L) VoiceUserSheet(sheet, {}) { sheet = 0L }
    val rows = remember(v.tick, v.chans.size, v.users.size) {
        val out = ArrayList<Row_>()
        fun walk(id: Long, depth: Int) {
            val c = v.chans[id] ?: return
            out.add(ChanRow(depth, c))
            v.users.values.filter { it.optLong("channel") == id }.sortedBy { it.s("name").lowercase() }.forEach { out.add(UserRow(depth, it)) }
            v.chans.values.filter { it.optLong("id") != 0L && it.optLong("id") != id && it.optLong("parent", -1) == id }
                .sortedWith(compareBy({ it.optInt("position") }, { it.s("name").lowercase() })).forEach { walk(it.optLong("id"), depth + 1) }
        }
        walk(0, 0); out
    }
    LazyColumn(modifier, verticalArrangement = Arrangement.spacedBy(1.dp)) {
        items(rows) { r ->
            when (r) {
                is ChanRow -> {
                    val id = r.c.optLong("id"); val mine = id == v.myChannel()
                    Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(7.dp))
                        .combinedClickable(onClick = { if (!mine) v.join(id) }, onLongClick = { v.askPerms(id); chanMenu = id })
                        .padding(start = (8 + r.depth * 14).dp, end = 4.dp, top = 6.dp, bottom = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                        Icon(Icons.AutoMirrored.Outlined.VolumeUp, null, Modifier.size(14.dp), tint = if (mine) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface)
                        Spacer(Modifier.width(6.dp))
                        Text(if (id == 0L) r.c.s("name").ifEmpty { "Root" } else r.c.s("name"), fontWeight = FontWeight.SemiBold, fontSize = 13.sp,
                            color = if (mine) MaterialTheme.colorScheme.primary else Color.Unspecified, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                    }
                }
                is UserRow -> UserLine(r.u, r.depth, now) { sheet = r.u.optLong("session") }
            }
        }
    }
}

@Composable
private fun VPill(t: String, c: Color = muted()) {
    Text(t, fontSize = 9.sp, fontWeight = FontWeight.Bold, color = c, maxLines = 1,
        modifier = Modifier.padding(end = 4.dp).border(1.dp, c.copy(alpha = 0.6f), RoundedCornerShape(5.dp)).padding(horizontal = 4.dp, vertical = 1.dp))
}

@Composable
private fun UserLine(u: JSONObject, depth: Int, now: Long, onTap: () -> Unit) {
    val v = NativeVoice
    val s = u.optLong("session")
    val talk = (v.talking[s] ?: 0L) > now || (s == v.me && v.speaking)
    val p = VoicePeople.get(u.s("name"))
    Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(7.dp)).clickable(onClick = onTap)
        .padding(start = (26 + depth * 14).dp, end = 8.dp, top = 4.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(if (talk) 12.dp else 8.dp).clip(CircleShape).background(if (talk) TALK.copy(alpha = 0.35f) else Color.Transparent), contentAlignment = Alignment.Center) {
            Box(Modifier.size(8.dp).clip(CircleShape).background(if (talk) TALK else MaterialTheme.colorScheme.outlineVariant))
        }
        Spacer(Modifier.width(6.dp))
        Text(u.s("name") + if (s == v.me) " (you)" else "", fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
        // 0.9.5: push to talk, sharing the screen, latency
        if (u.b("ptt")) VPill("PTT")
        if (u.s("share").isNotEmpty()) VPill("Screen", MaterialTheme.colorScheme.primary)
        val lat = if (s == v.me) v.myLat.takeIf { it > 0 } ?: u.optLong("latency") else u.optLong("latency")
        if (lat > 0) Text("$lat ms ", fontSize = 11.sp, color = when { lat < 100 -> TALK; lat < 250 -> warnC(); else -> crit() })
        if (p.mute) Icon(Icons.AutoMirrored.Outlined.VolumeOff, "Muted on this phone", Modifier.size(14.dp), tint = muted())
        else if (p.vol != 1f) Text("${(p.vol * 100).toInt()}% ", fontSize = 11.sp, color = muted())
        when {
            u.b("selfDeaf") || u.b("deaf") -> Icon(Icons.Outlined.Close, "deafened", Modifier.size(12.dp), tint = if (u.b("deaf")) crit() else muted())
            u.b("selfMute") || u.b("mute") -> Text("muted", fontSize = 11.sp, color = if (u.b("mute")) crit() else muted())
        }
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
                "recording".takeIf { u.b("recording") }, "registered".takeIf { u.b("registered") },
                "push to talk".takeIf { u.b("ptt") }, u.optLong("latency").takeIf { it > 0 }?.let { "latency $it ms" },
                u.s("guestBy").takeIf { it.isNotEmpty() }?.let { "guest invited by $it" })
            if (marks.isNotEmpty()) Text(marks.joinToString(" · "), fontSize = 13.sp, color = muted())
            val comment = u.s("comment").let { if (it.isNotEmpty()) androidx.core.text.HtmlCompat.fromHtml(it, 0).toString().trim() else "" }
            if (u.s("share").isNotEmpty()) Text("Sharing their screen. To watch it, open voice in the Windows app or a web browser.", fontSize = 13.sp, color = muted())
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
            val canMute = v.can(ch, VP_MUTE_DEAFEN); val canMove = v.can(ch, VP_MOVE); val canKick = (v.can(ch, VP_KICK) || (u.s("guestBy").isNotEmpty() && u.s("guestBy").equals(AppState.me.s("user"), true))) && !self // 0.9.5: or their guest link is mine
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

/** The messages (like the Windows app's: "name: text", what happened in grey) and the box to write in. */
@Composable
private fun VoiceChat(modifier: Modifier) {
    val v = NativeVoice
    var text by remember { mutableStateOf("") }
    val list = rememberLazyListState()
    LaunchedEffect(v.log.size) { if (v.log.isNotEmpty()) list.scrollToItem(v.log.size - 1) }
    Column(modifier) {
        LazyColumn(Modifier.weight(1f).fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp), state = list, verticalArrangement = Arrangement.spacedBy(3.dp)) {
            items(v.log.toList()) { m ->
                if (m.sys) Text(m.text, fontSize = 13.sp, color = muted())
                else Text(androidx.compose.ui.text.buildAnnotatedString {
                    val who = m.from.ifEmpty { "Server" }
                    pushStyle(androidx.compose.ui.text.SpanStyle(fontWeight = FontWeight.Bold))
                    append(when {
                        m.private && m.mine -> "You → ${m.to} (private)"
                        m.private -> "$who (private)"
                        m.to.isNotEmpty() -> "$who → ${m.to}"
                        else -> who
                    })
                    pop(); append(": "); append(m.text)
                }, fontSize = 13.sp, modifier = Modifier.clickable(enabled = !m.mine && m.from.isNotEmpty()) {
                    v.users.entries.firstOrNull { it.value.s("name") == m.from }?.let { (s, u) -> v.target = VoiceTarget(session = s, name = u.s("name").substringBefore("@")) }
                })
            }
        }
        val tg = v.target
        if (tg != VoiceTarget()) Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(horizontal = 12.dp)) {
            Text(if (tg.session != 0L) "Private message to ${tg.name}" else "Message to ${tg.name.ifEmpty { v.chanName(tg.chan) }}", fontSize = 12.sp,
                color = MaterialTheme.colorScheme.tertiary, modifier = Modifier.weight(1f))
            IconButton({ v.target = VoiceTarget() }, Modifier.size(28.dp)) { Icon(Icons.Outlined.Close, "Back to my channel", Modifier.size(16.dp)) }
        }
        HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(8.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            OutlinedTextField(text, { text = it.take(2000) }, Modifier.weight(1f), singleLine = true, textStyle = androidx.compose.ui.text.TextStyle(fontSize = 14.sp),
                placeholder = { Text("Message to ${v.chanName(v.myChannel()).ifEmpty { "the channel" }}", fontSize = 13.sp) })
            Button({ val x = text.trim(); if (x.isNotEmpty()) { v.say(x); text = "" } }) { Text("Send") }
        }
    }
}

/**
 * Guest links (0.8.7): a link (and its QR code) that lets a friend join from a web browser,
 * without Action Tunnel. Shows the links in force (who is in by each, End), and makes new ones.
 */
@Composable
fun GuestLinksDialog(close: () -> Unit) {
    val ctx = androidx.compose.ui.platform.LocalContext.current
    var data by remember { mutableStateOf<JSONObject?>(null) }
    var err by remember { mutableStateOf("") }
    var made by remember { mutableStateOf<JSONObject?>(null) }
    var busy by remember { mutableStateOf(false) }
    var hours by remember { mutableStateOf("24") }
    // 0.9.5: they start in the channel you are in now
    val myCh = NativeVoice.myChannel().takeIf { NativeVoice.connected } ?: 0L
    var room by remember { mutableStateOf(myCh.toString()) }
    var label by remember { mutableStateOf("") }
    var reload by remember { mutableStateOf(0) }
    LaunchedEffect(reload) { try { data = AppState.conn?.call("GET", "/api/voice/guests"); err = "" } catch (e: Exception) { err = e.message ?: "Could not load the guest links" } }
    val m = made
    if (m != null) {
        val url = m.s("url")
        AppDialog(onDismissRequest = { made = null; reload++ }, title = { Text("Guest link ready") }, text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                if (url.isEmpty()) Text(m.s("warn").ifEmpty { "No internet address is known for the cluster." }, color = crit(), fontSize = 13.sp)
                else {
                    val bmp = remember(url) { Profile.qr(url) }
                    if (bmp != null) androidx.compose.foundation.Image(bmp, "QR code of the guest link", Modifier.size(240.dp))
                    Text(url, fontSize = 12.sp, color = muted())
                    Text("Friends open it (or scan the code) in Chrome, Edge or Safari, type a name and talk. It works until ${whenStr(m.l("exp"))}. Copy or share it now: it is shown only this once.", fontSize = 13.sp)
                    if (m.s("warn").isNotEmpty()) Text(m.s("warn"), fontSize = 12.sp, color = warnC())
                    Text("Their browser may warn about the certificate the first time; they can continue.", fontSize = 12.sp, color = muted())
                }
            }
        }, confirmButton = {
            if (url.isNotEmpty()) TextButton({
                val i = android.content.Intent(android.content.Intent.ACTION_SEND).setType("text/plain").putExtra(android.content.Intent.EXTRA_TEXT, "Join me in voice chat: $url")
                ctx.startActivity(android.content.Intent.createChooser(i, "Share the guest link").addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK))
            }) { Text("Share") }
        }, dismissButton = {
            Row {
                if (url.isNotEmpty()) TextButton({
                    ctx.getSystemService(android.content.ClipboardManager::class.java).setPrimaryClip(android.content.ClipData.newPlainText("Guest link", url))
                }) { Text("Copy") }
                TextButton({ made = null; reload++ }) { Text("Done") }
            }
        })
        return
    }
    AppDialog(onDismissRequest = close, title = { Text("Invite guests") }, text = {
        Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text("A link friends open in a web browser to join voice, without Action Tunnel or an account.", fontSize = 13.sp, color = muted())
            OutlinedTextField(label, { label = it.take(60) }, Modifier.fillMaxWidth(), singleLine = true, label = { Text("Who it's for (optional)") })
            Text("Lasts", fontSize = 13.sp)
            Tabs(listOf("1" to "1 hour", "4" to "4 hours", "24" to "1 day", "72" to "3 days", "168" to "7 days"), hours) { hours = it }
            Text("They start in", fontSize = 13.sp)
            val rooms = data?.a("rooms")?.objs().orEmpty()
            val opts = listOf("0" to "Lobby") + rooms.map { it.optLong("id").toString() to it.s("name") }
            Tabs(opts + listOfNotNull(if (myCh != 0L && opts.none { it.first == myCh.toString() }) myCh.toString() to NativeVoice.chanName(myCh) + " (yours)" else null), room) { room = it }
            Button({
                busy = true
                AppState.scope.launchSafe {
                    try { made = AppState.conn?.call("POST", "/api/voice/guests", jobj("hours" to hours.toDouble(), "room" to room.toLong(), "roomName" to NativeVoice.chanName(room.toLong()), "label" to label.trim())); label = "" }
                    catch (e: Exception) { err = e.message ?: "Could not make the link" } finally { busy = false }
                }
            }, enabled = !busy) { Icon(Icons.Outlined.Link, null, Modifier.size(16.dp)); Spacer(Modifier.width(6.dp)); Text(if (busy) "Making…" else "Make a guest link") }
            if (err.isNotEmpty()) Text(err, color = crit(), fontSize = 13.sp)
            val links = data?.a("links")?.objs().orEmpty()
            if (links.isNotEmpty()) {
                HorizontalDivider()
                Text("Links in force", fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                links.forEach { g ->
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(g.s("label").ifEmpty { "Guest link" }, fontSize = 14.sp)
                            Text(listOfNotNull("until ${whenStr(g.l("exp"))}", "${g.i("here")} in now".takeIf { g.i("here") > 0 }, "used ${g.i("uses")}×".takeIf { g.i("uses") > 0 },
                                "by ${g.s("by")}").joinToString(" · "), fontSize = 12.sp, color = muted())
                        }
                        TextButton({ AppState.scope.launchSafe { try { AppState.conn?.call("DELETE", "/api/voice/guests?id=${g.s("id")}"); reload++ } catch (e: Exception) { err = e.message ?: "Failed" } } }) { Text("End", color = crit()) }
                    }
                }
            }
        }
    }, confirmButton = { TextButton(close) { Text("Close") } })
}
