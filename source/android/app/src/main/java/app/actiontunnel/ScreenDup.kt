package app.actiontunnel

import android.content.Context
import android.hardware.display.DisplayManager
import android.hardware.display.VirtualDisplay
import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaCodecList
import android.media.MediaFormat
import android.media.projection.MediaProjection
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.HandlerThread
import android.util.DisplayMetrics
import android.view.Display
import android.view.Surface
import org.json.JSONObject

/**
 * ScreenDup (after 1.0.3): the Android counterpart of Windows Desktop Duplication
 * (IDXGIOutput1::DuplicateOutput), the engine behind "Fast capture" for this phone's screen
 * in Remote Desktop › Phones and in voice screen share.
 *
 * What Desktop Duplication does on a PC: the compositor hands over each new desktop picture
 * as a GPU texture, only when something changed, and it goes straight to the hardware encoder
 * without a copy through the processor. Android has the same thing in public API, so nothing
 * is rebuilt by hand: MediaProjection mirrors the screen into a VirtualDisplay whose Surface
 * IS the hardware encoder's input surface (MediaCodec.createInputSurface). SurfaceFlinger
 * composes into that surface's buffers and the encoder reads them where they are: no
 * ImageReader, no Bitmap, no JPEG, no copy. That is the fastest path Android allows an app
 * (scrcpy uses the same pipeline, with a shell-only display API in place of MediaProjection).
 *
 * On top of it, the things that make it behave like a good desktop duplication stream:
 *  - a frame rate cap (KEY_MAX_FPS_TO_ENCODER): 120 Hz phones send at most 60 (or 30);
 *  - a few repeats after a change, then a floor of one a second (GlRelay): like DDA, a new
 *    picture comes only when the screen changes, so the last one used to stay blurry. The
 *    repeats let it sharpen and push it through the viewer's decoder; repeating it all the
 *    time (until 1.0.4) sent 55 frames and 2 Mbit a second of a still screen;
 *  - real-time settings (priority 0, no B-frames, low latency where the encoder has it,
 *    SPS/PPS before every key frame), key frames on request (the viewer's PLI) and bitrate
 *    changes without a restart;
 *  - the hardware encoder first (H.264, or H.265 where the phone has a hardware HEVC encoder),
 *    a size the encoder really supports at that frame rate, and a new encoder on rotation or
 *    when Android 14+ shares a single app whose window changes size.
 */
class ScreenDup(
    private val ctx: Context,
    private val projection: MediaProjection,
    @Volatile var opts: Opts,
    private val sink: Sink,
) {
    data class Opts(
        val codec: String = "h264",   // "h264" or "h265"
        val fps: Int = 60,            // most frames a second
        val floor: Int = 1,           // fewest frames a second on a still screen; 0: only on change, no repeats
        val maxSide: Int = 1920,      // the long side of the picture, at most
        val bitrate: Int = 0,         // bits a second; 0 picks one from size and frame rate
        val name: String = "ActionTunnelDup",
    )

    fun interface Sink { fun frame(data: ByteArray, key: Boolean, ptsUs: Long) }

    @Volatile var w = 0; private set
    @Volatile var h = 0; private set
    @Volatile var encoderName = ""; private set
    @Volatile var hardware = false; private set
    /** H.264 goes out as Constrained High (else Constrained Baseline). */
    @Volatile var highProfile = false; private set
    @Volatile var bitrate = 0; private set
    /** The size changed (rotation, or the shared app's window). */
    @Volatile var onResize: ((Int, Int) -> Unit)? = null
    /** Capture stopped on its own (encoder failure, Android ended the projection). */
    @Volatile var onEnd: ((String) -> Unit)? = null

    private val lock = Object()
    @Volatile private var running = false
    @Volatile private var codec: MediaCodec? = null
    private var surface: Surface? = null
    private var vd: VirtualDisplay? = null
    private var drain: Thread? = null
    private var listener: DisplayManager.DisplayListener? = null
    private val ht = HandlerThread("screendup").also { it.start() }
    private val handler = Handler(ht.looper)
    @Volatile private var lastKeyAsk = 0L
    /** after 1.0.4: the floor drawn by the app (GlRelay); null: only the encoder's own repeat. */
    private var relay: GlRelay? = null
    private val relayWanted get() = opts.floor > 0
    @Volatile private var contentW = 0
    @Volatile private var contentH = 0

    // counters for the viewer's tip and the log
    @Volatile var framesOut = 0L; private set
    @Volatile var bytesOut = 0L; private set

    /** Starts capturing; false (with the reason in [lastError]) when no encoder would start. */
    fun start(): Boolean {
        synchronized(lock) {
            if (running) return true
            val (rw, rh, dpi) = screenSize()
            val c = try { openFor(rw, rh) } catch (e: Exception) { lastError = e.message ?: e.javaClass.simpleName; VLog.w("screendup: no encoder: $lastError"); return false }
            val s = c.createInputSurface()
            try { c.start() } catch (e: Exception) { lastError = "encoder would not start: ${e.message}"; try { c.release() } catch (_: Exception) {}; s.release(); return false }
            projection.registerCallback(object : MediaProjection.Callback() {
                override fun onStop() { end("Android stopped the screen capture.") }
                // Android 14+: the person shared one app; its window size is what is captured
                override fun onCapturedContentResize(width: Int, height: Int) {
                    if (width <= 0 || height <= 0) return
                    contentW = width; contentH = height
                    handler.post { reshape() }
                }
            }, handler)
            // the floor: the screen goes into a GPU texture that is drawn into the encoder at least
            // `floor` times a second (encoders' own repeat stops after one frame on some phones)
            var into: Surface = s
            if (relayWanted) {
                val r = GlRelay(opts.fps, opts.floor)
                if (r.start(w, h)) { r.target(s, w, h); relay = r; into = r.input }
                else { r.release(); VLog.w("screendup: no GL relay; the encoder's own repeat is used") }
            }
            val d = try {
                projection.createVirtualDisplay(opts.name, w, h, dpi, DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR, into, null, handler)
            } catch (e: Exception) {
                lastError = "screen capture would not start: ${e.message ?: e.javaClass.simpleName}"
                relay?.release(); relay = null
                try { c.stop() } catch (_: Exception) {}; try { c.release() } catch (_: Exception) {}; s.release()
                return false
            }
            codec = c; surface = s; vd = d; running = true
            drain = Thread({ drainLoop(c, s) }, "screendup-enc").apply { isDaemon = true; start() }
            watchDisplay()
            VLog.i("screendup: ${opts.codec} ${w}x$h ≤${opts.fps} fps (floor ${opts.floor}${if (relay != null) " drawn by the app" else ""}), ${bitrate / 1000} kbit/s, $encoderName${if (hardware) " (hardware)" else ""}${if (highProfile) ", High profile" else ""}")
            return true
        }
    }

    @Volatile var lastError = ""; private set

    // ---- a second encoder of the same screen (voice share: H.265 beside H.264) ----
    @Volatile private var tcodec: MediaCodec? = null
    private var tsurface: Surface? = null
    private var twinOpts: Opts? = null
    private var twinSink: Sink? = null

    /**
     * Also encodes the screen as [o] into [s], or stops doing so (null). The one virtual display
     * is drawn into both encoders by the app, so this needs the GL relay (not Classic · 15).
     */
    fun twin(o: Opts?, s: Sink?) {
        handler.post {
            synchronized(lock) {
                if (!running || o == twinOpts) return@synchronized
                closeTwin()
                twinOpts = o; twinSink = s
                openTwin()
            }
        }
    }

    private fun openTwin() {
        val o = twinOpts ?: return
        val sink2 = twinSink ?: return
        val r = relay ?: return
        val mime = mimeOf(o.codec)
        val (rw, rh, _) = screenSize()
        for (e in encoders(mime).filter { it.hw }) {
            val vc = e.caps.videoCapabilities ?: continue
            val (cw, ch) = fit(vc, rw, rh, o.maxSide, o.fps)
            if (cw <= 0) continue
            val rate = vc.bitrateRange.clamp(if (o.bitrate > 0) o.bitrate else autoRate(cw, ch, o.fps, o.codec))
            for (tier in 0..2) {
                val c = try { MediaCodec.createByCodecName(e.name) } catch (_: Exception) { break }
                try {
                    c.configure(format(mime, cw, ch, rate, e.caps, tier), null, null, MediaCodec.CONFIGURE_FLAG_ENCODE)
                    val s = c.createInputSurface()
                    c.start()
                    tcodec = c; tsurface = s
                    r.second(s, cw, ch)
                    Thread({ twinLoop(c, s, o.codec, sink2) }, "screendup-enc2").apply { isDaemon = true; start() }
                    VLog.i("screendup: also ${o.codec} ${cw}x$ch, ${rate / 1000} kbit/s, ${e.name}")
                    return
                } catch (x: Exception) {
                    VLog.w("screendup: second encoder: $x")
                    try { c.release() } catch (_: Exception) {}
                }
            }
        }
    }

    // the drain thread frees the encoder once it sees it is no longer the one in use
    private fun closeTwin() {
        if (tcodec == null) return
        relay?.second(null, 0, 0)
        tcodec = null; tsurface = null
    }

    private fun twinLoop(c: MediaCodec, s: Surface, kind: String, sink2: Sink) {
        val info = MediaCodec.BufferInfo()
        var csd: ByteArray? = null
        try {
            while (running && tcodec === c) {
                val i = c.dequeueOutputBuffer(info, 20_000)
                if (i < 0) continue
                try {
                    if (info.size <= 0) continue
                    val buf = c.getOutputBuffer(i) ?: continue
                    buf.position(info.offset); buf.limit(info.offset + info.size)
                    val b = ByteArray(info.size); buf.get(b)
                    if (info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG != 0) { csd = b; continue }
                    val key = info.flags and MediaCodec.BUFFER_FLAG_KEY_FRAME != 0
                    val cs = csd
                    if (tcodec === c) sink2.frame(if (key && cs != null && !startsWithParams(b, kind)) cs + b else b, key, info.presentationTimeUs)
                } finally {
                    try { c.releaseOutputBuffer(i, false) } catch (_: Exception) {}
                }
            }
        } catch (e: Exception) {
            VLog.w("screendup: second encoder stopped: $e")
        } finally {
            try { c.stop() } catch (_: Exception) {}
            try { c.release() } catch (_: Exception) {}
            try { s.release() } catch (_: Exception) {}
        }
    }

    /** A key frame as soon as possible (the viewer lost a packet, or someone new is watching). */
    fun keyFrame() {
        val now = System.currentTimeMillis()
        if (now - lastKeyAsk < 300) return
        lastKeyAsk = now
        relay?.nudge() // a still screen: the encoder needs a picture to make the key frame from
        for (c in listOfNotNull(codec, tcodec)) try { c.setParameters(Bundle().apply { putInt(MediaCodec.PARAMETER_KEY_REQUEST_SYNC_FRAME, 0) }) } catch (_: Exception) {}
    }

    /** A new bitrate, at once (the path got slower or faster). */
    fun setBitrate(bps: Int) {
        val c = codec ?: return
        val b = bps.coerceIn(300_000, maxRate)
        if (b == bitrate) return
        bitrate = b
        try { c.setParameters(Bundle().apply { putInt(MediaCodec.PARAMETER_KEY_VIDEO_BITRATE, b) }) } catch (_: Exception) {}
    }

    /** New options (frame rate, size): a new encoder on the same virtual display. */
    fun change(o: Opts) {
        if (o == opts) return
        opts = o
        relay?.let { it.cap = o.fps; it.floor = o.floor }
        handler.post { reshape(force = true) }
    }

    fun stop() {
        val t: Thread?
        synchronized(lock) {
            if (!running && codec == null) return
            running = false
            VLog.i("screendup: stopped after $framesOut pictures, ${bytesOut / 1024} KB")
            unwatchDisplay()
            try { vd?.release() } catch (_: Exception) {}
            vd = null
            closeTwin()
            relay?.release(); relay = null
            try { codec?.signalEndOfInputStream() } catch (_: Exception) {}
            try { codec?.stop() } catch (_: Exception) {}
            try { codec?.release() } catch (_: Exception) {}
            codec = null
            try { surface?.release() } catch (_: Exception) {}
            surface = null
            t = drain; drain = null
        }
        t?.interrupt()
        ht.quitSafely()
    }

    private fun end(why: String) {
        if (!running) return
        stop()
        onEnd?.invoke(why)
    }

    // ---------------- size, encoder ----------------

    private var maxRate = 20_000_000

    private fun screenSize(): Triple<Int, Int, Int> {
        val dm = DisplayMetrics()
        val disp = ctx.getSystemService(DisplayManager::class.java)?.getDisplay(Display.DEFAULT_DISPLAY)
        @Suppress("DEPRECATION") disp?.getRealMetrics(dm)
        var rw = dm.widthPixels.coerceAtLeast(320); var rh = dm.heightPixels.coerceAtLeast(320)
        // a single app shared (Android 14+): its window's shape, turned like the screen
        if (contentW > 0 && contentH > 0) { rw = contentW; rh = contentH }
        return Triple(rw, rh, dm.densityDpi.coerceAtLeast(160))
    }

    /** Picks the encoder and a size it supports for this screen, and configures it. */
    private fun openFor(rw: Int, rh: Int): MediaCodec {
        val mime = mimeOf(opts.codec)
        val list = encoders(mime).let { l -> if (opts.codec == "h265") l.filter { it.hw } else l }
        if (list.isEmpty()) throw IllegalStateException(if (opts.codec == "h265") "this phone has no hardware H.265 encoder" else "this phone has no H.264 encoder")
        var last: Exception? = null
        highProfile = false
        for (e in list) {
            val vc = e.caps.videoCapabilities ?: continue
            val (cw, ch) = fit(vc, rw, rh, opts.maxSide, opts.fps)
            if (cw <= 0) { last = IllegalStateException("${e.name}: no size fits"); continue }
            val rate = (if (opts.bitrate > 0) opts.bitrate else autoRate(cw, ch, opts.fps, opts.codec)).let { r -> vc.bitrateRange.clamp(r) }
            for (tier in 0..2) {
                val c = try { MediaCodec.createByCodecName(e.name) } catch (x: Exception) { last = x; break }
                try {
                    c.configure(format(mime, cw, ch, rate, e.caps, tier), null, null, MediaCodec.CONFIGURE_FLAG_ENCODE)
                    w = cw; h = ch; encoderName = e.name; hardware = e.hw; bitrate = rate; maxRate = vc.bitrateRange.upper.coerceAtMost(40_000_000)
                    return c
                } catch (x: Exception) {
                    last = x
                    try { c.release() } catch (_: Exception) {}
                }
            }
        }
        throw IllegalStateException("no encoder would take this screen (${last?.message ?: "?"})")
    }

    /** tier 0: everything; 1: without the optional real-time keys; 2: the bare minimum. */
    private fun format(mime: String, cw: Int, ch: Int, rate: Int, caps: MediaCodecInfo.CodecCapabilities, tier: Int) =
        MediaFormat.createVideoFormat(mime, cw, ch).apply {
            setInteger(MediaFormat.KEY_COLOR_FORMAT, MediaCodecInfo.CodecCapabilities.COLOR_FormatSurface)
            setInteger(MediaFormat.KEY_BIT_RATE, rate)
            setInteger(MediaFormat.KEY_FRAME_RATE, opts.fps)
            setInteger(MediaFormat.KEY_I_FRAME_INTERVAL, 10) // key frames come when asked for
            if (opts.floor > 0 && relay == null) setLong(MediaFormat.KEY_REPEAT_PREVIOUS_FRAME_AFTER, 1_000_000L / opts.floor)
            if (tier >= 2) return@apply
            val enc = caps.encoderCapabilities
            if (enc != null && enc.isBitrateModeSupported(MediaCodecInfo.EncoderCapabilities.BITRATE_MODE_CBR))
                setInteger(MediaFormat.KEY_BITRATE_MODE, MediaCodecInfo.EncoderCapabilities.BITRATE_MODE_CBR)
            else if (enc != null && enc.isBitrateModeSupported(MediaCodecInfo.EncoderCapabilities.BITRATE_MODE_VBR))
                setInteger(MediaFormat.KEY_BITRATE_MODE, MediaCodecInfo.EncoderCapabilities.BITRATE_MODE_VBR)
            val profile = profileFor(mime, caps)
            profile?.let { setInteger(MediaFormat.KEY_PROFILE, it) }
            if (mime == MediaFormat.MIMETYPE_VIDEO_AVC) highProfile = profile == MediaCodecInfo.CodecProfileLevel.AVCProfileConstrainedHigh
            setFloat(MediaFormat.KEY_MAX_FPS_TO_ENCODER, opts.fps.toFloat())
            setInteger(MediaFormat.KEY_MAX_B_FRAMES, 0)
            setInteger(MediaFormat.KEY_PREPEND_HEADER_TO_SYNC_FRAMES, 1)
            if (tier >= 1) return@apply
            setInteger(MediaFormat.KEY_PRIORITY, 0) // real time
            setInteger(MediaFormat.KEY_LATENCY, 1)
            setInteger(MediaFormat.KEY_OPERATING_RATE, opts.fps)
        }

    private fun profileFor(mime: String, caps: MediaCodecInfo.CodecCapabilities): Int? {
        val have = caps.profileLevels.map { it.profile }.toSet()
        return if (mime == MediaFormat.MIMETYPE_VIDEO_AVC) {
            // Constrained High: sharper than Constrained Baseline at the same bitrate, and like it
            // says there are no reordered frames. Plain High does not, and Chrome's hardware
            // decoder then holds one frame back.
            if (Build.VERSION.SDK_INT >= 27 && (MediaCodecInfo.CodecProfileLevel.AVCProfileConstrainedHigh in have || MediaCodecInfo.CodecProfileLevel.AVCProfileHigh in have)) MediaCodecInfo.CodecProfileLevel.AVCProfileConstrainedHigh
            else if (Build.VERSION.SDK_INT >= 27 && MediaCodecInfo.CodecProfileLevel.AVCProfileConstrainedBaseline in have) MediaCodecInfo.CodecProfileLevel.AVCProfileConstrainedBaseline
            else if (MediaCodecInfo.CodecProfileLevel.AVCProfileBaseline in have) MediaCodecInfo.CodecProfileLevel.AVCProfileBaseline
            else null
        } else if (MediaCodecInfo.CodecProfileLevel.HEVCProfileMain in have) MediaCodecInfo.CodecProfileLevel.HEVCProfileMain else null
    }

    // ---------------- rotation, new options ----------------

    private fun watchDisplay() {
        val dm = ctx.getSystemService(DisplayManager::class.java) ?: return
        val l = object : DisplayManager.DisplayListener {
            override fun onDisplayAdded(displayId: Int) {}
            override fun onDisplayRemoved(displayId: Int) {}
            override fun onDisplayChanged(displayId: Int) { if (displayId == Display.DEFAULT_DISPLAY) reshape() }
        }
        listener = l
        dm.registerDisplayListener(l, handler)
    }

    private fun unwatchDisplay() {
        val l = listener ?: return
        listener = null
        try { ctx.getSystemService(DisplayManager::class.java)?.unregisterDisplayListener(l) } catch (_: Exception) {}
    }

    /**
     * A new encoder for the new shape; the virtual display stays (Android 14+ allows one per
     * MediaProjection) and only gets the new size and surface.
     */
    private fun reshape(force: Boolean = false) {
        var resized = false
        synchronized(lock) {
            if (!running) return
            val d = vd ?: return
            val (rw, rh, dpi) = screenSize()
            val oldW = w; val oldH = h
            val c: MediaCodec; val s: Surface
            try {
                c = openFor(rw, rh)
                if (!force && w == oldW && h == oldH) { c.release(); return }
                s = c.createInputSurface()
                c.start()
            } catch (e: Exception) { VLog.w("screendup: re-size failed: $e"); w = oldW; h = oldH; return }
            try {
                val r = relay
                if (r != null) { r.target(s, w, h); d.resize(w, h, dpi) } else { d.resize(w, h, dpi); d.surface = s }
            } catch (e: Exception) {
                VLog.w("screendup: display re-size failed: $e")
                try { c.stop() } catch (_: Exception) {}; try { c.release() } catch (_: Exception) {}; s.release()
                w = oldW; h = oldH
                return
            }
            codec = c; surface = s // the old drain loop sees it is no longer current and frees its encoder
            drain = Thread({ drainLoop(c, s) }, "screendup-enc").apply { isDaemon = true; start() }
            resized = w != oldW || h != oldH
            if (resized) { closeTwin(); openTwin() } // the second encoder follows the screen's shape
            VLog.i("screendup: now ${w}x$h ≤${opts.fps} fps (floor ${opts.floor})")
        }
        if (resized) onResize?.invoke(w, h)
    }

    // ---------------- the encoder's output ----------------

    private fun drainLoop(c: MediaCodec, s: Surface) {
        val info = MediaCodec.BufferInfo()
        var csd: ByteArray? = null
        try {
            while (running && codec === c) {
                val i = try { c.dequeueOutputBuffer(info, 20_000) } catch (_: IllegalStateException) { break }
                if (i < 0) continue
                try {
                    if (info.size <= 0) continue
                    val buf = c.getOutputBuffer(i) ?: continue
                    buf.position(info.offset); buf.limit(info.offset + info.size)
                    val b = ByteArray(info.size); buf.get(b)
                    if (info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG != 0) { csd = b; continue }
                    val key = info.flags and MediaCodec.BUFFER_FLAG_KEY_FRAME != 0
                    val cs = csd
                    val data = if (key && cs != null && !startsWithParams(b, opts.codec)) cs + b else b
                    framesOut++; bytesOut += data.size
                    sink.frame(data, key, info.presentationTimeUs)
                } finally {
                    try { c.releaseOutputBuffer(i, false) } catch (_: Exception) {}
                }
            }
        } catch (e: Exception) {
            if (running && codec === c) { VLog.w("screendup: encoder failed: $e"); handler.post { end("The encoder stopped: ${e.message ?: e.javaClass.simpleName}") } }
        } finally {
            if (codec !== c) { try { c.stop() } catch (_: Exception) {}; try { c.release() } catch (_: Exception) {}; try { s.release() } catch (_: Exception) {} }
        }
    }

    companion object {
        fun mimeOf(codec: String) = if (codec == "h265") MediaFormat.MIMETYPE_VIDEO_HEVC else MediaFormat.MIMETYPE_VIDEO_AVC

        data class Enc(val name: String, val hw: Boolean, val caps: MediaCodecInfo.CodecCapabilities)

        /** The phone's encoders for a type, hardware first. */
        fun encoders(mime: String): List<Enc> = try {
            MediaCodecList(MediaCodecList.REGULAR_CODECS).codecInfos
                .filter { it.isEncoder && it.supportedTypes.any { t -> t.equals(mime, true) } && !it.isAlias }
                .mapNotNull { info ->
                    val caps = try { info.getCapabilitiesForType(mime) } catch (_: Exception) { null } ?: return@mapNotNull null
                    if (MediaCodecInfo.CodecCapabilities.COLOR_FormatSurface !in caps.colorFormats) return@mapNotNull null
                    Enc(info.name, info.isHardwareAccelerated && !info.isSoftwareOnly, caps)
                }.sortedBy { if (it.hw) 0 else 1 }
        } catch (_: Exception) { emptyList() }

        @Volatile private var capsCache: JSONObject? = null

        /** What this phone can send, for the site (phone metrics "capture"): viewers offer only that. */
        fun caps(): JSONObject = capsCache ?: JSONObject().apply {
            val avc = encoders(MediaFormat.MIMETYPE_VIDEO_AVC)
            val hevc = encoders(MediaFormat.MIMETYPE_VIDEO_HEVC).filter { it.hw }
            put("v", 1)
            put("h264", avc.isNotEmpty())
            put("h265", hevc.isNotEmpty())
            put("enc264", avc.firstOrNull()?.let { it.name + if (it.hw) "" else " (software)" } ?: "")
            put("enc265", hevc.firstOrNull()?.name ?: "")
            fun fps(e: Enc?): Int = try { e?.caps?.videoCapabilities?.getSupportedFrameRatesFor(1280, 720)?.upper?.toInt() ?: 0 } catch (_: Exception) { 0 }
            put("fps264", fps(avc.firstOrNull())); put("fps265", fps(hevc.firstOrNull()))
        }.also { capsCache = it }

        /** Bits a second for a picture: screen content needs fewer than camera video. */
        fun autoRate(w: Int, h: Int, fps: Int, codec: String): Int {
            val bpp = if (codec == "h265") 0.045 else 0.07
            // a repeated (still) frame costs almost nothing: the rate grows slower than the frame rate
            val f = fps.coerceAtLeast(1).let { if (it > 30) 30 + (it - 30) / 2 else it }
            return (w.toLong() * h * f * bpp).toInt().coerceIn(1_500_000, 16_000_000)
        }

        /**
         * The largest size with the screen's shape, the long side at most maxSide, that the
         * encoder takes at this frame rate (a 1080p-only encoder gets a smaller picture, not a
         * failure), on the encoder's alignment.
         */
        fun fit(vc: MediaCodecInfo.VideoCapabilities, rw: Int, rh: Int, maxSide: Int, fps: Int): Pair<Int, Int> {
            val wa = vc.widthAlignment.coerceAtLeast(2); val ha = vc.heightAlignment.coerceAtLeast(2)
            var k = minOf(1.0, maxSide.toDouble() / maxOf(rw, rh))
            repeat(24) {
                val cw = ((rw * k).toInt() / wa) * wa; val ch = ((rh * k).toInt() / ha) * ha
                if (cw >= 64 && ch >= 64) {
                    val ok = try { vc.isSizeSupported(cw, ch) && vc.areSizeAndRateSupported(cw, ch, fps.toDouble()) } catch (_: Exception) { false }
                    if (ok) return cw to ch
                    // some encoders list no rates at all: a supported size is enough
                    val sizeOnly = try { vc.isSizeSupported(cw, ch) && vc.getSupportedFrameRatesFor(cw, ch).upper <= 0.0 } catch (_: Exception) { false }
                    if (sizeOnly) return cw to ch
                }
                k *= 0.88
            }
            return 0 to 0
        }

        /** Does this key frame already start with SPS (H.264) or VPS (H.265)? */
        fun startsWithParams(b: ByteArray, codec: String): Boolean {
            var i = 0
            while (i + 4 < b.size && i < 64) {
                if (b[i] == 0.toByte() && b[i + 1] == 0.toByte()) {
                    val n = when { b[i + 2] == 1.toByte() -> i + 3; b[i + 2] == 0.toByte() && b[i + 3] == 1.toByte() -> i + 4; else -> -1 }
                    if (n in b.indices) {
                        return if (codec == "h265") ((b[n].toInt() shr 1) and 0x3F) == 32 else (b[n].toInt() and 0x1F) == 7
                    }
                }
                i++
            }
            return false
        }
    }
}
