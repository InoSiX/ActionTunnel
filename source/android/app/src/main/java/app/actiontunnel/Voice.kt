package app.actiontunnel

import android.annotation.SuppressLint
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.AudioTrack
import android.media.MediaCodec
import android.media.MediaFormat
import android.media.MediaRecorder
import android.net.wifi.WifiManager
import android.os.Handler
import android.os.HandlerThread
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Mic
import androidx.compose.material.icons.outlined.MicOff
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString
import okio.ByteString.Companion.toByteString
import org.json.JSONObject
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.concurrent.ConcurrentHashMap
import kotlin.math.log10
import kotlin.math.sqrt

/**
 * Voice chat in the app (0.8.7), replacing the hand-off to Mumla. It is the same client the
 * Windows app and the web pages use: the device the app is connected to holds the connection
 * to the cluster's Mumble server and passes it over a WebSocket (GET /api/mumble): channels,
 * people and text as JSON, voice as 20 ms Opus frames. The phone encodes and decodes Opus
 * itself (Android's own codec), and a foreground service keeps voice going with the screen
 * locked or another app in front. The Voice screen and Watch Together rooms share it.
 */
object NativeVoice {
    // ---- what the screens show ----
    var status by mutableStateOf("off") // off, connecting, on
    var err by mutableStateOf("")
    var me by mutableStateOf(0L)
    val users = mutableStateMapOf<Long, JSONObject>()
    val chans = mutableStateMapOf<Long, JSONObject>()
    val log = mutableStateListOf<Triple<String, String, Boolean>>() // from, text, from the system
    val talking = mutableStateMapOf<Long, Long>() // session → until (ms)
    var muted by mutableStateOf(false)
    var deaf by mutableStateOf(false)
    var open by mutableStateOf(Store.str("voiceMode", "ptt") == "open") // open microphone, else push to talk
    var held by mutableStateOf(false)   // the talk button is down
    var speaking by mutableStateOf(false) // the microphone is sending right now
    var tick by mutableIntStateOf(0)

    /** The channel to stay in (a watch room's voice), or "" for wherever the person goes. */
    var wantChan = ""
    /** Who asked for voice: "screen" (the Voice screen) or "room:<id>" (a watch room). */
    var owner by mutableStateOf("")

    private val main = Handler(Looper.getMainLooper())
    private var ws: WebSocket? = null
    private var gen = 0
    private var stay = false
    private var lastTry = 0L
    private var healAt = 0L
    private var loopOn = false

    private fun ui(f: () -> Unit) { if (Looper.myLooper() == Looper.getMainLooper()) f() else main.post(f) }

    val connected get() = status == "on" && me != 0L
    fun myChannel(): Long = users[me]?.optLong("channel", 0) ?: 0
    fun chanName(id: Long) = chans[id]?.optString("name", "") ?: ""

    /** Connects to the cluster's voice server (when not already), and with chan set, into that channel. */
    fun start(who: String, chan: String = "") {
        owner = who; wantChan = chan; stay = true; err = ""; Mic.broken = false
        val ctx = AppState.ctx
        AppState.scope.launch {
            val mic = Act.mic?.invoke() ?: false
            if (!mic) ui { err = "Without the microphone you can listen but not talk. Allow it in Android Settings › Apps › Action Tunnel › Permissions." }
            VoiceService.start(ctx)
            if (ws == null || status == "off") connect() else if (chan.isNotEmpty() && connected) send(jobj("t" to "mkchan", "name" to chan))
        }
        if (!loopOn) { loopOn = true; AppState.scope.launch { heal() } }
    }

    /** Leaves voice. With who set, only if that screen or room is the one that asked for it. */
    fun stop(who: String = "") {
        if (who.isNotEmpty() && who != owner) return
        stay = false; wantChan = ""; owner = ""
        send(jobj("t" to "bye"))
        val w = ws; ws = null; gen++
        try { w?.close(1000, "bye") } catch (_: Exception) {}
        Mic.stop(); Speaker.stop()
        ui { status = "off"; me = 0; users.clear(); chans.clear(); talking.clear(); held = false; speaking = false }
        VoiceService.stop(AppState.ctx)
    }

    private suspend fun connect() {
        val c = AppState.conn ?: run { ui { err = "Not connected to a cluster" }; return }
        val g = ++gen
        lastTry = System.currentTimeMillis()
        ui { status = "connecting"; me = 0; users.clear(); chans.clear() }
        try { ws?.cancel() } catch (_: Exception) {}
        ws = try { c.openWs("/api/mumble", Listener(g)) } catch (e: Exception) {
            ui { status = "off"; err = e.message ?: "Could not connect" }; null
        }
    }

    fun send(o: JSONObject) { try { ws?.send(o.toString()) } catch (_: Exception) {} }
    fun sendVoice(b: ByteArray) { try { ws?.send(b.toByteString()) } catch (_: Exception) {} }

    private class Listener(val g: Int) : WebSocketListener() {
        override fun onOpen(webSocket: WebSocket, response: Response) {
            if (g != gen) return
            webSocket.send(jobj("t" to "connect", "server" to "", "user" to "", "password" to "", "device" to "").toString())
        }
        override fun onMessage(webSocket: WebSocket, text: String) {
            if (g != gen) return
            val m = try { JSONObject(text) } catch (_: Exception) { return }
            ui { if (g == gen) onJson(m) }
        }
        override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
            if (g != gen || deaf) return
            val b = bytes.toByteArray()
            if (b.size < 6) return
            val s = ByteBuffer.wrap(b, 0, 4).order(ByteOrder.BIG_ENDIAN).int.toLong() and 0xffffffffL
            Speaker.frame(s, b, 5, b.size - 5)
            val until = System.currentTimeMillis() + 350
            if ((talking[s] ?: 0L) < System.currentTimeMillis()) ui { talking[s] = until } else talkUntil[s] = until
        }
        override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
            if (g != gen) return
            ui { if (g == gen) { if (stay) err = "Voice lost its connection: ${t.message ?: "network"}. Reconnecting…"; status = "off"; me = 0; speaking = false } }
            Mic.stop()
        }
        override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
            if (g != gen) return
            ui { if (g == gen) { status = "off"; me = 0; speaking = false } }
            Mic.stop()
        }
    }
    private val talkUntil = ConcurrentHashMap<Long, Long>()

    private fun onJson(m: JSONObject) {
        when (m.s("t")) {
            "ready" -> {
                me = m.optLong("me"); status = "on"; err = ""
                if (wantChan.isNotEmpty()) send(jobj("t" to "mkchan", "name" to wantChan))
                if (muted || deaf) send(jobj("t" to if (deaf) "deaf" else "mute", "on" to true))
                Mic.update()
            }
            "state" -> {
                m.a("users").objs().forEach { users[it.optLong("session")] = it }
                m.a("channels").objs().forEach { chans[it.optLong("id")] = it }
            }
            "user" -> {
                val s = m.optLong("session"); val old = users[s]
                if (me != 0L && old == null) note("${m.s("name")} connected")
                else if (old != null && me != 0L && s != me && old.optLong("channel") != m.optLong("channel") && m.optLong("channel") == myChannel()) note("${m.s("name")} joined the channel")
                val n = JSONObject(old?.toString() ?: "{}"); m.keys().forEach { n.put(it, m.get(it)) }
                users[s] = n
            }
            "userGone" -> { val s = m.optLong("session"); users[s]?.let { note("${it.s("name")} left") }; users.remove(s) }
            "channel" -> { val id = m.optLong("id"); val n = JSONObject(chans[id]?.toString() ?: "{}"); m.keys().forEach { n.put(it, m.get(it)) }; chans[id] = n }
            "channelGone" -> chans.remove(m.optLong("id"))
            "text" -> if (m.s("text").isNotBlank()) { log.add(Triple(if (m.b("welcome")) "" else m.s("from"), plain(m.s("text")), m.b("welcome"))); trim() }
            "notice" -> note(m.s("text"))
            "error" -> { err = m.s("text"); me = 0; status = "off" }
            "closed" -> { if (stay && me != 0L) err = m.s("text"); me = 0; status = "off"; Mic.stop() }
        }
        tick++
    }

    private fun note(t: String) { log.add(Triple("", t, true)); trim() }
    private fun trim() { while (log.size > 300) log.removeAt(0) }
    /** Mumble text is HTML: shown as plain text. */
    private fun plain(h: String) = androidx.core.text.HtmlCompat.fromHtml(h, androidx.core.text.HtmlCompat.FROM_HTML_MODE_COMPACT).toString().trim()

    /** Keeps voice connected while wanted, and in the watch room's channel (like the PC's). */
    private suspend fun heal() {
        while (true) {
            delay(1000)
            val now = System.currentTimeMillis()
            talkUntil.forEach { (s, u) -> talking[s] = u }; talkUntil.clear()
            talking.keys.filter { (talking[it] ?: 0L) < now }.forEach { talking.remove(it) }
            if (!stay) continue
            if (status == "off" && now - lastTry > 10_000) connect()
            else if (connected && wantChan.isNotEmpty() && chanName(myChannel()) != wantChan && now - healAt > 4000) {
                healAt = now; send(jobj("t" to "mkchan", "name" to wantChan))
            }
        }
    }

    // ---- what the person does ----
    fun join(chan: Long) = send(jobj("t" to "join", "channel" to chan))
    fun say(t: String) {
        val esc = t.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")
        send(jobj("t" to "text", "text" to esc, "channel" to myChannel()))
        log.add(Triple(users[me]?.s("name") ?: "me", t, false)); trim()
    }
    fun toggleMute() { muted = !muted; if (!muted && deaf) { deaf = false; send(jobj("t" to "deaf", "on" to false)) }; send(jobj("t" to "mute", "on" to muted)); Mic.update() }
    fun toggleDeaf() { deaf = !deaf; muted = deaf || muted; send(jobj("t" to "deaf", "on" to deaf)); if (deaf) Speaker.stop(); Mic.update() }
    fun useOpenMic(on: Boolean) { open = on; Store.putStr("voiceMode", if (on) "open" else "ptt"); Mic.update() }
    fun talk(down: Boolean) { held = down; Mic.update() }
}

/** Incoming voice: an Opus decoder and a player for each person talking. */
private object Speaker {
    private class Voice(val dec: MediaCodec, val track: AudioTrack) { var last = 0L; var pts = 0L }
    private val voices = HashMap<Long, Voice>()
    private val th = HandlerThread("voice-play").apply { start() }
    private val h = Handler(th.looper)

    fun frame(s: Long, b: ByteArray, off: Int, len: Int) {
        if (len <= 0) return
        val data = b.copyOfRange(off, off + len)
        h.post { play(s, data) }
    }

    private fun opusHead(): ByteArray = ByteBuffer.allocate(19).order(ByteOrder.LITTLE_ENDIAN).apply {
        put("OpusHead".toByteArray()); put(1); put(1); putShort(0); putInt(48000); putShort(0); put(0)
    }.array()

    private fun open(): Voice? = try {
        val f = MediaFormat.createAudioFormat(MediaFormat.MIMETYPE_AUDIO_OPUS, 48000, 1)
        f.setByteBuffer("csd-0", ByteBuffer.wrap(opusHead()))
        f.setByteBuffer("csd-1", ByteBuffer.allocate(8).order(ByteOrder.nativeOrder()).putLong(0, 0L))
        f.setByteBuffer("csd-2", ByteBuffer.allocate(8).order(ByteOrder.nativeOrder()).putLong(0, 80_000_000L))
        val dec = MediaCodec.createDecoderByType(MediaFormat.MIMETYPE_AUDIO_OPUS)
        dec.configure(f, null, null, 0); dec.start()
        val min = AudioTrack.getMinBufferSize(48000, AudioFormat.CHANNEL_OUT_MONO, AudioFormat.ENCODING_PCM_16BIT)
        val tr = AudioTrack.Builder()
            .setAudioAttributes(AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_VOICE_COMMUNICATION).setContentType(AudioAttributes.CONTENT_TYPE_SPEECH).build())
            .setAudioFormat(AudioFormat.Builder().setSampleRate(48000).setChannelMask(AudioFormat.CHANNEL_OUT_MONO).setEncoding(AudioFormat.ENCODING_PCM_16BIT).build())
            .setBufferSizeInBytes(maxOf(min, 48000 * 2 / 2)) // up to half a second
            .setTransferMode(AudioTrack.MODE_STREAM).build()
        tr.play()
        Voice(dec, tr)
    } catch (e: Exception) { android.util.Log.w("ActionTunnelVoice", "decoder: $e"); null }

    private fun play(s: Long, data: ByteArray) {
        val v = voices[s] ?: open()?.also { voices[s] = it } ?: return
        val now = System.currentTimeMillis()
        // after a pause, a little silence first: a cushion against frames arriving unevenly
        if (now - v.last > 200) { val z = ByteArray(48 * 2 * 60); v.track.write(z, 0, z.size, AudioTrack.WRITE_NON_BLOCKING) }
        v.last = now
        try {
            val i = v.dec.dequeueInputBuffer(20_000)
            if (i >= 0) {
                v.dec.getInputBuffer(i)!!.apply { clear(); put(data) }
                v.dec.queueInputBuffer(i, 0, data.size, v.pts, 0); v.pts += 20_000
            }
            val info = MediaCodec.BufferInfo()
            var tries = 0
            while (tries < 4) {
                val o = v.dec.dequeueOutputBuffer(info, 5_000)
                if (o >= 0) {
                    if (info.size > 0) {
                        val buf = v.dec.getOutputBuffer(o)!!
                        val pcm = ByteArray(info.size); buf.position(info.offset); buf.get(pcm)
                        v.track.write(pcm, 0, pcm.size, AudioTrack.WRITE_NON_BLOCKING)
                    }
                    v.dec.releaseOutputBuffer(o, false); break
                } else if (o == MediaCodec.INFO_TRY_AGAIN_LATER) tries++
            }
        } catch (e: Exception) {
            android.util.Log.w("ActionTunnelVoice", "decode: $e"); close(s)
        }
        // people who stopped talking a while ago give their decoder back
        voices.entries.filter { now - it.value.last > 60_000 }.map { it.key }.forEach { close(it) }
    }

    private fun close(s: Long) { voices.remove(s)?.let { v -> try { v.dec.stop(); v.dec.release() } catch (_: Exception) {}; try { v.track.stop(); v.track.release() } catch (_: Exception) {} } }
    fun stop() { h.post { voices.keys.toList().forEach { close(it) } } }
}

/** The microphone: 20 ms pieces, Opus-encoded, sent while talking (push to talk or open microphone). */
private object Mic {
    @Volatile private var run = false
    private var thread: Thread? = null
    @Volatile private var sendWanted = false
    /** The microphone or the encoder failed: not tried again until voice starts again. */
    @Volatile var broken = false

    /** Turns capture on or off from the voice state. */
    fun update() {
        val v = NativeVoice
        val want = v.connected && !v.muted && (v.held || v.open)
        sendWanted = v.connected && !v.muted && v.held
        if (want && !run) begin() else if (!want && run) run = false // the loop ends the sentence and stops
    }

    fun stop() { run = false }

    @SuppressLint("MissingPermission")
    private fun begin() {
        val ctx = AppState.ctx
        if (broken || ContextCompat.checkSelfPermission(ctx, android.Manifest.permission.RECORD_AUDIO) != PackageManager.PERMISSION_GRANTED) return
        run = true
        thread = Thread({ loop() }, "voice-mic").also { it.start() }
    }

    private fun loop() {
        var rec: AudioRecord? = null; var enc: MediaCodec? = null
        try {
            val min = AudioRecord.getMinBufferSize(48000, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT)
            @SuppressLint("MissingPermission")
            val r = AudioRecord(MediaRecorder.AudioSource.VOICE_COMMUNICATION, 48000, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT, maxOf(min, 960 * 2 * 8))
            rec = r
            val f = MediaFormat.createAudioFormat(MediaFormat.MIMETYPE_AUDIO_OPUS, 48000, 1)
            f.setInteger(MediaFormat.KEY_BIT_RATE, 40_000)
            f.setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, 960 * 2)
            val e = MediaCodec.createEncoderByType(MediaFormat.MIMETYPE_AUDIO_OPUS)
            e.configure(f, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE); e.start(); enc = e
            r.startRecording()
            val pcm = ByteArray(960 * 2)
            var pts = 0L; var hang = 0; var sending = false; var tail = 0
            val vad = Store.str("voiceVad", "-50").toDoubleOrNull() ?: -50.0
            val info = MediaCodec.BufferInfo()
            fun drain(last: Boolean) {
                val out = ArrayList<ByteArray>()
                var tries = 0
                while (tries < (if (last) 4 else 1)) {
                    val o = e.dequeueOutputBuffer(info, if (last) 5_000 else 0)
                    if (o >= 0) {
                        if (info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG == 0 && info.size > 0) {
                            val b = ByteArray(info.size); e.getOutputBuffer(o)!!.apply { position(info.offset); get(b) }; out.add(b)
                        }
                        e.releaseOutputBuffer(o, false)
                    } else if (o == MediaCodec.INFO_TRY_AGAIN_LATER) tries++
                }
                out.forEachIndexed { i, b ->
                    val pk = ByteArray(b.size + 1); pk[0] = if (last && i == out.size - 1) 1 else 0
                    System.arraycopy(b, 0, pk, 1, b.size); NativeVoice.sendVoice(pk)
                }
            }
            while (true) {
                var got = 0
                while (got < pcm.size) { val n = r.read(pcm, got, pcm.size - got); if (n <= 0) break; got += n }
                if (got < pcm.size) break
                val stopping = !run
                val on = if (sendWanted) { hang = 0; true } else if (NativeVoice.open && !stopping) {
                    var q = 0.0
                    for (i in 0 until 960) { val x = ((pcm[2 * i + 1].toInt() shl 8) or (pcm[2 * i].toInt() and 0xff)).toShort() / 32768.0; q += x * x }
                    val db = 20 * log10(sqrt(q / 960) + 1e-9)
                    if (db >= vad) hang = 20 else if (hang > 0) hang--
                    hang > 0
                } else false
                if (on) { sending = true; tail = 2 }
                else if (sending && tail > 0) tail--
                val feed = on || (sending && tail >= 0)
                if (feed) {
                    val i = e.dequeueInputBuffer(10_000)
                    if (i >= 0) { e.getInputBuffer(i)!!.apply { clear(); put(pcm) }; e.queueInputBuffer(i, 0, pcm.size, pts, 0); pts += 20_000 }
                    val ending = !on && tail == 0
                    drain(ending)
                    if (ending) sending = false
                }
                if (NativeVoice.speaking != (on || sending)) { val x = on || sending; Handler(Looper.getMainLooper()).post { NativeVoice.speaking = x } }
                if (stopping && !sending) break
            }
        } catch (x: Exception) {
            android.util.Log.w("ActionTunnelVoice", "mic: $x"); broken = true
            Handler(Looper.getMainLooper()).post { NativeVoice.err = "The microphone could not be used: ${x.message ?: x.javaClass.simpleName}" }
        } finally {
            try { rec?.stop() } catch (_: Exception) {}; try { rec?.release() } catch (_: Exception) {}
            try { enc?.stop() } catch (_: Exception) {}; try { enc?.release() } catch (_: Exception) {}
            run = false
            Handler(Looper.getMainLooper()).post { NativeVoice.speaking = false; Mic.update() }
        }
    }
}

/**
 * Keeps voice going with the screen locked or another app in front: a notification, the
 * microphone allowed in the background, and the phone's CPU and Wi-Fi kept awake.
 */
class VoiceService : Service() {
    private var wake: PowerManager.WakeLock? = null
    private var wifi: WifiManager.WifiLock? = null
    override fun onBind(i: Intent?): IBinder? = null
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == "leave") { NativeVoice.stop(); return START_NOT_STICKY }
        val open = PendingIntent.getActivity(this, 48, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        val leave = PendingIntent.getService(this, 49, Intent(this, VoiceService::class.java).setAction("leave"), PendingIntent.FLAG_IMMUTABLE)
        val n = NotificationCompat.Builder(this, "downloads").setSmallIcon(R.drawable.ic_stat).setOngoing(true).setOnlyAlertOnce(true)
            .setContentTitle("Voice chat").setContentText("Connected to your cluster's voice: tap to go back")
            .setContentIntent(open).addAction(0, "Leave voice", leave).build()
        val mic = ContextCompat.checkSelfPermission(this, android.Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
        val type = if (mic) ServiceInfo.FOREGROUND_SERVICE_TYPE_MICROPHONE or ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK
            else ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK
        try { startForeground(50, n, type) } catch (e: Exception) { android.util.Log.w("ActionTunnelVoice", "service: $e"); stopSelf(); return START_NOT_STICKY }
        if (wake == null) wake = getSystemService(PowerManager::class.java).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "ActionTunnel:voice").apply { setReferenceCounted(false); acquire() }
        if (wifi == null) wifi = try {
            @Suppress("DEPRECATION")
            applicationContext.getSystemService(WifiManager::class.java).createWifiLock(
                if (android.os.Build.VERSION.SDK_INT >= 29) WifiManager.WIFI_MODE_FULL_LOW_LATENCY else WifiManager.WIFI_MODE_FULL_HIGH_PERF, "ActionTunnel:voice").apply { setReferenceCounted(false); acquire() }
        } catch (_: Exception) { null }
        VoiceAudio.apply(this, true)
        return START_NOT_STICKY
    }
    override fun onDestroy() {
        try { wake?.release() } catch (_: Exception) {}; try { wifi?.release() } catch (_: Exception) {}
        VoiceAudio.release(this)
        super.onDestroy()
    }
    companion object {
        fun start(c: Context) { try { ContextCompat.startForegroundService(c, Intent(c, VoiceService::class.java)) } catch (_: Exception) {} }
        fun stop(c: Context) { try { c.stopService(Intent(c, VoiceService::class.java)) } catch (_: Exception) {} }
    }
}

// ---------- screens ----------

/** Hold to talk, or the open microphone's state; with the mute switch next to it. */
@Composable
fun TalkButton(modifier: Modifier = Modifier, onDark: Boolean = false) {
    val v = NativeVoice
    val active = v.speaking || v.held
    val label = when {
        v.muted -> "Muted"
        v.open -> if (active) "Speaking…" else "Open mic · quiet"
        else -> if (active) "Talking…" else "Hold to talk"
    }
    val bg = if (active) MaterialTheme.colorScheme.primary else if (onDark) Color(0x33FFFFFF) else MaterialTheme.colorScheme.surfaceVariant
    val fg = if (active) MaterialTheme.colorScheme.onPrimary else if (onDark) Color.White else MaterialTheme.colorScheme.onSurfaceVariant
    Row(modifier.clip(RoundedCornerShape(24.dp)).background(bg)
        .pointerInput(Unit) { awaitEachGesture { awaitFirstDown(); NativeVoice.talk(true); waitForUpOrCancellation(); NativeVoice.talk(false) } }
        .padding(horizontal = 16.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
        Icon(if (v.muted) Icons.Outlined.MicOff else Icons.Outlined.Mic, null, tint = fg, modifier = Modifier.size(18.dp))
        Spacer(Modifier.width(8.dp))
        Text(label, color = fg, fontSize = 14.sp, fontWeight = FontWeight.Medium)
    }
}

@Composable
fun VoiceScreen() {
    val v = NativeVoice
    @Suppress("UNUSED_VARIABLE") val t = v.tick
    LaunchedEffect(Unit) { if (v.status == "off") v.start("screen") }
    Column(Modifier.fillMaxSize().padding(horizontal = 12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        VoiceOutputPicker()
        if (v.err.isNotEmpty()) Banner(v.err, warnC())
        when {
            v.status == "connecting" || (v.status == "on" && v.me == 0L) -> Text("Connecting to your cluster's voice…", color = muted())
            v.status == "off" -> Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button({ v.start("screen") }) { Text("Connect") }
            }
        }
        if (v.connected) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                TalkButton()
                Spacer(Modifier.weight(1f))
                TextButton({ v.stop() }) { Text("Leave", color = crit()) }
            }
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Switch(v.open, { v.useOpenMic(it) }); Text("Open microphone", fontSize = 13.sp, modifier = Modifier.weight(1f))
                FilterChip(v.muted, { v.toggleMute() }, { Text(if (v.muted) "Unmute" else "Mute") })
                FilterChip(v.deaf, { v.toggleDeaf() }, { Text(if (v.deaf) "Undeafen" else "Deafen") })
            }
            Text("Voice keeps going with the screen locked. Leave it here or from the notification.", fontSize = 11.sp, color = muted())
            ChannelTree(Modifier.weight(1f))
            VoiceLog(Modifier.height(140.dp))
        }
    }
}

@Composable
private fun ChannelTree(modifier: Modifier) {
    val v = NativeVoice
    val now = System.currentTimeMillis()
    val rows = remember(v.tick, v.chans.size, v.users.size, v.talking.size) {
        val out = ArrayList<Pair<Int, Any>>()
        fun walk(id: Long, depth: Int) {
            v.chans[id]?.let { out.add(depth to it) }
            v.users.values.filter { it.optLong("channel") == id }.sortedBy { it.s("name").lowercase() }.forEach { out.add(depth + 1 to it) }
            v.chans.values.filter { it.optLong("id") != 0L && it.optLong("parent", -1) == id }
                .sortedWith(compareBy({ it.optInt("position") }, { it.s("name").lowercase() })).forEach { walk(it.optLong("id"), depth + 1) }
        }
        walk(0, 0); out
    }
    LazyColumn(modifier.fillMaxWidth()) {
        items(rows) { (d, o) ->
            o as JSONObject
            if (o.has("session")) {
                val s = o.optLong("session")
                val talk = (v.talking[s] ?: 0L) > now || (s == v.me && v.speaking)
                Row(Modifier.fillMaxWidth().padding(start = (12 + d * 14).dp, top = 2.dp, bottom = 2.dp), verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.size(8.dp).clip(CircleShape).background(if (talk) Color(0xFF3FB950) else muted().copy(alpha = 0.4f)))
                    Spacer(Modifier.width(8.dp))
                    Text(o.s("name") + if (s == v.me) " (you)" else "", fontSize = 14.sp, modifier = Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis)
                    if (o.b("selfDeaf") || o.b("deaf")) Text("deafened", fontSize = 11.sp, color = muted())
                    else if (o.b("selfMute") || o.b("mute")) Text("muted", fontSize = 11.sp, color = muted())
                }
            } else {
                val id = o.optLong("id"); val mine = id == v.myChannel()
                Text((if (id == 0L) o.s("name").ifEmpty { "Root" } else o.s("name")) + if (mine) "  ·  you are here" else "",
                    fontWeight = FontWeight.SemiBold, fontSize = 14.sp, color = if (mine) MaterialTheme.colorScheme.primary else Color.Unspecified,
                    modifier = Modifier.fillMaxWidth().clickable(enabled = !mine) { v.join(id) }.padding(start = (d * 14).dp, top = 6.dp, bottom = 4.dp))
            }
        }
    }
}

@Composable
private fun VoiceLog(modifier: Modifier) {
    val v = NativeVoice
    var text by remember { mutableStateOf("") }
    val list = rememberLazyListState()
    LaunchedEffect(v.log.size) { if (v.log.isNotEmpty()) list.scrollToItem(v.log.size - 1) }
    Column(modifier.fillMaxWidth()) {
        LazyColumn(Modifier.weight(1f).fillMaxWidth(), state = list) {
            items(v.log.toList()) { (from, t, sys) ->
                Text(if (from.isNotEmpty()) "$from: $t" else t, fontSize = 12.sp, color = if (sys) muted() else Color.Unspecified)
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            OutlinedTextField(text, { text = it.take(2000) }, Modifier.weight(1f), singleLine = true,
                placeholder = { Text("Message to ${v.chanName(v.myChannel()).ifEmpty { "the channel" }}", fontSize = 13.sp) })
            TextButton({ val x = text.trim(); if (x.isNotEmpty()) { v.say(x); text = "" } }) { Text("Send") }
        }
    }
}

/**
 * A watch room's Voice tab (0.8.7), next to Chat and People: Connect while out of voice; once
 * connected, who is in the room's voice channel (each lights up while talking), the talk
 * button, open microphone, Mute and Leave voice.
 */
@Composable
fun RoomVoicePanel(roomId: String, chan: String) {
    val v = NativeVoice
    @Suppress("UNUSED_VARIABLE") val t = v.tick
    val who = "room:$roomId"
    val mine = v.owner == who && v.status != "off"
    Column(Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (!mine) {
            Text("Talk with the people in this room. Voice keeps going with the screen locked.", fontSize = 13.sp, color = muted())
            Button({ v.start(who, chan) }, enabled = chan.isNotEmpty()) {
                Icon(Icons.Outlined.Mic, null, Modifier.size(16.dp)); Spacer(Modifier.width(6.dp)); Text("Connect to voice")
            }
            if (v.owner.isEmpty() && v.err.isNotEmpty()) Text(v.err, fontSize = 12.sp, color = warnC())
            return@Column
        }
        if (!v.connected) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("Connecting to the room's voice…", fontSize = 13.sp, color = muted(), modifier = Modifier.weight(1f))
                TextButton({ v.stop(who) }) { Text("Cancel") }
            }
            if (v.err.isNotEmpty()) Text(v.err, fontSize = 12.sp, color = warnC())
            return@Column
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(v.chanName(v.myChannel()).ifEmpty { "Voice" }, fontWeight = FontWeight.SemiBold, fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            OutlinedButton({ v.stop(who) }) { Text("Leave voice", color = crit()) }
        }
        if (v.err.isNotEmpty()) Text(v.err, fontSize = 12.sp, color = warnC())
        val now = System.currentTimeMillis()
        val here = v.users.values.filter { it.optLong("channel") == v.myChannel() }.sortedBy { it.s("name").lowercase() }
        LazyColumn(Modifier.weight(1f).fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            items(here, key = { it.optLong("session") }) { u ->
                val s = u.optLong("session")
                val talk = (v.talking[s] ?: 0L) > now || (s == v.me && v.speaking)
                val mute = u.b("selfMute") || u.b("mute")
                val name = u.s("name").substringBefore("@"); val dev = u.s("name").substringAfter("@", "")
                Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp))
                    .background(if (talk) Color(0xFF3FB950).copy(alpha = 0.18f) else Color.Transparent).padding(horizontal = 8.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically) {
                    Icon(if (mute) Icons.Outlined.MicOff else Icons.Outlined.Mic, if (talk) "talking" else null, Modifier.size(18.dp),
                        tint = if (talk) Color(0xFF3FB950) else muted().copy(alpha = if (mute) 0.4f else 1f))
                    Spacer(Modifier.width(10.dp))
                    Text(name + if (s == v.me) " (you)" else "", fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    if (dev.isNotEmpty()) Text("  $dev", fontSize = 11.sp, color = muted(), maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                    Spacer(Modifier.weight(1f))
                    if (u.b("selfDeaf") || u.b("deaf")) Text("deafened", fontSize = 11.sp, color = muted()) else if (mute) Text("muted", fontSize = 11.sp, color = muted())
                }
            }
            if (here.size <= 1) item { Text("Nobody else is in the room's voice yet.", fontSize = 12.sp, color = muted(), modifier = Modifier.padding(8.dp)) }
        }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            TalkButton()
            Spacer(Modifier.weight(1f))
            FilterChip(v.open, { v.useOpenMic(!v.open) }, { Text("Open mic", fontSize = 12.sp) })
            FilterChip(v.muted, { v.toggleMute() }, { Text(if (v.muted) "Unmute" else "Mute", fontSize = 12.sp) })
        }
    }
}
