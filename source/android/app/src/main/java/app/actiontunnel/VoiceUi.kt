@file:OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class, androidx.compose.material3.ExperimentalMaterial3Api::class)

package app.actiontunnel

import androidx.compose.ui.res.vectorResource
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.material.icons.outlined.VideocamOff
import androidx.compose.material.icons.outlined.Videocam
import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.content.pm.ActivityInfo
import android.graphics.SurfaceTexture
import android.view.Surface
import android.view.TextureView
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.automirrored.outlined.VolumeUp
import androidx.compose.material.icons.outlined.Link
import androidx.compose.material.icons.outlined.PersonAdd
import androidx.compose.material.icons.outlined.ScreenRotation
import androidx.compose.material.icons.outlined.ScreenShare
import androidx.compose.material.icons.outlined.StopScreenShare
import androidx.compose.material3.FilledTonalIconButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.PrimaryTabRow
import androidx.compose.material3.Tab
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.DialogWindowProvider
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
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
import kotlinx.coroutines.delay
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.mutableIntStateOf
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
 * Docked voice channel status bar shown across the app while connected to a voice channel
 * (hidden on the Voice screen itself, which already shows the full controls).
 */
@Composable
fun VoiceDockBar() {
    val v = NativeVoice
    @Suppress("UNUSED_VARIABLE") val t = v.tick
    if (v.status == "off") return
    if (AppState.tab == "more" && AppState.sub == "voice") return
    val curChan = v.myChannel()
    val chanLabel = if (v.connected) v.chanName(curChan).ifEmpty { "Root" } else "Connecting…"
    val now = System.currentTimeMillis()
    val here = if (v.connected) v.users.values.filter { it.optLong("channel") == curChan } else emptyList()
    val activeNames = here.filter {
        val s = it.optLong("session")
        (v.talking[s] ?: 0L) > now || (s == v.me && v.speaking)
    }.map { it.s("name").substringBefore("@") }
    val sub = when {
        !v.connected -> "Connecting to voice"
        v.deaf -> "Deafened"
        v.muted -> "Muted"
        activeNames.isNotEmpty() -> "Speaking: ${activeNames.joinToString(", ")}"
        else -> "${here.size} ${if (here.size == 1) "person" else "people"} in channel" + if (v.myLat > 0) " · ${v.myLat} ms" else ""
    }
    val openVoice = {
        if (v.owner.startsWith("room:")) AppState.go("more", "watch/${v.owner.removePrefix("room:")}")
        else AppState.go("more", "voice")
    }
    Row(
        Modifier
            .fillMaxWidth()
            .background(MaterialTheme.colorScheme.surface)
            .border(1.dp, if (v.connected) TALK.copy(alpha = 0.45f) else MaterialTheme.colorScheme.outline)
            .clickable { openVoice() }
            .padding(horizontal = 12.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Box(
            Modifier
                .size(9.dp)
                .clip(CircleShape)
                .background(if (v.connected) TALK else MaterialTheme.colorScheme.primary)
        )
        Column(Modifier.weight(1f)) {
            Text(
                "Voice · $chanLabel",
                fontWeight = FontWeight.SemiBold,
                fontSize = 13.sp,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                sub,
                fontSize = 11.sp,
                color = if (activeNames.isNotEmpty()) TALK else muted(),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        IconButton({ v.toggleMute() }, Modifier.size(34.dp)) {
            Icon(
                if (v.muted) Icons.Outlined.MicOff else Icons.Outlined.Mic,
                if (v.muted) "Unmute" else "Mute",
                Modifier.size(18.dp),
                tint = if (v.muted) crit() else MaterialTheme.colorScheme.onSurface,
            )
        }
        IconButton({ v.toggleDeaf() }, Modifier.size(34.dp)) {
            Icon(
                if (v.deaf) Icons.Outlined.HeadsetOff else Icons.Outlined.Headset,
                if (v.deaf) "Undeafen" else "Deafen",
                Modifier.size(18.dp),
                tint = if (v.deaf) crit() else MaterialTheme.colorScheme.onSurface,
            )
        }
        IconButton({ v.stop() }, Modifier.size(34.dp)) {
            Icon(
                Icons.AutoMirrored.Outlined.ExitToApp,
                "Disconnect from voice",
                Modifier.size(18.dp),
                tint = crit(),
            )
        }
    }
}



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
    var tab by remember { mutableStateOf(0) } // 0 = Channels, 1 = Chat
    var fullscreenSession by remember { mutableStateOf<Long?>(null) }
    if (invite) GuestLinksDialog { invite = false }
    LaunchedEffect(Unit) { if (v.status == "off") v.start("screen"); VoiceNotify.clear(); v.unread = 0 }
    LaunchedEffect(tab, v.log.size) { if (tab == 1) v.unread = 0 }
    val curChan = v.myChannel()
    val allSharers = v.users.values
        .filter { val s = it.optLong("session"); s != v.me && it.optLong("channel") == curChan && it.s("share").isNotEmpty() }
        .sortedBy { it.s("name").lowercase() }
    val visibleSharers = allSharers.filter { !v.isShareHidden(it.optLong("session")) }
    val hiddenCount = allSharers.size - visibleSharers.size

    fullscreenSession?.let { fsSess ->
        val u = v.users[fsSess]
        val codec = u?.s("share").orEmpty()
        if (u == null || codec.isEmpty() || u.optLong("channel") != curChan || v.isShareHidden(fsSess)) {
            fullscreenSession = null
        } else {
            FullscreenShareDialog(
                session = fsSess,
                name = u.s("name").substringBefore("@"),
                codec = codec,
                what = if (u.b("cam")) "webcam" else "screen",
                onDismiss = { fullscreenSession = null },
            )
        }
    }

    // too short for everything at once (landscape): the page scrolls, so the buttons keep their size
    BoxWithConstraints(Modifier.fillMaxSize()) {
    val short = maxHeight < 480.dp
    Column((if (short) Modifier.fillMaxWidth().verticalScroll(rememberScrollState()) else Modifier.fillMaxSize())
        .padding(horizontal = 10.dp).padding(bottom = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (!v.connected) {
            Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp)).border(1.dp, MaterialTheme.colorScheme.outlineVariant, RoundedCornerShape(14.dp)).padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text("Mumble voice chat", fontWeight = FontWeight.SemiBold, fontSize = 17.sp)
                Text("The Cluster Master hosts the cluster's own voice server: join it with one tap, nothing to set up. Voice keeps going with the screen locked.", fontSize = 13.sp, color = muted())
                if (v.status == "off") Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button({ v.start("screen") }) { Icon(Icons.Outlined.Mic, null, Modifier.size(16.dp)); Spacer(Modifier.width(6.dp)); Text("Join cluster voice") }
                    OutlinedButton({ AppState.go("more", "voice/settings") }) { Text("Settings") }
                } else Text("Connecting…", fontSize = 13.sp, color = muted())
                if (VoiceScreenShare.active) {
                    Text("Your screen share is paused until voice is back.", fontSize = 13.sp, color = muted())
                    OutlinedButton({ VoiceScreenShare.stop() }) { Text("Stop sharing", color = crit()) }
                }
                if (v.err.isNotEmpty()) Text(v.err, fontSize = 13.sp, color = crit())
                if (v.lastDrop.isNotEmpty()) Text("Last dropped at ${v.lastDrop}", fontSize = 11.sp, color = muted())
            }
            return@Column
        }
        Column((if (short) Modifier else Modifier.weight(1f)).fillMaxWidth().clip(RoundedCornerShape(14.dp)).border(1.dp, MaterialTheme.colorScheme.outlineVariant, RoundedCornerShape(14.dp))) {
            // header: server/channel title, Invite and Leave
            Row(
                Modifier.fillMaxWidth().padding(start = 12.dp, end = 10.dp, top = 6.dp, bottom = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Column(Modifier.weight(1f)) {
                    Text("Cluster voice · ${v.chanName(0).ifEmpty { "Action Tunnel" }}", fontWeight = FontWeight.SemiBold, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    val hereCount = v.users.values.count { it.optLong("channel") == curChan }
                    Text("In ${v.chanName(curChan).ifEmpty { "Root" }} · $hereCount ${if (hereCount == 1) "person" else "people"}" + if (v.myLat > 0) " · ${v.myLat} ms" else "",
                        fontSize = 11.sp, color = muted(), maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                FilledTonalButton({ invite = true }, contentPadding = PaddingValues(horizontal = 10.dp), modifier = Modifier.height(34.dp)) {
                    Icon(Icons.Outlined.PersonAdd, null, Modifier.size(16.dp)); Spacer(Modifier.width(4.dp)); Text("Invite", fontSize = 13.sp)
                }
                OutlinedButton({ v.stop() }, contentPadding = PaddingValues(horizontal = 10.dp), modifier = Modifier.height(34.dp),
                    colors = ButtonDefaults.outlinedButtonColors(contentColor = crit())) {
                    Icon(Icons.AutoMirrored.Outlined.ExitToApp, null, Modifier.size(16.dp)); Spacer(Modifier.width(4.dp)); Text("Leave", fontSize = 13.sp)
                }
            }
            HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
            if (VoiceScreenShare.active) {
                Row(
                    Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.primary.copy(alpha = 0.12f)).padding(horizontal = 12.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Icon(Icons.Outlined.ScreenShare, null, Modifier.size(16.dp), tint = MaterialTheme.colorScheme.primary)
                    Column(Modifier.weight(1f)) {
                        Text("Sharing your screen with this channel", fontSize = 12.sp, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        if (VoiceScreenShare.inUse.isNotEmpty()) Text(VoiceScreenShare.inUse, fontSize = 11.sp, color = muted(), maxLines = 1, overflow = TextOverflow.Ellipsis)
                        if (VoiceScreenShare.stats.isNotEmpty()) Text(VoiceScreenShare.stats, fontSize = 11.sp, color = muted())
                        if (VoiceScreenShare.slowUpload) Text("Your connection can't keep up, so the picture quality is lowered.", fontSize = 11.sp, color = crit())
                        Text(VoiceScreenShare.soundNote.ifEmpty { if (VoiceScreenShare.soundPausedUi) "Screen sound paused" else "With your apps' sound (not the voice chat)" },
                            fontSize = 11.sp, color = muted(), maxLines = 2, overflow = TextOverflow.Ellipsis)
                    }
                    if (VoiceScreenShare.soundNote.isEmpty()) TextButton({ VoiceScreenShare.pauseSound(!VoiceScreenShare.soundPausedUi) }, contentPadding = PaddingValues(horizontal = 8.dp)) {
                        Text(if (VoiceScreenShare.soundPausedUi) "Sound on" else "Mute sound", fontSize = 12.sp)
                    }
                    TextButton({ VoiceScreenShare.stop() }, contentPadding = PaddingValues(horizontal = 8.dp)) {
                        Text("Stop", fontSize = 12.sp, color = crit())
                    }
                }
                HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
            }
            if (VoiceCamera.active) {
                VoiceCameraBar()
                HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
            }
            // shared screens in this channel (inline above the tabs, with fullscreen & hide)
            if (visibleSharers.isNotEmpty() && fullscreenSession == null) {
                VoiceScreenShares(visibleSharers, onFullscreen = { fullscreenSession = it }, onHide = { v.setShareHidden(it, true) })
                HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
            } else if (hiddenCount > 0) {
                Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text("$hiddenCount shared ${if (hiddenCount == 1) "screen" else "screens"} hidden", fontSize = 12.sp, color = muted(), modifier = Modifier.weight(1f))
                    TextButton({ allSharers.forEach { v.setShareHidden(it.optLong("session"), false) } }, contentPadding = PaddingValues(horizontal = 8.dp)) {
                        Text("Show", fontSize = 12.sp)
                    }
                }
                HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
            }
            // segmented tabs so channels and chat each get full height without squashing
            PrimaryTabRow(selectedTabIndex = tab) {
                Tab(selected = tab == 0, onClick = { tab = 0 }, text = { Text("Channels", fontSize = 13.sp) })
                Tab(selected = tab == 1, onClick = { tab = 1; v.unread = 0 }, text = {
                    Text(if (v.unread > 0 && tab != 1) "Chat (${v.unread})" else "Chat", fontSize = 13.sp)
                })
            }
            if (tab == 0) {
                ChannelTree(Modifier.fillMaxWidth().then(if (short) Modifier.height(200.dp) else Modifier.weight(1f)).padding(horizontal = 8.dp, vertical = 6.dp))
            } else {
                InChannelStrip(curChan)
                HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                VoiceChat(Modifier.fillMaxWidth().then(if (short) Modifier.height(240.dp) else Modifier.weight(1f)))
            }
            HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
            // spacious bottom controls: wide talk button + compact icon toggles
            Row(Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                TalkButton(Modifier.weight(1f))
                VoiceIconToggle(
                    on = v.muted,
                    icon = if (v.muted) Icons.Outlined.MicOff else Icons.Outlined.Mic,
                    desc = if (v.muted) "Unmute" else "Mute",
                    onClick = { v.toggleMute() },
                )
                VoiceIconToggle(
                    on = v.deaf,
                    icon = if (v.deaf) Icons.Outlined.HeadsetOff else Icons.Outlined.Headset,
                    desc = if (v.deaf) "Undeafen" else "Deafen",
                    onClick = { v.toggleDeaf() },
                )
                VoiceIconToggle(
                    on = VoiceScreenShare.active,
                    icon = if (VoiceScreenShare.active) Icons.Outlined.StopScreenShare else Icons.Outlined.ScreenShare,
                    desc = if (VoiceScreenShare.active) "Stop sharing screen" else "Share screen",
                    onClick = { VoiceScreenShare.toggle(AppState.ctx) },
                )
                VoiceIconToggle(
                    on = VoiceCamera.active,
                    icon = if (VoiceCamera.active) Icons.Outlined.VideocamOff else Icons.Outlined.Videocam,
                    desc = if (VoiceCamera.active) "Stop camera" else "Share camera",
                    onClick = { VoiceCamera.toggle(AppState.ctx) },
                )
                IconButton({ AppState.go("more", "voice/settings") }, Modifier.size(40.dp)) {
                    Icon(Icons.Outlined.Settings, "Voice settings", Modifier.size(20.dp))
                }
            }
        }
        if (VoiceScreenShare.err.isNotEmpty()) Text(VoiceScreenShare.err, fontSize = 12.sp, color = crit())
        if (VoiceCamera.err.isNotEmpty()) Text(VoiceCamera.err, fontSize = 12.sp, color = crit())
        VoiceSharePicker()
        if (v.err.isNotEmpty()) Text(v.err, fontSize = 12.sp, color = crit())
        if (v.lastDrop.isNotEmpty()) Text("Last dropped at ${v.lastDrop}", fontSize = 11.sp, color = muted())
    }
    }
}

/** While the camera is shared: what others see, front/back and stop. */
@Composable
private fun VoiceCameraBar() {
    Row(
        Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.primary.copy(alpha = 0.12f)).padding(horizontal = 12.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        AndroidView(
            factory = { c ->
                TextureView(c).apply {
                    surfaceTextureListener = object : TextureView.SurfaceTextureListener {
                        override fun onSurfaceTextureAvailable(st: SurfaceTexture, w: Int, h: Int) = VoiceCamera.preview(this@apply, st, w, h)
                        override fun onSurfaceTextureSizeChanged(st: SurfaceTexture, w: Int, h: Int) = VoiceCamera.preview(this@apply, st, w, h)
                        override fun onSurfaceTextureDestroyed(st: SurfaceTexture): Boolean { VoiceCamera.preview(null, null, 0, 0); return true }
                        override fun onSurfaceTextureUpdated(st: SurfaceTexture) {}
                    }
                }
            },
            modifier = Modifier.size(96.dp).clip(RoundedCornerShape(8.dp)).background(Color.Black),
        )
        Column(Modifier.weight(1f)) {
            Text("Sharing your camera with this channel", fontSize = 12.sp, fontWeight = FontWeight.Medium)
            Text("It stops when you leave the app or lock the phone", fontSize = 11.sp, color = muted())
            Row {
                TextButton({ VoiceCamera.flip() }, contentPadding = PaddingValues(horizontal = 8.dp)) {
                    Text(if (VoiceCamera.front) "Use back camera" else "Use front camera", fontSize = 12.sp)
                }
                TextButton({ VoiceCamera.stop() }, contentPadding = PaddingValues(horizontal = 8.dp)) {
                    Text("Stop", fontSize = 12.sp, color = crit())
                }
            }
        }
    }
}

@Composable
private fun VoiceIconToggle(on: Boolean, icon: androidx.compose.ui.graphics.vector.ImageVector, desc: String, onClick: () -> Unit) {
    val colors = if (on) IconButtonDefaults.filledTonalIconButtonColors(
        containerColor = MaterialTheme.colorScheme.primary,
        contentColor = MaterialTheme.colorScheme.onPrimary,
    ) else IconButtonDefaults.filledTonalIconButtonColors(
        containerColor = MaterialTheme.colorScheme.surfaceVariant,
        contentColor = MaterialTheme.colorScheme.onSurfaceVariant,
    )
    FilledTonalIconButton(onClick = onClick, modifier = Modifier.size(40.dp), colors = colors) {
        Icon(icon, desc, Modifier.size(20.dp))
    }
}

@Composable
private fun InChannelStrip(chanId: Long) {
    val v = NativeVoice
    val now = System.currentTimeMillis()
    val here = v.users.values.filter { it.optLong("channel") == chanId }.sortedBy { it.s("name").lowercase() }
    val activeNames = here.filter {
        val s = it.optLong("session")
        (v.talking[s] ?: 0L) > now || (s == v.me && v.speaking)
    }.map { it.s("name").substringBefore("@") }
    val label = if (activeNames.isNotEmpty()) "Talking: ${activeNames.joinToString(", ")}"
    else "In channel: ${here.joinToString(", ") { it.s("name").substringBefore("@") }}"
    Text(label, fontSize = 12.sp, color = if (activeNames.isNotEmpty()) TALK else muted(),
        maxLines = 1, overflow = TextOverflow.Ellipsis,
        modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp))
}

@Composable
private fun VoiceScreenShares(sharers: List<JSONObject>, onFullscreen: (Long) -> Unit, onHide: (Long) -> Unit) {
    Column(Modifier.fillMaxWidth().padding(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        sharers.forEach { u ->
            val s = u.optLong("session")
            val codec = u.s("share")
            val name = u.s("name").substringBefore("@")
            val what = if (u.b("cam")) "webcam" else "screen"
            val st = ScreenViewer.state(s, codec)
            val bars = rememberShareBars(st.live)
            val aspect = st.aspect.coerceIn(0.5f, 3f)
            // at most 210 high; a portrait camera sits inside that with black at its sides (a box
            // that is both full width and capped cannot keep its shape, and drew over the tabs)
            BoxWithConstraints(Modifier.fillMaxWidth()) {
            Box(Modifier.fillMaxWidth().height(minOf(210.dp, maxWidth / aspect))
                .clip(RoundedCornerShape(10.dp)).background(Color.Black).then(bars.touches).clickable { if (bars.shown) onFullscreen(s) else bars.show() }) {
                ScreenSurface(s, codec, Modifier.align(Alignment.Center).aspectRatio(aspect))
                if (!st.live) {
                    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                        Text(st.err.ifEmpty { "Waiting for the picture…" }, color = Color(0xFFCCCCCC), fontSize = 13.sp)
                    }
                }
                if (bars.shown) Row(Modifier.fillMaxWidth().align(Alignment.TopCenter).background(Color.Black.copy(alpha = 0.55f)).padding(horizontal = 8.dp, vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text("$name's $what", color = Color.White, fontSize = 12.sp, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                    IconButton({ onFullscreen(s) }, Modifier.size(28.dp)) { Icon(ImageVector.vectorResource(R.drawable.ic_full_screen), "Full screen", tint = Color.White, modifier = Modifier.size(16.dp)) }
                    IconButton({ onHide(s) }, Modifier.size(28.dp)) { Icon(Icons.Outlined.Close, "Hide screen", tint = Color.White, modifier = Modifier.size(16.dp)) }
                }
                if (bars.shown && !u.b("cam")) Column(Modifier.align(Alignment.BottomCenter)) {
                    ShareStats(st.stats)
                    ShareVolume(s, u.s("name"), Modifier)
                }
            }
            }
        }
    }
}

/** Turns a shared screen's sound off or on here. */
@Composable
private fun ShareMute(session: Long, heard: Boolean, modifier: Modifier) {
    val on = session !in NativeVoice.shareSoundOff
    IconButton({ NativeVoice.setShareSound(session, !on) }, modifier) {
        Icon(if (heard) Icons.AutoMirrored.Outlined.VolumeUp else Icons.AutoMirrored.Outlined.VolumeOff,
            if (on) "Turn off screen sound" else "Turn on screen sound", tint = Color.White, modifier = Modifier.size(18.dp))
    }
}

/**
 * The bars over a shared screen go away after 5 seconds without a touch, as the video player's
 * do. [touches] restarts the wait; they stay until there is a picture.
 */
private class ShareBars(val shown: Boolean, val show: () -> Unit, val hide: () -> Unit, val touches: Modifier)

@Composable
private fun rememberShareBars(live: Boolean): ShareBars {
    var shown by remember { mutableStateOf(true) }
    var touched by remember { mutableIntStateOf(0) }
    var down by remember { mutableStateOf(false) }
    LaunchedEffect(touched, down, live, shown) {
        if (live && shown && !down) { delay(5_000); shown = false }
    }
    // Initial pass: a touch on a button or the slider counts too, and still reaches it
    val touches = Modifier.pointerInput(Unit) {
        awaitPointerEventScope {
            while (true) {
                val e = awaitPointerEvent(PointerEventPass.Initial)
                down = e.changes.any { it.pressed }
                if (e.changes.any { it.pressed != it.previousPressed }) touched++
            }
        }
    }
    return ShareBars(shown, { shown = true; touched++ }, { shown = false }, touches)
}

/** Over a shared screen: its figures. */
@Composable
private fun ShareStats(text: String) {
    if (text.isNotEmpty()) Text(text, color = Color(0xFFDDDDDD), fontSize = 10.sp, lineHeight = 13.sp,
        modifier = Modifier.fillMaxWidth().background(Color.Black.copy(alpha = 0.55f)).padding(horizontal = 8.dp, vertical = 2.dp))
}

/** Over a shared screen: how loud its sound is here, kept by the sharer's name. */
@Composable
private fun ShareVolume(session: Long, name: String, modifier: Modifier, muteButton: Boolean = true) {
    val v = NativeVoice
    @Suppress("UNUSED_VARIABLE") val ticks = v.tick + VoicePeople.tick
    var vol by remember(name) { mutableFloatStateOf(VoicePeople.get(name).screenVol) }
    val on = session !in v.shareSoundOff
    fun save() { VoicePeople.put(name, VoicePeople.get(name).copy(screenVol = vol)) }
    Row(modifier.fillMaxWidth().background(Color.Black.copy(alpha = 0.55f)).padding(horizontal = 8.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        if (muteButton) ShareMute(session, on && vol > 0f, Modifier.size(32.dp))
        Slider(if (on) vol else 0f, {
            vol = (it * 20).toInt() / 20f
            if (!on && vol > 0f) v.setShareSound(session, true)
            v.sessShareGain[session] = vol
        }, modifier = Modifier.weight(1f).height(32.dp), valueRange = 0f..2f, onValueChangeFinished = { save() })
        Text("${((if (on) vol else 0f) * 100).toInt()}%", color = Color.White, fontSize = 12.sp)
    }
}

@Composable
private fun ScreenSurface(session: Long, codec: String, modifier: Modifier) {
    // Recompose when WebRTC video transitions live/off for this session.
    val rtcRev = VoiceRtcVideo.rev
    val useRtc = rtcRev >= 0 && VoiceRtcVideo.isLive(session)
    if (useRtc) {
        androidx.compose.runtime.key(session, "rtc") {
            AndroidView(
                modifier = modifier,
                factory = { ctx ->
                    org.webrtc.SurfaceViewRenderer(ctx).apply {
                        init(RtcLib.egl.eglBaseContext, null)
                        setScalingType(org.webrtc.RendererCommon.ScalingType.SCALE_ASPECT_FIT)
                        setEnableHardwareScaler(true)
                        VoiceRtcVideo.attachRenderer(session, this)
                    }
                },
                onRelease = { r ->
                    VoiceRtcVideo.detachRenderer(session, r)
                    try { r.release() } catch (_: Throwable) {}
                }
            )
        }
        return
    }
    androidx.compose.runtime.key(session, codec) {
        AndroidView(modifier = modifier, factory = { ctx ->
            TextureView(ctx).apply {
                var boundSurface: Surface? = null
                surfaceTextureListener = object : TextureView.SurfaceTextureListener {
                    override fun onSurfaceTextureAvailable(st: SurfaceTexture, width: Int, height: Int) {
                        val s = Surface(st)
                        boundSurface = s
                        ScreenViewer.attachSurface(session, codec, s)
                    }
                    override fun onSurfaceTextureSizeChanged(st: SurfaceTexture, width: Int, height: Int) {}
                    override fun onSurfaceTextureDestroyed(st: SurfaceTexture): Boolean {
                        boundSurface?.let { ScreenViewer.detachSurface(session, it); it.release() }
                        boundSurface = null
                        return true
                    }
                    override fun onSurfaceTextureUpdated(st: SurfaceTexture) {}
                }
            }
        })
    }
}

private fun Context.findActivity(): Activity? {
    var c: Context? = this
    while (c is ContextWrapper) {
        if (c is Activity) return c
        c = c.baseContext
    }
    return null
}

@Composable
private fun FullscreenShareDialog(session: Long, name: String, codec: String, what: String, onDismiss: () -> Unit) {
    val st = ScreenViewer.state(session, codec)
    val ctx = LocalContext.current
    var landscape by remember { mutableStateOf(false) }
    var scale by remember { mutableFloatStateOf(1f) }
    var offset by remember { mutableStateOf(Offset.Zero) }
    DisposableEffect(landscape) {
        val act = ctx.findActivity()
        if (landscape) act?.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
        onDispose {
            act?.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
        }
    }
    Dialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        val view = LocalView.current
        DisposableEffect(view) {
            val win = (view.parent as? DialogWindowProvider)?.window
            if (win != null) {
                val ctl = WindowCompat.getInsetsController(win, view)
                ctl.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
                ctl.hide(WindowInsetsCompat.Type.systemBars())
            }
            onDispose {
                val win2 = (view.parent as? DialogWindowProvider)?.window
                if (win2 != null) {
                    WindowCompat.getInsetsController(win2, view).show(WindowInsetsCompat.Type.systemBars())
                }
            }
        }
        val bars = rememberShareBars(st.live)
        val tap by rememberUpdatedState { if (bars.shown) bars.hide() else bars.show() }
        Box(
            Modifier
                .fillMaxSize()
                .background(Color.Black)
                .pointerInput(Unit) {
                    detectTapGestures(onDoubleTap = { scale = 1f; offset = Offset.Zero }, onTap = { tap() })
                }
                .pointerInput(Unit) {
                    detectTransformGestures { _, pan, zoom, _ ->
                        val next = (scale * zoom).coerceIn(1f, 4f)
                        scale = next
                        offset = if (next <= 1.01f) Offset.Zero else offset + pan
                    }
                }
        ) {
            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                Box(
                    Modifier
                        .aspectRatio(st.aspect.coerceIn(0.5f, 3f))
                        .graphicsLayer(
                            scaleX = scale,
                            scaleY = scale,
                            translationX = offset.x,
                            translationY = offset.y,
                        )
                ) {
                    ScreenSurface(session, codec, Modifier.fillMaxSize())
                }
            }
            if (!st.live) {
                Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    Text(st.err.ifEmpty { "Waiting for the picture…" }, color = Color(0xFFCCCCCC), fontSize = 14.sp)
                }
            }
            val sharer = NativeVoice.users[session]
            val screen = sharer != null && !sharer.b("cam")
            if (bars.shown) Row(Modifier.fillMaxWidth().align(Alignment.TopCenter).background(Color.Black.copy(alpha = 0.6f)).then(bars.touches).padding(horizontal = 12.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("$name's $what", color = Color.White, fontSize = 14.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    if (screen && st.stats.isNotEmpty()) Text(st.stats.removePrefix("through the Cluster Master · "), color = Color(0xFFDDDDDD), fontSize = 10.sp, lineHeight = 13.sp)
                }
                if (screen) ShareMute(session, session !in NativeVoice.shareSoundOff && VoicePeople.get(sharer!!.s("name")).screenVol > 0f, Modifier)
                IconButton({ landscape = !landscape }) {
                    Icon(Icons.Outlined.ScreenRotation, if (landscape) "Portrait" else "Landscape", tint = Color.White)
                }
                IconButton(onDismiss) { Icon(ImageVector.vectorResource(R.drawable.ic_exit_full_screen), "Exit full screen", tint = Color.White) }
            }
            Row(Modifier.fillMaxWidth().align(Alignment.BottomCenter).padding(16.dp), horizontalArrangement = Arrangement.Center) {
                TalkButton(Modifier.fillMaxWidth(0.75f), onDark = true)
            }
            if (bars.shown && screen) ShareVolume(session, sharer!!.s("name"), Modifier.align(Alignment.BottomCenter).padding(bottom = 80.dp).then(bars.touches), muteButton = false)
        }
    }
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
        if (u.s("share").isNotEmpty()) VPill(if (u.b("cam")) "Webcam" else "Screen", MaterialTheme.colorScheme.primary)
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
        FormDialog("Remove $name from voice?", listOf(Field("why", "Reason (everyone sees it; optional)")), "Remove", danger = true, big = true, onDismiss = { kicking = false; close() }) { f ->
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
            if (u.s("share").isNotEmpty()) {
                val what = if (u.b("cam")) "webcam" else "screen"
                Text("Sharing their $what.", fontSize = 13.sp, color = muted())
                if (!self && ch == v.myChannel()) {
                    val hidden = v.isShareHidden(session)
                    MenuItem(if (hidden) "Show their $what" else "Hide their $what") { v.setShareHidden(session, !hidden); close() }
                    val soundOn = session !in v.shareSoundOff
                    if (!u.b("cam")) {
                        MenuItem(if (soundOn) "Turn off their screen's sound" else "Turn on their screen's sound") { v.setShareSound(session, !soundOn); close() }
                        Text("Screen sound volume: ${(p.screenVol * 100).toInt()}%", fontSize = 14.sp, fontWeight = FontWeight.Medium)
                        Slider(p.screenVol, { p = p.copy(screenVol = (it * 20).toInt() / 20f) }, valueRange = 0f..2f, onValueChangeFinished = { VoicePeople.put(full, p) })
                    }
                }
            }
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
    var delMsg by remember { mutableStateOf<VoiceMsg?>(null) }
    delMsg?.let { d ->
        ConfirmDialog("Delete ${d.from}'s message for everyone?", d.text.take(140), "Delete", danger = true, onDismiss = { delMsg = null }) { v.deleteText(d.id); delMsg = null }
    }
    val link = MaterialTheme.colorScheme.primary
    Column(modifier) {
        LazyColumn(Modifier.weight(1f).fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp), state = list, verticalArrangement = Arrangement.spacedBy(3.dp)) {
            items(v.log.toList()) { m ->
                if (m.sys) Text(linked(m.text), fontSize = 13.sp, color = muted())
                else Text(androidx.compose.ui.text.buildAnnotatedString {
                    val who = m.from.ifEmpty { "Server" }
                    pushStyle(androidx.compose.ui.text.SpanStyle(fontWeight = FontWeight.Bold))
                    append(when {
                        m.private && m.mine -> "You → ${m.to} (private)"
                        m.private -> "$who (private)"
                        m.to.isNotEmpty() -> "$who → ${m.to}"
                        else -> who
                    })
                    pop(); append(": "); appendLinked(m.text, link)
                }, fontSize = 13.sp, modifier = Modifier.combinedClickable(
                    enabled = (!m.mine && m.from.isNotEmpty()) || (v.moderator && m.id != 0L),
                    onLongClick = if (v.moderator && m.id != 0L) ({ delMsg = m }) else null,
                ) {
                    if (!m.mine) v.users.entries.firstOrNull { it.value.s("name") == m.from }?.let { (s, u) -> v.target = VoiceTarget(session = s, name = u.s("name").substringBefore("@")) }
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
