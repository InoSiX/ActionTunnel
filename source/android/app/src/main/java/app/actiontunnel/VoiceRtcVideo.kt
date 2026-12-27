package app.actiontunnel

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.setValue
import org.webrtc.DataChannel
import org.webrtc.IceCandidate
import org.webrtc.MediaConstraints
import org.webrtc.MediaStream
import org.webrtc.MediaStreamTrack
import org.webrtc.PeerConnection
import org.webrtc.RtpReceiver
import org.webrtc.RtpTransceiver
import org.webrtc.SdpObserver
import org.webrtc.SessionDescription
import org.webrtc.SurfaceViewRenderer
import org.webrtc.VideoTrack
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger

/**
 * Direct P2P WebRTC H.264 video receiver for Voice screen sharing on Android.
 *
 * Uses the exact same Mumble `vsig` / `vsig_bye` signaling protocol as the web client
 * (`voice-kit.js`), reusing the app's existing [RtcLib] PeerConnectionFactory and EglBase.
 * One PeerConnection per remote sharer session; falls back seamlessly to [ScreenViewer]
 * (WebSocket MediaCodec) if the sharer is sending H.265 or if ICE fails.
 */
object VoiceRtcVideo {
    private class Entry(val session: Long, val gen: Int) {
        var pc: PeerConnection? = null
        var videoTrack: VideoTrack? = null
        val renderers: MutableSet<SurfaceViewRenderer> = ConcurrentHashMap.newKeySet()
        val live = AtomicBoolean(false)
        val sentOffer = AtomicBoolean(false)
        @Volatile var width = 0
        @Volatile var height = 0
        @Volatile var closed = false
        @Volatile var direct = false // the server was told to stop sending this picture
    }

    private val entries = ConcurrentHashMap<Long, Entry>()
    private val genSeq = AtomicInteger(0)

    private val main = android.os.Handler(android.os.Looper.getMainLooper())
    private fun onUi(block: () -> Unit) { main.post(block) }
    /** Compose observable bumped whenever a session transitions live/off so UI swaps cleanly. */
    var rev by mutableIntStateOf(0)
        private set

    private val iceServers by lazy {
        listOf(
            PeerConnection.IceServer.builder(
                listOf("stun:stun.cloudflare.com:3478", "stun:stun.l.google.com:19302")
            ).createIceServer()
        )
    }

    fun isLive(session: Long): Boolean = entries[session]?.live?.get() == true

    fun videoSize(session: Long): Pair<Int, Int> {
        val e = entries[session] ?: return 0 to 0
        return e.width to e.height
    }

    /** Reconciles active WebRTC video receivers with the channel's active sharers. */
    fun sync(active: Map<Long, String>) {
        // Close sessions that are no longer active or changed away from H.264.
        entries.keys.toList().forEach { s ->
            val codec = active[s]
            if (codec == null || !codec.startsWith("avc", ignoreCase = true)) {
                close(s)
            }
        }
        // Open direct WebRTC receivers for H.264 sharers we aren't already connecting to.
        active.forEach { (s, codec) ->
            if (codec.startsWith("avc", ignoreCase = true) && !entries.containsKey(s)) {
                open(s)
            }
        }
    }

    /** The sharer changed what they share: the direct picture is made anew. */
    fun redo(session: Long) {
        if (entries.containsKey(session)) open(session)
    }

    fun open(session: Long) {
        close(session)
        val g = genSeq.incrementAndGet()
        val entry = Entry(session, g)
        entries[session] = entry
        try {
            val f = RtcLib.factory(AppState.ctx)
            val conf = PeerConnection.RTCConfiguration(iceServers).apply {
                sdpSemantics = PeerConnection.SdpSemantics.UNIFIED_PLAN
                continualGatheringPolicy = PeerConnection.ContinualGatheringPolicy.GATHER_ONCE
            }
            val pc = f.createPeerConnection(conf, object : PeerConnection.Observer {
                override fun onIceCandidate(c: IceCandidate?) {}
                override fun onIceCandidatesRemoved(c: Array<out IceCandidate>?) {}
                override fun onSignalingChange(s: PeerConnection.SignalingState?) {}
                override fun onIceConnectionReceivingChange(b: Boolean) {}
                override fun onAddStream(ms: MediaStream?) {}
                override fun onRemoveStream(ms: MediaStream?) {}
                override fun onDataChannel(dc: DataChannel?) {}
                override fun onRenegotiationNeeded() {}
                override fun onIceConnectionChange(s: PeerConnection.IceConnectionState?) {
                    if (entry.closed || entries[session] !== entry) return
                    // the picture comes directly: the voice server need not send it too
                    if (s == PeerConnection.IceConnectionState.CONNECTED || s == PeerConnection.IceConnectionState.COMPLETED) {
                        if (!entry.direct && NativeVoice.connected) {
                            entry.direct = true
                            NativeVoice.send(jobj("t" to "vdirect", "session" to session, "on" to true))
                        }
                    }
                    if (s == PeerConnection.IceConnectionState.FAILED || s == PeerConnection.IceConnectionState.CLOSED) {
                        close(session)
                    }
                }
                override fun onIceGatheringChange(s: PeerConnection.IceGatheringState?) {
                    if (s == PeerConnection.IceGatheringState.COMPLETE) {
                        sendLocalOffer(entry)
                    }
                }
                override fun onAddTrack(receiver: RtpReceiver?, streams: Array<out MediaStream>?) {
                    if (entry.closed || entries[session] !== entry) return
                    val tr = receiver?.track() as? VideoTrack ?: return
                    attachTrack(entry, tr)
                }
                override fun onTrack(transceiver: RtpTransceiver?) {
                    if (entry.closed || entries[session] !== entry) return
                    val tr = transceiver?.receiver?.track() as? VideoTrack ?: return
                    attachTrack(entry, tr)
                }
                override fun onConnectionChange(newState: PeerConnection.PeerConnectionState?) {
                    if (entry.closed || entries[session] !== entry) return
                    if (newState == PeerConnection.PeerConnectionState.FAILED || newState == PeerConnection.PeerConnectionState.CLOSED) {
                        close(session)
                    }
                }
            })
            if (pc == null) {
                entries.remove(session, entry)
                return
            }
            entry.pc = pc
            pc.addTransceiver(
                MediaStreamTrack.MediaType.MEDIA_TYPE_VIDEO,
                RtpTransceiver.RtpTransceiverInit(RtpTransceiver.RtpTransceiverDirection.RECV_ONLY)
            )
            pc.addTransceiver(
                MediaStreamTrack.MediaType.MEDIA_TYPE_AUDIO,
                RtpTransceiver.RtpTransceiverInit(RtpTransceiver.RtpTransceiverDirection.RECV_ONLY)
            )
            pc.createOffer(object : SimpleSdpObserver() {
                override fun onCreateSuccess(desc: SessionDescription?) {
                    if (desc == null || entry.closed || entries[session] !== entry) return
                    pc.setLocalDescription(object : SimpleSdpObserver() {
                        override fun onSetSuccess() {
                            if (entry.closed || entries[session] !== entry) return
                            // Give ICE gathering up to 1.2 s to collect host/srflx candidates,
                            // matching the web client's voice-kit.js timeout.
                            main.postDelayed({ sendLocalOffer(entry) }, 1200)
                        }
                        override fun onSetFailure(err: String?) {
                            VLog.w("voice webrtc setLocalDescription failed: $err")
                            close(session)
                        }
                    }, desc)
                }
                override fun onCreateFailure(err: String?) {
                    VLog.w("voice webrtc createOffer failed: $err")
                    close(session)
                }
            }, MediaConstraints())
        } catch (t: Throwable) {
            VLog.w("voice webrtc open failed for $session: ${t.message}")
            close(session)
        }
    }

    private fun sendLocalOffer(entry: Entry) {
        if (entry.closed || entries[entry.session] !== entry) return
        if (!entry.sentOffer.compareAndSet(false, true)) return
        val sdp = entry.pc?.localDescription?.description ?: return
        NativeVoice.send(jobj("t" to "vsig", "session" to entry.session, "sdp" to sdp))
    }

    private fun attachTrack(entry: Entry, track: VideoTrack) {
        if (entry.videoTrack === track) return
        entry.videoTrack?.let { old -> entry.renderers.forEach { r -> try { old.removeSink(r) } catch (_: Throwable) {} } }
        entry.videoTrack = track
        track.setEnabled(true)
        entry.renderers.forEach { r -> try { track.addSink(r) } catch (_: Throwable) {} }
        if (entry.live.compareAndSet(false, true)) {
            onUi { rev++ }
        }
    }

    /** Handles `{t: "vsig", session, sdp}` SDP answer from the sharer's PC. */
    fun onAnswer(session: Long, sdp: String) {
        if (sdp.isEmpty()) return
        val entry = entries[session] ?: return
        if (entry.closed) return
        val pc = entry.pc ?: return
        pc.setRemoteDescription(object : SimpleSdpObserver() {
            override fun onSetFailure(err: String?) {
                VLog.w("voice webrtc setRemoteDescription failed for $session: $err")
                close(session)
            }
        }, SessionDescription(SessionDescription.Type.ANSWER, sdp))
    }

    fun attachRenderer(session: Long, renderer: SurfaceViewRenderer) {
        val entry = entries[session] ?: return
        if (entry.closed) return
        entry.renderers.add(renderer)
        entry.videoTrack?.let { tr -> try { tr.addSink(renderer) } catch (_: Throwable) {} }
    }

    fun detachRenderer(session: Long, renderer: SurfaceViewRenderer) {
        val entry = entries[session] ?: return
        entry.renderers.remove(renderer)
        entry.videoTrack?.let { tr -> try { tr.removeSink(renderer) } catch (_: Throwable) {} }
    }

    fun close(session: Long) {
        val entry = entries.remove(session) ?: return
        if (entry.closed) return
        entry.closed = true
        val wasLive = entry.live.getAndSet(false)
        entry.videoTrack?.let { tr ->
            entry.renderers.forEach { r -> try { tr.removeSink(r) } catch (_: Throwable) {} }
        }
        entry.renderers.clear()
        entry.videoTrack = null
        try { entry.pc?.close() } catch (_: Throwable) {}
        try { entry.pc?.dispose() } catch (_: Throwable) {}
        entry.pc = null
        if (NativeVoice.connected) {
            if (entry.direct) NativeVoice.send(jobj("t" to "vdirect", "session" to session, "on" to false))
            if (wasLive) NativeVoice.send(jobj("t" to "vkey", "session" to session)) // the server picture starts at a full frame
            NativeVoice.send(jobj("t" to "vsig_bye", "session" to session))
        }
        if (wasLive) onUi { rev++ }
    }

    fun closeAll() {
        entries.keys.toList().forEach { close(it) }
    }

    private open class SimpleSdpObserver : SdpObserver {
        override fun onCreateSuccess(desc: SessionDescription?) {}
        override fun onSetSuccess() {}
        override fun onCreateFailure(err: String?) {}
        override fun onSetFailure(err: String?) {}
    }
}
