package app.actiontunnel

import java.nio.ByteBuffer
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import org.webrtc.EncodedImage
import org.webrtc.HardwareVideoDecoderFactory
import org.webrtc.VideoCodecInfo
import org.webrtc.VideoCodecStatus
import org.webrtc.VideoDecoder
import org.webrtc.VideoSink

/**
 * H.265 for the remote screen, as the Windows app gets it: the PC sends the pictures on a data
 * channel named "video" (rtc_dcvideo.go) and the phone's own decoder plays them into [sink].
 * Each message is one piece of a picture; its first byte is 1 when more follows.
 */
class DcVideo(private val askKeyFrame: () -> Unit) {
    @Volatile var sink: VideoSink? = null
    private val exec = Executors.newSingleThreadExecutor()
    private val parts = ArrayList<ByteArray>()
    private val waiting = AtomicInteger()
    private val shown = AtomicInteger()
    private val bytes = AtomicLong()
    private var dec: VideoDecoder? = null
    private var needKey = true
    private var askedAt = 0L
    @Volatile private var closed = false

    /** Pictures decoded and bytes received since the last call. */
    fun take(): Pair<Int, Long> = shown.getAndSet(0) to bytes.getAndSet(0)

    fun onData(a: ByteArray) {
        if (closed || a.isEmpty()) return
        bytes.addAndGet(a.size.toLong())
        parts.add(a.copyOfRange(1, a.size))
        if (a[0].toInt() == 1) return
        val all = ByteArray(parts.sumOf { it.size }).also { o -> var i = 0; parts.forEach { System.arraycopy(it, 0, o, i, it.size); i += it.size } }
        parts.clear()
        waiting.incrementAndGet()
        try { exec.execute { decode(all) } } catch (_: java.util.concurrent.RejectedExecutionException) {}
    }

    private fun decode(b: ByteArray) {
        val behind = waiting.decrementAndGet() > 30
        if (closed) return
        val key = isKey(b)
        // fallen behind or started in mid stream: wait for the next key frame
        if (behind || (needKey && !key)) { needKey = true; ask(); return }
        try {
            val d = dec ?: open() ?: return
            val buf = ByteBuffer.allocateDirect(b.size).put(b)
            buf.rewind()
            // size 0: the decoder reads it from the stream
            val img = EncodedImage.builder().setBuffer(buf, null).setEncodedWidth(0).setEncodedHeight(0)
                .setCaptureTimeNs(System.nanoTime()).setRotation(0)
                .setFrameType(if (key) EncodedImage.FrameType.VideoFrameKey else EncodedImage.FrameType.VideoFrameDelta)
                .createEncodedImage()
            val r = d.decode(img, VideoDecoder.DecodeInfo(false, 0))
            img.release()
            if (r == VideoCodecStatus.OK) needKey = false else { release(); ask() }
        } catch (_: Throwable) { release(); ask() }
    }

    private fun open(): VideoDecoder? {
        val d = HardwareVideoDecoderFactory(RtcLib.egl.eglBaseContext).createDecoder(VideoCodecInfo("H265", HashMap<String, String>(), ArrayList<String>())) ?: return null
        val r = d.initDecode(VideoDecoder.Settings(2, 1920, 1080)) { frame, _, _ -> shown.incrementAndGet(); sink?.onFrame(frame) }
        if (r != VideoCodecStatus.OK) return null
        return d.also { dec = it }
    }

    private fun ask() {
        val now = System.currentTimeMillis()
        if (now - askedAt > 1000) { askedAt = now; askKeyFrame() }
    }

    private fun release() {
        try { dec?.release() } catch (_: Throwable) {}
        dec = null
        needKey = true
    }

    /** The screen is off show: give the hardware decoder back until a key frame arrives again. */
    fun pause() {
        try { exec.execute { release() } } catch (_: java.util.concurrent.RejectedExecutionException) {}
    }

    fun close() {
        if (closed) return
        closed = true
        sink = null
        try { exec.execute { release() } } catch (_: java.util.concurrent.RejectedExecutionException) {}
        exec.shutdown()
    }

    /** An Annex B picture that starts a stream: it holds a VPS or an IRAP slice. */
    private fun isKey(b: ByteArray): Boolean {
        var i = 0
        while (i + 3 < b.size) {
            if (b[i].toInt() == 0 && b[i + 1].toInt() == 0 && b[i + 2].toInt() == 1) {
                val t = (b[i + 3].toInt() shr 1) and 0x3f
                if (t == 32 || t in 16..23) return true
                if (t < 16) return false
                i += 3
            }
            i++
        }
        return false
    }
}
