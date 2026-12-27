package app.actiontunnel

import androidx.compose.material.icons.outlined.SkipPrevious
import androidx.compose.material.icons.outlined.SkipNext
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.ui.res.vectorResource
import androidx.compose.ui.graphics.vector.ImageVector
import android.app.PendingIntent
import android.app.PictureInPictureParams
import android.app.RemoteAction
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.ActivityInfo
import android.content.res.Configuration
import android.graphics.drawable.Icon as DrawableIcon
import android.os.Bundle
import android.util.Rational
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.VolumeOff
import androidx.compose.material.icons.automirrored.outlined.VolumeUp
import androidx.compose.material.icons.outlined.Bookmarks
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Forward10
import androidx.compose.material.icons.outlined.MusicNote
import androidx.compose.material.icons.outlined.Pause
import androidx.compose.material.icons.outlined.PictureInPictureAlt
import androidx.compose.material.icons.outlined.PlayArrow
import androidx.compose.material.icons.outlined.Replay10
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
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
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.lifecycle.lifecycleScope
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.VideoSize
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.ui.PlayerView
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private const val PIP_ACTION = "app.actiontunnel.PLAYER"

/**
 * The player for videos and music from Files: the same controls as the web and desktop player
 * (wtSolo in views-watch.js). A window of its own, so that in picture in picture the video floats
 * while the rest of the app is used.
 */
class PlayerActivity : ComponentActivity() {
    private var inPip by mutableStateOf(false)
    private var player: ExoPlayer? = null
    private var audio = false
    // kept across Previous and Next, which start the screen over for the new file
    private var fullAsked by mutableStateOf<Boolean?>(null) // null: full screen when the phone is sideways

    private val pipButtons = object : BroadcastReceiver() {
        override fun onReceive(c: Context, i: Intent) {
            val p = player ?: return
            when (i.getIntExtra("do", 0)) {
                1 -> skipBack(p)
                2 -> toggle(p)
                3 -> skipForward(p)
            }
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (MediaPlay.cur == null) { finishAndRemoveTask(); return } // the app was restarted underneath
        MediaPlay.owner = this
        enableEdgeToEdge(SystemBarStyle.dark(android.graphics.Color.TRANSPARENT), SystemBarStyle.dark(android.graphics.Color.TRANSPARENT))
        ContextCompat.registerReceiver(this, pipButtons, IntentFilter(PIP_ACTION), ContextCompat.RECEIVER_NOT_EXPORTED)
        // closed from outside (another site chosen, signed out), also while the window is out of sight,
        // where nothing is redrawn
        lifecycleScope.launch { snapshotFlow { MediaPlay.cur }.collect { if (it == null) finishAndRemoveTask() } }
        addOnPictureInPictureModeChangedListener { info ->
            inPip = info.isInPictureInPictureMode
            // the small window was closed (not opened up again)
            if (!inPip && lifecycle.currentState == androidx.lifecycle.Lifecycle.State.CREATED) finishAndRemoveTask()
        }
        setContent {
            AppTheme {
                val cur = MediaPlay.cur
                if (cur != null) androidx.compose.runtime.key(cur) { Screen(cur.first, cur.second) }
            }
        }
    }

    // a video stops when it can no longer be seen (screen off, another app); music plays on
    override fun onStop() { if (!audio) player?.pause(); super.onStop() }

    override fun onDestroy() {
        try { unregisterReceiver(pipButtons) } catch (_: Exception) {}
        if (isFinishing && MediaPlay.owner === this) { MediaPlay.owner = null; MediaPlay.cur = null; MediaPlay.forget() }
        super.onDestroy()
    }

    private fun toggle(p: ExoPlayer) {
        if (p.playbackState == Player.STATE_ENDED) { p.seekTo(0); p.play() }
        else if (p.playWhenReady) p.pause() else p.play()
    }

    private fun skipBack(p: ExoPlayer) = p.seekTo((p.currentPosition - 10_000).coerceAtLeast(0))

    private fun skipForward(p: ExoPlayer) {
        val to = p.currentPosition + 10_000
        p.seekTo(if (p.duration > 0) minOf(to, p.duration) else to)
    }

    private fun pipParams(p: ExoPlayer, playing: Boolean): PictureInPictureParams {
        fun action(n: Int, icon: Int, title: String) = RemoteAction(DrawableIcon.createWithResource(this, icon), title, title,
            PendingIntent.getBroadcast(this, n, Intent(PIP_ACTION).setPackage(packageName).putExtra("do", n), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
        val v = p.videoSize
        // Android takes no window narrower or wider than about 1:2.39 to 2.39:1
        val ratio = if (v.width > 0 && v.height > 0) (v.width * v.pixelWidthHeightRatio / v.height).coerceIn(0.42f, 2.38f) else 16f / 9f
        return PictureInPictureParams.Builder().setAspectRatio(Rational((ratio * 1000).toInt(), 1000)).setActions(listOf(
            action(1, android.R.drawable.ic_media_rew, "Back 10 seconds"),
            if (playing) action(2, android.R.drawable.ic_media_pause, "Pause") else action(2, android.R.drawable.ic_media_play, "Play"),
            action(3, android.R.drawable.ic_media_ff, "Forward 10 seconds"),
        )).build()
    }

    @Composable
    private fun Screen(loc: String, name: String) {
        val isAudio = name.substringAfterLast('.', "").lowercase() in MediaPlay.AUDIO
        var posMs by remember { mutableLongStateOf(0L) }
        var durMs by remember { mutableLongStateOf(0L) }
        var playing by remember { mutableStateOf(true) }
        var buffering by remember { mutableStateOf(true) }
        var err by remember { mutableStateOf("") }
        var videoSize by remember { mutableStateOf(VideoSize.UNKNOWN) }
        var rate by remember { mutableFloatStateOf(1f) }
        var vol by remember { mutableFloatStateOf(if (Store.volumeMuted()) 0f else Store.volume()) }
        var before by remember { mutableFloatStateOf(Store.volume()) }
        var drag by remember { mutableStateOf<Float?>(null) }
        var controls by remember { mutableStateOf(true) }
        var touched by remember { mutableLongStateOf(0L) }
        var rateMenu by remember { mutableStateOf(false) }
        var marks by remember { mutableStateOf(false) }
        var scrub by remember { mutableStateOf<Pair<Long, Long>?>(null) } // a finger sliding: from, to (ms)
        var skipped by remember { mutableStateOf<Pair<Boolean, Long>?>(null) } // a double tap: forward, when
        LaunchedEffect(skipped) { if (skipped != null) { delay(600); skipped = null } }
        val scope = rememberCoroutineScope()

        val p = remember {
            // the phone's own decoders first; Dolby, DTS and TrueHD sound most phones lack goes to FFmpeg
            ExoPlayer.Builder(this).setRenderersFactory(DefaultRenderersFactory(this).setExtensionRendererMode(DefaultRenderersFactory.EXTENSION_RENDERER_MODE_ON))
                .setAudioAttributes(AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).build(), true)
                .setHandleAudioBecomingNoisy(true)
                .build()
        }
        LaunchedEffect(p) { p.volume = vol }
        DisposableEffect(p) {
            player = p; audio = isAudio
            var fails = 0
            var failAt = 0L
            p.addListener(object : Player.Listener {
                override fun onPlayerError(error: PlaybackException) {
                    Diag.log("player", "${error.errorCodeName}: ${error.cause?.message ?: error.message}")
                    // a dropped stream (the network changed) is opened again where it was
                    val now = android.os.SystemClock.elapsedRealtime()
                    if (now - failAt > 60_000) fails = 0
                    failAt = now; fails++
                    if (error.errorCode in 2000..2999 && fails <= 5) scope.launch { delay(1500L * fails); p.prepare() }
                    else err = "Cannot play this file: " + (error.cause?.message ?: error.errorCodeName)
                }
                override fun onVideoSizeChanged(size: VideoSize) { videoSize = size }
            })
            p.setMediaItem(MediaItem.fromUri(MediaPlay.url(loc)))
            p.playWhenReady = true
            p.prepare()
            onDispose { if (player === p) player = null; p.release() }
        }
        val bm = remember { Bookmarks(pos = { p.currentPosition / 1000.0 }, dur = { if (p.duration > 0) p.duration / 1000.0 else 0.0 }, seek = { p.seekTo((it * 1000).toLong()); p.play() }) }
        LaunchedEffect(p) {
            while (true) {
                posMs = p.currentPosition
                durMs = if (p.duration > 0) p.duration else 0
                playing = p.playWhenReady && p.playbackState != Player.STATE_ENDED
                buffering = p.playbackState == Player.STATE_BUFFERING
                if (p.isPlaying || (p.playbackState == Player.STATE_ENDED && p.playWhenReady)) bm.look()
                delay(200)
            }
        }
        // the small window's buttons and shape follow the video
        LaunchedEffect(playing, videoSize, inPip) { if (inPip) try { setPictureInPictureParams(pipParams(p, playing)) } catch (_: Exception) {} }

        val landscape = LocalConfiguration.current.orientation == Configuration.ORIENTATION_LANDSCAPE
        val immersive = fullAsked ?: landscape
        val view = LocalView.current
        // full screen turns a video sideways; leaving it gives the phone its own way back
        LaunchedEffect(fullAsked) {
            requestedOrientation = if (fullAsked == true && !isAudio) ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE else ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
        }
        LaunchedEffect(immersive, inPip) {
            WindowCompat.getInsetsController(window, view).apply {
                systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
                if (immersive) hide(WindowInsetsCompat.Type.systemBars()) else show(WindowInsetsCompat.Type.systemBars())
            }
        }
        DisposableEffect(playing) { view.keepScreenOn = playing && !isAudio; onDispose { view.keepScreenOn = false } }
        // the controls lie over the video and hide after 5 quiet seconds while it plays; music has no picture to uncover
        LaunchedEffect(controls, touched, playing, inPip, rateMenu, marks, drag == null) {
            if (controls && !isAudio && playing && !inPip && !rateMenu && !marks && drag == null) { delay(5000); controls = false }
        }
        BackHandler { if (fullAsked == true) fullAsked = null else finishAndRemoveTask() }
        val touch = { touched = System.currentTimeMillis() }
        val showOver = !inPip && (controls || !playing || isAudio || err.isNotEmpty())

        val title: @Composable (Modifier) -> Unit = { m ->
            Row(m.fillMaxWidth().padding(8.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(name, color = Color.White, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f).padding(start = 8.dp))
                IconButton({ finishAndRemoveTask() }) { Icon(Icons.Outlined.Close, "Close", tint = Color.White) }
            }
        }
        val bar: @Composable (Modifier) -> Unit = { m ->
            val white = SliderDefaults.colors(thumbColor = Color.White, activeTrackColor = Color.White, inactiveTrackColor = Color(0x55FFFFFF))
            val dur = durMs.coerceAtLeast(1)
            val time = "${Rooms.fmt((drag?.times(dur) ?: posMs.toFloat()) / 1000.0)} / ${Rooms.fmt(durMs / 1000.0)}"
            Column(m.fillMaxWidth().padding(horizontal = 4.dp)) {
                Slider(drag ?: (posMs.toFloat() / dur).coerceIn(0f, 1f), { drag = it; touch() },
                    onValueChangeFinished = { drag?.let { p.seekTo((it * dur).toLong()); posMs = (it * dur).toLong() }; drag = null; touch() },
                    enabled = durMs > 0, colors = white, modifier = Modifier.padding(horizontal = 8.dp).heightIn(max = 28.dp))
                BoxWithConstraints(Modifier.fillMaxWidth()) {
                    val wide = maxWidth >= 600.dp
                    // this file's volume only; unmuting goes back to what it was
                    val volume: @Composable (Modifier) -> Unit = { vm ->
                        IconButton({ if (vol > 0f) { before = vol; vol = 0f } else vol = before; p.volume = vol; Store.saveVolume(if (vol > 0f) vol else before, vol <= 0f); touch() }) {
                            Icon(if (vol > 0f) Icons.AutoMirrored.Outlined.VolumeUp else Icons.AutoMirrored.Outlined.VolumeOff, if (vol > 0f) "Mute" else "Unmute", tint = Color.White)
                        }
                        Slider(vol, { vol = it; p.volume = it; Store.saveVolume(it, it <= 0f); touch() }, colors = white, modifier = vm.heightIn(max = 28.dp))
                    }
                    Column {
                        // a phone held upright cannot fit the time and the volume beside the buttons
                        if (!wide) Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(time, color = Color.White, fontSize = 12.sp, maxLines = 1, modifier = Modifier.weight(1f).padding(start = 12.dp))
                            volume(Modifier.width(140.dp).padding(end = 8.dp))
                        }
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            IconButton({ skipBack(p); touch() }) { Icon(Icons.Outlined.Replay10, "Back 10 seconds", tint = Color.White) }
                            IconButton({ toggle(p); playing = p.playWhenReady; touch() }) { Icon(if (playing) Icons.Outlined.Pause else Icons.Outlined.PlayArrow, if (playing) "Pause" else "Play", tint = Color.White, modifier = Modifier.size(32.dp)) }
                            IconButton({ skipForward(p); touch() }) { Icon(Icons.Outlined.Forward10, "Forward 10 seconds", tint = Color.White) }
                            if (wide) Text(time, color = Color.White, fontSize = 12.sp, maxLines = 1, modifier = Modifier.weight(1f).padding(start = 4.dp))
                            else Spacer(Modifier.weight(1f))
                            Box {
                                TextButton({ rateMenu = true }) { Text("${if (rate % 1f == 0f) rate.toInt().toString() else rate.toString()}×", color = Color.White, maxLines = 1) }
                                DropdownMenu(rateMenu, { rateMenu = false }) {
                                    listOf(0.5f, 0.75f, 1f, 1.25f, 1.5f, 2f).forEach { x ->
                                        DropdownMenuItem({ Text("${if (x % 1f == 0f) x.toInt().toString() else x.toString()}×" + if (x == 1f) " (normal)" else "") }, { rateMenu = false; rate = x; p.setPlaybackSpeed(x); touch() })
                                    }
                                }
                            }
                            if (wide) volume(Modifier.width(120.dp))
                            if (loc.startsWith("n/")) IconButton({ marks = true; touch() }) { Icon(Icons.Outlined.Bookmarks, "Bookmarks", tint = if (bm.loopOn.isEmpty()) Color.White else Color(0xFF80CBC4)) }
                            if (!isAudio) IconButton({
                                val ok = try { enterPictureInPictureMode(pipParams(p, playing)) } catch (_: Exception) { false }
                                if (!ok) Toast.makeText(this@PlayerActivity, "Picture in picture is turned off for Action Tunnel on this phone", Toast.LENGTH_LONG).show()
                            }) { Icon(Icons.Outlined.PictureInPictureAlt, "Picture in picture", tint = Color.White) }
                            IconButton({ fullAsked = !immersive; controls = true; touch() }) { Icon(if (immersive) ImageVector.vectorResource(R.drawable.ic_exit_full_screen) else ImageVector.vectorResource(R.drawable.ic_full_screen), if (immersive) "Leave full screen" else "Full screen", tint = Color.White) }
                        }
                    }
                }
            }
        }

        // on the picture: a tap shows or hides the controls, a double tap on a side skips 10 seconds,
        // and sliding sideways seeks, showing the frame under the finger (the whole width is 2 minutes at most)
        val gestures = Modifier.fillMaxSize()
            .pointerInput(p) {
                detectTapGestures(onDoubleTap = { at ->
                    val forward = at.x > size.width / 2
                    if (forward) skipForward(p) else skipBack(p)
                    posMs = p.currentPosition
                    skipped = forward to android.os.SystemClock.elapsedRealtime()
                }, onTap = { controls = !controls; touch() })
            }
            .pointerInput(p) {
                var from = 0L
                var slid = 0f
                fun done() {
                    val to = scrub?.second ?: return
                    p.setScrubbingModeEnabled(false)
                    p.seekTo(to); posMs = to; scrub = null; touch()
                }
                detectHorizontalDragGestures(
                    onDragStart = {
                        if (p.duration > 0) { from = p.currentPosition; slid = 0f; scrub = from to from; p.setScrubbingModeEnabled(true) }
                    },
                    onDragEnd = { done() }, onDragCancel = { done() },
                ) { change, by ->
                    if (scrub != null) {
                        change.consume()
                        slid += by
                        val to = (from + (slid / size.width * minOf(p.duration, 120_000L)).toLong()).coerceIn(0L, p.duration)
                        scrub = from to to
                        p.seekTo(to)
                    }
                }
            }

        // a touch on the overlay itself keeps it up, rather than falling through to the video and hiding it
        val overlay = Modifier.background(Color(0x99000000)).clickable(interactionSource = null, indication = null) { touch() }.windowInsetsPadding(WindowInsets.displayCutout)
        // the video keeps the whole screen; the title and controls never take room from it
        Box(Modifier.fillMaxSize().background(Color.Black).then(if (immersive || inPip) Modifier else Modifier.systemBarsPadding()), contentAlignment = Alignment.Center) {
            AndroidView({ c -> PlayerView(c).apply { useController = false; player = p } }, Modifier.fillMaxSize())
            if (isAudio && err.isEmpty()) Icon(Icons.Outlined.MusicNote, null, Modifier.size(72.dp), tint = Color.White)
            if (!inPip) Box(gestures)
            if (buffering && err.isEmpty() && scrub == null) CircularProgressIndicator(color = Color.White)
            if (err.isNotEmpty()) Text(err, color = Color.White, textAlign = TextAlign.Center, modifier = Modifier.padding(24.dp))
            val pill = Modifier.background(Color(0x99000000), RoundedCornerShape(12.dp)).padding(horizontal = 16.dp, vertical = 8.dp)
            scrub?.let { (from, to) ->
                Column(pill, horizontalAlignment = Alignment.CenterHorizontally) {
                    Text("${Rooms.fmt(to / 1000.0)} / ${Rooms.fmt(durMs / 1000.0)}", color = Color.White, fontSize = 20.sp, fontWeight = FontWeight.SemiBold)
                    Text((if (to < from) "−" else "+") + Rooms.fmt(kotlin.math.abs(to - from) / 1000.0), color = Color.White, fontSize = 13.sp)
                }
            }
            skipped?.let { (forward, _) ->
                Text(if (forward) "+10 s" else "−10 s", color = Color.White, fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.align(if (forward) Alignment.CenterEnd else Alignment.CenterStart).padding(horizontal = 72.dp).then(pill))
            }
            // out of the way while sliding, so the picture can be seen
            if (showOver && scrub == null) {
                title(Modifier.align(Alignment.TopCenter).then(overlay))
                bar(Modifier.align(Alignment.BottomCenter).then(overlay))
                // Previous and Next file of the folder, at the two edges, halfway up
                val at = MediaPlay.list.indexOfFirst { it.first == loc }
                val step: @Composable (Int, ImageVector, String, Modifier) -> Unit = { by, icon, label, m ->
                    MediaPlay.list.getOrNull(at + by)?.let { to ->
                        IconButton({ MediaPlay.cur = to }, m.windowInsetsPadding(WindowInsets.displayCutout).padding(8.dp).size(52.dp).background(Color(0x99000000), CircleShape)) {
                            Icon(icon, label, Modifier.size(32.dp), tint = Color.White)
                        }
                    }
                }
                if (at >= 0) {
                    step(-1, Icons.Outlined.SkipPrevious, "Previous", Modifier.align(Alignment.CenterStart))
                    step(1, Icons.Outlined.SkipNext, "Next", Modifier.align(Alignment.CenterEnd))
                }
            }
        }
        if (marks && !inPip) BookmarksDialog(loc, bm, posMs / 1000.0, true, onGo = { p.seekTo((it * 1000).toLong()) }) { marks = false }
    }
}
