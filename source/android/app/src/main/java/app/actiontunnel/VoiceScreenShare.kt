package app.actiontunnel

import kotlin.math.roundToInt
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicInteger
import android.app.Activity
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.hardware.display.DisplayManager
import android.hardware.display.VirtualDisplay
import android.annotation.SuppressLint
import android.content.pm.PackageManager
import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioPlaybackCaptureConfiguration
import android.media.AudioRecord
import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaFormat
import android.media.projection.MediaProjection
import android.media.projection.MediaProjectionManager
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.util.DisplayMetrics
import android.view.Display
import android.view.Surface
import android.view.WindowManager
import android.widget.Toast
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import kotlinx.coroutines.launch

/**
 * Shares this Android device's screen into the active voice channel using MediaProjection and
 * hardware H.264 (Annex B, avc1.640C32, or avc1.42E032 where the encoder has no High profile) over the voice WebSocket: `[0x10][flags][data]`.
 * After 1.0.3 the capture is ScreenDup (Fast capture: 60 fps / Eco 30, or Classic 15).
 */
object VoiceScreenShare {
    private val codecName get() = if (dup?.highProfile == true) "avc1.640C32" else "avc1.42E032"
    private const val MAX_PACKET_BYTES = 1_000_000

    var active by mutableStateOf(false)
    var err by mutableStateOf("")
    /** The upload cannot keep up: the picture is being sent well below full quality. */
    var weak by mutableStateOf(false)
    const val WEAK_TEXT = "Slow connection: your screen is sent at lower quality"
    /** after 1.0.3: the engine/frame-rate picker shows before Android's capture prompt. */
    var picking by mutableStateOf(false)
    /** What is in use while sharing ("Fast capture · 60 fps · c2.qti.avc.encoder"). */
    var inUse by mutableStateOf("")

    private val main = Handler(Looper.getMainLooper())
    private val lock = Object()
    @Volatile private var running = false
    private var projection: MediaProjection? = null
    @Volatile private var dup: ScreenDup? = null
    private var announced = false

    /**
     * The engines offered where the screen is shared (after 1.0.3). All of them send H.264, which
     * every voice viewer decodes (browsers, the Windows app, phones); they differ in frame rate and size.
     */
    val ENGINES = listOf(
        Triple("smooth", "Fast capture · 60 fps", "Up to 60 frames a second, straight to the hardware encoder. A still screen is sharpened, then sends little."),
        Triple("sharp", "Fast capture · Full size 60", "Like 60 fps at the screen's full resolution: crisper text, about a third more data."),
        Triple("eco", "Fast capture · Eco 30", "Sends when the screen changes, up to 30 frames a second: less data and battery."),
        Triple("classic", "Classic · 15", "15 frames a second, only when the screen changes (the engine before 1.0.4)."),
    )

    private fun optsFor(engine: String) = when (engine) {
        "sharp" -> ScreenDup.Opts(fps = 60, maxSide = 2560, bitrate = 8_000_000, name = "ActionTunnelVoiceShare")
        "eco" -> ScreenDup.Opts(fps = 30, maxSide = 1920, bitrate = 3_500_000, name = "ActionTunnelVoiceShare")
        "classic" -> ScreenDup.Opts(fps = 15, floor = 0, maxSide = 1280, bitrate = 2_000_000, name = "ActionTunnelVoiceShare")
        else -> ScreenDup.Opts(fps = 60, maxSide = 1920, bitrate = 6_000_000, name = "ActionTunnelVoiceShare")
    }

    /** The Share button: stop, or ask which engine (then Android's prompt). */
    fun toggle(ctx: Context) {
        if (active || running) { stop(); return }
        if (!NativeVoice.connected) { err = "Connect to voice before sharing your screen."; return }
        err = ""
        picking = true
    }

    /** The picker's Share: remember the choice and start. */
    fun startWith(ctx: Context, engine: String) {
        picking = false
        VoiceCfg.changeShareEngine(engine)
        startCapture(ctx)
    }

    private fun startCapture(ctx: Context) {
        AppState.scope.launch {
            val res = Act.screenCapture?.invoke()
            if (res == null) return@launch
            val (code, data) = res
            if (code != Activity.RESULT_OK) return@launch
            val i = Intent(ctx, VoiceShareService::class.java)
                .setAction("start")
                .putExtra("code", code)
                .putExtra("data", data)
            try {
                ContextCompat.startForegroundService(ctx, i)
            } catch (e: Exception) {
                main.post { err = "Could not start screen sharing: ${e.message ?: e.javaClass.simpleName}" }
            }
        }
    }

    internal fun begin(ctx: Context, resultCode: Int, data: Intent): Boolean {
        synchronized(lock) {
            if (running) return true
            if (!NativeVoice.connected) return false
            VoiceCamera.stop() // one picture per person
            val mpm = ctx.getSystemService(MediaProjectionManager::class.java) ?: return false
            val mp = try {
                mpm.getMediaProjection(resultCode, data)
            } catch (e: Exception) {
                VLog.w("getMediaProjection failed: $e")
                main.post { err = "Screen capture permission failed: ${e.message ?: e.javaClass.simpleName}" }
                return false
            } ?: return false
            // Android 14+: a callback before the virtual display (ScreenDup adds its own as well)
            mp.registerCallback(object : MediaProjection.Callback() {
                override fun onStop() { VLog.i("MediaProjection stopped by system"); stop() }
            }, main)
            val engine = VoiceCfg.shareEngine
            val d = ScreenDup(ctx.applicationContext, mp, optsFor(engine)) { data, key, _ -> sendFrame(data, key) }
            d.onEnd = { why -> main.post { if (running) err = "Screen sharing stopped: $why" }; stop() }
            if (!d.start()) {
                try { mp.stop() } catch (_: Exception) {}
                main.post { err = "Video encoder unavailable: ${d.lastError}" }
                return false
            }
            projection = mp
            dup = d
            running = true
            announced = true
            overRtc.fill(false); behind.fill(false)
            heldSince = 0L
            sendingHevc = false
            twinLive = false; hevcWanted = false; hevcMixed = false
            val label = ENGINES.firstOrNull { it.first == engine }?.second ?: engine
            main.post { active = true; err = ""; inUse = "$label · ${d.w}×${d.h}" + if (d.hardware) "" else " · software encoder" }
            NativeVoice.shareUnwatched = false
            NativeVoice.send(jobj("t" to "share", "name" to codecName))
            startSound(ctx, mp)
            keepKeys()
            VLog.i("voice screen share started (${d.w}x${d.h}, $engine, ${d.encoderName})")
            return true
        }
    }

    private fun sendFrame(payload: ByteArray, key: Boolean) {
        if (!running || held || !NativeVoice.connected) return
        if (payload.size + 2 > MAX_PACKET_BYTES) { requestKeyFrame(); return }
        val pkt = ByteArray(payload.size + 2)
        pkt[0] = 0x10
        // a key frame says which format this and the following pictures are (it changes mid-share)
        if (key) sendingHevc = ScreenDup.startsWithParams(payload, "h265")
        pkt[1] = ((if (key) 1 else 0) or (if (sendingHevc) 2 else 0) or (if (twinLive && !sendingHevc) 4 else 0)).toByte()
        System.arraycopy(payload, 0, pkt, 2, payload.size)
        if (!sendPicture(pkt, key, 0)) return
        pacedBytes.addAndGet(pkt.size.toLong())
        statFrames.incrementAndGet(); statBytes.addAndGet(pkt.size.toLong())
        if (key) lastKeyAt = System.currentTimeMillis()
    }

    @Volatile private var sendingHevc = false

    // which way each stream's pictures go (0: the share, 1: its H.265 twin); it changes only at
    // a key frame, so the server never gets pictures that build on ones that went the other way
    private val overRtc = booleanArrayOf(false, false)
    // a picture was skipped because the line was behind: the ones that build on it are skipped too
    private val behind = booleanArrayOf(false, false)
    @Volatile private var caughtUpAskedAt = 0L

    private fun sendPicture(pkt: ByteArray, key: Boolean, stream: Int): Boolean {
        if (key) overRtc[stream] = VoiceSfu.videoOpen
        if (!overRtc[stream]) { NativeVoice.sendVoice(pkt); return true }
        if (key) behind[stream] = false
        if (behind[stream]) {
            // one key frame once the line has caught up (asking while it is behind only adds to it)
            val now = System.currentTimeMillis()
            if (VoiceSfu.videoQueued() < 500_000 && now - caughtUpAskedAt > 1_000) { caughtUpAskedAt = now; requestKeyFrame() }
            return false
        }
        if (VoiceSfu.sendVideo(pkt)) return true
        if (VoiceSfu.videoOpen) { behind[stream] = true; VLog.i("screen picture skipped, line behind: ${VoiceSfu.videoQueued()} bytes waiting") }
        else { overRtc[stream] = false; requestKeyFrame() } // gone: the next key frame takes the voice socket
        return false
    }

    // the second stream is out: the H.264 pictures are marked as one of a pair from here on
    @Volatile private var twinLive = false
    @Volatile private var hevcWanted = false
    @Volatile private var hevcMixed = false

    private fun sendTwin(payload: ByteArray, key: Boolean) {
        if (!running || held || !NativeVoice.connected || payload.size + 2 > MAX_PACKET_BYTES) return
        val pkt = ByteArray(payload.size + 2)
        pkt[0] = 0x10
        pkt[1] = ((if (key) 1 else 0) or 6).toByte()
        System.arraycopy(payload, 0, pkt, 2, payload.size)
        twinLive = true
        if (!sendPicture(pkt, key, 1)) return
        statBytes.addAndGet(pkt.size.toLong())
    }

    /** Everyone watching plays H.265 ([on]), or only some do ([mixed]): the encoders follow, the share goes on. */
    fun useHevc(on: Boolean, mixed: Boolean) {
        hevcWanted = on; hevcMixed = mixed
        applyCodec()
    }

    fun applyCodec() {
        val d = dup ?: return
        if (!running) return
        val o = optsFor(VoiceCfg.shareEngine)
        val can = ScreenDup.encoders(MediaFormat.MIMETYPE_VIDEO_HEVC).any { it.hw }
        val h265 = o.copy(codec = "h265", bitrate = o.bitrate * 13 / 20)
        d.change(if (hevcWanted && can) h265 else o)
        // one codec for all was not asked for, and only some can play H.265: both at once
        val both = can && hevcMixed && !hevcWanted && !VoiceCfg.oneCodec
        d.twin(if (both) h265 else null) { data, key, _ -> sendTwin(data, key) }
        if (!both && twinLive) { twinLive = false; requestKeyFrame() }
    }

    /** The figures of what is being sent, as the remote screen shows them. */
    var stats by mutableStateOf("")
    private val statFrames = AtomicInteger()
    private val statBytes = AtomicLong()

    // the bitrate follows what the upload takes: down as soon as pictures pile up waiting to leave,
    // back up little by little once the line has stayed clear
    private val pacedBytes = AtomicLong()
    private var waitingBefore = 0L
    private var paceAt = 0L
    private var clearFor = 0
    private var behindTicks = 0
    private var lowFor = 0
    private var goodFor = 0
    private var warnedAt = 0L

    // said once it has lasted, taken back only once the line has been good for a while
    private fun watchWeak(rate: Int) {
        val full = fullRate()
        lowFor = if (rate < full / 2) lowFor + 1 else 0
        goodFor = if (rate >= full * 3 / 4) goodFor + 1 else 0
        if (!weak && lowFor >= 5) flagWeak(true) else if (weak && goodFor >= 10) flagWeak(false)
    }

    private fun flagWeak(on: Boolean) {
        weak = on
        VLog.i("voice screen share: " + if (on) "the upload cannot keep up, warning" else "the upload keeps up again")
        val now = System.currentTimeMillis()
        val toast = on && now - warnedAt > 120_000L
        if (toast) warnedAt = now
        main.post {
            if (!running) return@post
            VoiceShareService.say(on)
            // the sharer is usually in another app, where the voice page's line is not seen
            if (toast) Toast.makeText(AppState.ctx, WEAK_TEXT, Toast.LENGTH_LONG).show()
        }
    }

    private fun fullRate(): Int = optsFor(VoiceCfg.shareEngine).bitrate.let { if (sendingHevc) it * 13 / 20 else it }

    private fun pace() {
        val d = dup ?: return
        val now = System.currentTimeMillis()
        val secs = (now - paceAt) / 1000.0
        paceAt = now
        val waiting = maxOf(NativeVoice.queued(), VoiceSfu.videoQueued())
        val sent = pacedBytes.getAndSet(0) - (waiting - waitingBefore)
        waitingBefore = waiting
        if (secs <= 0 || secs > 5) return
        val cur = d.bitrate
        // half a second's worth at this rate; a key frame alone can pass that once, so it has to last
        val limit = maxOf(400_000, cur / 16)
        behindTicks = if (waiting > limit) behindTicks + 1 else 0
        if (waiting > limit) clearFor = 0
        if (behindTicks >= 2 || waiting > limit * 3) {
            behindTicks = 0
            val took = (sent.coerceAtLeast(0) * 8 / secs * 0.85).toInt() // what really left, with room to drain
            val next = minOf(cur * 3 / 4, maxOf(took, cur * 2 / 3)).coerceAtLeast(800_000)
            if (next < cur) { d.setBitrate(next); VLog.i("voice screen share: upload is behind ($waiting bytes waiting), ${next / 1000} kbit/s") }
        } else if (waiting < 100_000 && cur < fullRate()) {
            if (++clearFor >= 2) { clearFor = 0; d.setBitrate(minOf(cur * 5 / 4, fullRate())) }
        } else clearFor = 0
        watchWeak(d.bitrate)
    }

    // every 2 s: shown here and told to the viewers
    private fun sendStats(secs: Double) {
        val d = dup ?: return
        val fps = statFrames.getAndSet(0) / secs
        val bytes = statBytes.getAndSet(0) / secs
        val want = optsFor(VoiceCfg.shareEngine).fps
        val lim = if (maxOf(NativeVoice.queued(), VoiceSfu.videoQueued()) > 300_000 || d.bitrate < fullRate() * 9 / 10) "net" else if (fps < want * 0.8) "still" else ""
        val w = d.w; val h = d.h
        NativeVoice.send(jobj("t" to "vstats", "s" to jobj("codec" to if (sendingHevc) "hvc1" else codecName, "w" to w, "h" to h,
            "fps" to (fps * 10).roundToInt() / 10.0, "want" to want, "bytes" to bytes.roundToInt(), "lim" to lim)))
        val line = shareStatLine(if (sendingHevc) "hvc1" else codecName, w, h, "sending ${fps.roundToInt()}/$want fps", bytes, shareLimit(lim))
        main.post { if (running) stats = line }
    }

    // A key frame at least every 5 s, so someone who starts watching sees a picture soon
    @Volatile private var lastKeyAt = 0L
    private fun keepKeys() {
        Thread({
            var statAt = System.currentTimeMillis()
            statFrames.set(0); statBytes.set(0)
            pacedBytes.set(0); waitingBefore = 0L; clearFor = 0; behindTicks = 0; paceAt = System.currentTimeMillis()
            lowFor = 0; goodFor = 0; warnedAt = 0L; weak = false
            while (running) {
                try { Thread.sleep(1000) } catch (_: InterruptedException) { break }
                if (held) continue
                if (!NativeVoice.connected) { stop(); break }
                pace()
                val now = System.currentTimeMillis()
                if (now - statAt >= 2_000L) { sendStats((now - statAt) / 1000.0); statAt = now }
                if (System.currentTimeMillis() - lastKeyAt > 20_000L) { lastKeyAt = System.currentTimeMillis(); requestKeyFrame() }
            }
        }, "voice-share-keys").apply { isDaemon = true; start() }
    }

    // ---- 1.0: the sound of what is shared ----
    // Other apps' media and game sound (Android's playback capture), never this app's own: the
    // voice chat is played by this app, so nobody hears themselves again. 20 ms Opus, stereo,
    // as [0x11][Opus]. Apps that forbid capture (and calls) are silent, as Android decides.
    @Volatile private var soundRun = false
    /** Why the shared screen has no sound ("" while it has). */
    var soundNote by mutableStateOf("")
    /** Pauses (or resumes) sending the screen's sound while sharing goes on. */
    @Volatile private var soundPaused = false
    var soundPausedUi by mutableStateOf(false)
    fun pauseSound(p: Boolean) { soundPaused = p; soundPausedUi = p }

    @SuppressLint("MissingPermission")
    private fun startSound(ctx: Context, mp: MediaProjection) {
        main.post { pauseSound(false) }
        if (!VoiceCfg.shareSound) { main.post { soundNote = "Screen sound is off in voice settings." }; return }
        if (ContextCompat.checkSelfPermission(ctx, android.Manifest.permission.RECORD_AUDIO) != PackageManager.PERMISSION_GRANTED) {
            main.post { soundNote = "No screen sound: allow the microphone for Action Tunnel." }; return
        }
        soundRun = true
        Thread({
            var rec: AudioRecord? = null; var enc: MediaCodec? = null
            try {
                val cfg = AudioPlaybackCaptureConfiguration.Builder(mp)
                    .addMatchingUsage(AudioAttributes.USAGE_MEDIA)
                    .addMatchingUsage(AudioAttributes.USAGE_GAME)
                    .addMatchingUsage(AudioAttributes.USAGE_UNKNOWN)
                    .excludeUid(android.os.Process.myUid())
                    .build()
                val fmt = AudioFormat.Builder().setEncoding(AudioFormat.ENCODING_PCM_16BIT).setSampleRate(48000)
                    .setChannelMask(AudioFormat.CHANNEL_IN_STEREO).build()
                val min = AudioRecord.getMinBufferSize(48000, AudioFormat.CHANNEL_IN_STEREO, AudioFormat.ENCODING_PCM_16BIT)
                val r = AudioRecord.Builder().setAudioFormat(fmt).setBufferSizeInBytes(maxOf(min, 3840 * 8))
                    .setAudioPlaybackCaptureConfig(cfg).build()
                rec = r
                val f = MediaFormat.createAudioFormat(MediaFormat.MIMETYPE_AUDIO_OPUS, 48000, 2)
                f.setInteger(MediaFormat.KEY_BIT_RATE, 96_000)
                f.setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, 3840)
                val e = MediaCodec.createEncoderByType(MediaFormat.MIMETYPE_AUDIO_OPUS)
                e.configure(f, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE); e.start(); enc = e
                r.startRecording()
                main.post { soundNote = "" }
                VLog.i("voice screen share: sound on")
                val pcm = ByteArray(3840) // 20 ms, stereo, 16 bit
                var pts = 0L
                val info = MediaCodec.BufferInfo()
                while (soundRun && running) {
                    var got = 0
                    while (got < pcm.size) { val n = r.read(pcm, got, pcm.size - got); if (n <= 0) break; got += n }
                    if (got < pcm.size) break
                    val i = e.dequeueInputBuffer(10_000)
                    if (i >= 0) { e.getInputBuffer(i)!!.apply { clear(); put(pcm) }; e.queueInputBuffer(i, 0, pcm.size, pts, 0); pts += 20_000 }
                    while (true) {
                        val o = e.dequeueOutputBuffer(info, 0)
                        if (o < 0) break
                        if (info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG == 0 && info.size in 1..4000 && !soundPaused && !held) {
                            val pk = ByteArray(info.size + 1); pk[0] = 0x11
                            e.getOutputBuffer(o)!!.apply { position(info.offset); get(pk, 1, info.size) }
                            NativeVoice.sendVoice(pk)
                        }
                        e.releaseOutputBuffer(o, false)
                    }
                }
            } catch (e: Exception) {
                VLog.w("voice screen share sound: $e")
                main.post { soundNote = "No screen sound: ${e.message ?: e.javaClass.simpleName}" }
            } finally {
                try { rec?.stop() } catch (_: Exception) {}
                try { rec?.release() } catch (_: Exception) {}
                try { enc?.stop() } catch (_: Exception) {}
                try { enc?.release() } catch (_: Exception) {}
            }
        }, "voice-share-sound").apply { isDaemon = true; start() }
    }

    fun requestKeyFrame() { if (running) dup?.keyFrame() }

    // The voice connection broke (Wi-Fi to mobile data): the capture goes on and nothing is sent
    // until this phone is back in the channel it was sharing to. A new connection starts in the
    // root channel, whose people were never meant to see the screen.
    @Volatile var heldSince = 0L
        private set
    val held get() = heldSince != 0L

    fun hold() {
        synchronized(lock) {
            if (!running || held) return
            heldSince = System.currentTimeMillis()
        }
        main.post { if (running && held) stats = "Connection lost. Sharing goes on when voice is back." }
        VLog.i("voice screen share held: connection lost")
    }

    fun resume() {
        synchronized(lock) {
            if (!running || !held) return
            overRtc.fill(false); behind.fill(false)
            heldSince = 0L
        }
        NativeVoice.shareUnwatched = false
        NativeVoice.send(jobj("t" to "share", "name" to codecName))
        requestKeyFrame()
        main.post { stats = "" }
        VLog.i("voice screen share resumed")
    }

    fun stop() {
        val wasAnnounced: Boolean
        synchronized(lock) {
            if (!running && projection == null && dup == null) return
            running = false
            heldSince = 0L
            wasAnnounced = announced
            announced = false
            soundRun = false
            try { dup?.stop() } catch (_: Exception) {}
            dup = null
            try { projection?.stop() } catch (_: Exception) {}
            projection = null
        }
        if (wasAnnounced && NativeVoice.connected) {
            NativeVoice.send(jobj("t" to "share", "name" to ""))
        }
        main.post { active = false; inUse = ""; stats = ""; weak = false }
        VoiceShareService.stop(AppState.ctx)
        VLog.i("voice screen share stopped")
    }
}

class VoiceShareService : Service() {
    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == "stop") {
            VoiceScreenShare.stop()
            stopSelf()
            return START_NOT_STICKY
        }
        val nm = getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel("voice", "Voice channel", NotificationManager.IMPORTANCE_LOW))
        val n = notification(this, VoiceScreenShare.weak)
        try {
            if (Build.VERSION.SDK_INT >= 29) {
                startForeground(57, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PROJECTION)
            } else {
                startForeground(57, n)
            }
        } catch (e: Exception) {
            VLog.w("VoiceShareService startForeground failed: $e")
            stopSelf()
            return START_NOT_STICKY
        }
        val code = intent?.getIntExtra("code", Activity.RESULT_CANCELED) ?: Activity.RESULT_CANCELED
        @Suppress("DEPRECATION")
        val data = if (Build.VERSION.SDK_INT >= 33) intent?.getParcelableExtra("data", Intent::class.java)
        else intent?.getParcelableExtra("data")
        if (code != Activity.RESULT_OK || data == null || !VoiceScreenShare.begin(this, code, data)) {
            stopSelf()
        }
        return START_NOT_STICKY
    }

    override fun onDestroy() {
        VoiceScreenShare.stop()
        super.onDestroy()
    }

    companion object {
        private fun notification(ctx: Context, weak: Boolean): Notification {
            val open = PendingIntent.getActivity(
                ctx, 58,
                Intent(ctx, MainActivity::class.java).putExtra("open", "voice").addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
                PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
            )
            val stopPi = PendingIntent.getService(
                ctx, 59,
                Intent(ctx, VoiceShareService::class.java).setAction("stop"),
                PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
            )
            return NotificationCompat.Builder(ctx, "voice")
                .setSmallIcon(R.drawable.ic_stat)
                .setOngoing(true)
                .setOnlyAlertOnce(true)
                .setSilent(true)
                .setContentTitle("Sharing your screen in voice")
                .setContentText(if (weak) VoiceScreenShare.WEAK_TEXT else "People in your voice channel can see your screen")
                .setContentIntent(open)
                .addAction(0, "Stop sharing", stopPi)
                .build()
        }

        /** The ongoing notification says when the upload cannot keep up. */
        fun say(weak: Boolean) {
            val ctx = AppState.ctx
            try { ctx.getSystemService(NotificationManager::class.java).notify(57, notification(ctx, weak)) } catch (_: Exception) {}
        }

        fun stop(ctx: Context) {
            try { ctx.stopService(Intent(ctx, VoiceShareService::class.java)) } catch (_: Exception) {}
        }
    }
}
