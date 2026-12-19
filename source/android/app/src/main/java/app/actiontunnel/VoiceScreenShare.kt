package app.actiontunnel

import android.app.Activity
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
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import kotlinx.coroutines.launch

/**
 * Shares this Android device's screen into the active voice channel using MediaProjection and
 * hardware H.264 (Annex B, avc1.42E032) over the voice WebSocket: `[0x10][flags][data]`.
 */
object VoiceScreenShare {
    private const val CODEC_NAME = "avc1.42E032"
    private const val MAX_DIM = 1280
    private const val FPS = 15
    private const val BITRATE = 2_000_000
    private const val MAX_PACKET_BYTES = 1_000_000

    var active by mutableStateOf(false)
    var err by mutableStateOf("")

    private val main = Handler(Looper.getMainLooper())
    private val lock = Object()
    @Volatile private var running = false
    @Volatile private var encoder: MediaCodec? = null
    private var projection: MediaProjection? = null
    private var virtualDisplay: VirtualDisplay? = null
    private var inputSurface: Surface? = null
    private var thread: Thread? = null
    private var announced = false
    private var curW = 0
    private var curH = 0
    private var displayListener: DisplayManager.DisplayListener? = null
    private var appCtx: Context? = null

    fun toggle(ctx: Context) {
        if (active || running) {
            stop()
            return
        }
        if (!NativeVoice.connected) {
            err = "Connect to voice before sharing your screen."
            return
        }
        err = ""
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
            val mpm = ctx.getSystemService(MediaProjectionManager::class.java) ?: return false
            val mp = try {
                mpm.getMediaProjection(resultCode, data)
            } catch (e: Exception) {
                VLog.w("getMediaProjection failed: $e")
                main.post { err = "Screen capture permission failed: ${e.message ?: e.javaClass.simpleName}" }
                return false
            } ?: return false

            val (w, h, dpi) = captureSize(ctx)
            val codec = try {
                openEncoder(w, h)
            } catch (e: Exception) {
                VLog.w("voice screen encoder init failed: $e")
                try { mp.stop() } catch (_: Exception) {}
                main.post { err = "Video encoder unavailable: ${e.message ?: e.javaClass.simpleName}" }
                return false
            }
            val surf = try {
                codec.createInputSurface()
            } catch (e: Exception) {
                VLog.w("createInputSurface failed: $e")
                try { codec.release() } catch (_: Exception) {}
                try { mp.stop() } catch (_: Exception) {}
                main.post { err = "Could not create capture surface: ${e.message ?: e.javaClass.simpleName}" }
                return false
            }

            mp.registerCallback(object : MediaProjection.Callback() {
                override fun onStop() {
                    VLog.i("MediaProjection stopped by system")
                    stop()
                }
            }, main)

            val vd = try {
                codec.start()
                mp.createVirtualDisplay(
                    "ActionTunnelVoiceShare",
                    w, h, dpi,
                    DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR,
                    surf, null, null,
                )
            } catch (e: Exception) {
                VLog.w("createVirtualDisplay failed: $e")
                try { codec.stop() } catch (_: Exception) {}
                try { codec.release() } catch (_: Exception) {}
                try { surf.release() } catch (_: Exception) {}
                try { mp.stop() } catch (_: Exception) {}
                main.post { err = "Could not start screen capture: ${e.message ?: e.javaClass.simpleName}" }
                return false
            }

            projection = mp
            encoder = codec
            inputSurface = surf
            virtualDisplay = vd
            curW = w; curH = h
            appCtx = ctx.applicationContext
            running = true
            announced = true
            main.post { active = true; err = "" }
            NativeVoice.send(jobj("t" to "share", "name" to CODEC_NAME))
            thread = Thread({ drainLoop(codec, surf) }, "voice-share-enc").apply { isDaemon = true; start() }
            startSound(ctx, mp)
            watchRotation(ctx)
            VLog.i("voice screen share started (${w}x${h})")
            return true
        }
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
                        if (info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG == 0 && info.size in 1..4000 && !soundPaused) {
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

    fun requestKeyFrame() {
        val c = encoder ?: return
        if (!running) return
        try {
            c.setParameters(Bundle().apply { putInt(MediaCodec.PARAMETER_KEY_REQUEST_SYNC_FRAME, 0) })
        } catch (_: Exception) {}
    }

    fun stop() {
        val wasAnnounced: Boolean
        val t: Thread?
        synchronized(lock) {
            if (!running && projection == null && encoder == null) return
            running = false
            wasAnnounced = announced
            announced = false
            t = thread; thread = null
            unwatchRotation()
            try { virtualDisplay?.release() } catch (_: Exception) {}
            virtualDisplay = null
            soundRun = false
            try { projection?.stop() } catch (_: Exception) {}
            projection = null
            try { encoder?.signalEndOfInputStream() } catch (_: Exception) {}
            try { encoder?.stop() } catch (_: Exception) {}
            try { encoder?.release() } catch (_: Exception) {}
            encoder = null
            try { inputSurface?.release() } catch (_: Exception) {}
            inputSurface = null
        }
        t?.interrupt()
        if (wasAnnounced && NativeVoice.connected) {
            NativeVoice.send(jobj("t" to "share", "name" to ""))
        }
        main.post { active = false }
        VoiceShareService.stop(AppState.ctx)
        VLog.i("voice screen share stopped")
    }

    private fun captureSize(ctx: Context): Triple<Int, Int, Int> {
        val wm = ctx.getSystemService(WindowManager::class.java)
        val rawW: Int
        val rawH: Int
        val dpi: Int
        val disp = ctx.getSystemService(DisplayManager::class.java)?.getDisplay(Display.DEFAULT_DISPLAY)
        if (disp != null) {
            // the real display in its current rotation (a Service has no window of its own)
            val dm = DisplayMetrics()
            @Suppress("DEPRECATION")
            disp.getRealMetrics(dm)
            rawW = dm.widthPixels.coerceAtLeast(320)
            rawH = dm.heightPixels.coerceAtLeast(320)
            dpi = dm.densityDpi.coerceAtLeast(160)
        } else if (Build.VERSION.SDK_INT >= 30 && wm != null) {
            val b = wm.currentWindowMetrics.bounds
            rawW = b.width().coerceAtLeast(320)
            rawH = b.height().coerceAtLeast(320)
            dpi = ctx.resources.displayMetrics.densityDpi.coerceAtLeast(160)
        } else {
            val dm = DisplayMetrics()
            @Suppress("DEPRECATION")
            wm?.defaultDisplay?.getRealMetrics(dm)
            rawW = dm.widthPixels.coerceAtLeast(320)
            rawH = dm.heightPixels.coerceAtLeast(320)
            dpi = dm.densityDpi.coerceAtLeast(160)
        }
        val maxSide = maxOf(rawW, rawH)
        val scale = if (maxSide > MAX_DIM) MAX_DIM.toFloat() / maxSide else 1f
        val w = ((rawW * scale).toInt() and 1.inv()).coerceAtLeast(2)
        val h = ((rawH * scale).toInt() and 1.inv()).coerceAtLeast(2)
        return Triple(w, h, dpi)
    }

    /**
     * The virtual display keeps the size it was made with, so after the phone turns the picture
     * was letterboxed into the old shape (tiny landscape picture inside a portrait frame). On a
     * rotation the capture gets a new encoder and the virtual display the new shape.
     */
    private fun watchRotation(ctx: Context) {
        val dm = ctx.getSystemService(DisplayManager::class.java) ?: return
        val l = object : DisplayManager.DisplayListener {
            override fun onDisplayAdded(displayId: Int) {}
            override fun onDisplayRemoved(displayId: Int) {}
            override fun onDisplayChanged(displayId: Int) {
                if (displayId == Display.DEFAULT_DISPLAY) reshape()
            }
        }
        displayListener = l
        main.post { if (displayListener === l) dm.registerDisplayListener(l, main) }
    }

    private fun unwatchRotation() {
        val l = displayListener ?: return
        displayListener = null
        val dm = appCtx?.getSystemService(DisplayManager::class.java) ?: return
        main.post { try { dm.unregisterDisplayListener(l) } catch (_: Exception) {} }
    }

    private fun reshape() {
        val ctx = appCtx ?: return
        synchronized(lock) {
            if (!running) return
            val vd = virtualDisplay ?: return
            val (w, h, dpi) = captureSize(ctx)
            if (w == curW && h == curH) return
            val codec: MediaCodec
            val surf: Surface
            try {
                codec = openEncoder(w, h)
                surf = codec.createInputSurface()
                codec.start()
            } catch (e: Exception) {
                VLog.w("voice screen share re-size failed: $e")
                return
            }
            try {
                vd.resize(w, h, dpi)
                vd.surface = surf
            } catch (e: Exception) {
                VLog.w("voice screen share virtual display re-size failed: $e")
                try { codec.stop() } catch (_: Exception) {}
                try { codec.release() } catch (_: Exception) {}
                try { surf.release() } catch (_: Exception) {}
                return
            }
            // the old drain thread sees encoder != its codec, stops and frees the old encoder
            encoder = codec
            inputSurface = surf
            curW = w; curH = h
            thread = Thread({ drainLoop(codec, surf) }, "voice-share-enc").apply { isDaemon = true; start() }
            VLog.i("voice screen share turned (${w}x${h})")
        }
    }

    private fun openEncoder(w: Int, h: Int): MediaCodec {
        fun makeFmt(withProfile: Boolean) = MediaFormat.createVideoFormat(MediaFormat.MIMETYPE_VIDEO_AVC, w, h).apply {
            setInteger(MediaFormat.KEY_COLOR_FORMAT, MediaCodecInfo.CodecCapabilities.COLOR_FormatSurface)
            setInteger(MediaFormat.KEY_BIT_RATE, BITRATE)
            setInteger(MediaFormat.KEY_FRAME_RATE, FPS)
            setInteger(MediaFormat.KEY_I_FRAME_INTERVAL, 5)
            if (withProfile) {
                setInteger(MediaFormat.KEY_PROFILE, MediaCodecInfo.CodecProfileLevel.AVCProfileBaseline)
                setInteger(MediaFormat.KEY_LEVEL, MediaCodecInfo.CodecProfileLevel.AVCLevel32)
            }
        }
        try {
            return MediaCodec.createEncoderByType(MediaFormat.MIMETYPE_VIDEO_AVC).apply {
                configure(makeFmt(true), null, null, MediaCodec.CONFIGURE_FLAG_ENCODE)
            }
        } catch (_: Exception) {
            return MediaCodec.createEncoderByType(MediaFormat.MIMETYPE_VIDEO_AVC).apply {
                configure(makeFmt(false), null, null, MediaCodec.CONFIGURE_FLAG_ENCODE)
            }
        }
    }

    private fun startsWithSps(b: ByteArray): Boolean {
        var i = 0
        while (i + 4 < b.size) {
            if (b[i] == 0.toByte() && b[i + 1] == 0.toByte()) {
                val naluIdx = when {
                    b[i + 2] == 1.toByte() -> i + 3
                    b[i + 2] == 0.toByte() && b[i + 3] == 1.toByte() -> i + 4
                    else -> -1
                }
                if (naluIdx in b.indices) {
                    val nalType = b[naluIdx].toInt() and 0x1F
                    return nalType == 7 // SPS
                }
            }
            i++
        }
        return false
    }

    private fun drainLoop(codec: MediaCodec, surf: Surface) {
        val info = MediaCodec.BufferInfo()
        var csd: ByteArray? = null
        var lastKeyAt = System.currentTimeMillis()
        try {
            while (running && NativeVoice.connected && encoder === codec) {
                val now = System.currentTimeMillis()
                if (now - lastKeyAt > 5_000L) {
                    lastKeyAt = now
                    requestKeyFrame()
                }
                val outIdx = try {
                    codec.dequeueOutputBuffer(info, 50_000)
                } catch (_: IllegalStateException) {
                    break
                }
                if (outIdx < 0) continue
                try {
                    val buf = codec.getOutputBuffer(outIdx) ?: continue
                    if (info.size > 0) {
                        buf.position(info.offset)
                        buf.limit(info.offset + info.size)
                        val bytes = ByteArray(info.size)
                        buf.get(bytes)
                        val isConfig = (info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG) != 0
                        if (isConfig) {
                            csd = bytes
                        } else {
                            val isKey = (info.flags and MediaCodec.BUFFER_FLAG_KEY_FRAME) != 0
                            val payload = if (isKey && csd != null && !startsWithSps(bytes)) {
                                ByteArray(csd!!.size + bytes.size).also {
                                    System.arraycopy(csd!!, 0, it, 0, csd!!.size)
                                    System.arraycopy(bytes, 0, it, csd!!.size, bytes.size)
                                }
                            } else bytes
                            if (payload.size + 2 <= MAX_PACKET_BYTES) {
                                val pkt = ByteArray(payload.size + 2)
                                pkt[0] = 0x10
                                pkt[1] = if (isKey) 1 else 0
                                System.arraycopy(payload, 0, pkt, 2, payload.size)
                                NativeVoice.sendVoice(pkt)
                                if (isKey) lastKeyAt = now
                            } else {
                                requestKeyFrame()
                            }
                        }
                    }
                } finally {
                    try { codec.releaseOutputBuffer(outIdx, false) } catch (_: Exception) {}
                }
            }
        } catch (e: Exception) {
            if (running && encoder === codec) {
                VLog.w("voice screen share error: $e")
                main.post { err = "Screen sharing stopped: ${e.message ?: e.javaClass.simpleName}" }
            }
        } finally {
            if (encoder === codec) stop()
            else {
                // replaced after a rotation: free this encoder only
                try { codec.stop() } catch (_: Exception) {}
                try { codec.release() } catch (_: Exception) {}
                try { surf.release() } catch (_: Exception) {}
            }
        }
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
        val open = PendingIntent.getActivity(
            this, 58,
            Intent(this, MainActivity::class.java).putExtra("open", "voice").addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val stopPi = PendingIntent.getService(
            this, 59,
            Intent(this, VoiceShareService::class.java).setAction("stop"),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val n = NotificationCompat.Builder(this, "voice")
            .setSmallIcon(R.drawable.ic_stat)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setSilent(true)
            .setContentTitle("Sharing your screen in voice")
            .setContentText("People in your voice channel can see your screen")
            .setContentIntent(open)
            .addAction(0, "Stop sharing", stopPi)
            .build()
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
        fun stop(ctx: Context) {
            try { ctx.stopService(Intent(ctx, VoiceShareService::class.java)) } catch (_: Exception) {}
        }
    }
}
