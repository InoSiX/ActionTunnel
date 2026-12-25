package app.actiontunnel

import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.combinedClickable
import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.content.pm.ActivityInfo
import android.content.res.Configuration
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.VolumeOff
import androidx.compose.material.icons.automirrored.outlined.VolumeUp
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Bookmarks
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material.icons.outlined.Forward10
import androidx.compose.material.icons.outlined.Fullscreen
import androidx.compose.material.icons.outlined.FullscreenExit
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.MusicNote
import androidx.compose.material.icons.outlined.Pause
import androidx.compose.material.icons.outlined.Person
import androidx.compose.material.icons.outlined.PersonAdd
import androidx.compose.material.icons.outlined.PlayArrow
import androidx.compose.material.icons.outlined.PlayCircle
import androidx.compose.material.icons.outlined.Replay10
import androidx.compose.material3.Checkbox
import androidx.compose.material3.AssistChip
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.DialogWindowProvider
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.media3.common.MediaItem
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.ui.PlayerView
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import org.json.JSONObject
import kotlin.math.abs
import kotlin.math.max
import kotlin.math.roundToInt

/**
 * The media player (watch together) natively, 0.8.2: it was the web interface's "pop/rooms" and
 * "pop/watch" pages in a WebView, where full screen did not work. The rooms are the same ones
 * the web interface and the Windows app use (watch.go on the device that hosts chat): the host
 * chooses what plays and plays, pauses, seeks and sets the speed; everyone follows the room's
 * timeline on the shared clock (as views-watch.js does it) and each phone streams the file
 * itself, through MediaPlay's local address, into ExoPlayer (Media3, already in the app with
 * ComposeMediaPlayer), which also plays MKV and AVI.
 */
object Rooms {
    /** The device that keeps the rooms: the chat role's holder, else the Cluster Master. */
    fun hub(): String = AppState.site.a("svcRoles").objs().firstOrNull { it.s("role") == "chat" }?.s("holder")?.ifEmpty { null } ?: relayHolderId()
    private val MEDIA = Regex("(?i)\\.(mp4|mkv|webm|mov|m4v|avi|wmv|ts|mpe?g|mp3|flac|wav|aac|ogg|opus|m4a)$")
    private val AUDIO = Regex("(?i)\\.(mp3|flac|wav|aac|ogg|opus|m4a)$")
    fun media(n: String) = MEDIA.containsMatchIn(n)
    fun audio(n: String) = AUDIO.containsMatchIn(n)
    fun fmt(sec: Double): String {
        val s = max(0, sec.toLong()); val h = s / 3600; val m = s % 3600 / 60; val x = s % 60
        return if (h > 0) "%d:%02d:%02d".format(h, m, x) else "%d:%02d".format(m, x)
    }
    fun title(r: JSONObject) = r.s("title").ifEmpty { r.s("name") }.ifEmpty { "Nothing chosen yet" }
    fun who(nick: String) = nick.substringBefore("@")
    /** "six (SiX-PC)": the same account on two devices tells apart */
    fun whoAt(nick: String) = if (nick.contains("@")) "${nick.substringBefore("@")} (${nick.substringAfter("@")})" else nick

    /** A new room, the caller its host; gives back its id. */
    suspend fun create(loc: String, title: String = ""): String =
        AppState.api("POST", "/api/watch", jobj("loc" to loc, "title" to title, "device" to AppState.me.s("device")), hub()).s("id")
    fun open(id: String) = AppState.go("more", "watch/$id")

    @Volatile private var lastVideoPlayingAt = 0L
    fun markVideoPlaying() { lastVideoPlayingAt = System.currentTimeMillis() }
    fun clearVideoPlaying() { lastVideoPlayingAt = 0L }
    fun isVideoPlaying(): Boolean = System.currentTimeMillis() - lastVideoPlayingAt < 5_000L
}

// ---------- the open rooms, and Create room ----------

@Composable
fun RoomsScreen() {
    var rooms by remember { mutableStateOf<List<JSONObject>?>(null) }
    var err by remember { mutableStateOf("") }
    var pick by remember { mutableStateOf(false) }
    Every(5000) {
        try { rooms = AppState.api("GET", "/api/watch", null, Rooms.hub()).a("rooms").objs(); err = "" }
        catch (e: Exception) { err = e.message ?: "The rooms could not be loaded" }
    }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        item {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("Rooms", style = MaterialTheme.typography.titleMedium, modifier = Modifier.weight(1f))
                if (AppState.canAny("files.read")) Button({ pick = true }) { Icon(Icons.Outlined.Add, null, Modifier.size(18.dp)); Spacer(Modifier.width(6.dp)); Text("Create room") }
            }
            Text("Watch a video or listen to music from a published folder together. Whoever creates the room chooses what plays and plays, pauses and seeks for everyone; the others follow. Each room has its own chat.",
                fontSize = 13.sp, color = muted(), modifier = Modifier.padding(top = 4.dp))
        }
        if (err.isNotEmpty()) item { Banner(err, crit()) }
        val l = rooms
        when {
            l == null -> if (err.isEmpty()) item { Row(verticalAlignment = Alignment.CenterVertically) { CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp); Text("  Looking for open rooms…", color = muted()) } }
            l.isEmpty() -> item { Empty("No rooms are open. Create one to watch or listen together.") }
            else -> items(l, key = { it.s("id") }) { r ->
                Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp)).background(MaterialTheme.colorScheme.surface)
                    .border(1.dp, MaterialTheme.colorScheme.outline, RoundedCornerShape(14.dp)).clickable { Rooms.open(r.s("id")) }.padding(12.dp),
                    verticalAlignment = Alignment.CenterVertically) {
                    Icon(if (Rooms.audio(r.s("name"))) Icons.Outlined.MusicNote else Icons.Outlined.PlayCircle, null, tint = MaterialTheme.colorScheme.primary)
                    Column(Modifier.weight(1f).padding(horizontal = 10.dp)) {
                        Text(Rooms.title(r), fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        val n = r.a("members").length()
                        Text(listOfNotNull(if (r.s("title").isNotEmpty() && r.s("name").isNotEmpty()) r.s("name") else null,
                            "${Rooms.who(r.s("host"))} hosts", if (n == 1) "1 person" else "$n people",
                            if (r.s("loc").isEmpty()) "waiting for the host to choose" else if (r.b("playing")) "playing" else "paused").joinToString(" · "),
                            fontSize = 12.sp, color = muted(), maxLines = 2, overflow = TextOverflow.Ellipsis)
                    }
                    Button({ Rooms.open(r.s("id")) }) { Text("Join") }
                }
            }
        }
    }
    if (pick) MediaPicker("Create a room", "Create room", allowNone = true, askName = true, onDismiss = { pick = false }) { loc, title ->
        val id = Rooms.create(loc, title); pick = false; Rooms.open(id)
    }
}

/**
 * Choosing a video or music file from the published folders (subfolders can be opened).
 * allowNone: the room may open with nothing chosen yet. askName: also asks for the room's name.
 */
@Composable
fun MediaPicker(title: String, ok: String, allowNone: Boolean, askName: Boolean, onDismiss: () -> Unit, onOk: suspend (loc: String, name: String) -> Unit) {
    var roots by remember { mutableStateOf<List<Pair<String, String>>?>(null) }
    var base by remember { mutableStateOf("") }
    val sub = remember { mutableStateListOf<String>() }
    var entries by remember { mutableStateOf<List<JSONObject>?>(null) }
    var lerr by remember { mutableStateOf("") }
    var pick by remember { mutableStateOf("") }
    var name by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var rootMenu by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        roots = try {
            AppState.api("GET", "/api/fs/roots").a("nodes").objs().filter { it.b("online", true) }
                .flatMap { n -> n.a("folders").strs().map { f -> "n/${n.s("id")}/$f" to "${n.s("name")} › $f" } }
        } catch (e: Exception) { lerr = e.message ?: ""; emptyList() }
        if (base.isEmpty()) base = roots?.firstOrNull()?.first ?: ""
    }
    val here = base + sub.joinToString("") { "/$it" }
    LaunchedEffect(here) {
        if (base.isEmpty()) return@LaunchedEffect
        entries = null
        entries = try {
            val e = AppState.api("GET", "/api/fs/list?loc=" + enc(here)).a("entries").objs()
            val nas = SysDirs.isNasLoc(here)
            e.filter { it.b("dir") && SysDirs.ok(it, nas) }.sortedBy { it.s("name").lowercase() } + e.filter { !it.b("dir") && Rooms.media(it.s("name")) }.sortedBy { it.s("name").lowercase() }
        } catch (x: Exception) { lerr = x.message ?: ""; emptyList() }
    }
    AppDialog(onDismissRequest = onDismiss, title = { Text(title) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (askName) OutlinedTextField(name, { name = it.take(60) }, label = { Text("Room name (optional)") }, singleLine = true, modifier = Modifier.fillMaxWidth())
                val rl = roots
                when {
                    rl == null -> CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                    rl.isEmpty() -> Text(if (allowNone) "No published folder is online. You can open the room now and choose what plays later." else "No published folder is online.", fontSize = 13.sp, color = warnC())
                    else -> {
                        Box {
                            OutlinedButton({ rootMenu = true }, Modifier.fillMaxWidth()) {
                                Icon(Icons.Outlined.FolderOpen, null, Modifier.size(18.dp)); Spacer(Modifier.width(6.dp))
                                Text(rl.find { it.first == base }?.second ?: "Published folder", maxLines = 1, overflow = TextOverflow.Ellipsis)
                            }
                            DropdownMenu(rootMenu, { rootMenu = false }) {
                                rl.forEach { (k, l) -> DropdownMenuItem({ Text(l) }, { rootMenu = false; base = k; sub.clear() }) }
                            }
                        }
                        if (sub.isNotEmpty()) Row(verticalAlignment = Alignment.CenterVertically) {
                            TextButton({ sub.removeAt(sub.size - 1) }) { Icon(Icons.AutoMirrored.Outlined.ArrowBack, null, Modifier.size(16.dp)); Text(" Up") }
                            Text(sub.joinToString(" / "), fontSize = 12.sp, color = muted(), maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                        val es = entries
                        Box(Modifier.fillMaxWidth().heightIn(min = 80.dp, max = 300.dp)) {
                            when {
                                es == null -> CircularProgressIndicator(Modifier.size(20.dp).align(Alignment.Center), strokeWidth = 2.dp)
                                es.isEmpty() -> Text(lerr.ifEmpty { "No video or music here." }, fontSize = 13.sp, color = muted())
                                else -> LazyColumn {
                                    items(es, key = { (if (it.b("dir")) "d:" else "f:") + it.s("name") }) { e ->
                                        val loc = "$here/${e.s("name")}"
                                        Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp))
                                            .background(if (loc == pick) MaterialTheme.colorScheme.primary.copy(alpha = 0.15f) else Color.Transparent)
                                            .clickable { if (e.b("dir")) sub.add(e.s("name")) else pick = loc }.padding(horizontal = 6.dp, vertical = 9.dp),
                                            verticalAlignment = Alignment.CenterVertically) {
                                            Icon(if (e.b("dir")) Icons.Outlined.Folder else if (Rooms.audio(e.s("name"))) Icons.Outlined.MusicNote else Icons.Outlined.PlayCircle, null, Modifier.size(18.dp),
                                                tint = if (e.b("dir")) muted() else MaterialTheme.colorScheme.primary)
                                            Text(e.s("name"), Modifier.weight(1f).padding(horizontal = 8.dp), fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                            if (!e.b("dir")) Text(bytesText(e.l("size")), fontSize = 11.sp, color = muted())
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
                Text(if (pick.isEmpty()) (if (allowNone) "Nothing chosen yet: you can also choose once everyone is there." else "Choose a video or music file.") else "Plays: " + pick.substringAfterLast('/'),
                    fontSize = 12.sp, color = muted())
            }
        },
        confirmButton = {
            TextButton({
                busy = true
                AppState.scope.launch { try { onOk(pick, name.trim()) } catch (e: Exception) { AppState.toast(e.message ?: "It did not work") } finally { busy = false } }
            }, enabled = !busy && (allowNone || pick.isNotEmpty())) { Text(ok) }
        },
        dismissButton = { TextButton(onDismiss) { Text("Cancel") } })
}

// ---------- a room ----------

/** One room on this phone: its state from the long poll, the shared clock, chat and the player. */
class RoomSession(val id: String) {
    val hub = Rooms.hub()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    var room by mutableStateOf<JSONObject?>(null)
    var ended by mutableStateOf("")
    private val playErrState = mutableStateOf("")
    var playErr: String
        get() = playErrState.value
        set(v) { if (v.isNotEmpty()) Diag.log("player", v); playErrState.value = v }
    var buffering by mutableStateOf(false)
    var posMs by mutableLongStateOf(0L)
    var durMs by mutableLongStateOf(0L)
    var muted by mutableStateOf(false)
    val msgs = mutableStateListOf<JSONObject>()
    private var ver = 0L
    private var off = 0L
    private var synced = false
    private var loc: String? = null
    private var lastJump = 0L
    private var startFor = ""
    private var startJob: Job? = null
    private var seq = 0L
    private var chan = ""
    private var closed = false
    private var fails = 0
    private var failAt = 0L
    // 0.8.6: a jump to catch up lands a little ahead of the room, and this player waits there,
    // paused, until the room reaches it. Jumping straight to the room's spot never caught up when
    // a jump took more than a second to play (a big file over the tunnel): by the time the picture
    // was back the room had moved on again, so the player jumped again, and again.
    private var park = -1.0
    private var parkFor = ""
    private var parkJob: Job? = null
    private var jumpAt = 0L
    private var jumpCost = 1000L // how long a jump takes to play on this phone (ms), smoothed

    /** 0.8.6: how long a seek takes here, for the room to wait that long before everyone starts. */
    private val seekArg get() = if (jumpMeasured) "&seek=$jumpCost" else ""
    private var jumpMeasured = false

    // 0.8.6: ready to play after 1 s of picture instead of ExoPlayer's 2.5 s, so a seek on slow
    // Wi-Fi is back sooner; the buffer still fills to 50 s while it plays
    // the phone's own decoders first; Dolby, DTS and TrueHD sound most phones lack goes to FFmpeg
    val player: ExoPlayer = ExoPlayer.Builder(AppState.ctx).setRenderersFactory(
        androidx.media3.exoplayer.DefaultRenderersFactory(AppState.ctx).setExtensionRendererMode(androidx.media3.exoplayer.DefaultRenderersFactory.EXTENSION_RENDERER_MODE_ON)
    ).setLoadControl(
        androidx.media3.exoplayer.DefaultLoadControl.Builder().setBufferDurationsMs(50_000, 50_000, 1_000, 2_000).build()
    ).build().apply {
        addListener(object : Player.Listener {
            override fun onPlayerError(error: PlaybackException) {
                Diag.log("player", "${error.errorCodeName}: ${error.cause?.message ?: error.message}")
                // a dropped stream (the phone's network changed, or the app was in the background)
                // is opened again by itself; a format the phone cannot play is said at once
                val now = android.os.SystemClock.elapsedRealtime()
                if (now - failAt > 60_000) fails = 0
                failAt = now; fails++
                if (error.errorCode in 2000..2999 && fails <= 5) scope.launch { delay(1500L * fails); reload() }
                else playErr = "This file cannot be played here: " + (error.cause?.message ?: error.errorCodeName)
            }
            override fun onPlaybackStateChanged(state: Int) {
                buffering = state == Player.STATE_BUFFERING
                if (state == Player.STATE_READY) {
                    if (jumpAt > 0) {
                        val took = android.os.SystemClock.elapsedRealtime() - jumpAt
                        jumpCost = (if (jumpMeasured) (jumpCost + took) / 2 else took).coerceIn(300L, 15_000L); jumpAt = 0; jumpMeasured = true
                    }
                    durMs = duration.coerceAtLeast(0); follow(true)
                }
            }
        })
    }

    val amHost get() = room?.b("amHost") == true

    // Loops: a bookmark with an end can be ticked. The host's player plays the ticked ones one after
    // the other, earliest first, and starts over after the last (the same rules as views-watch.js).
    var marks by mutableStateOf<List<JSONObject>?>(null)
    val loopOn = mutableStateListOf<String>()
    private var loopCur: JSONObject? = null
    private var loopLast = -1.0
    private var loopJump = -1.0
    private var loopJumpUntil = 0L

    private fun loops() = marks.orEmpty().filter { it.d("end") > it.d("t") && it.s("id") in loopOn }
        .sortedWith(compareBy<JSONObject>({ it.d("t") }, { it.d("end") }, { it.s("id") }))

    /** The bookmarks as the device gave them last. */
    fun takeMarks(list: List<JSONObject>) {
        marks = list
        loopOn.removeAll { id -> list.none { it.s("id") == id && it.d("end") > it.d("t") } }
        loopCur = loopCur?.let { c -> list.firstOrNull { it.s("id") == c.s("id") && it.d("end") > it.d("t") } }
        if (loopOn.isEmpty()) loopCur = null
    }

    /** Ticking the first box starts that loop; ticking another only puts it in the queue. */
    fun tickLoop(m: JSONObject, on: Boolean) {
        val idle = loops().isEmpty() && loopCur == null
        if (!on) { loopOn.remove(m.s("id")); if (loopOn.isEmpty()) loopCur = null; return }
        loopOn.add(m.s("id"))
        if (!idle) return
        loopCur = m; loopLast = -1.0
        val pos = player.currentPosition / 1000.0
        if (pos < m.d("t") || pos >= m.d("end")) loopTo(m)
    }

    /** The host went to a bookmark: a ticked one is the loop that plays now. */
    fun loopFrom(m: JSONObject) { if (m.s("id") in loopOn) loopCur = m; loopLast = -1.0 }

    private fun loopTo(m: JSONObject) {
        loopCur = m; loopLast = -1.0; loopJump = m.d("t"); loopJumpUntil = android.os.SystemClock.elapsedRealtime() + 4000
        ctl("seek", "pos" to m.d("t"))
    }

    private fun loopLook() {
        val r = room ?: return
        val over = player.playbackState == Player.STATE_ENDED
        if (closed || !amHost || loopOn.isEmpty() || !r.b("playing") || (!player.isPlaying && !over)) return
        val pos = player.currentPosition / 1000.0
        if (loopJump >= 0) {
            if (kotlin.math.abs(pos - loopJump) > 1.5 && android.os.SystemClock.elapsedRealtime() < loopJumpUntil) return
            loopJump = -1.0; loopLast = pos; return
        }
        val last = loopLast; loopLast = pos
        if (last < 0 || pos - last <= 0 || pos - last > 3) return // only playing on counts, not a jump by hand
        fun stop(m: JSONObject) = if (durMs > 0) minOf(m.d("end"), durMs / 1000.0 - 0.3) else m.d("end")
        fun passed(m: JSONObject) = last < stop(m) && pos >= stop(m)
        val all = loops()
        val c = loopCur
        // inside the loop being played only its own end counts; elsewhere the end of any ticked loop
        val done = (if (c != null && pos >= c.d("t") - 0.5 && last < stop(c)) c.takeIf { passed(it) } else all.firstOrNull { passed(it) }) ?: return
        val next = all.firstOrNull { it.d("t") > done.d("t") || (it.d("t") == done.d("t") && (it.d("end") > done.d("end") || (it.d("end") == done.d("end") && it.s("id") > done.s("id")))) }
            ?: all.firstOrNull() ?: return
        loopTo(next)
    }

    /** The file opened again at the room's spot (after a dropped stream, or Try again). */
    fun reload() { val r = room ?: return; if (closed) return; loc = null; load(r); follow(true) }
    fun retry() { fails = 0; reload() }
    /** Back on screen: open the file again if it failed meanwhile, and catch up with the room. */
    fun resume() { if (closed) return; if (playErr.isNotEmpty() || player.playbackState == Player.STATE_IDLE) retry() else follow(true) }

    fun start() {
        // 0.8.2: the room keeps going while another app is in front (voice, the home screen), instead
        // of the phone freezing the app and the room going on without it
        RoomService.start(AppState.ctx)
        scope.launch { roomLoop() }
        scope.launch { clockLoop() }
        scope.launch {
            var n = 0
            while (isActive) {
                delay(250)
                posMs = player.currentPosition
                if (player.duration > 0) durMs = player.duration
                val r = room
                if (!closed && r != null && r.s("loc").isNotEmpty() && (r.b("playing") || player.isPlaying)) {
                    Rooms.markVideoPlaying()
                }
                loopLook()
                if (++n % 2 == 0) follow(false)
            }
        }
    }

    private suspend fun roomLoop() {
        var first = true
        while (!closed) {
            val r = try {
                AppState.api("GET", "/api/watch/room?id=${enc(id)}&ver=${if (first) 0 else ver}&wait=${if (first) 0 else 1}$seekArg", null, hub)
            } catch (e: ApiError) {
                if (closed) return
                // the room closed, or the host removed this person from it
                if (e.code == 404 || e.code == 403) { end(e.message ?: "The room has closed"); return }
                delay(3000); continue
            } catch (e: Exception) { if (closed) return; delay(3000); continue }
            if (closed) return
            if (!synced) off = r.l("now") - System.currentTimeMillis()
            if (first) { first = false; chan = r.s("chan"); scope.launch { chatLoop() } }
            apply(r)
        }
    }

    /** This phone's clock against the room's, as NTP does it: the quickest of a few answers counts. */
    private suspend fun clockLoop() {
        while (!closed) {
            var best: Pair<Long, Long>? = null // rtt to offset
            repeat(4) {
                if (closed) return
                try {
                    val t0 = System.currentTimeMillis()
                    val r = AppState.api("GET", "/api/watch/room?id=${enc(id)}&ver=0&wait=0$seekArg", null, hub)
                    val t1 = System.currentTimeMillis()
                    val s = (t1 - t0) to (r.l("now") - (t0 + t1) / 2)
                    if (best == null || s.first < best!!.first) best = s
                } catch (_: Exception) {}
                delay(150)
            }
            best?.let { off = if (synced) (off + it.second) / 2 else it.second; synced = true }
            delay(if (synced) 30_000 else 5_000)
        }
    }

    private suspend fun chatLoop() {
        while (!closed) {
            val r = try {
                AppState.api("GET", "/api/chat?since=$seq&wait=${if (seq > 0) 1 else 0}&chans=${enc(chan)}", null, hub)
            } catch (e: Exception) { if (closed) return; delay(3000); continue }
            if (closed) return
            val new = r.a("msgs").objs().filter { it.l("seq") > seq && it.s("chan") == chan }
            // a "delete" line takes the one it names out of the view
            val gone = new.filter { it.s("kind") == "delete" }.mapNotNull { it.s("text").toLongOrNull() }.toSet()
            if (gone.isNotEmpty()) msgs.removeAll { it.l("seq") in gone }
            seq = max(seq, r.l("seq"))
            msgs.addAll(new.filter { it.s("kind") != "delete" && it.l("seq") !in gone }); while (msgs.size > 300) msgs.removeAt(0)
        }
    }

    fun delete(seqNo: Long) = scope.launch {
        try { AppState.api("DELETE", "/api/chat?seq=$seqNo", null, hub); msgs.removeAll { it.l("seq") == seqNo } } catch (e: Exception) { RtcNotice.say(e.message ?: "Not deleted") }
    }

    fun say(t: String) = scope.launch {
        try { AppState.api("POST", "/api/chat", jobj("chan" to chan, "text" to t), hub) } catch (e: Exception) { RtcNotice.say(e.message ?: "Not sent") }
    }

    /** A new state of the room, from the long poll or as the answer to one of the host's own actions. */
    private fun apply(r: JSONObject) {
        if (closed || (room != null && r.l("ver") < ver)) return
        room = r; ver = r.l("ver")
        if (r.s("loc") != loc) load(r)
        follow(true)
    }

    private fun load(r: JSONObject) {
        val l = r.s("loc")
        if (l != loc && loc != null) { marks = null; loopOn.clear(); loopCur = null }
        loc = l; playErr = ""; durMs = 0; posMs = 0; park = -1.0; parkJob?.cancel()
        if (l.isEmpty()) { player.stop(); player.clearMediaItems(); return }
        // each phone streams the file itself, from the device that has it
        player.setMediaItem(MediaItem.fromUri(MediaPlay.url(l)))
        player.playWhenReady = false
        player.prepare()
    }

    /**
     * Every player, the host's too, follows the room's timeline on the shared clock. Play and seek
     * start a second ahead: each player waits at the spot, paused, and starts at that instant.
     * While playing, a drift of more than 40 ms is evened out by playing up to 8 % faster or
     * slower; more than a second is closed with a jump.
     */
    private fun follow(force: Boolean) {
        val r = room ?: return
        if (closed || ended.isNotEmpty() || r.s("loc").isEmpty() || playErr.isNotEmpty()) return
        val p = player
        val st = p.playbackState
        if (st == Player.STATE_IDLE || (st != Player.STATE_READY && !force && st != Player.STATE_BUFFERING)) return
        val rt = r.d("rate", 1.0).let { if (it > 0) it else 1.0 }
        val now = System.currentTimeMillis() + off
        val playing = r.b("playing")
        val at = r.l("at"); val pos = r.d("pos")
        val wait = if (playing) at - now else 0L
        val target = pos + if (playing) max(0L, now - at) / 1000.0 * rt else 0.0
        val cur = p.currentPosition / 1000.0
        val dur = if (p.duration > 0) p.duration / 1000.0 else 0.0
        val jump = { t: Double ->
            val n = System.currentTimeMillis()
            if ((dur <= 0 || t < dur) && n - lastJump > 800) {
                lastJump = n; jumpAt = android.os.SystemClock.elapsedRealtime(); p.seekTo((t * 1000).toLong()); true
            } else false
        }
        val hold = { if (p.playWhenReady) p.playWhenReady = false }
        val speed = { x: Double -> if (abs(p.playbackParameters.speed - x) > 0.004) p.setPlaybackSpeed(x.toFloat()) }
        // a new timeline from the host (play, pause, seek, speed) drops a spot this player waits at
        val timeline = "$playing:$at:$pos:$rt"
        if (parkFor != timeline) { park = -1.0; parkJob?.cancel() }
        if (playing && wait > 25) {
            hold(); if (abs(cur - pos) > 0.05) jump(pos); speed(rt)
            val key = "${r.l("ver")}:$at"
            if (startFor != key) { startFor = key; startJob?.cancel(); startJob = scope.launch { delay(wait); if (room === r) follow(true) } }
            return
        }
        if (!playing) { hold(); if (abs(cur - target) > 0.25) jump(target); speed(rt); return }
        if (dur > 0 && target >= dur) { hold(); return }
        // waiting, paused, a little ahead of the room after a jump: start once the room gets here
        if (park >= 0) {
            if (target < park - 0.02) {
                hold(); speed(rt)
                parkJob?.cancel()
                parkJob = scope.launch { delay(((park - target) / rt * 1000).toLong()); if (room === r) follow(true) }
                return
            }
            park = -1.0
        }
        // still loading after a jump: let it start, and correct once it plays
        if (st == Player.STATE_BUFFERING) { if (!p.playWhenReady) p.playWhenReady = true; return }
        val diff = target - cur // more than 0: behind the room
        var want = rt
        if (diff > 1) {
            // behind: a jump takes about jumpCost to play here, so land past the room and wait there
            val ahead = target + (jumpCost / 1000.0 * 1.5 + 0.3) * rt
            if ((dur <= 0 || ahead < dur) && jump(ahead)) { park = ahead; parkFor = timeline; hold(); return }
            jump(target)
        }
        else if (diff < -1) jump(target)
        else if (abs(diff) > 0.04) want = rt * (1 + (diff * 0.5).coerceIn(-0.08, 0.08))
        speed((want * 100).roundToInt() / 100.0)
        if (!p.playWhenReady) p.playWhenReady = true
    }

    /** The host's actions go to everyone; the room answers with the new timeline, which every player follows. */
    fun ctl(op: String, vararg extra: Pair<String, Any?>) {
        if (!amHost && op != "leave") { RtcNotice.say("${Rooms.who(room?.s("host") ?: "")} hosts the room and plays, pauses and seeks for everyone"); return }
        scope.launch {
            try {
                val b = jobj("id" to id, "op" to op, "pos" to player.currentPosition / 1000.0, "device" to AppState.me.s("device"))
                extra.forEach { b.put(it.first, it.second) }
                val r = AppState.api("POST", "/api/watch/ctl", b, hub)
                if (r.has("id")) apply(r)
            } catch (e: Exception) { RtcNotice.say(e.message ?: "It did not work") }
        }
    }

    var vol by mutableStateOf(1f)
    fun playPause() { val r = room ?: return; if (r.s("loc").isEmpty()) return; ctl(if (r.b("playing")) "pause" else "play") }
    fun skip(sec: Double) = ctl("seek", "pos" to (player.currentPosition / 1000.0 + sec).coerceIn(0.0, if (durMs > 0) durMs / 1000.0 else 1e9))
    fun toggleMute() { muted = !muted; player.volume = if (muted) 0f else vol }
    fun setVolume(v: Float) { vol = v.coerceIn(0f, 1f); muted = vol <= 0f; player.volume = if (muted) 0f else vol }

    private fun end(why: String) { ended = why; try { player.pause() } catch (_: Exception) {} }

    fun endRoom(onDone: () -> Unit) {
        if (!amHost) { RtcNotice.say("${Rooms.who(room?.s("host") ?: "")} hosts the room"); return }
        val dev = AppState.me.s("device")
        AppState.scope.launch {
            try {
                AppState.api("POST", "/api/watch/ctl", jobj("id" to id, "op" to "end", "pos" to 0.0, "device" to dev), hub)
                onDone()
            } catch (e: Exception) { RtcNotice.say(e.message ?: "It did not work") }
        }
    }

    fun close() {
        if (closed) return
        closed = true
        Rooms.clearVideoPlaying()
        startJob?.cancel(); scope.cancel()
        try { player.release() } catch (_: Exception) {}
        MediaPlay.forget()
        RoomService.stop(AppState.ctx)
        NativeVoice.stop("room:$id")
        val dev = AppState.me.s("device"); val c = chan
        AppState.scope.launch {
            try { AppState.api("POST", "/api/watch/ctl", jobj("id" to id, "op" to "leave", "device" to dev), hub) } catch (_: Exception) {}
            if (c.isNotEmpty()) try { AppState.api("POST", "/api/chat", jobj("chan" to c, "text" to "/part"), hub) } catch (_: Exception) {}
        }
    }
}

private fun Context.activity(): Activity? { var c: Context? = this; while (c is ContextWrapper) { if (c is Activity) return c; c = c.baseContext }; return null }

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun RoomScreen(id: String, onClose: () -> Unit) {
    val s = remember(id) { RoomSession(id).also { it.start() } }
    DisposableEffect(s) { onDispose { s.close() } }
    // back from another app (the home screen): open the file again if it failed, and catch up
    val owner = androidx.lifecycle.compose.LocalLifecycleOwner.current
    DisposableEffect(owner, s) {
        val o = androidx.lifecycle.LifecycleEventObserver { _, e -> if (e == androidx.lifecycle.Lifecycle.Event.ON_START) s.resume() }
        owner.lifecycle.addObserver(o); onDispose { owner.lifecycle.removeObserver(o) }
    }
    val ctx = LocalContext.current
    var full by remember { mutableStateOf(false) }
    var controls by remember { mutableStateOf(true) }
    var touched by remember { mutableLongStateOf(0L) }
    var panel by remember { mutableStateOf("chat") }
    var pickMedia by remember { mutableStateOf(false) }
    var marks by remember { mutableStateOf(false) }
    var rename by remember { mutableStateOf(false) }
    var menu by remember { mutableStateOf(false) }
    var endAsk by remember { mutableStateOf(false) }
    var invite by remember { mutableStateOf(false) }
    var memberAsk by remember { mutableStateOf<Pair<String, JSONObject>?>(null) }
    var diag by remember { mutableStateOf(false) }
    val r = s.room
    val audio = Rooms.audio(r?.s("name") ?: "")
    // full screen turns a video sideways; leaving it gives the phone its own way back
    LaunchedEffect(full) {
        ctx.activity()?.requestedOrientation = if (full && !audio) ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE else ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
    }
    DisposableEffect(Unit) { onDispose { ctx.activity()?.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED } }
    // the controls hide after 3 quiet seconds while it plays
    LaunchedEffect(controls, touched, r?.b("playing")) { if (controls && r?.b("playing") == true) { delay(3000); controls = false } }
    Dialog({ if (full) full = false else onClose() }, DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        val landscape = LocalConfiguration.current.orientation == Configuration.ORIENTATION_LANDSCAPE
        val immersive = full || landscape
        val view = LocalView.current
        val window = (view.parent as? DialogWindowProvider)?.window
        LaunchedEffect(immersive, window) {
            window?.let { w ->
                w.setSoftInputMode(android.view.WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE)
                WindowCompat.getInsetsController(w, view).apply {
                    systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
                    if (immersive) hide(WindowInsetsCompat.Type.systemBars()) else show(WindowInsetsCompat.Type.systemBars())
                }
            }
        }
        DisposableEffect(Unit) { view.keepScreenOn = true; onDispose { view.keepScreenOn = false } }
        Column(Modifier.fillMaxSize().background(if (immersive) Color.Black else MaterialTheme.colorScheme.background)
            .then(if (immersive) Modifier else Modifier.systemBarsPadding()).imePadding()) {
            if (!immersive) Row(Modifier.fillMaxWidth().padding(end = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                IconButton(onClose) { Icon(Icons.AutoMirrored.Outlined.ArrowBack, "Leave the room") }
                Column(Modifier.weight(1f)) {
                    Text(if (r == null) "Joining the room…" else Rooms.title(r), fontWeight = FontWeight.SemiBold, fontSize = 16.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    if (r != null) Text("${Rooms.who(r.s("host"))} hosts · ${r.a("members").length().let { if (it == 1) "1 person" else "$it people" }}${if (r.b("amHost")) " · you play and pause for everyone" else ""}",
                        fontSize = 12.sp, color = muted(), maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                if (r?.s("loc")?.isNotEmpty() == true) IconButton({ marks = true }) { Icon(Icons.Outlined.Bookmarks, "Bookmarks") }
                if (s.amHost) IconButton({ pickMedia = true }) { Icon(Icons.Outlined.FolderOpen, "Change what plays") }
                Box {
                    IconButton({ menu = true }) { Icon(Icons.Outlined.MoreVert, "More") }
                    DropdownMenu(menu, { menu = false }) {
                        DropdownMenuItem({ Text("Diagnostics") }, { menu = false; diag = true })
                        if (s.amHost) DropdownMenuItem({ Text("Rename the room") }, { menu = false; rename = true })
                        if (s.amHost) DropdownMenuItem({ Text("End the room for everyone", color = crit()) }, { menu = false; endAsk = true })
                    }
                }
            }
            // the picture, with its controls over it
            Box(Modifier.fillMaxWidth().then(if (immersive) Modifier.weight(1f) else Modifier.aspectRatio(16f / 9f)).background(Color.Black)
                .clickable(interactionSource = null, indication = null) { controls = !controls; touched = System.currentTimeMillis() }) {
                AndroidView({ c -> PlayerView(c).apply { useController = false; player = s.player; keepScreenOn = true } }, Modifier.fillMaxSize())
                if (audio && s.playErr.isEmpty()) Column(Modifier.align(Alignment.Center), horizontalAlignment = Alignment.CenterHorizontally) {
                    Icon(Icons.Outlined.MusicNote, null, Modifier.size(72.dp), tint = Color.White)
                    Text(r?.s("name") ?: "", color = Color.White, fontSize = 14.sp, textAlign = TextAlign.Center, modifier = Modifier.padding(horizontal = 24.dp))
                }
                val cover: (@Composable () -> Unit)? = when {
                    s.ended.isNotEmpty() -> { { Text("The room has closed for you.\n${s.ended}", color = Color.White, textAlign = TextAlign.Center, fontSize = 14.sp) } }
                    r == null -> { { CircularProgressIndicator(color = Color.White) } }
                    r.s("loc").isEmpty() -> { {
                        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            if (r.b("amHost")) {
                                Text("Nothing is playing yet. Choose a video or music file from a published folder; everyone in the room sees it at once.", color = Color.White, textAlign = TextAlign.Center, fontSize = 14.sp)
                                Button({ pickMedia = true }) { Icon(Icons.Outlined.FolderOpen, null, Modifier.size(18.dp)); Text("  Choose what to play") }
                            } else {
                                CircularProgressIndicator(color = Color.White)
                                Text("Waiting for ${Rooms.who(r.s("host"))}, who hosts the room, to choose what to play. Chat works meanwhile.", color = Color.White, textAlign = TextAlign.Center, fontSize = 14.sp)
                            }
                        }
                    } }
                    s.playErr.isNotEmpty() -> { {
                        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            Text(s.playErr, color = Color(0xFFFF8A80), textAlign = TextAlign.Center, fontSize = 14.sp)
                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                Button({ s.retry() }) { Text("Try again") }
                                if (r.b("amHost")) OutlinedButton({ pickMedia = true }) { Text("Choose another file", color = Color.White) }
                            }
                        }
                    } }
                    s.buffering -> { { CircularProgressIndicator(color = Color.White) } }
                    else -> null
                }
                if (cover != null) Box(Modifier.align(Alignment.Center).padding(24.dp)) { cover() }
                if ((controls || r?.b("playing") != true) && r != null && r.s("loc").isNotEmpty() && s.ended.isEmpty())
                    RoomBar(s, r, full, Modifier.align(Alignment.BottomCenter), onFull = { full = !full; touched = System.currentTimeMillis() }) { touched = System.currentTimeMillis() }
                if (immersive && (controls || NativeVoice.held) && NativeVoice.owner == "room:$id" && NativeVoice.connected) TalkButton(Modifier.align(Alignment.TopEnd).padding(12.dp), onDark = true)
                if (immersive) IconButton(onClose, Modifier.align(Alignment.TopStart).padding(4.dp)) { if (controls) Icon(Icons.AutoMirrored.Outlined.ArrowBack, "Leave the room", tint = Color.White) }
                if (RtcNotice.text.isNotEmpty()) Text(RtcNotice.text, Modifier.align(Alignment.TopCenter).padding(12.dp).background(Color(0xDD202428), RoundedCornerShape(10.dp)).padding(horizontal = 14.dp, vertical = 10.dp), color = Color.White, fontSize = 13.sp)
            }
            if (!immersive && r != null) {
                // wraps, so Invite drops to a second line on a narrow phone or with large text
                FlowRow(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    FilterChip(panel == "chat", { panel = "chat" }, { Text("Chat") })
                    FilterChip(panel == "people", { panel = "people" }, { Text("People (${r.a("members").length()})") })
                    // 0.8.7: the room's voice, in the app (it was Mumla before)
                    val inVoice = NativeVoice.owner == "room:$id" && NativeVoice.connected
                    FilterChip(panel == "voice", { panel = "voice" }, { Text(if (inVoice) "Voice ●" else "Voice") })
                    if (s.ended.isEmpty()) AssistChip({ invite = true }, { Text("Invite") }, leadingIcon = { Icon(Icons.Outlined.PersonAdd, null, Modifier.size(18.dp)) })
                }
                Box(Modifier.weight(1f).fillMaxWidth().padding(horizontal = 12.dp)) {
                    if (panel == "voice") RoomVoicePanel(id, r.s("voice"))
                    else if (panel == "chat") RoomChat(s, r) else RoomPeople(s, r, { endAsk = true }) { op, m -> memberAsk = op to m }
                }
            }
        }
        // Auto-place the user in the room's voice channel once when joining Watch Together
        var autoJoinedVoice by remember(id) { mutableStateOf(false) }
        val roomVoice = r?.s("voice") ?: ""
        LaunchedEffect(roomVoice) {
            if (!autoJoinedVoice && roomVoice.isNotEmpty() && NativeVoice.owner != "room:$id") {
                autoJoinedVoice = true
                NativeVoice.start("room:$id", roomVoice)
            }
        }
        if (invite) WatchInviteDialog(id, s.hub) { invite = false }
        if (diag) DiagDialog("Watch Together room", "File: ${r?.s("name")}\nPlayer error: ${s.playErr}\nBuffering: ${s.buffering}") { diag = false }
        if (pickMedia) MediaPicker("Change what plays", "Play this", allowNone = false, askName = false, onDismiss = { pickMedia = false }) { loc, _ ->
            pickMedia = false; s.ctl("media", "loc" to loc)
        }
        if (rename && r != null) {
            var t by remember { mutableStateOf(r.s("title").ifEmpty { r.s("name") }) }
            AppDialog(onDismissRequest = { rename = false }, title = { Text("Rename the room") },
                text = { OutlinedTextField(t, { t = it.take(60) }, label = { Text("Room name") }, singleLine = true, placeholder = { Text(r.s("name")) }) },
                confirmButton = { TextButton({ rename = false; s.ctl("rename", "title" to t.trim()) }) { Text("Save") } },
                dismissButton = { TextButton({ rename = false }) { Text("Cancel") } })
        }
        if (endAsk) ConfirmDialog("End the room for everyone?", "Everyone in it leaves its picture and chat.", "End room", danger = true, onDismiss = { endAsk = false }) { endAsk = false; s.endRoom(onClose) }
        memberAsk?.let { (op, m) ->
            val n = Rooms.who(m.s("nick"))
            if (op == "host") ConfirmDialog("Make $n the host?", "They will play, pause and choose what plays for everyone; you will follow like the others.", "Make host", onDismiss = { memberAsk = null }) { memberAsk = null; s.ctl("host", "nick" to m.s("nick")) }
            else ConfirmDialog("Remove $n from the room?", "They leave its picture, chat and voice, and cannot come back to this room.", "Remove", danger = true, onDismiss = { memberAsk = null }) { memberAsk = null; s.ctl("kick", "nick" to m.s("nick")) }
        }
        if (marks && r != null) RoomMarks(s, r) { marks = false }
    }
}

/** The bar over the picture: the host's play, pause, seek and speed; everyone's mute and full screen. */
@Composable
private fun RoomBar(s: RoomSession, r: JSONObject, full: Boolean, modifier: Modifier, onFull: () -> Unit, onTouch: () -> Unit) {
    val host = r.b("amHost")
    var drag by remember { mutableStateOf<Float?>(null) }
    var rateMenu by remember { mutableStateOf(false) }
    val dur = s.durMs.coerceAtLeast(1)
    Column(modifier.fillMaxWidth().background(Color(0x99000000)).padding(horizontal = 8.dp)) {
        Slider(drag ?: (s.posMs.toFloat() / dur).coerceIn(0f, 1f), { if (host) { drag = it; onTouch() } },
            onValueChangeFinished = { drag?.let { s.ctl("seek", "pos" to it * dur / 1000.0) }; drag = null }, enabled = host && s.durMs > 0,
            colors = SliderDefaults.colors(thumbColor = Color.White, activeTrackColor = Color.White, inactiveTrackColor = Color(0x55FFFFFF),
                disabledThumbColor = Color(0xCCFFFFFF), disabledActiveTrackColor = Color(0xCCFFFFFF), disabledInactiveTrackColor = Color(0x44FFFFFF)),
            modifier = Modifier.heightIn(max = 28.dp))
        // A phone held upright cannot fit the time and the volume slider beside the buttons (the time
        // was squeezed to one character per line): there they share a line above the buttons.
        BoxWithConstraints(Modifier.fillMaxWidth()) {
            val wide = maxWidth >= 600.dp
            val time = "${Rooms.fmt((drag?.times(dur) ?: s.posMs.toFloat()) / 1000.0)} / ${Rooms.fmt(s.durMs / 1000.0)}"
            Column {
                val volume: @Composable (Modifier) -> Unit = { m ->
                    Slider(if (s.muted) 0f else s.vol, { s.setVolume(it); onTouch() },
                        colors = SliderDefaults.colors(thumbColor = Color.White, activeTrackColor = Color.White, inactiveTrackColor = Color(0x55FFFFFF)),
                        modifier = m.heightIn(max = 28.dp))
                }
                if (!wide) Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(time, color = Color.White, fontSize = 12.sp, maxLines = 1, modifier = Modifier.weight(1f).padding(start = 8.dp))
                    volume(Modifier.width(140.dp).padding(end = 8.dp))
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    if (host) {
                        IconButton({ s.skip(-10.0); onTouch() }) { Icon(Icons.Outlined.Replay10, "Back 10 seconds", tint = Color.White) }
                        IconButton({ s.playPause(); onTouch() }) { Icon(if (r.b("playing")) Icons.Outlined.Pause else Icons.Outlined.PlayArrow, if (r.b("playing")) "Pause for everyone" else "Play for everyone", tint = Color.White, modifier = Modifier.size(32.dp)) }
                        IconButton({ s.skip(10.0); onTouch() }) { Icon(Icons.Outlined.Forward10, "Forward 10 seconds", tint = Color.White) }
                    } else Icon(if (r.b("playing")) Icons.Outlined.PlayArrow else Icons.Outlined.Pause, null, Modifier.padding(horizontal = 8.dp), tint = Color.White)
                    if (wide) Text(time, color = Color.White, fontSize = 12.sp, maxLines = 1, modifier = Modifier.weight(1f).padding(start = 4.dp))
                    else Spacer(Modifier.weight(1f))
                    val rt = r.d("rate", 1.0)
                    if (host) Box {
                        TextButton({ rateMenu = true }) { Text("${if (rt % 1.0 == 0.0) rt.toInt().toString() else rt.toString()}×", color = Color.White, maxLines = 1) }
                        DropdownMenu(rateMenu, { rateMenu = false }) {
                            listOf(0.5, 0.75, 1.0, 1.25, 1.5, 2.0).forEach { x -> DropdownMenuItem({ Text("$x×" + if (x == 1.0) " (normal)" else "") }, { rateMenu = false; s.ctl("rate", "rate" to x) }) }
                        }
                    } else if (rt != 1.0) Text("$rt×", color = Color.White, fontSize = 12.sp)
                    IconButton({ s.toggleMute(); onTouch() }) { Icon(if (s.muted) Icons.AutoMirrored.Outlined.VolumeOff else Icons.AutoMirrored.Outlined.VolumeUp, if (s.muted) "Unmute (only for you)" else "Mute (only for you)", tint = Color.White) }
                    if (wide) volume(Modifier.width(120.dp))
                    IconButton(onFull) { Icon(if (full) Icons.Outlined.FullscreenExit else Icons.Outlined.Fullscreen, if (full) "Leave full screen" else "Full screen", tint = Color.White) }
                }
            }
        }
    }
}

@OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)
@Composable
private fun RoomChat(s: RoomSession, r: JSONObject) {
    // the master (or an account that manages users) deletes a message with a long press
    val canDelete = AppState.me.b("master") || AppState.can("users.manage", "*")
    var delMsg by remember { mutableStateOf<JSONObject?>(null) }
    delMsg?.let { d ->
        ConfirmDialog("Delete ${Rooms.who(d.s("nick"))}'s message for everyone?", d.s("text").take(140), "Delete", danger = true, onDismiss = { delMsg = null }) { s.delete(d.l("seq")); delMsg = null }
    }
    var text by remember { mutableStateOf("") }
    val list = rememberLazyListState()
    val shown = s.msgs.filter { it.s("kind") !in listOf("join", "part") }
    LaunchedEffect(shown.size) { if (shown.isNotEmpty()) list.animateScrollToItem(shown.size - 1) }
    Column(Modifier.fillMaxSize()) {
        LazyColumn(Modifier.weight(1f).fillMaxWidth(), state = list, verticalArrangement = Arrangement.spacedBy(4.dp)) {
            if (shown.isEmpty()) item { Text("Messages here go to everyone in the room (${r.s("chan")}).", fontSize = 13.sp, color = muted()) }
            items(shown, key = { it.l("seq") }) { m ->
                if (m.s("kind") == "topic") Text(linked(m.s("text")), fontSize = 12.sp, color = muted())
                else Text(linked(Rooms.who(m.s("nick")) + (if (m.s("kind") == "action") " " else ": ") + m.s("text")), fontSize = 14.sp,
                    modifier = if (canDelete) Modifier.fillMaxWidth().combinedClickable(onClick = {}, onLongClick = { delMsg = m }) else Modifier,
                    color = if (m.s("nick") == r.s("me")) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onBackground)
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp), modifier = Modifier.padding(top = 6.dp, bottom = 6.dp + TAB_LINE)) { // clear of the Apps tab
            OutlinedTextField(text, { text = it }, Modifier.weight(1f), placeholder = { Text("Message to the room") }, maxLines = 3)
            Button({ val t = text.trim(); if (t.isNotEmpty()) { text = ""; s.say(t) } }) { Text("Send") }
        }
    }
}

@Composable
private fun RoomPeople(s: RoomSession, r: JSONObject, onEnd: () -> Unit, onMember: (String, JSONObject) -> Unit) {
    val host = r.b("amHost")
    LazyColumn(Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        items(r.a("members").objs(), key = { it.s("nick") }) { m ->
            val me = m.s("nick") == r.s("me")
            Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                Icon(Icons.Outlined.Person, null, Modifier.size(18.dp), tint = muted())
                Text(Rooms.whoAt(m.s("nick")) + if (me) " · you" else "", Modifier.weight(1f).padding(horizontal = 8.dp), maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (m.b("host")) Text("host", fontSize = 12.sp, color = MaterialTheme.colorScheme.primary, modifier = Modifier.border(1.dp, MaterialTheme.colorScheme.primary, RoundedCornerShape(6.dp)).padding(horizontal = 6.dp, vertical = 1.dp))
                if (host && !me) {
                    if (!m.s("nick").endsWith("@guest")) TextButton({ onMember("host", m) }) { Text("Make host") } // a guest never hosts
                    TextButton({ onMember("kick", m) }) { Text("Remove", color = crit()) }
                }
            }
        }
        item {
            if (host) OutlinedButton(onEnd, Modifier.padding(top = 8.dp)) { Text("End the room", color = crit()) }
            else Text("${Rooms.who(r.s("host"))} plays and pauses; muting is yours.", fontSize = 12.sp, color = muted(), modifier = Modifier.padding(top = 8.dp))
        }
    }
}

/** Bookmarks: a time and a note, kept next to the video, so everyone who can open it sees the same ones. */
@Composable
private fun RoomMarks(s: RoomSession, r: JSONObject, onDismiss: () -> Unit) {
    val loc = r.s("loc")
    val list = s.marks
    var err by remember { mutableStateOf("") }
    var note by remember { mutableStateOf("") }
    val t0 = remember { s.player.currentPosition / 1000.0 }
    val now = s.posMs / 1000.0
    LaunchedEffect(loc) { try { s.takeMarks(AppState.api("GET", "/api/watch/marks?loc=" + enc(loc)).a("marks").objs()) } catch (e: Exception) { err = e.message ?: ""; s.takeMarks(emptyList()) } }
    AppDialog(onDismissRequest = onDismiss, title = { Text("Bookmarks") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                // 0.8.2: the note across the dialog, room for a few lines, and Add under it
                OutlinedTextField(note, { note = it }, Modifier.fillMaxWidth().heightIn(min = 96.dp), placeholder = { Text("A note (optional)") }, minLines = 3, maxLines = 5)
                androidx.compose.material3.Button({
                    AppState.scope.launch {
                        try { s.takeMarks(AppState.api("POST", "/api/watch/marks", jobj("loc" to loc, "op" to "add", "t" to t0, "note" to note)).a("marks").objs()); note = "" }
                        catch (e: Exception) { err = e.message ?: "" }
                    }
                }, Modifier.fillMaxWidth()) { Text("Add at ${Rooms.fmt(t0)}") }
                if (err.isNotEmpty()) Text(err, color = crit(), fontSize = 13.sp)
                val l = list
                Box(Modifier.heightIn(max = 300.dp)) {
                    when {
                        l == null -> CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                        l.isEmpty() -> Text("No bookmarks yet.", fontSize = 13.sp, color = muted())
                        else -> LazyColumn(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            items(l.sortedBy { it.d("t") }, key = { it.s("id") }) { m ->
                                Row(verticalAlignment = Alignment.CenterVertically) {
                                    val loop = m.d("end") > m.d("t")
                                    TextButton({ if (r.b("amHost")) { s.loopFrom(m); s.ctl("seek", "pos" to m.d("t")); onDismiss() } else RtcNotice.say("Only the host moves the playback for everyone") }) { Text(Rooms.fmt(m.d("t")) + if (loop) " – " + Rooms.fmt(m.d("end")) else "") }
                                    // one line a bookmark; a long note scrolls in its own space
                                    Box(Modifier.weight(1f).heightIn(max = 44.dp).verticalScroll(rememberScrollState())) {
                                        Text(m.s("note").ifEmpty { "No note" }, fontSize = 14.sp, color = if (m.s("note").isEmpty()) muted() else MaterialTheme.colorScheme.onSurface)
                                    }
                                    if (loop) {
                                        Checkbox(m.s("id") in s.loopOn, { s.tickLoop(m, it) }, enabled = r.b("amHost"))
                                        Text("Loop", fontSize = 13.sp)
                                    } else TextButton({
                                        val end = s.player.currentPosition / 1000.0
                                        AppState.scope.launch {
                                            try {
                                                val got = AppState.api("POST", "/api/watch/marks", jobj("loc" to loc, "op" to "edit", "id" to m.s("id"), "end" to end)).a("marks").objs()
                                                s.takeMarks(got)
                                                if (got.none { it.s("id") == m.s("id") && it.d("end") > 0 }) err = "The device that has this video needs an update to keep loop ends"
                                            } catch (e: Exception) { err = e.message ?: "" }
                                        }
                                    }, enabled = now > m.d("t")) { Text("Set end") }
                                }
                            }
                        }
                    }
                }
            }
        },
        confirmButton = { TextButton(onDismiss) { Text("Close") } })
}

/**
 * Keeps the app running while a room is open and another app is in front (the home
 * screen, another app): without it the phone freezes the app, its picture stops and it no
 * longer follows the host's play and pause.
 */
class RoomService : android.app.Service() {
    override fun onBind(i: android.content.Intent?): android.os.IBinder? = null
    override fun onStartCommand(intent: android.content.Intent?, flags: Int, startId: Int): Int {
        val n = androidx.core.app.NotificationCompat.Builder(this, "downloads").setSmallIcon(R.drawable.ic_stat).setOngoing(true).setOnlyAlertOnce(true)
            .setContentTitle("In a media room").setContentText("Watching together: tap to go back")
            .setContentIntent(android.app.PendingIntent.getActivity(this, 47, android.content.Intent(this, MainActivity::class.java), android.app.PendingIntent.FLAG_IMMUTABLE))
            .build()
        try { startForeground(47, n, android.content.pm.ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK) } catch (_: Exception) { stopSelf() }
        return START_NOT_STICKY
    }
    companion object {
        fun start(c: Context) { try { androidx.core.content.ContextCompat.startForegroundService(c, android.content.Intent(c, RoomService::class.java)) } catch (_: Exception) {} }
        fun stop(c: Context) { try { c.stopService(android.content.Intent(c, RoomService::class.java)) } catch (_: Exception) {} }
    }
}
