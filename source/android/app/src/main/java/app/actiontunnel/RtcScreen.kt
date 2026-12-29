package app.actiontunnel

import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.selection.selectable
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.material.icons.filled.ArrowDropUp
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.graphics.BitmapFactory
import android.os.Handler
import android.os.Looper
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.filled.ArrowDropDown
import androidx.compose.material.icons.filled.Check
import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.VolumeOff
import androidx.compose.material.icons.automirrored.outlined.VolumeUp
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.Keyboard
import androidx.compose.material.icons.outlined.KeyboardCommandKey
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Usb
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Slider
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.DialogWindowProvider
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import io.getstream.webrtc.android.ui.VideoTextureViewRenderer
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeoutOrNull
import org.json.JSONObject
import androidx.compose.foundation.layout.wrapContentSize
import kotlin.math.ceil
import androidx.compose.material.icons.outlined.MoreVert
import org.webrtc.DataChannel
import org.webrtc.DefaultVideoDecoderFactory
import org.webrtc.DefaultVideoEncoderFactory
import org.webrtc.EglBase
import org.webrtc.IceCandidate
import org.webrtc.MediaConstraints
import org.webrtc.MediaStream
import org.webrtc.MediaStreamTrack
import org.webrtc.PeerConnection
import org.webrtc.PeerConnectionFactory
import org.webrtc.RendererCommon
import org.webrtc.RtpReceiver
import org.webrtc.RtpTransceiver
import org.webrtc.SdpObserver
import org.webrtc.SessionDescription
import org.webrtc.VideoTrack
import org.webrtc.audio.JavaAudioDeviceModule
import java.nio.ByteBuffer
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlin.math.abs
import kotlin.math.min
import kotlin.math.roundToInt

/*
 * 0.8.2: a PC's screen over WebRTC, native. Until now this was the web interface's page in a
 * WebView, which the cluster refused away from home when the web interface is off for the
 * internet. Same protocol as views-rtc.js and rtc.go: the phone makes the offer with a "screen"
 * channel (JPEG pictures in pieces of up to 60 KB, first byte 1 = more follows, or JSON notes)
 * and an "input" channel (JSON events), plus a receive-only video transceiver for H.264.
 */

/** 1.0.2: stereo=1 on the Opus line of an offer. */
fun rtcStereo(sdp: String): String {
    val pt = Regex("a=rtpmap:(\\d+) opus/48000/2", RegexOption.IGNORE_CASE).find(sdp)?.groupValues?.get(1) ?: return sdp
    return Regex("a=fmtp:$pt ([^\\r\\n]*)").replace(sdp) { m -> if ("stereo=1" in m.groupValues[1]) m.value else "${m.value};stereo=1;sprop-stereo=1" }
}

object RtcLib {
    val egl: EglBase by lazy { EglBase.create() }
    private var f: PeerConnectionFactory? = null

    @Synchronized
    fun factory(ctx: Context): PeerConnectionFactory = f ?: run {
        PeerConnectionFactory.initialize(PeerConnectionFactory.InitializationOptions.builder(ctx.applicationContext).createInitializationOptions())
        // 1.0.2: the PC's sound plays as media (music volume, speaker or headphones), in stereo
        val adm = JavaAudioDeviceModule.builder(ctx.applicationContext).setUseStereoOutput(true)
            .setAudioAttributes(android.media.AudioAttributes.Builder().setUsage(android.media.AudioAttributes.USAGE_MEDIA)
                .setContentType(android.media.AudioAttributes.CONTENT_TYPE_MUSIC).build())
            .createAudioDeviceModule()
        PeerConnectionFactory.builder()
            .setAudioDeviceModule(adm)
            .setVideoDecoderFactory(DefaultVideoDecoderFactory(egl.eglBaseContext))
            .setVideoEncoderFactory(DefaultVideoEncoderFactory(egl.eglBaseContext, true, true))
            .createPeerConnectionFactory().also { f = it }
    }

    // factory() first: before WebRTC is initialised the list cannot be read. H.265 does not come over
    // the WebRTC video track (this build of the library puts no H.265 pictures together): see DcVideo.
    /** 0.9.3: the video codecs this phone decodes ("h264", "vp8", "vp9", "av1"). */
    val decodes: Set<String> by lazy {
        try { factory(AppState.ctx); DefaultVideoDecoderFactory(egl.eglBaseContext).supportedCodecs.map { it.name.lowercase() }.toSet() } catch (_: Throwable) { setOf("h264") }
    }
}

/** After 1.0.3: the picture choices, as the viewer names them and as the PC is asked for them. */
object RtcCodecs {
    fun wire(k: String) = when (k) { "hs" -> "h265"; "av1", "vp9", "vp8" -> k; else -> "h264" }
    fun name(c: String) = when (c) { "h265" -> "H.265"; "h264" -> "H.264"; "av1" -> "AV1"; "vp9" -> "VP9"; "vp8" -> "VP8"; else -> "JPEG" }
}

/** The viewer's choices, kept between screens (like the web interface's at_rtc). */
object RtcPrefs {
    private val p get() = AppState.ctx.getSharedPreferences("rtc", Context.MODE_PRIVATE)
    var q: String get() = p.getString("q", "m") ?: "m"; set(v) { p.edit().putString("q", v).apply() }
    /**
     * After 1.0.3, the picture: "vs" H.264 Smooth, "hs" H.265 Smooth (the default where
     * the PC's graphics card and this phone both have it), "av1", "vp9", "vp8" (ffmpeg on the PC), "p" JPEG
     * pictures.
     */
    var vcodec: String
        // "vcodec2": choices saved before are dropped once, so H.265 Smooth is the default again
        get() = p.getString("vcodec2", null) ?: "hs"
        set(v) { p.edit().putString("vcodec2", v).apply() }
    /** After 1.0.3, the frame rate: stored values: "60" Smooth 60 (default), "eco" Smooth 30, "saver" Eco (only on change, up to 30), "auto" steady by quality. */
    var rate: String get() = p.getString("rate", "60") ?: "60"; set(v) { p.edit().putString("rate", v).apply() }
    fun h264Mode() = when (rate) { "60", "eco" -> "smooth"; "saver" -> "eco"; else -> "" }
    var direct: Boolean get() = p.getBoolean("direct", false); set(v) { p.edit().putBoolean("direct", v).apply() }
    /** 1.0.2: the PC's sound: sent at all (reconnects), muted here, volume 0-100. */
    var sound: Boolean get() = p.getBoolean("sound", true); set(v) { p.edit().putBoolean("sound", v).apply() }
    var mute: Boolean get() = p.getBoolean("mute", false); set(v) { p.edit().putBoolean("mute", v).apply() }
    var vol: Int get() = p.getInt("vol", 80); set(v) { p.edit().putInt("vol", v).apply() }

    /** While connected, what is copied on either side can be pasted on the other; on unless unticked. */
    var clipShare: Boolean get() = p.getBoolean("clipShare", true); set(v) { p.edit().putBoolean("clipShare", v).apply() }

    /** How the picture fills the phone's screen, scaled here: "fit" (default), "stretch" or "fill" (crops). */
    var fit: String get() = p.getString("fit", "fit") ?: "fit"; set(v) { p.edit().putString("fit", v).apply() }

    /** How touch drives the PC's mouse: "pointer" (default: it jumps to the finger) or "pad" (a trackpad). */
    var mouse: String get() = p.getString("mouse", "pointer") ?: "pointer"; set(v) { p.edit().putString("mouse", v).apply() }

    fun preset(o: JSONObject): JSONObject {
        val (f, w, q) = when (q) { "l" -> Triple(10, 1280, 45); "h" -> Triple(30, 2560, 75); "x" -> Triple(30, 3840, 90); else -> Triple(24, 1600, 60) }
        val fps = when (rate) { "60" -> 60; "eco", "saver" -> 30; else -> f }
        return o.put("fps", min(60, fps)).put("width", w).put("quality", q).put("h264Mode", h264Mode())
    }
}

class RtcSession(val node: String, monitor: Int, val name: String, jpeg: Boolean = false, startHeld: Boolean = false) {
    /** The screen being shown (-1: all of them). */
    var monitor by mutableIntStateOf(monitor)
        private set
    /** Video was asked for (JPEG pictures otherwise). */
    val askedVideo = !jpeg && RtcPrefs.vcodec != "p"
    /** After 1.0.3: the video codec asked for and the one the PC says it sends ("h265", "h264", "av1", ...). */
    var asked = "h264"
    var inUse by mutableStateOf("")
    /** Why the PC cannot send a codec (from /api/rtc/config), and whether it has ffmpeg. */
    var codecWhy by mutableStateOf(mapOf<String, String>())
    var pcFfmpeg by mutableStateOf(false)
    var status by mutableStateOf("Connecting…")
    var error by mutableStateOf("")
    var up by mutableStateOf(false)
    var track by mutableStateOf<VideoTrack?>(null)
    var videoShown by mutableStateOf(false)
    /** H.265 from the "video" data channel instead of a track (null: not used). */
    var dc by mutableStateOf<DcVideo?>(null)
    /** The picture now comes from [dc] rather than the track (they change places while connected). */
    var onDc by mutableStateOf(false)
    /** The PC can change between H.264 and H.265 without reconnecting. */
    var liveCodec = false
    var frame by mutableStateOf<ImageBitmap?>(null)
    var picW by mutableIntStateOf(0)
    var picH by mutableIntStateOf(0)
    var monitors by mutableIntStateOf(0)
    /** The screen on show is a phone's: touched directly, never with a trackpad. */
    var isPhone = false
        private set
    var stalled by mutableStateOf(false)
    var perf by mutableStateOf("")
    /** After 1.0.3: the network path (direct, through the Cluster Master) and the PC's capture path. */
    var netPath by mutableStateOf("")
    var capPath by mutableStateOf("")
    var encoder = ""
    val mods = mutableStateListOf<String>()
    /** 0.9.3: the video codecs the PC sends, best first. */
    var pcCodecs by mutableStateOf(listOf("h264"))
    /** 1.0.2: the PC's sound */
    val soundOn = RtcPrefs.sound
    var fit by mutableStateOf(RtcPrefs.fit)
    var muted by mutableStateOf(RtcPrefs.mute)
    var vol by mutableIntStateOf(RtcPrefs.vol)
    var soundWhy by mutableStateOf("")
    @Volatile private var audio: org.webrtc.AudioTrack? = null
    fun applySound() { try { audio?.setVolume(if (muted) 0.0 else vol / 100.0) } catch (_: Exception) {} }
    fun toggleMute() { muted = !muted; if (!muted && vol == 0) vol = 50; RtcPrefs.mute = muted; RtcPrefs.vol = vol; applySound() }
    fun setVolume(v: Int) { vol = v; muted = false; RtcPrefs.vol = v; RtcPrefs.mute = false; applySound() }

    /** The PC can hold a connection that is not on show (it captures and sends nothing for it). */
    var tabs by mutableStateOf(false)
    @Volatile private var held = startHeld

    private var pc: PeerConnection? = null
    private var inp: DataChannel? = null
    private var id = ""
    @Volatile private var closed = false
    private val main = Handler(Looper.getMainLooper())
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    private val parts = ArrayList<ByteArray>()
    @Volatile private var frames = 0
    @Volatile private var bytesIn = 0L
    @Volatile private var lastPic = 0L
    /** Pictures a second the PC last said it sent: it sends none while its screen stands still. */
    @Volatile private var pcSent = -1.0
    private var upAt = 0L
    private var wantClip = false
    private var lastDecoded = 0L
    private val decoder = Executors.newSingleThreadExecutor()
    private val pending = AtomicReference<ByteArray?>(null)
    private val decoding = AtomicBoolean(false)
    private val giveUp = Runnable { if (!up && !closed && error.isEmpty()) fail("The screen of $name did not connect within 25 seconds.") }

    private fun ui(f: () -> Unit) { main.post { if (!closed) f() } }

    fun start() { scope.launch { try { connect() } catch (e: Exception) { if (!closed) fail(e.message ?: "The screen did not connect") } } }

    private suspend fun connect() {
        val cfg = AppState.api("GET", "/api/rtc/config", null, node)
        if (!cfg.b("ok")) { fail(cfg.s("why").ifEmpty { "This PC cannot share its screen." }); return }
        monitors = cfg.i("monitors")
        tabs = cfg.b("tabs")
        cfg.a("codecs").strs().takeIf { it.isNotEmpty() }?.let { pcCodecs = it }
        pcFfmpeg = cfg.optBoolean("ffmpeg", false)
        cfg.optJSONObject("codecWhy")?.let { o -> codecWhy = o.keys().asSequence().associateWith { o.optString(it) } }
        // after 1.0.3: H.265 Smooth when both ends have it; a choice this PC or phone lacks is sent as H.264 Smooth
        val want = RtcCodecs.wire(RtcPrefs.vcodec).let { c -> if (c != "h264" && c in pcCodecs && c in RtcLib.decodes) c else "h264" }
        asked = want
        liveCodec = cfg.optBoolean("liveCodec", false)
        val direct = RtcPrefs.direct
        // "Direct only" leaves out the Cluster Master's relay (TURN), as in the web interface
        val ice = cfg.a("iceServers").objs().mapNotNull { s ->
            val urls = (s.optJSONArray("urls")?.let { a -> (0 until a.length()).map { a.optString(it) } } ?: listOf(s.s("urls")))
                .filter { it.isNotEmpty() && !(direct && it.startsWith("turn")) }
            if (urls.isEmpty()) null
            else PeerConnection.IceServer.builder(urls).setUsername(s.s("username")).setPassword(s.s("credential")).createIceServer()
        }
        val conf = PeerConnection.RTCConfiguration(ice).apply { sdpSemantics = PeerConnection.SdpSemantics.UNIFIED_PLAN }
        // enough of the network addresses to start with, as rtcGathered in views-rtc.js: a server that
        // never answers (the relay's internet name from inside the home) cost 4 seconds on each connect
        val gathered = CompletableDeferred<Unit>()
        val enough = Runnable { gathered.complete(Unit) }
        val f = RtcLib.factory(AppState.ctx)
        val p = f.createPeerConnection(conf, object : PeerConnection.Observer {
            override fun onSignalingChange(s: PeerConnection.SignalingState?) {}
            override fun onIceConnectionChange(s: PeerConnection.IceConnectionState?) {}
            override fun onIceConnectionReceivingChange(b: Boolean) {}
            override fun onIceGatheringChange(s: PeerConnection.IceGatheringState?) { if (s == PeerConnection.IceGatheringState.COMPLETE) gathered.complete(Unit) }
            override fun onIceCandidate(c: IceCandidate?) {
                if (c == null || gathered.isCompleted) return
                main.removeCallbacks(enough)
                main.postDelayed(enough, if (" typ host" in c.sdp) 1500L else 400L)
            }
            override fun onIceCandidatesRemoved(c: Array<out IceCandidate>?) {}
            override fun onAddStream(s: MediaStream?) {}
            override fun onRemoveStream(s: MediaStream?) {}
            override fun onDataChannel(d: DataChannel?) {}
            override fun onRenegotiationNeeded() {}
            override fun onAddTrack(r: RtpReceiver?, s: Array<out MediaStream>?) {
                (r?.track() as? VideoTrack)?.let { t -> ui { track = t } }
                (r?.track() as? org.webrtc.AudioTrack)?.let { t -> audio = t; t.setEnabled(!held); applySound() }
            }
            override fun onConnectionChange(s: PeerConnection.PeerConnectionState?) { ui { changed(s) } }
        }) ?: throw Exception("WebRTC could not start on this phone.")
        pc = p
        val scr = p.createDataChannel("screen", DataChannel.Init().apply { ordered = true })
        scr.registerObserver(object : DataChannel.Observer {
            override fun onBufferedAmountChange(l: Long) {}
            override fun onStateChange() {}
            override fun onMessage(b: DataChannel.Buffer) {
                // an exception out of a WebRTC callback aborts the whole app (0.8.2: a picture that
                // arrived just after Reconnect closed this session did, on the shut-down decoder)
                try { if (closed) return; val a = ByteArray(b.data.remaining()); b.data.get(a); onData(a, b.binary) } catch (_: Throwable) {}
            }
        })
        inp = p.createDataChannel("input", DataChannel.Init().apply { ordered = true })
        // a connection made ahead of time says it is not on show as soon as it can
        inp?.registerObserver(object : DataChannel.Observer {
            override fun onBufferedAmountChange(l: Long) {}
            override fun onStateChange() { try {
                if (held) send(jobj("t" to "hold", "on" to 1))
                main.post { if (!closed) syncClipShare() }
            } catch (_: Throwable) {} }
            override fun onMessage(b: DataChannel.Buffer) {}
        })
        // (also when H.264 is chosen on a PC that can change codec while connected: it may go to H.265)
        if (askedVideo && (want == "h265" || want == "h264" && liveCodec && "h265" in pcCodecs && "h265" in RtcLib.decodes)) {
            val v = DcVideo { send(jobj("t" to "kf")) }
            p.createDataChannel("video", DataChannel.Init().apply { ordered = true }).registerObserver(object : DataChannel.Observer {
                override fun onBufferedAmountChange(l: Long) {}
                override fun onStateChange() {}
                override fun onMessage(b: DataChannel.Buffer) {
                    try { if (closed) return; val a = ByteArray(b.data.remaining()); b.data.get(a); v.onData(a) } catch (_: Throwable) {}
                }
            })
            dc = v
        }
        // the picture as H.264 video when the PC can encode it; JPEG pictures stay as the fallback
        // (also with the "video" channel: the PC picks a codec only when the offer has a video line)
        if (askedVideo) try {
            p.addTransceiver(MediaStreamTrack.MediaType.MEDIA_TYPE_VIDEO, RtpTransceiver.RtpTransceiverInit(RtpTransceiver.RtpTransceiverDirection.RECV_ONLY))
        } catch (_: Exception) {}
        // 1.0.2: the PC's sound (Opus) on its own track
        if (soundOn) try {
            p.addTransceiver(MediaStreamTrack.MediaType.MEDIA_TYPE_AUDIO, RtpTransceiver.RtpTransceiverInit(RtpTransceiver.RtpTransceiverDirection.RECV_ONLY))
        } catch (_: Exception) {}
        main.postDelayed(giveUp, 25_000)
        val offer = sdp { o -> p.createOffer(o, MediaConstraints()) }.let { o ->
            // 1.0.2: the PC's sound in stereo (WebRTC decodes Opus to mono unless the offer asks for two channels)
            if (!soundOn) o else SessionDescription(o.type, rtcStereo(o.description))
        }
        set { o -> p.setLocalDescription(o, offer) }
        withTimeoutOrNull(4000) { gathered.await() }
        val body = RtcPrefs.preset(jobj("sdp" to p.localDescription.description, "monitor" to monitor, "direct" to direct, "codec" to want, "audio" to soundOn, "dc265" to (dc != null)))
        val a = withTimeoutOrNull(20_000) { AppState.api("POST", "/api/rtc/offer", body, node) }
            ?: throw Exception("$name did not answer the screen request within 20 seconds.")
        id = a.s("id")
        if (closed) {
            if (id.isNotEmpty()) { val i = id; id = ""; AppState.scope.launch { try { AppState.api("POST", "/api/rtc/close", jobj("id" to i), node) } catch (_: Exception) {} } }
            return
        }
        onDc = dc != null && a.b("dc265")
        if (dc != null && !onDc && !liveCodec) { dc?.close(); dc = null }
        set { o -> p.setRemoteDescription(o, SessionDescription(SessionDescription.Type.ANSWER, a.s("sdp"))) }
        stats(p)
    }

    private suspend fun sdp(call: (SdpObserver) -> Unit): SessionDescription = suspendCancellableCoroutine { k ->
        call(object : SdpObserver {
            override fun onCreateSuccess(d: SessionDescription) { if (k.isActive) k.resume(d) }
            override fun onSetSuccess() {}
            override fun onCreateFailure(e: String?) { if (k.isActive) k.resumeWithException(Exception(e ?: "WebRTC could not make the offer")) }
            override fun onSetFailure(e: String?) {}
        })
    }

    private suspend fun set(call: (SdpObserver) -> Unit): Unit = suspendCancellableCoroutine { k ->
        call(object : SdpObserver {
            override fun onCreateSuccess(d: SessionDescription?) {}
            override fun onSetSuccess() { if (k.isActive) k.resume(Unit) }
            override fun onCreateFailure(e: String?) {}
            override fun onSetFailure(e: String?) { if (k.isActive) k.resumeWithException(Exception(e ?: "WebRTC refused the answer")) }
        })
    }

    private fun changed(s: PeerConnection.PeerConnectionState?) {
        when (s) {
            PeerConnection.PeerConnectionState.CONNECTED -> { up = true; if (upAt == 0L) upAt = System.currentTimeMillis(); main.removeCallbacks(giveUp); if (status.startsWith("Reconnecting")) status = "Connected" }
            PeerConnection.PeerConnectionState.FAILED -> fail("No path to $name was found. At home this works directly; away from home, check that the Cluster Master's router forwards the relay's UDP port (UPnP does it when it is on), or connect the Action Tunnel VPN.")
            PeerConnection.PeerConnectionState.DISCONNECTED -> status = "Reconnecting…"
            else -> {}
        }
    }

    // ---- what the PC sends ----

    private fun onData(a: ByteArray, binary: Boolean) {
        if (!binary) { val t = String(a); ui { note(t) }; return }
        if (a.isEmpty()) return
        bytesIn += a.size
        parts.add(a.copyOfRange(1, a.size))
        if (a[0].toInt() == 1) return
        val all = ByteArray(parts.sumOf { it.size }).also { o -> var i = 0; parts.forEach { System.arraycopy(it, 0, o, i, it.size); i += it.size } }
        parts.clear()
        if (all.isNotEmpty() && all[0] == '{'.code.toByte()) { val t = String(all); ui { note(t) }; return }
        frames++
        pending.set(all)
        if (closed || decoder.isShutdown) return
        if (decoding.compareAndSet(false, true)) try { decoder.execute { decodeLoop() } } catch (_: java.util.concurrent.RejectedExecutionException) { decoding.set(false) }
    }

    /** Only the newest picture is decoded: one that arrives while another decodes replaces it. */
    private fun decodeLoop() {
        while (true) {
            val b = pending.getAndSet(null)
            if (b == null) {
                decoding.set(false)
                if (pending.get() != null && decoding.compareAndSet(false, true)) continue
                return
            }
            val bmp = try { BitmapFactory.decodeByteArray(b, 0, b.size) } catch (_: Throwable) { null } ?: continue
            val img = bmp.asImageBitmap()
            lastPic = System.currentTimeMillis()
            ui { frame = img; if (!videoShown) { picW = bmp.width; picH = bmp.height } }
        }
    }

    private fun note(t: String) {
        val j = try { JSONObject(t) } catch (_: Exception) { return }
        if (j.has("clip") && wantClip) {
            wantClip = false
            val c = j.s("clip")
            if (c.isEmpty()) RtcNotice.say("$name's clipboard holds no text")
            else { AppState.ctx.getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText("From $name", c)); RtcNotice.say("Copied $name's clipboard here") }
            return
        }
        if (j.has("clipShare")) {
            val c = j.s("clipShare")
            if (RtcPrefs.clipShare && !held && c.isNotEmpty() && c != clipSeen[name]) {
                clipSeen[name] = c // before it is set: the listener must not send it back
                try { AppState.ctx.getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText("From $name", c)) } catch (_: Exception) {}
            }
            return
        }
        if (j.has("error")) { fail(j.s("error")); return }
        if (j.has("sound")) { soundWhy = if (j.s("sound") == "off") j.s("why").ifEmpty { "the PC could not capture its sound" } else ""; if (soundWhy.isNotEmpty()) RtcNotice.say("No sound from $name: $soundWhy"); return }
        if (j.s("switch").isNotEmpty()) { // the PC changed codec on this connection
            val c = j.s("switch"); asked = c; inUse = c; encoder = ""; onDc = dc != null && c == "h265"; lastPic = System.currentTimeMillis()
            if (j.b("stalled")) RtcNotice.say("$name sent no H.265 picture (${j.s("why")}); changed to ${RtcCodecs.name(c)}")
            else if (j.s("why").isNotEmpty()) RtcNotice.say("$name could not change to H.265 (${j.s("why")}); staying on ${RtcCodecs.name(c)}")
            return
        }
        if (j.has("noswitch")) { RtcNotice.say("$name cannot change to ${RtcCodecs.name(j.s("noswitch"))} now: close and open the screen again"); return }
        if (j.s("video") == "jpeg") { videoShown = false; inUse = "jpeg"; if (j.s("why").isNotEmpty()) RtcNotice.say(j.s("why")); return }
        if (j.s("video").isNotEmpty()) { inUse = j.s("video"); encoder = j.s("encoder"); if (inUse != asked) RtcNotice.say("Asked for ${RtcCodecs.name(asked)}; $name sends ${RtcCodecs.name(inUse)}"); return }
        if (j.has("perf")) {
            val p = j.optJSONObject("perf") ?: return
            pcSent = p.optDouble("sent", -1.0)
            val cn = RtcCodecs.name(p.s("codec"))
            // after 1.0.3: the PC's own path (zero-copy on the graphics card, as H.264/H.265 Smooth use) was shown as GDI
            capPath = when (p.s("via")) { "ffmpeg" -> "ffmpeg ${p.s("path")}"; "d3d11-mft" -> p.s("path").ifEmpty { "zero-copy D3D11" }; "dxgi" -> "Desktop Duplication"; else -> "GDI" }
            perf = when (p.s("via")) {
                "ffmpeg" -> "Capture and encoding: ffmpeg on the PC ($cn), ${p.s("path")}, ${p.s("size")}"
                "d3d11-mft" -> "Capture and encoding: Desktop Duplication → graphics card ($cn${if (encoder.isNotEmpty()) ", $encoder" else ""}), ${p.s("path")}, ${p.s("size")} · capture ${p.s("cap")} ms, encoding ${p.s("enc")} ms"
                else -> "Capture: ${if (p.s("via") == "dxgi") "Desktop Duplication" else "GDI"}${if (p.s("why").isNotEmpty()) " (${p.s("why")})" else ""}, ${p.s("cap")} ms a picture · Encoding ($cn): ${p.s("enc")} ms"
            } + " · sent ${p.s("sent")} of ${p.s("want")} a second"
            return
        }
        j.optJSONObject("screen")?.let { monitors = it.i("monitors", 1); isPhone = it.b("phone") }
    }

    private suspend fun stats(p: PeerConnection) {
        var lastT = System.currentTimeMillis()
        var vbLast = 0L
        while (scope.isActive && !closed) {
            delay(2000)
            if (closed || error.isNotEmpty()) return
            val rep = suspendCancellableCoroutine { k -> p.getStats { r -> if (k.isActive) k.resume(r) } }
            var via = ""; var vfps: Double? = null; var vb = 0L; var decoded = 0L
            // after 1.0.3: the pair in use is the transport's selected one (Android's WebRTC may not mark it nominated)
            val sel = rep.statsMap.values.firstOrNull { it.type == "transport" }?.members?.get("selectedCandidatePairId") as? String
            val pair = sel?.let { rep.statsMap[it] }
                ?: rep.statsMap.values.firstOrNull { it.type == "candidate-pair" && it.members["state"] == "succeeded" && it.members["nominated"] == true }
                ?: rep.statsMap.values.firstOrNull { it.type == "candidate-pair" && it.members["state"] == "succeeded" }
            pair?.let { r ->
                val l = rep.statsMap[r.members["localCandidateId"] as? String]
                val rm = rep.statsMap[r.members["remoteCandidateId"] as? String]
                via = if (l?.members?.get("candidateType") == "relay" || rm?.members?.get("candidateType") == "relay") "through the Cluster Master" else "direct"
            }
            rep.statsMap.values.forEach { r ->
                if (r.type == "inbound-rtp" && r.members["kind"] == "video") {
                    vfps = (r.members["framesPerSecond"] as? Number)?.toDouble() ?: 0.0
                    vb = (r.members["bytesReceived"] as? Number)?.toLong() ?: 0L
                    decoded = (r.members["framesDecoded"] as? Number)?.toLong() ?: 0L
                }
            }
            val now = System.currentTimeMillis()
            val dt = (now - lastT) / 1000.0; lastT = now
            if (held) { frames = 0; bytesIn = 0; continue }
            if (decoded > lastDecoded) { lastDecoded = decoded; lastPic = now }
            dc?.let { v -> val (n, size) = v.take(); if (onDc) { vfps = n / dt; bytesIn += size; if (n > 0) lastPic = now } }
            val video = videoShown && vfps != null
            if (vb > vbLast) { bytesIn += vb - vbLast; vbLast = vb }
            val shown = if (video) vfps!!.roundToInt() else (frames / dt).roundToInt()
            if (via.isNotEmpty()) netPath = via
            val cn = if (video) RtcCodecs.name(inUse.ifEmpty { asked }) else "JPEG"
            if (up) status = listOf(netPath.ifEmpty { "finding the path" }, cn, "$shown fps", "${humanBytes((bytesIn / dt).toLong())}/s", capPath).filter { it.isNotEmpty() }.joinToString(" · ")
            frames = 0; bytesIn = 0
            // connected but no picture: say so, and offer pictures instead of video
            val quiet = now - (if (lastPic > 0) lastPic else if (upAt > 0) upAt else now)
            // a still desktop sends nothing, which is not a fault: only when the PC says it is sending
            if (up && quiet > 12_000 && (pcSent > 0 || lastPic == 0L)) stalled = true else if (quiet < 3000) stalled = false
        }
    }

    fun fail(why: String) {
        main.removeCallbacks(giveUp)
        error = why; status = "Stopped"
        if (id.isNotEmpty()) { val i = id; id = ""; AppState.scope.launch { try { AppState.api("POST", "/api/rtc/close", jobj("id" to i), node) } catch (_: Exception) {} } }
        val p = pc; pc = null; inp = null
        dc?.close()
        if (p != null) main.postDelayed({ try { p.close(); p.dispose() } catch (_: Exception) {} }, 300)
    }

    fun close() {
        if (closed) return
        send(jobj("t" to "bye"))
        closed = true
        main.removeCallbacks(giveUp)
        scope.cancel()
        decoder.shutdown()
        dc?.close()
        if (id.isNotEmpty()) { val i = id; id = ""; AppState.scope.launch { try { AppState.api("POST", "/api/rtc/close", jobj("id" to i), node) } catch (_: Exception) {} } }
        val p = pc; pc = null; inp = null; track = null; audio = null
        if (p != null) main.postDelayed({ try { p.close(); p.dispose() } catch (_: Exception) {} }, 300)
    }

    // ---- what goes to the PC ----

    fun send(o: JSONObject) {
        val d = inp ?: return
        if (d.state() != DataChannel.State.OPEN) return
        try { d.send(DataChannel.Buffer(ByteBuffer.wrap(o.toString().toByteArray()), false)) } catch (_: Exception) {}
    }

    private fun at(t: String, p: Offset, b: Int? = null) = send(jobj("t" to t, "x" to p.x.toDouble(), "y" to p.y.toDouble()).also { if (b != null) it.put("b", b) })
    fun move(p: Offset) = at("m", p)
    fun down(p: Offset, b: Int = 0) = at("d", p, b)
    fun up(p: Offset, b: Int = 0) = at("u", p, b)
    fun click(p: Offset, b: Int = 0) { move(p); down(p, b); up(p, b) }
    /** A trackpad's move and buttons: from wherever the PC's pointer is. */
    fun moveBy(dx: Int, dy: Int) = send(jobj("t" to "r", "dx" to dx, "dy" to dy))
    fun button(down: Boolean, b: Int = 0) = send(jobj("t" to if (down) "d" else "u", "b" to b, "rel" to 1))
    fun clickHere(b: Int = 0) { button(true, b); button(false, b) }
    /** Positive scrolls down, as the browser's wheel does. */
    fun wheel(dy: Int) = send(jobj("t" to "w", "dy" to dy, "dx" to 0))

    fun key(code: String, key: String, down: Boolean) = send(jobj("t" to "k", "code" to code, "key" to key, "down" to down))

    /** A key pressed and let go, with the held modifiers (Ctrl, Alt, Win) then let go too. */
    fun press(code: String, key: String = "") { key(code, key, true); key(code, key, false); releaseMods() }

    fun toggleMod(code: String) {
        if (code in mods) { mods.remove(code); key(code, "", false) } else { mods.add(code); key(code, "", true) }
    }

    private fun releaseMods() { if (mods.isEmpty()) return; mods.toList().reversed().forEach { key(it, "", false) }; mods.clear() }

    fun type(c: Char) {
        when {
            c == '\n' -> press("Enter")
            c == '\t' -> press("Tab")
            c == ' ' -> press("Space", " ")
            // with Ctrl, Alt or Win held, the key itself (Ctrl+C is a key, not a character)
            mods.isNotEmpty() && c in 'a'..'z' -> press("Key" + c.uppercaseChar())
            mods.isNotEmpty() && c in 'A'..'Z' -> press("Key$c")
            mods.isNotEmpty() && c in '0'..'9' -> press("Digit$c")
            else -> press("", c.toString())
        }
    }

    fun combo(codes: List<String>) { codes.forEach { key(it, "", true) }; codes.reversed().forEach { key(it, "", false) } }

    /** Whether the codec chosen in the settings can be had on this connection. */
    fun canSwitch(k: String): Boolean {
        val c = RtcCodecs.wire(k)
        return liveCodec && up && videoShown && k != "p" && (c == "h264" || c == "h265") && (inUse == "h264" || inUse == "h265") && (c != "h265" || dc != null)
    }

    fun switchCodec(k: String) = send(jobj("t" to "codec", "c" to RtcCodecs.wire(k), "m" to if (RtcPrefs.h264Mode() == "eco") "eco" else "smooth"))

    /** Switches screens on the open connection; false when it takes a new connection instead. */
    fun switchTo(i: Int): Boolean {
        // not connected yet, or H.265: WebRTC's Android decoder stops when the picture changes size
        if (!up || onDc) return false
        monitor = i
        send(jobj("t" to "mon", "i" to i))
        return true
    }
    /** Takes this screen off show, keeping its connection, or brings it back. */
    fun hold(on: Boolean) {
        if (on) releaseMods()
        held = on
        send(jobj("t" to "hold", "on" to if (on) 1 else 0))
        try { audio?.setEnabled(!on) } catch (_: Exception) {}
        if (on) { dc?.pause(); return }
        muted = RtcPrefs.mute; vol = RtcPrefs.vol; fit = RtcPrefs.fit; applySound()
        lastPic = System.currentTimeMillis(); pcSent = -1.0; stalled = false
        send(jobj("t" to "kf"))
        syncClipShare() // the tick may have changed on another screen
    }
    fun quality() = send(RtcPrefs.preset(jobj("t" to "q")))
    fun clip(text: String) = send(jobj("t" to "clip", "text" to text.take(60_000)))
    fun clipGet() { wantClip = true; send(jobj("t" to "clipget")) }
    fun cad() = send(jobj("t" to "cad"))

    // ---- "Share clipboard" ----

    fun shareClipboard(on: Boolean) {
        RtcPrefs.clipShare = on
        clipSeen.remove(name) // ticking it sends what is here now
        syncClipShare()
    }

    private fun syncClipShare() {
        send(jobj("t" to "clipshare", "on" to if (RtcPrefs.clipShare) 1 else 0))
        pushClip()
    }

    /** Sends what was newly copied on this phone. Android lets an app read it only while in front. */
    fun pushClip() {
        if (!RtcPrefs.clipShare || held || isPhone || inp?.state() != DataChannel.State.OPEN) return
        val t = try { AppState.ctx.getSystemService(ClipboardManager::class.java).primaryClip?.getItemAt(0)?.coerceToText(AppState.ctx)?.toString() ?: "" } catch (_: Exception) { "" }
            .replace("\r\n", "\n")
        if (t.isEmpty() || t == clipSeen[name]) return
        clipSeen[name] = t
        if (JSONObject.quote(t).toByteArray().size > 60_000) RtcNotice.say("Too long to share with $name: send it as a file instead")
        else send(jobj("t" to "clip", "text" to t))
    }

    private companion object {
        /** Per PC: what this phone's clipboard held when last dealt with, so nothing goes round. */
        val clipSeen = HashMap<String, String>()
    }
}

private fun humanBytes(b: Long): String = when {
    b >= 1_048_576 -> "%.1f MB".format(b / 1_048_576.0)
    b >= 1024 -> "${b / 1024} KB"
    else -> "$b B"
}

/** Android key codes to the browser's key codes, which the PC's tray app understands (Rtc.cs). */
private fun domCode(k: Int): String? {
    return when (k) {
        in android.view.KeyEvent.KEYCODE_A..android.view.KeyEvent.KEYCODE_Z -> "Key" + ('A' + (k - android.view.KeyEvent.KEYCODE_A))
        in android.view.KeyEvent.KEYCODE_0..android.view.KeyEvent.KEYCODE_9 -> "Digit" + (k - android.view.KeyEvent.KEYCODE_0)
        in android.view.KeyEvent.KEYCODE_F1..android.view.KeyEvent.KEYCODE_F12 -> "F" + (k - android.view.KeyEvent.KEYCODE_F1 + 1)
        in android.view.KeyEvent.KEYCODE_NUMPAD_0..android.view.KeyEvent.KEYCODE_NUMPAD_9 -> "Numpad" + (k - android.view.KeyEvent.KEYCODE_NUMPAD_0)
        android.view.KeyEvent.KEYCODE_ENTER -> "Enter"
        android.view.KeyEvent.KEYCODE_NUMPAD_ENTER -> "NumpadEnter"
        android.view.KeyEvent.KEYCODE_DEL -> "Backspace"
        android.view.KeyEvent.KEYCODE_FORWARD_DEL -> "Delete"
        android.view.KeyEvent.KEYCODE_TAB -> "Tab"
        android.view.KeyEvent.KEYCODE_ESCAPE -> "Escape"
        android.view.KeyEvent.KEYCODE_SPACE -> "Space"
        android.view.KeyEvent.KEYCODE_DPAD_LEFT -> "ArrowLeft"
        android.view.KeyEvent.KEYCODE_DPAD_RIGHT -> "ArrowRight"
        android.view.KeyEvent.KEYCODE_DPAD_UP -> "ArrowUp"
        android.view.KeyEvent.KEYCODE_DPAD_DOWN -> "ArrowDown"
        android.view.KeyEvent.KEYCODE_MOVE_HOME -> "Home"
        android.view.KeyEvent.KEYCODE_MOVE_END -> "End"
        android.view.KeyEvent.KEYCODE_PAGE_UP -> "PageUp"
        android.view.KeyEvent.KEYCODE_PAGE_DOWN -> "PageDown"
        android.view.KeyEvent.KEYCODE_INSERT -> "Insert"
        android.view.KeyEvent.KEYCODE_SHIFT_LEFT -> "ShiftLeft"
        android.view.KeyEvent.KEYCODE_SHIFT_RIGHT -> "ShiftRight"
        android.view.KeyEvent.KEYCODE_CTRL_LEFT -> "ControlLeft"
        android.view.KeyEvent.KEYCODE_CTRL_RIGHT -> "ControlRight"
        android.view.KeyEvent.KEYCODE_ALT_LEFT -> "AltLeft"
        android.view.KeyEvent.KEYCODE_ALT_RIGHT -> "AltRight"
        android.view.KeyEvent.KEYCODE_META_LEFT -> "MetaLeft"
        android.view.KeyEvent.KEYCODE_META_RIGHT -> "MetaRight"
        android.view.KeyEvent.KEYCODE_CAPS_LOCK -> "CapsLock"
        android.view.KeyEvent.KEYCODE_MINUS -> "Minus"
        android.view.KeyEvent.KEYCODE_EQUALS -> "Equal"
        android.view.KeyEvent.KEYCODE_LEFT_BRACKET -> "BracketLeft"
        android.view.KeyEvent.KEYCODE_RIGHT_BRACKET -> "BracketRight"
        android.view.KeyEvent.KEYCODE_BACKSLASH -> "Backslash"
        android.view.KeyEvent.KEYCODE_SEMICOLON -> "Semicolon"
        android.view.KeyEvent.KEYCODE_APOSTROPHE -> "Quote"
        android.view.KeyEvent.KEYCODE_GRAVE -> "Backquote"
        android.view.KeyEvent.KEYCODE_COMMA -> "Comma"
        android.view.KeyEvent.KEYCODE_PERIOD -> "Period"
        android.view.KeyEvent.KEYCODE_SLASH -> "Slash"
        android.view.KeyEvent.KEYCODE_SYSRQ -> "PrintScreen"
        else -> null
    }
}

private const val SENTINEL = "  "

/**
 * The screen: the picture fills the phone, with a bar of controls over it that rolls up.
 * Touch works like a touch screen on the PC: tap to click, hold for a right click, drag to drag,
 * two fingers to scroll, pinch to zoom in (then two fingers move the view).
 */
@Composable
fun RtcScreen(node: String, monitor: Int, onClose: () -> Unit) {
    val name = AppState.nodeName(node)
    var gen by remember { mutableIntStateOf(0) }
    // a PC that stops as soon as it is asked for video (an encoder that fails there) gets asked
    // for pictures instead, once, without making the viewer find the setting
    var jpeg by remember(node) { mutableStateOf(false) }
    var mon by rememberSaveable(node, monitor) { mutableIntStateOf(monitor) }
    // as the Windows app's tabs: a connection for each screen, made ahead of time and held, so
    // changing screens is near instant
    val sessions = remember(node, monitor, gen) { HashMap<Int, RtcSession>() }
    fun open(i: Int, held: Boolean) = RtcSession(node, i, name, jpeg, held).also { it.start() }
    val s = remember(sessions, mon) { sessions.getOrPut(mon) { open(mon, false) } }
    var warm by remember { mutableIntStateOf(0) }
    // the screen count is kept over a new connection, so the selector does not blink away
    var screens by remember(node) { mutableIntStateOf(0) }
    LaunchedEffect(s.monitors) { if (s.monitors > 0) screens = s.monitors }
    val asking = rememberCoroutineScope()
    val identify: () -> Unit = {
        asking.launch { try { AppState.api("POST", "/api/rtc/identify", jobj(), node) } catch (e: Exception) { AppState.toast(e.message ?: "The numbers could not be shown") } }
    }
    val pick = { i: Int ->
        if (i != mon) {
            if (s.tabs) {
                s.hold(true)
                sessions[i]?.let { if (it.error.isNotEmpty()) { it.close(); sessions.remove(i) } else it.hold(false) }
            } else if (s.switchTo(i)) { sessions.remove(mon); sessions[i] = s } // an older PC: the one connection
            else gen++
            mon = i
        }
    }
    // the other screens connect in the background once this one is up (four at most)
    LaunchedEffect(sessions, s.up, screens, warm) {
        if (!s.up || !s.tabs || screens < 2) return@LaunchedEffect
        delay(1200)
        for (i in 0 until min(screens, 4)) if (sessions[i] == null) { sessions[i] = open(i, true); delay(300) }
    }
    LaunchedEffect(s, s.error) {
        if (s.error.isNotEmpty() && s.askedVideo && s.frame == null && !s.videoShown && !jpeg) {
            jpeg = true; RtcNotice.say("$name stopped when asked for video: showing pictures (JPEG) instead"); gen++
        }
    }
    DisposableEffect(sessions) { onDispose { sessions.values.forEach { it.close() }; sessions.clear() } }
    var bars by remember { mutableStateOf(true) }
    var kb by remember { mutableStateOf(false) }
    var keysMenu by remember { mutableStateOf(false) }
    var settings by remember { mutableStateOf(false) }
    var usb by remember { mutableStateOf(false) }
    var clip by remember { mutableStateOf<String?>(null) }
    val landscape = LocalConfiguration.current.orientation == android.content.res.Configuration.ORIENTATION_LANDSCAPE
    Dialog(onClose, DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        val view = LocalView.current
        val window = (view.parent as? DialogWindowProvider)?.window
        // full screen: the bar lies over the picture, the phone's own bars come back with a swipe
        LaunchedEffect(window) {
            window?.let { w ->
                w.setSoftInputMode(android.view.WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE)
                WindowCompat.getInsetsController(w, view).apply {
                    systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
                    hide(WindowInsetsCompat.Type.systemBars())
                }
            }
        }
        DisposableEffect(Unit) { view.keepScreenOn = true; onDispose { view.keepScreenOn = false } }
        DisposableEffect(s) {
            val cm = AppState.ctx.getSystemService(ClipboardManager::class.java)
            val copied = ClipboardManager.OnPrimaryClipChangedListener { s.pushClip() }
            val focused = android.view.ViewTreeObserver.OnWindowFocusChangeListener { if (it) s.pushClip() }
            cm.addPrimaryClipChangedListener(copied)
            view.viewTreeObserver.addOnWindowFocusChangeListener(focused)
            onDispose { cm.removePrimaryClipChangedListener(copied); view.viewTreeObserver.removeOnWindowFocusChangeListener(focused) }
        }
        Column(Modifier.fillMaxSize().background(Color.Black).windowInsetsPadding(WindowInsets.displayCutout).imePadding()) {
            Box(Modifier.weight(1f).fillMaxWidth()) {
                RtcPicture(s)
                // a touch outside the open bar only rolls it up: it must not click on the PC
                if (bars && s.up && s.error.isEmpty()) Box(Modifier.fillMaxSize().pointerInput(Unit) {
                    awaitEachGesture {
                        awaitFirstDown().consume()
                        do { val e = awaitPointerEvent(); e.changes.forEach { it.consume() } } while (e.changes.any { it.pressed })
                        bars = false
                    }
                })
                // the last picture stays behind an error: dimmed, so the words can be read
                if (s.error.isNotEmpty()) Box(Modifier.fillMaxSize().background(Color(0x99000000)))
                when {
                    s.error.isNotEmpty() -> Column(Modifier.align(Alignment.Center).padding(24.dp).background(Color(0xF215181D), RoundedCornerShape(12.dp)).padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Text(s.error, color = Color(0xFFFF8A80), textAlign = TextAlign.Center, fontSize = 14.sp)
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            OutlinedButton({ gen++ }) { Text("Refresh") }
                            AppState.nodeObj(node)?.let { n -> OutlinedButton({ onClose(); remote(n, 3389) }) { Text("Remote Desktop instead") } }
                        }
                    }
                    !s.up || (s.frame == null && !s.videoShown) -> Column(Modifier.align(Alignment.Center), horizontalAlignment = Alignment.CenterHorizontally) {
                        CircularProgressIndicator(color = Color.White)
                        Spacer(Modifier.height(12.dp))
                        Text(if (s.up) "Waiting for the picture from $name…" else "Connecting to $name…", color = Color(0xFFCCCCCC), fontSize = 13.sp)
                    }
                    s.stalled -> Column(Modifier.align(Alignment.Center).background(Color(0xCC000000), RoundedCornerShape(10.dp)).padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text("No picture from $name for 12 seconds.", color = Color.White, fontSize = 13.sp)
                        if (s.askedVideo) OutlinedButton({ jpeg = true; gen++ }) { Text("Retry with pictures (JPEG)") }
                    }
                }
                if (RtcNotice.text.isNotEmpty()) Text(RtcNotice.text, Modifier.align(Alignment.BottomCenter).padding(16.dp).background(Color(0xDD202428), RoundedCornerShape(10.dp)).padding(horizontal = 14.dp, vertical = 10.dp), color = Color.White, fontSize = 13.sp)
                // the bar, over the picture, with the tab under it that rolls it up and down
                Column(Modifier.align(Alignment.TopCenter).fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
                    if (bars) Column(Modifier.fillMaxWidth().background(Color(0xEB15181D)).pointerInput(Unit) { detectTapGestures {} }) {
                        Row(Modifier.fillMaxWidth().padding(end = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                            IconButton(onClose) { Icon(Icons.AutoMirrored.Outlined.ArrowBack, "Close", tint = Color.White) }
                            Column(Modifier.weight(1f)) {
                                Text((if (mon > 0) "Screen ${mon + 1} · " else if (mon < 0) "All screens · " else "") + name, color = Color.White, fontWeight = FontWeight.SemiBold, fontSize = 15.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Text(s.status, color = Color(0xFFAAB0B8), fontSize = 11.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            }
                            if (landscape && screens > 1) RtcScreens(screens, mon, pick, identify)
                            if (s.soundOn) IconButton({ s.toggleMute() }) { Icon(if (s.muted) Icons.AutoMirrored.Outlined.VolumeOff else Icons.AutoMirrored.Outlined.VolumeUp, if (s.muted) "Unmute the PC's sound" else "Mute the PC's sound", tint = if (s.soundWhy.isNotEmpty()) Color(0xFFAAB0B8) else Color.White) }
                            val paste = { clip = try { AppState.ctx.getSystemService(ClipboardManager::class.java).primaryClip?.getItemAt(0)?.coerceToText(AppState.ctx)?.toString() ?: "" } catch (_: Exception) { "" } }
                            @Composable fun keys() = DropdownMenu(keysMenu, { keysMenu = false }) {
                                listOf("Windows key" to listOf("MetaLeft"), "Alt+Tab" to listOf("AltLeft", "Tab"), "Task Manager (Ctrl+Shift+Esc)" to listOf("ControlLeft", "ShiftLeft", "Escape"),
                                    "Lock (Windows+L)" to listOf("MetaLeft", "KeyL"), "Desktop (Windows+D)" to listOf("MetaLeft", "KeyD"), "Close window (Alt+F4)" to listOf("AltLeft", "F4"))
                                    .forEach { (l, k) -> DropdownMenuItem({ Text(l) }, { keysMenu = false; s.combo(k) }) }
                                DropdownMenuItem({ Text("Ctrl+Alt+Del (secure sign-in)") }, { keysMenu = false; s.cad() })
                            }
                            if (landscape) {
                                IconButton({ kb = !kb }) { Icon(Icons.Outlined.Keyboard, "Keyboard", tint = if (kb) Color(0xFF7CB7FF) else Color.White) }
                                Box {
                                    IconButton({ keysMenu = true }) { Icon(Icons.Outlined.KeyboardCommandKey, "Send keys", tint = Color.White) }
                                    keys()
                                }
                                IconButton({ paste() }) { Icon(Icons.Outlined.ContentPaste, "Clipboard", tint = Color.White) }
                                IconButton({ usb = true }) { Icon(Icons.Outlined.Usb, "USB devices", tint = Color.White) }
                            }
                            if (landscape) IconButton({ gen++ }) { Icon(Icons.Outlined.Refresh, "Refresh", tint = Color.White) }
                            IconButton({ settings = true }) { Icon(Icons.Outlined.Settings, "Connection settings", tint = Color.White) }
                            // held upright there is no room: only sound and settings stay, the rest is in one menu
                            if (!landscape) Box {
                                var more by remember { mutableStateOf(false) }
                                IconButton({ more = true }) { Icon(Icons.Outlined.MoreVert, "More", tint = if (kb) Color(0xFF7CB7FF) else Color.White) }
                                DropdownMenu(more, { more = false }) {
                                    @Composable fun item(label: String, icon: androidx.compose.ui.graphics.vector.ImageVector, act: () -> Unit) =
                                        DropdownMenuItem({ Text(label) }, { more = false; act() }, leadingIcon = { Icon(icon, null) })
                                    item(if (kb) "Hide keyboard" else "Keyboard", Icons.Outlined.Keyboard) { kb = !kb }
                                    item("Send keys", Icons.Outlined.KeyboardCommandKey) { keysMenu = true }
                                    item("Clipboard", Icons.Outlined.ContentPaste) { paste() }
                                    item("USB devices", Icons.Outlined.Usb) { usb = true }
                                    item("Refresh", Icons.Outlined.Refresh) { gen++ }
                                }
                                keys()
                            }
                        }
                        if (!landscape && screens > 1) Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 8.dp), horizontalArrangement = Arrangement.Center) {
                            RtcScreens(screens, mon, pick, identify)
                        }
                    }
                    Box(Modifier.size(width = 112.dp, height = 40.dp)
                        .clip(RoundedCornerShape(bottomStart = 18.dp, bottomEnd = 18.dp)).background(if (bars) Color(0xEB15181D) else Color(0x59000000))
                        .clickable(onClickLabel = if (bars) "Roll up the title bar" else "Show the title bar") { bars = !bars }, contentAlignment = Alignment.Center) {
                        Icon(if (bars) Icons.Filled.ArrowDropUp else Icons.Filled.ArrowDropDown, if (bars) "Roll up the title bar" else "Show the title bar",
                            tint = Color.White.copy(alpha = if (bars) 1f else 0.7f), modifier = Modifier.size(36.dp))
                    }
                }
            }
            if (kb) RtcKeyboard(s) { kb = false }
        }
        clip?.let { c ->
            var text by remember(c) { mutableStateOf(c) }
            AlertDialog({ clip = null }, title = { Text("Clipboard · $name") },
                text = { Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(text, { text = it }, label = { Text("Text for $name's clipboard") }, modifier = Modifier.fillMaxWidth(), maxLines = 6)
                    if (!s.isPhone) RtcShareClip(s)
                    Text("Send puts the text on the PC's clipboard: paste it there with Ctrl+V. Get copies the PC's clipboard to this phone.", fontSize = 12.sp, color = muted())
                } },
                confirmButton = { TextButton({ s.clip(text); clip = null; RtcNotice.say("On $name's clipboard: press Ctrl+V there") }) { Text("Send") } },
                dismissButton = { TextButton({ s.clipGet(); clip = null; RtcNotice.say("Asking $name for its clipboard…") }) { Text("Get the PC's") } })
        }
        // the held screens are connected again with the new choices
        if (settings) RtcSettings(s, { settings = false; sessions.keys.filter { it != mon }.forEach { sessions.remove(it)?.close() }; warm++ }) { gen++ }
        if (usb) UsbPicker(node, { usb = false }) { RtcNotice.say(it) }
    }
}

@Composable
private fun RtcPicture(s: RtcSession) {
    var box by remember { mutableStateOf(IntSize.Zero) }
    var zoom by remember { mutableStateOf(1f) }
    var pan by remember { mutableStateOf(Offset.Zero) }
    val haptic = LocalHapticFeedback.current
    val density = LocalDensity.current
    LaunchedEffect(s.monitor) { zoom = 1f; pan = Offset.Zero }
    /** Where the picture shows; [keep]: in its own shape, whatever the choice. */
    fun fit(keep: Boolean = false): Rect {
        val bw = box.width.toFloat(); val bh = box.height.toFloat()
        if (s.picW <= 0 || s.picH <= 0 || bw <= 0f) return Rect(0f, 0f, bw, bh)
        val sx = bw / s.picW; val sy = bh / s.picH
        val mode = if (keep) "fit" else s.fit
        val fw = s.picW * when (mode) { "stretch" -> sx; "fill" -> maxOf(sx, sy); else -> min(sx, sy) }
        val fh = s.picH * when (mode) { "stretch" -> sy; "fill" -> maxOf(sx, sy); else -> min(sx, sy) }
        return Rect((bw - fw) / 2, (bh - fh) / 2, (bw + fw) / 2, (bh + fh) / 2)
    }
    fun norm(p: Offset): Offset {
        val r = fit(); val c = (p - pan) / zoom
        return Offset(((c.x - r.left) / r.width).coerceIn(0f, 1f), ((c.y - r.top) / r.height).coerceIn(0f, 1f))
    }
    fun clampPan(p: Offset, z: Float) = Offset(p.x.coerceIn(box.width * (1 - z), 0f), p.y.coerceIn(box.height * (1 - z), 0f))
    Box(Modifier.fillMaxSize().clipToBounds().onSizeChanged { box = it }.pointerInput(s) {
        val slop = viewConfiguration.touchSlop
        awaitEachGesture {
            val first = awaitFirstDown(requireUnconsumed = false)
            val t0 = first.uptimeMillis
            var pos = first.position
            var dragging = false; var longFired = false
            var two = false; var twoMode = 0 // 0 not yet decided, 1 scroll, 2 pinch
            var span0 = 0f; var cent0 = Offset.Zero; var lastCent = Offset.Zero; var zoom0 = 1f; var pan0 = Offset.Zero
            var acc = 0f; var lastMove = 0L; var twoUpAt = 0L
            // trackpad: the finger moves the pointer from where it is; a tap clicks there, holding
            // and then moving drags, holding and letting go is a right click
            val pad = RtcPrefs.mouse == "pad" && !s.isPhone
            var last = first.position; var moved = false; var owed = Offset.Zero
            val step = 1.6f / density.density // PC pixels for each pixel of the phone
            while (true) {
                val ev = if (!dragging && !two && !longFired) withTimeoutOrNull(maxOf(1L, 500L - ((currentEvent.changes.firstOrNull()?.uptimeMillis ?: t0) - t0))) { awaitPointerEvent() } else awaitPointerEvent()
                if (ev == null) { // held without moving: a right click
                    longFired = true; haptic.performHapticFeedback(HapticFeedbackType.LongPress); if (!pad) s.click(norm(pos), 2); continue
                }
                ev.changes.forEach { it.consume() }
                val pressed = ev.changes.filter { it.pressed }
                if (pressed.size >= 2) {
                    val a = pressed[0].position; val b = pressed[1].position
                    val cent = (a + b) / 2f; val span = (a - b).getDistance()
                    if (!two) {
                        two = true
                        if (dragging) { if (pad) s.button(false) else s.up(norm(pos)); dragging = false }
                        span0 = span; cent0 = cent; lastCent = cent; zoom0 = zoom; pan0 = pan; twoUpAt = ev.changes.first().uptimeMillis
                    }
                    if (twoMode == 0) {
                        if (abs(span - span0) > 48f) twoMode = 2
                        else if ((cent - cent0).getDistance() > slop) twoMode = if (zoom > 1.01f) 2 else 1
                    }
                    if (twoMode == 2) {
                        val z = (zoom0 * span / maxOf(1f, span0)).coerceIn(1f, 5f)
                        zoom = z
                        pan = clampPan(cent - (cent0 - pan0) * (z / zoom0), z)
                    } else if (twoMode == 1) {
                        acc += cent.y - lastCent.y
                        while (acc <= -60f) { s.wheel(120); acc += 60f }  // fingers up: further down the page
                        while (acc >= 60f) { s.wheel(-120); acc -= 60f }
                    }
                    lastCent = cent
                    continue
                }
                if (pressed.isEmpty()) {
                    val c = ev.changes.first()
                    when {
                        two -> if (twoMode == 0 && c.uptimeMillis - twoUpAt < 350) { if (pad) s.clickHere(2) else s.click(norm(lastCent), 2) } // a two-finger tap: a right click
                        dragging -> if (pad) s.button(false) else s.up(norm(c.position))
                        pad -> if (!moved) s.clickHere(if (longFired) 2 else 0)
                        !longFired -> s.click(norm(pos))
                    }
                    break
                }
                if (two) continue // one finger left after two: wait for it to lift
                val c = pressed.first()
                if (pad) {
                    if (!moved && (c.position - first.position).getDistance() > slop) {
                        moved = true
                        if (longFired) { s.button(true); dragging = true }
                        longFired = true // no right click for a finger that moved
                    }
                    if (moved) {
                        owed += (c.position - last) * step
                        last = c.position
                        val t = c.uptimeMillis
                        val dx = owed.x.toInt(); val dy = owed.y.toInt()
                        if (t - lastMove >= 16 && (dx != 0 || dy != 0)) { lastMove = t; s.moveBy(dx, dy); owed -= Offset(dx.toFloat(), dy.toFloat()) }
                    }
                    continue
                }
                if (!dragging && !longFired && (c.position - first.position).getDistance() > slop) {
                    dragging = true; s.move(norm(first.position)); s.down(norm(first.position))
                }
                if (dragging) {
                    pos = c.position
                    val t = c.uptimeMillis
                    if (t - lastMove >= 16) { lastMove = t; s.move(norm(pos)) }
                }
            }
        }
    }) {
        Box(Modifier.fillMaxSize().graphicsLayer { scaleX = zoom; scaleY = zoom; translationX = pan.x; translationY = pan.y; transformOrigin = TransformOrigin(0f, 0f) }) {
            // the view keeps the picture's shape (its renderer crops otherwise) and is scaled to the chosen size
            val r = fit(keep = true); val shown = fit()
            val pic = Modifier.offset { IntOffset(r.left.roundToInt(), r.top.roundToInt()) }.size(with(density) { r.width.toDp() }, with(density) { r.height.toDp() })
                .graphicsLayer { if (r.width > 0f && r.height > 0f) { scaleX = shown.width / r.width; scaleY = shown.height / r.height } }
            val t = s.track
            val v = s.dc
            val source: Any? = if (s.onDc) v else t
            // zoomed in, the video view is laid out larger (and scaled back down): it draws at its own size in
            // pixels, so at the fitted size a zoom only enlarged a picture already shrunk to the phone's width
            val k = if (r.width > 0f) min(ceil(zoom), maxOf(1f, s.picW / r.width)) else 1f
            val vid = Modifier.offset { IntOffset(shown.left.roundToInt(), shown.top.roundToInt()) }
                .wrapContentSize(Alignment.TopStart, unbounded = true)
                .size(with(density) { (r.width * k).toDp() }, with(density) { (r.height * k).toDp() })
                .graphicsLayer {
                    transformOrigin = TransformOrigin(0f, 0f)
                    if (r.width > 0f && r.height > 0f) { scaleX = shown.width / (r.width * k); scaleY = shown.height / (r.height * k) }
                }
            if (source != null && s.askedVideo) androidx.compose.runtime.key(source) {
                AndroidView(modifier = vid.alpha(if (s.videoShown) 1f else 0f), factory = { ctx ->
                    VideoTextureViewRenderer(ctx).apply {
                        init(RtcLib.egl.eglBaseContext, object : RendererCommon.RendererEvents {
                            override fun onFirstFrameRendered() { post { s.videoShown = true } }
                            override fun onFrameResolutionChanged(w: Int, h: Int, rot: Int) {
                                post { if (rot % 180 == 0) { s.picW = w; s.picH = h } else { s.picW = h; s.picH = w } }
                            }
                        })
                        setScalingType(RendererCommon.ScalingType.SCALE_ASPECT_FIT)
                        if (source === v) v?.sink = this else t?.addSink(this)
                    }
                }, onRelease = { view ->
                    try { t?.removeSink(view); if (v?.sink === view) v.sink = null } catch (_: Exception) {}
                })
            }
            val f = s.frame
            if (f != null && !s.videoShown) Image(f, null, pic, contentScale = ContentScale.FillBounds)
        }
    }
}

/** A button for each screen (a monitor with its number inside, as on the web), one for all of them,
 *  and one that shows each screen's number on the PC. */
@Composable
private fun RtcScreens(count: Int, current: Int, pick: (Int) -> Unit, identify: () -> Unit) {
    Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
        ((0 until count) + -1).forEach { i ->
            val on = i == current
            val c = if (on) Color(0xFF7CB7FF) else Color.White
            Box(Modifier.height(40.dp).widthIn(min = 40.dp).clip(RoundedCornerShape(8.dp)).background(if (on) Color(0x337CB7FF) else Color.Transparent)
                .selectable(on) { pick(i) }.semantics { contentDescription = if (i < 0) "All screens" else "Screen ${i + 1}" }.padding(horizontal = 6.dp),
                contentAlignment = Alignment.Center) {
                if (i < 0) Text("All", color = c, fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                else Column(horizontalAlignment = Alignment.CenterHorizontally) {
                    Box(Modifier.size(width = 26.dp, height = 19.dp).border(1.5.dp, c, RoundedCornerShape(3.dp)), contentAlignment = Alignment.Center) {
                        Text("${i + 1}", color = c, fontSize = 11.sp, lineHeight = 11.sp, fontWeight = FontWeight.Bold)
                    }
                    Box(Modifier.size(width = 2.dp, height = 3.dp).background(c))
                    Box(Modifier.size(width = 12.dp, height = 1.5.dp).background(c))
                }
            }
        }
        Box(Modifier.height(40.dp).widthIn(min = 40.dp).clip(RoundedCornerShape(8.dp))
            .clickable(onClickLabel = "Identify screens") { identify() }.semantics { contentDescription = "Identify screens" }.padding(horizontal = 6.dp),
            contentAlignment = Alignment.Center) {
            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                Box(Modifier.size(width = 26.dp, height = 19.dp).border(1.5.dp, Color(0xFFAAB0B8), RoundedCornerShape(3.dp)), contentAlignment = Alignment.Center) {
                    Text("?", color = Color.White, fontSize = 11.sp, lineHeight = 11.sp, fontWeight = FontWeight.Bold)
                }
                Box(Modifier.size(width = 2.dp, height = 3.dp).background(Color(0xFFAAB0B8)))
                Box(Modifier.size(width = 12.dp, height = 1.5.dp).background(Color(0xFFAAB0B8)))
            }
        }
    }
}

/** The phone's keyboard for the PC, with the keys a phone keyboard lacks. */
@Composable
private fun RtcKeyboard(s: RtcSession, hide: () -> Unit) {
    val focus = remember { FocusRequester() }
    val ime = LocalSoftwareKeyboardController.current
    var tf by remember { mutableStateOf(TextFieldValue(SENTINEL, TextRange(SENTINEL.length))) }
    LaunchedEffect(Unit) { focus.requestFocus(); ime?.show() }
    DisposableEffect(Unit) { onDispose { ime?.hide() } }
    Row(Modifier.fillMaxWidth().background(Color(0xFF15181D)).horizontalScroll(rememberScrollState()).padding(horizontal = 4.dp, vertical = 2.dp),
        horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
        @Composable fun k(label: String, on: Boolean = false, act: () -> Unit) =
            FilterChip(on, act, { Text(label, fontSize = 13.sp) })
        k("Esc") { s.press("Escape") }
        k("Tab") { s.press("Tab") }
        k("Ctrl", "ControlLeft" in s.mods) { s.toggleMod("ControlLeft") }
        k("Alt", "AltLeft" in s.mods) { s.toggleMod("AltLeft") }
        k("Shift", "ShiftLeft" in s.mods) { s.toggleMod("ShiftLeft") }
        k("Win", "MetaLeft" in s.mods) { s.toggleMod("MetaLeft") }
        k("←") { s.press("ArrowLeft") }
        k("↑") { s.press("ArrowUp") }
        k("↓") { s.press("ArrowDown") }
        k("→") { s.press("ArrowRight") }
        k("Del") { s.press("Delete") }
        k("Home") { s.press("Home") }
        k("End") { s.press("End") }
        (1..12).forEach { n -> k("F$n") { s.press("F$n") } }
        k("Hide") { hide() }
    }
    BasicTextField(tf, { v ->
        val old = tf.text; val new = v.text
        val cp = old.commonPrefixWith(new)
        repeat(old.length - cp.length) { s.press("Backspace") }
        new.substring(cp.length).forEach { s.type(it) }
        tf = TextFieldValue(SENTINEL, TextRange(SENTINEL.length))
    }, Modifier.size(1.dp).alpha(0f).focusRequester(focus).onPreviewKeyEvent { e ->
        // a hardware keyboard (or a key the phone's keyboard sends as a key): the key itself
        val code = domCode(e.nativeKeyEvent.keyCode) ?: return@onPreviewKeyEvent false
        when (e.type) { KeyEventType.KeyDown -> s.key(code, "", true); KeyEventType.KeyUp -> s.key(code, "", false); else -> {} }
        true
    }, keyboardOptions = KeyboardOptions(autoCorrectEnabled = false, keyboardType = KeyboardType.Password))
}

@Composable
private fun RtcSettings(s: RtcSession, dismiss: () -> Unit, reconnect: () -> Unit) {
    var q by remember { mutableStateOf(RtcPrefs.q) }
    var rate by remember { mutableStateOf(RtcPrefs.rate) }
    var codec by remember { mutableStateOf(RtcPrefs.vcodec) }
    var direct by remember { mutableStateOf(RtcPrefs.direct) }
    var sound by remember { mutableStateOf(RtcPrefs.sound) }
    var mouse by remember { mutableStateOf(RtcPrefs.mouse) }
    // H.264 and H.265 change while connected; the rest reconnects
    val live = codec != RtcPrefs.vcodec && s.canSwitch(codec)
    val again = codec != RtcPrefs.vcodec && !live || direct != RtcPrefs.direct || sound != s.soundOn
    // after 1.0.3: drop-downs instead of rows of pills; what the PC or this phone cannot do stays listed, greyed, with why
    fun why(k: String): String? {
        val c = RtcCodecs.wire(k)
        if (k == "p" || k == "vs") return null
        if (c !in RtcLib.decodes) return "this phone can't decode ${RtcCodecs.name(c)}"
        if (c !in s.pcCodecs) return s.codecWhy[c]?.takeIf { it.isNotEmpty() }
            ?: if (c == "h265") "the PC's graphics card has no H.265 encoder" else if (!s.pcFfmpeg) "needs ffmpeg on the PC (Deployment › Programs)" else "the PC's encoder check failed"
        return null
    }
    AlertDialog(dismiss, title = { Text("Connection settings") }, text = {
        Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            RtcDrop("Picture", listOf(
                RtcOpt("vs", "Video · H.264", "Made on the PC's graphics card (recommended)"),
                RtcOpt("hs", "Video · H.265", "Like H.264 with about half the data", why("hs")),
                RtcOpt("av1", "Video · AV1", "Fewest bits for the same picture (ffmpeg on the PC)", why("av1")),
                RtcOpt("vp9", "Video · VP9", "Fewer bits than H.264 (ffmpeg on the PC)", why("vp9")),
                RtcOpt("vp8", "Video · VP8", "Works almost everywhere (ffmpeg on the PC)", why("vp8")),
                RtcOpt("p", "Pictures · JPEG", "Works everywhere, needs more data")), if (codec == "hs" && why("hs") != null) "vs" else codec) { codec = it }
            RtcDrop("Frame rate", listOf(
                RtcOpt("60", "Smooth · 60 fps", "Stays at 60 even when the screen is still (recommended)"),
                RtcOpt("eco", "Smooth · 30 fps", "Stays at 30 even when the screen is still; about half the work of 60"),
                RtcOpt("saver", "Eco · up to 30 fps", "Sends only when the screen changes: less data and battery"),
                RtcOpt("auto", "Smooth · by quality, 10 to 30 fps", "Steady at the rate set by the quality below")), rate) { rate = it; RtcPrefs.rate = it; s.quality() }
            RtcDrop("Quality", listOf(
                RtcOpt("l", "Low (slow connection)"), RtcOpt("m", "Medium"), RtcOpt("h", "High"), RtcOpt("x", "Very high (full size)")), q) { q = it; RtcPrefs.q = it; s.quality() }
            RtcDrop("Picture size", listOf(RtcOpt("fit", "Fit the screen"), RtcOpt("stretch", "Stretch to fill"), RtcOpt("fill", "Zoom to fill", "Crops the edges")),
                s.fit) { s.fit = it; RtcPrefs.fit = it }
            if (!s.isPhone) RtcDrop("Mouse", listOf(
                RtcOpt("pointer", "Pointer", "The mouse jumps to where you touch"),
                RtcOpt("pad", "Trackpad", "Drag to move, tap to click, hold then drag to drag, two fingers for right click and scroll")),
                mouse) { mouse = it; RtcPrefs.mouse = it }
            // 1.0.2: the PC's sound (what its speakers play; they keep playing)
            RtcDrop("Sound", listOf(RtcOpt("on", "Play the PC's sound"), RtcOpt("off", "Off")), if (sound) "on" else "off") { sound = it == "on" }
            if (sound && s.soundOn) {
                Text(if (s.muted) "Muted" else "Volume ${s.vol}%", fontSize = 12.sp, color = muted())
                Slider(s.vol.toFloat(), { s.setVolume(it.toInt()) }, valueRange = 0f..100f)
            }
            if (!s.isPhone) RtcShareClip(s)
            if (s.soundWhy.isNotEmpty()) Text("No sound from the PC: ${s.soundWhy}", fontSize = 11.sp, color = muted())
            RtcDrop("Path", listOf(RtcOpt("auto", "Auto", "Direct when it can, else through the Cluster Master"), RtcOpt("direct", "Direct only", "Never through the Cluster Master's relay")),
                if (direct) "direct" else "auto") { direct = it == "direct" }
            if (s.netPath.isNotEmpty()) Text("Now: ${s.netPath}${if (s.capPath.isNotEmpty()) " · on the PC: ${s.capPath}" else ""}", fontSize = 12.sp, color = muted())
            if (s.perf.isNotEmpty()) Text(s.perf, fontSize = 11.sp, color = muted())
        }
    }, confirmButton = {
        TextButton({ RtcPrefs.vcodec = codec; RtcPrefs.direct = direct; RtcPrefs.sound = sound; dismiss(); if (again) reconnect() else if (live) s.switchCodec(codec) }) { Text(if (again) "Reconnect" else "Done") }
    })
}

@Composable
private fun RtcShareClip(s: RtcSession) {
    var on by remember { mutableStateOf(RtcPrefs.clipShare) }
    val set = { v: Boolean -> on = v; s.shareClipboard(v) }
    Row(Modifier.fillMaxWidth().toggleable(value = on, role = androidx.compose.ui.semantics.Role.Checkbox, onValueChange = set), verticalAlignment = Alignment.CenterVertically) {
        androidx.compose.material3.Checkbox(on, null)
        Text("Share clipboard while connected", Modifier.padding(start = 10.dp), fontSize = 14.sp)
    }
}

/** After 1.0.3: one choice of a drop-down; off: why it cannot be picked here (null when it can). */
private data class RtcOpt(val key: String, val label: String, val note: String = "", val off: String? = null)

/** After 1.0.3: a labelled drop-down (it replaced rows of pills in Connection settings). */
@Composable
private fun RtcDrop(title: String, opts: List<RtcOpt>, sel: String, pick: (String) -> Unit) {
    var open by remember { mutableStateOf(false) }
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(title, fontWeight = FontWeight.SemiBold, fontSize = 13.sp)
        Box {
            Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).border(1.dp, MaterialTheme.colorScheme.outline, RoundedCornerShape(8.dp))
                .clickable { open = true }.padding(start = 12.dp, end = 4.dp, top = 9.dp, bottom = 9.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(opts.firstOrNull { it.key == sel }?.label ?: sel, Modifier.weight(1f), fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Icon(Icons.Filled.ArrowDropDown, null)
            }
            DropdownMenu(open, { open = false }) {
                opts.forEach { o ->
                    DropdownMenuItem({
                        Column(Modifier.padding(vertical = 2.dp)) {
                            Text(o.label, fontSize = 14.sp, fontWeight = if (o.key == sel) FontWeight.SemiBold else FontWeight.Normal)
                            val n = o.off ?: o.note
                            if (n.isNotEmpty()) Text(n, fontSize = 11.sp, color = muted())
                        }
                    }, { open = false; pick(o.key) }, enabled = o.off == null,
                        trailingIcon = if (o.key == sel) ({ Icon(Icons.Filled.Check, null) }) else null)
                }
            }
        }
    }
}

/** Notes shown on the screen itself: the app's own notes sit under this full-screen window. */
object RtcNotice {
    var text by mutableStateOf("")
    private val main = Handler(Looper.getMainLooper())
    fun say(m: String) {
        android.util.Log.i("ActionTunnelRtc", m)
        main.post { text = m; main.postDelayed({ if (text == m) text = "" }, 7000) }
    }
}
