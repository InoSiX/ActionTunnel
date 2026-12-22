package app.actiontunnel

import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioPlaybackCaptureConfiguration
import android.media.AudioRecord
import android.media.MediaCodec
import android.media.MediaFormat
import android.media.projection.MediaProjection
import androidx.core.content.ContextCompat

/**
 * After 1.0.4: what the phone plays (videos, games, music) for its remote screen, through
 * Android's playback capture, as 20 ms stereo Opus packets. Never this app's own sound; calls
 * and apps that forbid capture stay silent, as Android decides. [start] answers "" when the
 * sound runs, else why not (shown to the viewer).
 */
class PhoneSound(private val onPacket: (ByteArray) -> Unit) {
    @Volatile private var run = false
    private var rec: AudioRecord? = null
    private var enc: MediaCodec? = null

    @SuppressLint("MissingPermission")
    fun start(ctx: Context, mp: MediaProjection): String {
        if (ContextCompat.checkSelfPermission(ctx, android.Manifest.permission.RECORD_AUDIO) != PackageManager.PERMISSION_GRANTED)
            return "allow the microphone for Action Tunnel on the phone (Android needs it to share the phone's sound)"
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
            f.setInteger(MediaFormat.KEY_BIT_RATE, 128_000)
            f.setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, 3840)
            val e = MediaCodec.createEncoderByType(MediaFormat.MIMETYPE_AUDIO_OPUS)
            e.configure(f, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE); e.start(); enc = e
            r.startRecording()
        } catch (e: Exception) {
            VLog.w("phone screen sound: $e")
            stop()
            return "the phone could not capture its sound (${e.message ?: e.javaClass.simpleName})"
        }
        run = true
        Thread({ loop() }, "phone-screen-sound").apply { isDaemon = true; start() }
        VLog.i("phone screen: sound on")
        return ""
    }

    private fun loop() {
        val r = rec ?: return; val e = enc ?: return
        val pcm = ByteArray(3840) // 20 ms, stereo, 16 bit
        var pts = 0L
        val info = MediaCodec.BufferInfo()
        try {
            while (run) {
                var got = 0
                while (got < pcm.size) { val n = r.read(pcm, got, pcm.size - got); if (n <= 0) break; got += n }
                if (got < pcm.size || !run) break
                val i = e.dequeueInputBuffer(10_000)
                if (i >= 0) { e.getInputBuffer(i)!!.apply { clear(); put(pcm) }; e.queueInputBuffer(i, 0, pcm.size, pts, 0); pts += 20_000 }
                while (true) {
                    val o = e.dequeueOutputBuffer(info, 0)
                    if (o < 0) break
                    if (info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG == 0 && info.size in 1..4000) {
                        val pk = ByteArray(info.size)
                        e.getOutputBuffer(o)!!.apply { position(info.offset); get(pk, 0, info.size) }
                        onPacket(pk)
                    }
                    e.releaseOutputBuffer(o, false)
                }
            }
        } catch (ex: Exception) {
            if (run) VLog.w("phone screen sound stopped: $ex")
        } finally { stop() }
    }

    fun stop() {
        run = false
        val r = rec; val e = enc; rec = null; enc = null
        try { r?.stop() } catch (_: Exception) {}
        try { r?.release() } catch (_: Exception) {}
        try { e?.stop() } catch (_: Exception) {}
        try { e?.release() } catch (_: Exception) {}
    }
}
