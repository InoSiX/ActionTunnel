package app.actiontunnel

import android.media.AudioAttributes
import android.os.Handler
import android.os.Looper
import org.json.JSONObject
import org.webrtc.AudioTrack
import org.webrtc.DataChannel
import org.webrtc.IceCandidate
import org.webrtc.MediaConstraints
import org.webrtc.MediaStream
import org.webrtc.MediaStreamTrack
import org.webrtc.PeerConnection
import org.webrtc.PeerConnectionFactory
import org.webrtc.RtpReceiver
import org.webrtc.RtpTransceiver
import org.webrtc.SdpObserver
import org.webrtc.SessionDescription
import org.webrtc.audio.JavaAudioDeviceModule
import java.nio.ByteBuffer

/**
 * Voice over WebRTC straight from the voice server (node/voice_sfu.go, like the web page's
 * `VK.sfu`): each person heard arrives as an audio track of their own, so WebRTC's jitter
 * buffer and loss concealment do the timing; our microphone frames go up a data channel on the
 * same connection. Only Action Tunnel's own server answers. Until it does, and whenever the
 * connection is away, voice goes through the voice socket and [Speaker] as before.
 * [Speaker] keeps running either way (it keeps call audio steady).
 * The pictures of a shared screen go up a second channel (node/voice_sfu_video.go).
 */
internal object VoiceSfu {
    private const val SLOTS = 12
    private const val REDO_FIRST = 15_000L
    private const val REDO_MAX = 300_000L
    private val main = Handler(Looper.getMainLooper())
    /** One factory per kind of audio (call or media): its player's attributes are fixed. */
    private val factories = HashMap<Boolean, PeerConnectionFactory>()
    private val lock = Any() // the microphone's thread sends while the main thread closes
    private var pc: PeerConnection? = null
    private var dc: DataChannel? = null
    private var screen: DataChannel? = null
    private var frameNo = 0
    private const val PIECE = 16_000
    private const val SCREEN_BACKLOG = 1_500_000L
    @Volatile private var open = false
    val isOpen get() = open
    private var redoAt = 0L
    private var redoWait = REDO_FIRST
    private var gen = 0
    private var seq = 0
    private var tries = 0
    private var offered = false
    private val tracks = HashMap<Int, AudioTrack>()
    private val who = HashMap<Int, Long>()

    private fun factory(call: Boolean): PeerConnectionFactory = factories[call] ?: run {
        val ctx = AppState.ctx
        RtcLib.factory(ctx) // initialises WebRTC once
        val attrs = AudioAttributes.Builder()
            .setUsage(if (call) AudioAttributes.USAGE_VOICE_COMMUNICATION else AudioAttributes.USAGE_MEDIA)
            .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH).build()
        val adm = JavaAudioDeviceModule.builder(ctx.applicationContext).setAudioAttributes(attrs).createAudioDeviceModule()
        PeerConnectionFactory.builder().setAudioDeviceModule(adm).createPeerConnectionFactory().also { factories[call] = it }
    }

    fun start() { main.post { tries = 0; redoAt = 0L; redoWait = REDO_FIRST; open() } }
    fun stop() { main.post { close() } }
    /**
     * A call that ended up on TCP stays choppy while the line is bad, so WebRTC is tried again:
     * after 15 s, then less and less often, up to every 5 minutes (like the web's `VK.udpRetry`).
     */
    fun retry(now: Long) {
        main.post {
            if (open) { redoAt = 0L; redoWait = REDO_FIRST; return@post }
            if (redoAt == 0L) { redoAt = now + redoWait; return@post }
            if (now < redoAt) return@post
            redoWait = minOf(REDO_MAX, redoWait * 2)
            redoAt = now + redoWait
            tries = 0
            open()
        }
    }

    /** Call or media audio was changed: the connection is made again with the new player. */
    fun restart() { main.post { if (pc != null) { tries = 0; open() } } }

    private fun close() {
        gen++
        open = false
        main.removeCallbacks(volumes)
        tracks.clear(); who.clear()
        val p: PeerConnection?
        val d: DataChannel?
        val v: DataChannel?
        synchronized(lock) { p = pc; d = dc; v = screen; pc = null; dc = null; screen = null }
        try { v?.unregisterObserver(); v?.dispose() } catch (_: Throwable) {}
        try { d?.dispose() } catch (_: Throwable) {}
        try { p?.dispose() } catch (_: Throwable) {}
    }

    private fun open() {
        close()
        val g = gen
        offered = false
        try {
            val conf = PeerConnection.RTCConfiguration(listOf(
                PeerConnection.IceServer.builder(listOf("stun:stun.cloudflare.com:3478", "stun:stun.l.google.com:19302")).createIceServer()
            )).apply { sdpSemantics = PeerConnection.SdpSemantics.UNIFIED_PLAN }
            val p = factory(VoiceCfg.callStream).createPeerConnection(conf, object : PeerConnection.Observer {
                override fun onIceCandidate(c: IceCandidate?) {}
                override fun onIceCandidatesRemoved(c: Array<out IceCandidate>?) {}
                override fun onSignalingChange(s: PeerConnection.SignalingState?) {}
                override fun onIceConnectionReceivingChange(b: Boolean) {}
                override fun onIceConnectionChange(s: PeerConnection.IceConnectionState?) {}
                override fun onAddStream(ms: MediaStream?) {}
                override fun onRemoveStream(ms: MediaStream?) {}
                override fun onDataChannel(c: DataChannel?) {}
                override fun onRenegotiationNeeded() {}
                override fun onIceGatheringChange(s: PeerConnection.IceGatheringState?) {
                    if (s == PeerConnection.IceGatheringState.COMPLETE) main.post { offer(g) }
                }
                override fun onAddTrack(receiver: RtpReceiver?, streams: Array<out MediaStream>?) {
                    val tr = receiver?.track() as? AudioTrack ?: return
                    val slot = streams?.firstOrNull()?.id?.removePrefix("slot")?.toIntOrNull() ?: return
                    main.post { if (g == gen) { tracks[slot] = tr; volume(slot, tr) } }
                }
                override fun onConnectionChange(newState: PeerConnection.PeerConnectionState?) {
                    main.post {
                        if (g != gen) return@post
                        open = newState == PeerConnection.PeerConnectionState.CONNECTED
                        if (open) VLog.i("voice over WebRTC connected")
                        if (newState == PeerConnection.PeerConnectionState.FAILED) {
                            VLog.w("voice over WebRTC failed")
                            close()
                            if (++tries <= 3) { val again = gen; main.postDelayed({ if (again == gen) open() }, 3000L * tries) }
                        }
                    }
                }
            }) ?: return
            val init = DataChannel.Init().apply { ordered = false; maxRetransmits = 0 }
            // pictures: in order and nothing given up: a picture lost would freeze the viewers until
            // the next key frame. What the line cannot take is skipped before it is queued.
            val pictures = DataChannel.Init().apply { ordered = true }
            val v = p.createDataChannel("screen", pictures)
            v.registerObserver(object : DataChannel.Observer {
                override fun onBufferedAmountChange(previous: Long) {}
                override fun onMessage(buffer: DataChannel.Buffer?) {}
                // a key frame now, so a share already running moves over at once
                override fun onStateChange() { main.post { if (g == gen && videoOpen) VoiceScreenShare.requestKeyFrame() } }
            })
            synchronized(lock) { pc = p; dc = p.createDataChannel("voice", init); screen = v }
            repeat(SLOTS) {
                p.addTransceiver(MediaStreamTrack.MediaType.MEDIA_TYPE_AUDIO,
                    RtpTransceiver.RtpTransceiverInit(RtpTransceiver.RtpTransceiverDirection.RECV_ONLY))
            }
            p.createOffer(object : Sdp() {
                override fun onCreateSuccess(desc: SessionDescription?) {
                    main.post {
                        if (g != gen || desc == null) return@post
                        p.setLocalDescription(object : Sdp() {
                            // up to 1.2 s to collect addresses, like the web page
                            override fun onSetSuccess() { main.postDelayed({ offer(g) }, 1200) }
                        }, desc)
                    }
                }
            }, MediaConstraints())
            main.postDelayed(volumes, 200)
        } catch (t: Throwable) {
            VLog.w("voice webrtc: ${t.message}")
            close()
        }
    }

    private fun offer(g: Int) {
        if (g != gen || offered) return
        val sdp = pc?.localDescription?.description ?: return
        offered = true
        NativeVoice.send(jobj("t" to "vsfu", "sdp" to sdp))
    }

    /** `{t:"vsfu", k:"answer"|"slot"|"talk"}` from the server. */
    fun onMessage(m: JSONObject) {
        val p = pc ?: return
        when (m.s("k")) {
            "answer" -> p.setRemoteDescription(object : Sdp() {
                override fun onSetFailure(err: String?) { VLog.w("voice webrtc answer: $err"); stop() }
            }, SessionDescription(SessionDescription.Type.ANSWER, m.s("sdp")))
            "slot" -> { // may come before the track itself
                val i = m.optInt("i")
                who[i] = m.optLong("s")
                tracks[i]?.let { volume(i, it) }
            }
            "talk" -> NativeVoice.heard(m.optLong("s"))
        }
    }

    /** A microphone frame ([last][Opus]), numbered so that a lost one leaves its gap. */
    fun send(frame: ByteArray): Boolean = synchronized(lock) {
        val d = dc
        // only the microphone's frames (first byte 0 or 1): screen sound (0x11), webcam and screen
        // pictures (0x10) share the voice socket's sender and must stay on it
        if (!open || d == null || frame.size < 2 || (frame[0] != 0.toByte() && frame[0] != 1.toByte())) return false
        try {
            if (d.state() != DataChannel.State.OPEN) return false
            seq = (seq + 1) and 0xffff
            val b = ByteArray(frame.size + 2)
            b[0] = frame[0]; b[1] = (seq shr 8).toByte(); b[2] = seq.toByte()
            System.arraycopy(frame, 1, b, 3, frame.size - 1)
            d.send(DataChannel.Buffer(ByteBuffer.wrap(b), true))
        } catch (t: Throwable) { false }
    }

    /** Whether a shared screen's pictures can go this way now. */
    val videoOpen: Boolean get() = synchronized(lock) { open && screen?.state() == DataChannel.State.OPEN }
    fun videoQueued(): Long = synchronized(lock) { try { screen?.bufferedAmount() ?: 0L } catch (_: Throwable) { 0L } }

    /**
     * A picture ([0x10][flags][data], as for the voice socket), in pieces. False when it was not
     * sent; its number is used up all the same, so the server knows one is missing.
     */
    fun sendVideo(pkt: ByteArray): Boolean = synchronized(lock) {
        val d = screen
        if (!open || d == null || pkt.size < 3) return false
        try {
            if (d.state() != DataChannel.State.OPEN) return false
            frameNo = (frameNo + 1) and 0xffff
            val size = pkt.size - 1
            if (d.bufferedAmount() + size > SCREEN_BACKLOG) return false
            val count = (size + PIECE - 1) / PIECE
            for (i in 0 until count) {
                val from = 1 + i * PIECE
                val n = minOf(PIECE, pkt.size - from)
                val b = ByteBuffer.allocate(6 + n)
                b.putShort(frameNo.toShort()).putShort(i.toShort()).putShort(count.toShort()).put(pkt, from, n)
                b.flip()
                if (!d.send(DataChannel.Buffer(b, true))) return false
            }
            true
        } catch (t: Throwable) { false }
    }

    // each person's volume on their track, as the player does it for the other way
    private fun volume(slot: Int, track: AudioTrack) {
        val s = who[slot] ?: 0L
        var v = if (s == 0L || NativeVoice.deaf || s in NativeVoice.sessMuted) 0f else (NativeVoice.sessGain[s] ?: 1f) * VoiceCfg.outVol
        if (VoiceCfg.duck && NativeVoice.speaking) v *= 0.3f
        try { track.setVolume(v.coerceIn(0f, 10f).toDouble()) } catch (_: Throwable) {}
    }

    private val volumes = object : Runnable {
        override fun run() {
            tracks.forEach { (i, t) -> volume(i, t) }
            main.postDelayed(this, 200)
        }
    }

    private open class Sdp : SdpObserver {
        override fun onCreateSuccess(desc: SessionDescription?) {}
        override fun onSetSuccess() {}
        override fun onCreateFailure(err: String?) {}
        override fun onSetFailure(err: String?) {}
    }
}
