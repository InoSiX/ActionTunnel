package app.actiontunnel

import kotlin.math.roundToInt
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicInteger
import android.annotation.SuppressLint
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioManager
import android.media.AudioRecord
import android.media.AudioTrack
import android.media.MediaCodec
import android.media.MediaCodecList
import android.media.MediaFormat
import android.media.MediaRecorder
import android.media.ToneGenerator
import android.media.audiofx.AcousticEchoCanceler
import android.media.audiofx.AudioEffect
import android.media.audiofx.AutomaticGainControl
import android.media.audiofx.NoiseSuppressor
import android.net.wifi.WifiManager
import android.os.Handler
import android.os.HandlerThread
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager
import android.speech.tts.TextToSpeech
import android.view.Surface
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Mic
import androidx.compose.material.icons.outlined.MicOff
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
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

/** A line of the voice chat: a message, or something that happened (a "system" line). */
data class VoiceMsg(
    val from: String, val text: String, val sys: Boolean = false,
    val private: Boolean = false, val to: String = "", val mine: Boolean = false,
    val at: Long = System.currentTimeMillis(),
    val id: Long = 0, // the server's number for the line (an administrator deletes by it)
    val ref: Long = 0, // our own number for a line we sent, until the server says its id
)

/** Where the next chat message goes: a channel, or one person (a private message). */
data class VoiceTarget(val chan: Long = -1, val session: Long = 0, val name: String = "")

// what a Mumble server lets us do in a channel (PermissionQuery bits)
const val VP_WRITE = 0x1L
const val VP_MUTE_DEAFEN = 0x10L
const val VP_MOVE = 0x20L
const val VP_MAKE_CHANNEL = 0x40L
const val VP_TEXT = 0x200L
const val VP_MAKE_TEMP = 0x400L
const val VP_KICK = 0x10000L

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
    private val errState = mutableStateOf("")
    var err: String
        get() = errState.value
        set(v) { if (v.isNotEmpty() && v != errState.value) Diag.log("voice", v); errState.value = v }
    /** Why voice last dropped, with the time: stays on screen after reconnecting (0.8.7). */
    var lastDrop by mutableStateOf("")
    fun dropped(why: String) { lastDrop = java.text.DateFormat.getTimeInstance(java.text.DateFormat.MEDIUM).format(java.util.Date()) + ": " + why }
    var me by mutableStateOf(0L)
    val users = mutableStateMapOf<Long, JSONObject>()
    val chans = mutableStateMapOf<Long, JSONObject>()
    val log = mutableStateListOf<VoiceMsg>()
    var unread by mutableIntStateOf(0)
    val talking = mutableStateMapOf<Long, Long>() // session → until (ms)
    /** What the server lets us do, per channel; rootPerms until a channel was asked about. */
    val perms = mutableStateMapOf<Long, Long>()
    var rootPerms by mutableLongStateOf(0L)
    var muted by mutableStateOf(false)
    var deaf by mutableStateOf(false)
    /** Voice activity or continuous: the microphone is open without holding the button. */
    val open get() = VoiceCfg.mode != VoiceCfg.PTT
    var held by mutableStateOf(false)   // the talk button is down (or toggled on)
    var speaking by mutableStateOf(false) // the microphone is sending right now
    /** The microphone's loudness (dB, -90…0) while it runs: the sensitivity meter. */
    var level by mutableFloatStateOf(-90f)
    var tick by mutableIntStateOf(0)
    var target by mutableStateOf(VoiceTarget())
    val hiddenShares = mutableStateMapOf<Long, Boolean>()
    private var videoWanted = false
    private val watchedCodecs = HashMap<Long, String>()

    /** The channel to stay in (a watch room's voice), or "" for wherever the person goes. */
    var wantChan = ""
    /** Who asked for voice: "screen" (the Voice screen) or "room:<id>" (a watch room). */
    var owner by mutableStateOf("")

    private val main = Handler(Looper.getMainLooper())
    private var ws: WebSocket? = null
    private var gen = 0
    @Volatile internal var stay = false
    private var lastTry = 0L
    private var healAt = 0L
    private var pingAt = 0L
    // Auto-disconnect after 20 minutes with no sound from parties (unless watching a video in Watch Together).
    const val IDLE_TIMEOUT_MS = 20L * 60_000L
    @Volatile var lastSoundAt = 0L
    fun markSound() { lastSoundAt = System.currentTimeMillis() }
    /** The server says nobody is watching what this phone shares (it only says when that changes). */
    @Volatile var shareUnwatched = false
    // 0.9.5: latency, phone to the device it is connected to (timed here) and that device to the
    // voice server (it tells us); everyone's shows next to their name
    var rtt by mutableStateOf(0L)
    var srv by mutableStateOf(0L)
    val myLat get() = if (rtt > 0 || srv > 0) rtt + srv else 0L
    fun sendPtt() = send(jobj("t" to "ptt", "on" to (VoiceCfg.mode == VoiceCfg.PTT)))
    private var loopOn = false

    // read by the player's thread: each person's volume (1 = as sent) and who is muted here
    internal val sessGain = ConcurrentHashMap<Long, Float>()
    internal val sessMuted = ConcurrentHashMap.newKeySet<Long>()
    /** Volume of the sound of a person's shared screen, apart from their voice. */
    internal val sessShareGain = ConcurrentHashMap<Long, Float>()

    private fun ui(f: () -> Unit) { if (Looper.myLooper() == Looper.getMainLooper()) f() else main.post(f) }

    val connected get() = status == "on" && me != 0L
    fun myChannel(): Long = users[me]?.optLong("channel", 0) ?: 0
    fun chanName(id: Long) = chans[id]?.optString("name", "") ?: ""
    fun userName(s: Long) = users[s]?.s("name") ?: ""
    fun can(chan: Long, bit: Long) = ((perms[chan] ?: rootPerms) and bit) != 0L

    /** Connects to the cluster's voice server (when not already), and with chan set, into that channel. */
    fun start(who: String, chan: String = "") {
        owner = who; wantChan = chan; stay = true; err = ""; Mic.broken = false
        if (chan.isNotEmpty()) backTo = null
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
        stay = false; wantChan = ""; owner = ""; backTo = null
        send(jobj("t" to "bye"))
        val w = ws; ws = null; gen++
        try { w?.close(1000, "bye") } catch (_: Exception) {}
        Mic.stop(); Speaker.stop(); VoiceSfu.stop(); VoiceRtcVideo.closeAll(); ScreenViewer.stopAll(); VoiceScreenShare.stop(); VoiceCamera.stop()
        videoWanted = false; watchedCodecs.clear()
        ui { status = "off"; me = 0; users.clear(); chans.clear(); talking.clear(); perms.clear(); hiddenShares.clear(); held = false; speaking = false; target = VoiceTarget() }
        VoiceService.stop(AppState.ctx)
    }

    private suspend fun connect() {
        val c = AppState.conn ?: run { ui { err = "Not connected to a cluster" }; return }
        val g = ++gen
        lastTry = System.currentTimeMillis()
        ui { status = "connecting"; me = 0; users.clear(); chans.clear(); perms.clear() }
        try { ws?.cancel() } catch (_: Exception) {}
        ws = try { c.openWs("/api/mumble", Listener(g), ping = false) } catch (e: Exception) {
            ui { status = "off"; err = e.message ?: "Could not connect" }; null
        }
    }

    fun send(o: JSONObject) { try { ws?.send(o.toString()) } catch (_: Exception) {} }
    /** Bytes waiting to leave on the voice socket: a slow upload. */
    fun queued(): Long = ws?.queueSize() ?: 0L
    fun sendVoice(b: ByteArray) { if (VoiceSfu.send(b)) return; try { ws?.send(b.toByteString()) } catch (_: Exception) {} }

    private class Listener(val g: Int) : WebSocketListener() {
        override fun onOpen(webSocket: WebSocket, response: Response) {
            if (g != gen) return
            VLog.i("socket open")
            webSocket.send(jobj("t" to "connect", "server" to "", "user" to "", "password" to "", "device" to "").toString())
        }
        override fun onMessage(webSocket: WebSocket, text: String) {
            if (g != gen) return
            val m = try { JSONObject(text) } catch (_: Exception) { return }
            ui { if (g == gen) onJson(m) }
        }
        override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
            if (g != gen) return
            val b = bytes.toByteArray()
            if (b.size > 9 && b[0] == (-1).toByte() && b[1] == (-1).toByte() && b[2] == (-1).toByte() && b[3] == (-1).toByte()) {
                val sess = ByteBuffer.wrap(b, 4, 4).order(ByteOrder.BIG_ENDIAN).int.toLong() and 0xffffffffL
                if (VoiceRtcVideo.isLive(sess)) return
                val key = (b[8].toInt() and 1) != 0
                ScreenViewer.frame(sess, key, b, 9, b.size - 9, (b[8].toInt() and 2) != 0)
                return
            }
            // 1.0: a shared screen's sound: [FF FF FF FE][session 4][Opus]; played like a voice of
            // its own (bit 40 set), at that person's volume
            if (b.size > 8 && b[0] == (-1).toByte() && b[1] == (-1).toByte() && b[2] == (-1).toByte() && b[3] == (-2).toByte()) {
                markSound()
                val sess = ByteBuffer.wrap(b, 4, 4).order(ByteOrder.BIG_ENDIAN).int.toLong() and 0xffffffffL
                if (!deaf && sess !in sessMuted && hiddenShares[sess] != true && sess !in shareSoundOff) Speaker.frame(sess or SHARE_SOUND, b, 8, b.size - 8)
                return
            }
            if (b.size < 6) return
            markSound()
            if (deaf) return
            val s = ByteBuffer.wrap(b, 0, 4).order(ByteOrder.BIG_ENDIAN).int.toLong() and 0xffffffffL
            if (s !in sessMuted) Speaker.frame(s, b, 5, b.size - 5)
            lightUp(s)
        }
        override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
            if (g != gen) return
            VLog.w("socket failed at ${webSocket.request().url.host}:${webSocket.request().url.port}: ${response?.code ?: ""} $t")
            // the device reached after a network change may not know this sign-in: renew it, as
            // other requests do, instead of trying the same one again (at most every 10 s)
            if (response?.code == 401 && stay && System.currentTimeMillis() - renewedAt > 10_000) {
                renewedAt = System.currentTimeMillis()
                AppState.scope.launch { if (AppState.conn?.signInAgain() == true) lastTry = 0 }
            }
            // a lost network (not a goodbye from the server) keeps the screen share for the reconnect
            if (stay && connected && backTo == null) {
                backTo = myChannel() to chanName(myChannel())
                backUntil = System.currentTimeMillis() + 90_000; backTries = 0; backAt = 0L
            }
            if (stay && backTo != null) VoiceScreenShare.hold()
            if (!stay || !VoiceScreenShare.held) VoiceScreenShare.stop()
            VoiceSfu.stop(); VoiceRtcVideo.closeAll(); ScreenViewer.stopAll(); VoiceCamera.stop(); videoWanted = false; watchedCodecs.clear()
            ui { if (g == gen) { dropped("connection lost (${t.javaClass.simpleName}: ${t.message ?: "network"})"); if (stay) err = "Voice lost its connection: ${t.message ?: "network"}. Reconnecting…"; status = "off"; me = 0; speaking = false } }
            Mic.stop()
        }
        override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
            if (g != gen) return
            VLog.i("socket closed: $code $reason")
            VoiceSfu.stop(); VoiceRtcVideo.closeAll(); ScreenViewer.stopAll(); VoiceScreenShare.stop(); VoiceCamera.stop(); videoWanted = false; watchedCodecs.clear()
            ui { if (g == gen) { dropped("connection closed ($code ${reason.ifEmpty { "no reason" }})"); status = "off"; me = 0; speaking = false } }
            Mic.stop()
        }
    }
    private val talkUntil = ConcurrentHashMap<Long, Long>()
    /** Someone is being heard: their talk light, for a moment. */
    private fun lightUp(s: Long) {
        val until = System.currentTimeMillis() + 350
        if ((talking[s] ?: 0L) < System.currentTimeMillis()) ui { talking[s] = until } else talkUntil[s] = until
    }
    /** The same for a voice that arrives as a WebRTC track ([VoiceSfu]). */
    internal fun heard(s: Long) { markSound(); if (!deaf) lightUp(s) }

    private fun onJson(m: JSONObject) {
        when (m.s("t")) {
            "ready" -> {
                me = m.optLong("me"); status = "on"; err = ""
                markSound()
                VLog.i("voice ready (session $me)")
                Speaker.start() // plays silence until someone talks: keeps call audio steady
                rootPerms = m.optLong("perms", VP_TEXT or VP_MAKE_TEMP)
                sendPtt(); pingAt = 0L
                VoiceSfu.start()
                if (wantChan.isNotEmpty()) send(jobj("t" to "mkchan", "name" to wantChan))
                if (muted || deaf) send(jobj("t" to if (deaf) "deaf" else "mute", "on" to true))
                Mic.update(); VoiceService.refresh()
                syncVideo()
            }
            "state" -> {
                m.a("users").objs().forEach { users[it.optLong("session")] = it }
                m.a("channels").objs().forEach { chans[it.optLong("id")] = it }
                people(); syncVideo(); VoiceService.refresh()
            }
            "user" -> {
                val s = m.optLong("session"); val old = users[s]
                val name = m.s("name").ifEmpty { old?.s("name") ?: "" }
                if (me != 0L && old == null) note("$name connected")
                else if (old != null && me != 0L && s != me && old.optLong("channel") != m.optLong("channel", old.optLong("channel"))) {
                    if (m.optLong("channel") == myChannel()) { note("$name joined the channel"); Sounds.join() }
                    else if (old.optLong("channel") == myChannel()) { note("$name left the channel"); Sounds.leave() }
                }
                if (s == me && old != null && m.has("channel") && old.optLong("channel") != m.optLong("channel")) {
                    note("You are in ${chanName(m.optLong("channel")).ifEmpty { "Root" }}")
                    if (target.session == 0L) target = VoiceTarget()
                    VoiceService.refresh()
                }
                val n = JSONObject(old?.toString() ?: "{}"); m.keys().forEach { if (it != "t") n.put(it, m.get(it)) }
                users[s] = n
                people(); syncVideo(); VoiceService.refresh()
            }
            "vcodec" -> { shareUnwatched = m.optBoolean("idle"); VoiceScreenShare.useHevc(m.optBoolean("hevc"), m.optBoolean("mixed")) }
            "vstats" -> m.optJSONObject("s")?.let { ScreenViewer.senderStats(m.optLong("session"), it) }
            "userGone" -> {
                val s = m.optLong("session")
                val removed = m.s("by").isNotEmpty() || m.s("reason").isNotEmpty()
                val how = (if (m.s("by").isNotEmpty()) " by ${m.s("by")}" else "") + (if (m.s("reason").isNotEmpty()) ": ${m.s("reason")}" else "")
                if (s == me && removed) {
                    // removed from voice by a moderator: say why, and do not reconnect
                    val why = "You were removed from voice$how"
                    stop(); err = why; note(why); popUp(why)
                    KickNotice.show("You were removed from voice", listOfNotNull(m.s("by").takeIf { it.isNotEmpty() }?.let { "By $it" }, m.s("reason").takeIf { it.isNotEmpty() }?.let { "Reason: $it" }).joinToString("\n")); return
                }
                users[s]?.let {
                    val line = "${it.s("name")} " + if (removed) "was removed from voice$how" else "left"
                    note(line)
                    // a removal is shown to everyone, also away from the Chat tab
                    if (removed) { unread++; popUp(line) }
                    if (it.optLong("channel") == myChannel()) Sounds.leave()
                }
                users.remove(s); talking.remove(s); hiddenShares.remove(s)
                if (target.session == s) target = VoiceTarget()
                people(); syncVideo(); VoiceService.refresh()
            }
            "channel" -> { val id = m.optLong("id"); val n = JSONObject(chans[id]?.toString() ?: "{}"); m.keys().forEach { if (it != "t") n.put(it, m.get(it)) }; chans[id] = n }
            "channelGone" -> { val id = m.optLong("id"); chans.remove(id); perms.remove(id); if (target.chan == id) target = VoiceTarget() }
            "perm" -> { if (m.b("flush")) perms.clear(); perms[m.optLong("channel")] = m.optLong("perms") }
            "text" -> if (m.s("text").isNotBlank()) {
                val from = if (m.b("welcome")) "" else m.s("from")
                if (from.isNotEmpty() && VoicePeople.ignored(from)) return
                val msg = VoiceMsg(from, plain(m.s("text")), sys = m.b("welcome"), private = m.b("private"), id = m.optLong("id"))
                log.add(msg); trim()
                if (!m.b("welcome")) { unread++; VoiceNotify.message(msg) }
            }
            "textid" -> {
                val i = log.indexOfFirst { it.ref == m.optLong("ref") && it.mine && it.id == 0L }
                if (i >= 0) log[i] = log[i].copy(id = m.optLong("id"))
            }
            "textdel" -> log.removeAll { it.id == m.optLong("id") }
            "notice" -> note(m.s("text"))
            "pong" -> { val d = System.currentTimeMillis() - m.optDouble("ts", 0.0).toLong(); if (d in 0..59_999) rtt = if (rtt == 0L) d else (rtt * 3 + d * 2) / 5 }
            "lat" -> srv = m.optLong("server")
            "vkey" -> { VoiceScreenShare.requestKeyFrame(); VoiceCamera.requestKeyFrame() }
            "vsfu" -> VoiceSfu.onMessage(m)
            "vsig" -> VoiceRtcVideo.onAnswer(m.optLong("session"), m.s("sdp"))
            "vsig_end" -> { val s = m.optLong("session"); VoiceRtcVideo.redo(s); requestKeyFrame(s) }
            "error" -> { VoiceSfu.stop(); VLog.w("server error: ${m.s("text")}"); dropped(m.s("text")); err = m.s("text"); me = 0; status = "off" }
            "closed" -> { VoiceSfu.stop(); VLog.w("voice server closed: ${m.s("text")}"); dropped(m.s("text")); if (stay && me != 0L) err = m.s("text"); me = 0; status = "off"; Mic.stop(); VoiceScreenShare.stop(); VoiceCamera.stop() }
        }
        tick++
    }

    /** Each person's saved volume and mute, by session, for the player. */
    fun people() {
        sessGain.clear(); sessMuted.clear(); sessShareGain.clear()
        users.forEach { (s, u) ->
            val p = VoicePeople.get(u.s("name"))
            if (p.vol != 1f) sessGain[s] = p.vol
            if (p.screenVol != 1f) sessShareGain[s] = p.screenVol
            if (p.mute) sessMuted.add(s)
        }
    }

    /** Syncs screen-share video subscription with who is sharing in the current channel. */
    fun syncVideo() {
        val ch = myChannel()
        val active = if (!connected) emptyMap() else users.values
            .filter { val s = it.optLong("session"); s != me && it.optLong("channel") == ch && it.s("share").isNotEmpty() && hiddenShares[s] != true }
            .associate { it.optLong("session") to it.s("share") }
        ScreenViewer.sync(active)
        VoiceRtcVideo.sync(active)
        val want = active.isNotEmpty()
        if (want != videoWanted) {
            videoWanted = want
            send(jobj("t" to "video", "on" to want, "audio" to true, "hevc" to ScreenViewer.canHevc))
        }
        watchedCodecs.keys.filter { it !in active }.forEach { watchedCodecs.remove(it) }
        active.forEach { (s, codec) ->
            if (watchedCodecs[s] != codec) {
                watchedCodecs[s] = codec
                requestKeyFrame(s)
            }
        }
    }

    /** 1.0: people whose screen sound is turned off here. */
    val shareSoundOff: MutableSet<Long> = ConcurrentHashMap.newKeySet<Long>()
    fun setShareSound(session: Long, on: Boolean) { if (on) shareSoundOff.remove(session) else shareSoundOff.add(session); tick++ }

    fun isShareHidden(session: Long) = hiddenShares[session] == true
    fun setShareHidden(session: Long, hide: Boolean) {
        if (hide) hiddenShares[session] = true else hiddenShares.remove(session)
        syncVideo()
        tick++
    }
    fun requestKeyFrame(session: Long) {
        if (connected) send(jobj("t" to "vkey", "session" to session))
    }

    /** Over whatever is open, also the watch room's own window. */
    private fun popUp(t: String) = android.widget.Toast.makeText(AppState.ctx, t, android.widget.Toast.LENGTH_LONG).show()
    private fun note(t: String) { log.add(VoiceMsg("", t, sys = true)); trim() }
    private fun trim() { while (log.size > 300) log.removeAt(0) }
    /** Mumble text is HTML: shown as plain text. */
    private fun plain(h: String) = androidx.core.text.HtmlCompat.fromHtml(h, androidx.core.text.HtmlCompat.FROM_HTML_MODE_COMPACT).toString().trim()

    // the channel to go back to after the connection broke: a new one starts in the root channel
    @Volatile private var backTo: Pair<Long, String>? = null
    private var backUntil = 0L
    private var backTries = 0
    private var backAt = 0L
    private var renewedAt = 0L

    /** After a dropped connection: back to that channel, and a held screen share goes on there. */
    private fun goBack(now: Long) {
        val (id, name) = backTo ?: return
        if (now > backUntil) { giveUpBack(); return }
        if (!connected || users[me] == null || chans.isEmpty()) return
        when {
            chanName(myChannel()) == name && (myChannel() == id || name == wantChan) -> { backTo = null; VoiceScreenShare.resume() }
            name == wantChan -> {} // the watch room's channel: joined below, by name
            chanName(id) != name || backTries >= 3 -> giveUpBack() // gone, or not let in
            now - backAt > 2_000 -> { backAt = now; backTries++; send(jobj("t" to "join", "channel" to id)) }
        }
    }

    private fun giveUpBack() {
        backTo = null
        if (VoiceScreenShare.held) VoiceScreenShare.stop()
    }

    /** Keeps voice connected while wanted, and in the watch room's channel (like the PC's). */
    private suspend fun heal() {
        while (true) {
            delay(1000)
            val now = System.currentTimeMillis()
            talkUntil.forEach { (s, u) -> talking[s] = u }; talkUntil.clear()
            // keeps routers from closing a quiet line; 0.9.5: and times the trip (latency)
            if (connected && now - pingAt > 5_000) { pingAt = now; send(jobj("t" to "ping", "ts" to now.toDouble(), "rtt" to rtt, "via" to if (VoiceSfu.isOpen) "webrtc" else "tcp")); VoiceSfu.retry(now) }
            talking.keys.filter { (talking[it] ?: 0L) < now }.forEach { talking.remove(it) }
            if (!stay) continue
            goBack(now)
            if (connected) {
                // a share someone is watching is use of the channel too, however quiet it is
                if (Rooms.isVideoPlaying() || (VoiceScreenShare.active || VoiceCamera.active) && !shareUnwatched) {
                    markSound()
                } else if (lastSoundAt > 0L && now - lastSoundAt >= IDLE_TIMEOUT_MS) {
                    val msg = "Disconnected from voice after inactivity (no sound)"
                    VLog.i("idle timeout reached, disconnecting")
                    ui {
                        dropped("auto-disconnected: idle")
                        stop()
                        err = msg
                        note(msg)
                        AppState.toast(msg)
                    }
                    VoiceNotify.idleDisconnected()
                    continue
                }
            }
            if (status == "off" && now - lastTry > 10_000) { VLog.i("reconnecting"); connect() }
            else if (connected && wantChan.isNotEmpty() && chanName(myChannel()) != wantChan && now - healAt > 4000) {
                healAt = now; send(jobj("t" to "mkchan", "name" to wantChan))
            }
        }
    }

    // ---- what the person does ----
    fun join(chan: Long) {
        if (backTo != null) giveUpBack() // a channel picked by hand: not dragged back, nor shared there
        send(jobj("t" to "join", "channel" to chan))
    }
    /** The master or an account that manages users may delete anyone's message. */
    val moderator get() = rootPerms and VP_MOVE != 0L
    fun deleteText(id: Long) = send(jobj("t" to "textdel", "id" to id))
    private var textRef = 0L
    /** Sends to the chat target: the current channel, another channel, or one person. */
    fun say(t: String) {
        val esc = t.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;").replace("\n", "<br>")
        val tg = target
        val myName = users[me]?.s("name") ?: "me"
        if (tg.session != 0L) {
            send(jobj("t" to "text", "text" to esc, "session" to tg.session, "ref" to ++textRef))
            log.add(VoiceMsg(myName, t, private = true, to = tg.name, mine = true, ref = textRef))
        } else {
            val ch = if (tg.chan >= 0) tg.chan else myChannel()
            send(jobj("t" to "text", "text" to esc, "channel" to ch, "ref" to ++textRef))
            log.add(VoiceMsg(myName, t, to = if (ch != myChannel()) chanName(ch).ifEmpty { "Root" } else "", mine = true, ref = textRef))
        }
        trim()
    }
    fun toggleMute() { muted = !muted; if (!muted && deaf) { deaf = false; send(jobj("t" to "deaf", "on" to false)) }; send(jobj("t" to "mute", "on" to muted)); Mic.update(); VoiceService.refresh() }
    fun toggleDeaf() { deaf = !deaf; muted = deaf || muted; send(jobj("t" to "deaf", "on" to deaf)); if (deaf) Speaker.flush(); Mic.update(); VoiceService.refresh() }
    fun useOpenMic(on: Boolean) { VoiceCfg.changeMode(if (on) VoiceCfg.VAD else VoiceCfg.PTT) }
    /** The talk button (or the volume key): held down, or with "tap to toggle", each press switches. */
    fun talk(down: Boolean) {
        val was = held
        held = if (VoiceCfg.toggle) { if (down) !held else held } else down
        if (held != was && VoiceCfg.beep && !open) Sounds.talk(held)
        Mic.update()
    }
    fun makeChannel(name: String, parent: Long) = send(jobj("t" to "mkchan", "name" to name.trim().take(64), "parent" to parent))
    fun removeChannel(id: Long) = send(jobj("t" to "rmchan", "channel" to id))
    fun askPerms(chan: Long) = send(jobj("t" to "perm", "channel" to chan))
    fun move(session: Long, chan: Long) = send(jobj("t" to "move", "session" to session, "channel" to chan))
    fun serverMute(session: Long, on: Boolean) = send(jobj("t" to "smute", "session" to session, "on" to on))
    fun serverDeaf(session: Long, on: Boolean) = send(jobj("t" to "sdeaf", "session" to session, "on" to on))
    fun kick(session: Long, reason: String) = send(jobj("t" to "kick", "session" to session, "text" to reason.trim()))
}

/** Short sounds: the talk beep and people coming and going (each can be turned off). */
object Sounds {
    private var tg: ToneGenerator? = null
    private var stream = -1
    private fun play(tone: Int, ms: Int) {
        val st = if (VoiceCfg.callStream) AudioManager.STREAM_VOICE_CALL else AudioManager.STREAM_MUSIC
        try {
            if (tg == null || st != stream) { tg?.release(); tg = ToneGenerator(st, 55); stream = st }
            tg?.startTone(tone, ms)
        } catch (_: Exception) { tg = null }
    }
    fun talk(on: Boolean) = play(if (on) ToneGenerator.TONE_PROP_BEEP else ToneGenerator.TONE_PROP_BEEP2, 80)
    fun join() { if (VoiceCfg.joinSounds) play(ToneGenerator.TONE_PROP_PROMPT, 120) }
    fun leave() { if (VoiceCfg.joinSounds) play(ToneGenerator.TONE_PROP_NACK, 120) }
}

/** Chat messages while the Voice screen is not in front: a notification, and read aloud if chosen. */
object VoiceNotify {
    private var tts: TextToSpeech? = null
    private var ttsOk = false
    private var made = false
    private var n = 0

    fun message(m: VoiceMsg) {
        val ctx = AppState.ctx
        val name = m.from.substringBefore("@")
        if (VoiceCfg.readAloud) speak("${name} ${if (m.private) "privately " else ""}says: ${m.text}")
        val onScreen = AppState.foreground && AppState.sub == "voice"
        if (!VoiceCfg.notifyText || onScreen) return
        try {
            val nm = ctx.getSystemService(NotificationManager::class.java)
            if (!made) { nm.createNotificationChannel(NotificationChannel("voicechat", "Voice chat messages", NotificationManager.IMPORTANCE_DEFAULT)); made = true }
            val open = PendingIntent.getActivity(ctx, 52, Intent(ctx, MainActivity::class.java).putExtra("open", "voice").addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
            nm.notify(51, NotificationCompat.Builder(ctx, "voicechat").setSmallIcon(R.drawable.ic_stat).setAutoCancel(true)
                .setContentTitle(if (m.private) "$name (private)" else "$name · voice chat")
                .setContentText(m.text).setStyle(NotificationCompat.BigTextStyle().bigText(m.text))
                .setNumber(++n).setContentIntent(open).build())
        } catch (_: Exception) {}
    }

    fun clear() { n = 0; try { AppState.ctx.getSystemService(NotificationManager::class.java).cancel(51) } catch (_: Exception) {} }

    fun idleDisconnected() {
        if (AppState.foreground) return
        try {
            val ctx = AppState.ctx
            val nm = ctx.getSystemService(NotificationManager::class.java)
            nm.createNotificationChannel(NotificationChannel("voice", "Voice channel", NotificationManager.IMPORTANCE_LOW))
            val open = PendingIntent.getActivity(ctx, 55, Intent(ctx, MainActivity::class.java).putExtra("open", "voice").addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
            nm.notify(56, NotificationCompat.Builder(ctx, "voice").setSmallIcon(R.drawable.ic_stat).setAutoCancel(true)
                .setContentTitle("Disconnected from voice")
                .setContentText("No sound was detected in the voice channel.")
                .setContentIntent(open).build())
        } catch (_: Exception) {}
    }

    private fun speak(t: String) {
        val e = tts
        if (e == null) {
            tts = TextToSpeech(AppState.ctx) { st -> ttsOk = st == TextToSpeech.SUCCESS; if (ttsOk) tts?.speak(t, TextToSpeech.QUEUE_ADD, null, "vc") }
        } else if (ttsOk) e.speak(t.take(400), TextToSpeech.QUEUE_ADD, null, "vc${System.nanoTime()}")
    }
}

/**
 * Incoming voice: an Opus decoder for each person talking, and ONE player for the whole time in
 * voice that mixes everyone and plays silence in between. 0.8.7: before, each person had their
 * own player that went idle when they stopped; with nothing playing, Android takes call mode
 * back after a few seconds, and the next words started with a gap and a route change (heard
 * as voice dropping out).
 */
/** 1.0: Speaker's key for a person's screen sound (their session with bit 40 set). */
const val SHARE_SOUND = 1L shl 40

internal object Speaker {
    private const val FRAME = 960 // 20 ms at 48 kHz
    private class Voice(val dec: MediaCodec) {
        var last = 0L; var pts = 0L
        val q = java.util.ArrayDeque<ShortArray>()
        var primed = false // has a small cushion of frames before it starts to play
        var emptyTicks = 0
    }
    private val voices = HashMap<Long, Voice>()
    private val lock = Object()
    private val th = HandlerThread("voice-decode").apply { start() }
    private val h = Handler(th.looper)
    @Volatile private var mixRun = false
    @Volatile private var stopped = true
    @Volatile private var mixGen = 0
    private var mixer: Thread? = null

    fun frame(s: Long, b: ByteArray, off: Int, len: Int) {
        if (len <= 0 || stopped) return
        val data = b.copyOfRange(off, off + len)
        h.post { decode(s, data) }
        if (!mixRun && !stopped) start()
    }

    private fun opusHead(ch: Int): ByteArray = ByteBuffer.allocate(19).order(ByteOrder.LITTLE_ENDIAN).apply {
        put("OpusHead".toByteArray()); put(1); put(ch.toByte()); putShort(0); putInt(48000); putShort(0); put(0)
    }.array()

    private fun openDec(ch: Int): Voice? = try {
        val f = MediaFormat.createAudioFormat(MediaFormat.MIMETYPE_AUDIO_OPUS, 48000, ch)
        f.setByteBuffer("csd-0", ByteBuffer.wrap(opusHead(ch)))
        f.setByteBuffer("csd-1", ByteBuffer.allocate(8).order(ByteOrder.nativeOrder()).putLong(0, 0L))
        f.setByteBuffer("csd-2", ByteBuffer.allocate(8).order(ByteOrder.nativeOrder()).putLong(0, 80_000_000L))
        val dec = MediaCodec.createDecoderByType(MediaFormat.MIMETYPE_AUDIO_OPUS)
        dec.configure(f, null, null, 0); dec.start()
        Voice(dec)
    } catch (e: Exception) { VLog.w("decoder: $e"); null }

    /** This person's volume here × the overall volume, quieter while we talk if chosen. */
    private fun gain(s: Long): Float {
        val per = if ((s and SHARE_SOUND) != 0L) NativeVoice.sessShareGain else NativeVoice.sessGain
        var g = (per[s and 0xffffffffL] ?: 1f) * VoiceCfg.outVol
        if (VoiceCfg.duck && NativeVoice.speaking) g *= 0.3f
        return g
    }

    private fun decode(s: Long, data: ByteArray) {
        if (stopped) return
        val stereo = (s and SHARE_SOUND) != 0L
        val v = synchronized(lock) { voices[s] } ?: openDec(if (stereo) 2 else 1)?.also { synchronized(lock) { voices[s] = it } } ?: return
        v.last = System.currentTimeMillis()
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
                        val buf = v.dec.getOutputBuffer(o)!!.order(ByteOrder.LITTLE_ENDIAN)
                        buf.position(info.offset)
                        val pcm = ShortArray(info.size / 2); buf.asShortBuffer().get(pcm)
                        synchronized(lock) {
                            v.q.addLast(pcm)
                            while (v.q.size > 15) v.q.removeFirst() // more than 300 ms behind: catch up
                        }
                    }
                    v.dec.releaseOutputBuffer(o, false); break
                } else if (o == MediaCodec.INFO_TRY_AGAIN_LATER) tries++
            }
        } catch (e: Exception) {
            VLog.w("decode: $e"); close(s)
        }
        // people who stopped talking a while ago give their decoder back
        val now = System.currentTimeMillis()
        synchronized(lock) { voices.entries.filter { now - it.value.last > 60_000 && it.value.q.isEmpty() }.map { it.key } }.forEach { close(it) }
    }

    private fun close(s: Long) {
        val v = synchronized(lock) { voices.remove(s) } ?: return
        try { v.dec.stop(); v.dec.release() } catch (_: Exception) {}
    }

    /** Starts the player (once per time in voice): it runs until voice ends. */
    @Synchronized fun start() {
        stopped = false
        if (mixRun) return
        mixRun = true
        val g = ++mixGen
        mixer = Thread({ mix(g) }, "voice-play").also { it.priority = Thread.MAX_PRIORITY; it.start() }
    }

    private fun mix(myGen: Int) {
        var tr: AudioTrack? = null
        var stream = VoiceCfg.callStream
        var under = 0
        var writeFails = 0
        try {
            fun open(): AudioTrack {
                val min = AudioTrack.getMinBufferSize(48000, AudioFormat.CHANNEL_OUT_STEREO, AudioFormat.ENCODING_PCM_16BIT)
                val attrs = if (VoiceCfg.callStream)
                    AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_VOICE_COMMUNICATION).setContentType(AudioAttributes.CONTENT_TYPE_SPEECH).build()
                else AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).setContentType(AudioAttributes.CONTENT_TYPE_SPEECH).build()
                val t = AudioTrack.Builder().setAudioAttributes(attrs)
                    .setAudioFormat(AudioFormat.Builder().setSampleRate(48000).setChannelMask(AudioFormat.CHANNEL_OUT_STEREO).setEncoding(AudioFormat.ENCODING_PCM_16BIT).build())
                    .setBufferSizeInBytes(maxOf(min, FRAME * 2 * 2 * 4)) // about 80 ms stereo
                    .setTransferMode(AudioTrack.MODE_STREAM).build()
                t.play(); stream = VoiceCfg.callStream
                VLog.i("player started (${if (stream) "call" else "media"} audio)")
                return t
            }
            if (!mixRun || stopped || mixGen != myGen) return
            tr = open()
            val outLen = FRAME * 2
            val out = ShortArray(outLen)
            val acc = IntArray(outLen)
            while (mixRun && !stopped && mixGen == myGen) {
                if (stream != VoiceCfg.callStream) {
                    try { tr?.stop(); tr?.release() } catch (_: Exception) {}
                    tr = null
                    if (!mixRun || stopped || mixGen != myGen) break
                    tr = open()
                }
                java.util.Arrays.fill(acc, 0)
                synchronized(lock) {
                    for ((s, v) in voices) {
                        if (!v.primed) { if (v.q.size >= 2) { v.primed = true; v.emptyTicks = 0 } else continue } // a 40 ms cushion before playing
                        val f = v.q.pollFirst()
                        if (f == null) {
                            if (++v.emptyTicks > 1) v.primed = false // tolerate one jitter tick before re-priming
                            continue
                        }
                        v.emptyTicks = 0
                        val g = gain(s)
                        val stereo = (s and SHARE_SOUND) != 0L
                        if (stereo) {
                            val n = minOf(f.size, outLen)
                            for (k in 0 until n) acc[k] += (f[k] * g).toInt()
                        } else {
                            val n = minOf(f.size, FRAME)
                            for (k in 0 until n) {
                                val sample = (f[k] * g).toInt()
                                acc[k * 2] += sample
                                acc[k * 2 + 1] += sample
                            }
                        }
                    }
                }
                for (k in 0 until outLen) out[k] = acc[k].coerceIn(-32768, 32767).toShort()
                val t = tr ?: break
                val w = t.write(out, 0, outLen, AudioTrack.WRITE_BLOCKING) // paces the loop: 20 ms a frame
                if (w < 0) {
                    VLog.w("player write failed: $w")
                    try { t.stop(); t.release() } catch (_: Exception) {}
                    tr = null
                    if (!mixRun || stopped || mixGen != myGen) break
                    writeFails++
                    val waitMs = minOf(2000L, 100L shl minOf(writeFails - 1, 5))
                    try { Thread.sleep(waitMs) } catch (_: InterruptedException) { break }
                    if (!mixRun || stopped || mixGen != myGen) break
                    tr = open()
                } else {
                    writeFails = 0
                    val u = t.underrunCount
                    if (u != under) { VLog.i("player underrun (${u - under})"); under = u }
                }
            }
        } catch (e: Exception) {
            VLog.w("player: $e")
        } finally {
            try { tr?.stop(); tr?.release() } catch (_: Exception) {}
            if (mixGen == myGen) mixRun = false
            VLog.i("player stopped")
        }
    }

    /** Ends playback and gives back every decoder (voice ended, or deafened). */
    @Synchronized fun stop() {
        stopped = true
        mixRun = false
        mixGen++
        mixer?.interrupt()
        h.post { synchronized(lock) { voices.keys.toList() }.forEach { close(it) } }
    }

    /** Deafened: no voices, but the player keeps running so call audio stays put. */
    fun flush() { h.post { synchronized(lock) { voices.keys.toList() }.forEach { close(it) } } }
}

/** The voice log (adb logcat -s ActionTunnelVoice): connections, the player and the microphone. */
object VLog {
    fun i(m: String) { android.util.Log.i("ActionTunnelVoice", m) }
    fun w(m: String) { android.util.Log.w("ActionTunnelVoice", m) }
}

/**
 * The microphone: 20 ms pieces, Opus-encoded, sent while talking: push to talk, voice
 * activity (louder than the sensitivity, held a moment after) or continuously. It also runs
 * without sending while the settings screen shows the sensitivity meter.
 */
internal object Mic {
    @Volatile private var run = false
    private var thread: Thread? = null
    @Volatile private var sendWanted = false
    @Volatile private var canSend = false
    /** The settings screen is open: measure the microphone even when not talking. */
    @Volatile var monitor = false
    /** The microphone or the encoder failed: not tried again until voice starts again. */
    @Volatile var broken = false
    /** Settings that need a new recorder or encoder (quality, device, processing) changed. */
    @Volatile var restart = false

    /** Turns capture on or off from the voice state. */
    fun update() {
        val v = NativeVoice
        canSend = v.stay && v.connected && !v.muted
        val want = (canSend && (v.held || v.open)) || monitor
        sendWanted = canSend && v.held
        if (want && !run) begin() else if (!want && run) run = false // the loop ends the sentence and stops
    }

    fun stop() { run = false }
    /** Picks up new microphone settings: the recorder starts again if it is running. */
    fun reconfigure() { if (run) restart = true }

    @SuppressLint("MissingPermission")
    private fun begin() {
        val ctx = AppState.ctx
        if (broken || ContextCompat.checkSelfPermission(ctx, android.Manifest.permission.RECORD_AUDIO) != PackageManager.PERMISSION_GRANTED) return
        run = true; restart = false
        thread = Thread({ loop() }, "voice-mic").also { it.start() }
    }

    private fun loop() {
        var rec: AudioRecord? = null; var enc: MediaCodec? = null
        val fx = ArrayList<AudioEffect>()
        val post = Handler(Looper.getMainLooper())
        try {
            val processed = VoiceCfg.echo || VoiceCfg.noise || VoiceCfg.agc
            val min = AudioRecord.getMinBufferSize(48000, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT)
            @SuppressLint("MissingPermission")
            val r = AudioRecord(if (processed) MediaRecorder.AudioSource.VOICE_COMMUNICATION else MediaRecorder.AudioSource.MIC,
                48000, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT, maxOf(min, 960 * 2 * 8))
            rec = r
            VoiceCfg.inputDevice(AppState.ctx)?.let { try { r.setPreferredDevice(it) } catch (_: Exception) {} }
            // each clean-up the phone offers, on or off as chosen
            try { if (AcousticEchoCanceler.isAvailable()) AcousticEchoCanceler.create(r.audioSessionId)?.let { it.enabled = VoiceCfg.echo; fx.add(it) } } catch (_: Exception) {}
            try { if (NoiseSuppressor.isAvailable()) NoiseSuppressor.create(r.audioSessionId)?.let { it.enabled = VoiceCfg.noise; fx.add(it) } } catch (_: Exception) {}
            try { if (AutomaticGainControl.isAvailable()) AutomaticGainControl.create(r.audioSessionId)?.let { it.enabled = VoiceCfg.agc; fx.add(it) } } catch (_: Exception) {}
            val f = MediaFormat.createAudioFormat(MediaFormat.MIMETYPE_AUDIO_OPUS, 48000, 1)
            f.setInteger(MediaFormat.KEY_BIT_RATE, VoiceCfg.bitrate)
            f.setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, 960 * 2)
            val e = MediaCodec.createEncoderByType(MediaFormat.MIMETYPE_AUDIO_OPUS)
            e.configure(f, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE); e.start(); enc = e
            r.startRecording()
            VLog.i("microphone on (${VoiceCfg.bitrate / 1000} kbit/s, ${if (processed) "voice processing" else "raw"})")
            val pcm = ByteArray(960 * 2)
            var pts = 0L; var hang = 0; var sending = false; var tail = 0; var meter = 0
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
                val stopping = !run || restart
                // the microphone boost, then how loud this piece is
                val gain = VoiceCfg.inGain
                var q = 0.0
                for (i in 0 until 960) {
                    var x = ((pcm[2 * i + 1].toInt() shl 8) or (pcm[2 * i].toInt() and 0xff)).toShort().toInt()
                    if (gain != 1f) { x = (x * gain).toInt().coerceIn(-32768, 32767); pcm[2 * i] = (x and 0xff).toByte(); pcm[2 * i + 1] = (x shr 8).toByte() }
                    val d = x / 32768.0; q += d * d
                }
                val db = 20 * log10(sqrt(q / 960) + 1e-9)
                if (++meter >= 3) { meter = 0; val l = db.toFloat().coerceIn(-90f, 0f); post.post { NativeVoice.level = l } }
                val mode = VoiceCfg.mode
                val on = !stopping && canSend && when {
                    sendWanted -> { hang = 0; true }
                    mode == VoiceCfg.ALWAYS -> true
                    mode == VoiceCfg.VAD -> {
                        if (db >= VoiceCfg.vad) hang = maxOf(1, VoiceCfg.holdMs / 20) else if (hang > 0) hang--
                        hang > 0
                    }
                    else -> false
                }
                if (on) {
                    sending = true; tail = 2
                    if (mode != VoiceCfg.ALWAYS || db >= VoiceCfg.vad) NativeVoice.markSound()
                }
                else if (sending && tail > 0) tail--
                val feed = on || (sending && tail >= 0)
                if (feed) {
                    val i = e.dequeueInputBuffer(10_000)
                    if (i >= 0) { e.getInputBuffer(i)!!.apply { clear(); put(pcm) }; e.queueInputBuffer(i, 0, pcm.size, pts, 0); pts += 20_000 }
                    val ending = !on && tail == 0
                    drain(ending)
                    if (ending) sending = false
                }
                if (NativeVoice.speaking != (on || sending)) { val x = on || sending; post.post { NativeVoice.speaking = x } }
                if (stopping && !sending) break
            }
        } catch (x: Exception) {
            VLog.w("mic: $x"); broken = true
            post.post { NativeVoice.err = "The microphone could not be used: ${x.message ?: x.javaClass.simpleName}" }
        } finally {
            fx.forEach { try { it.release() } catch (_: Exception) {} }
            try { rec?.stop() } catch (_: Exception) {}; try { rec?.release() } catch (_: Exception) {}
            try { enc?.stop() } catch (_: Exception) {}; try { enc?.release() } catch (_: Exception) {}
            run = false; restart = false
            VLog.i("microphone off")
            post.post { NativeVoice.speaking = false; NativeVoice.level = -90f; Mic.update() }
        }
    }
}

/**
 * Keeps voice going with the screen locked or another app in front: a notification (with
 * Mute, Deafen and Leave), the microphone allowed in the background, and the phone's CPU and
 * Wi-Fi kept awake.
 */
class VoiceService : Service() {
    private var wake: PowerManager.WakeLock? = null
    private var wifi: WifiManager.WifiLock? = null
    override fun onBind(i: Intent?): IBinder? = null
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            "disconnect", "leave" -> { NativeVoice.stop(); stopSelf(); return START_NOT_STICKY }
            "mute" -> NativeVoice.toggleMute()
            "deaf" -> NativeVoice.toggleDeaf()
        }
        val v = NativeVoice
        val nm = getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel("voice", "Voice channel", NotificationManager.IMPORTANCE_LOW))
        val open = PendingIntent.getActivity(this, 48, Intent(this, MainActivity::class.java).putExtra("open", "voice").addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        fun act(a: String, code: Int) = PendingIntent.getService(this, code, Intent(this, VoiceService::class.java).setAction(a), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val where = if (v.connected) v.chanName(v.myChannel()).ifEmpty { "Root" } else "connecting…"
        val hereCount = if (v.connected) v.users.values.count { it.optLong("channel") == v.myChannel() } else 0
        val countText = if (v.connected) "$hereCount ${if (hereCount == 1) "person" else "people"} in channel" else "Connecting to voice"
        val state = when { v.deaf -> " · deafened"; v.muted -> " · muted"; else -> "" }
        val n = NotificationCompat.Builder(this, "voice").setSmallIcon(R.drawable.ic_stat).setOngoing(true).setOnlyAlertOnce(true)
            .setSilent(true).setCategory(NotificationCompat.CATEGORY_CALL)
            .setContentTitle("Voice · $where").setContentText("$countText$state · tap to open")
            .setContentIntent(open)
            .addAction(0, if (v.muted) "Unmute" else "Mute", act("mute", 53))
            .addAction(0, if (v.deaf) "Undeafen" else "Deafen", act("deaf", 54))
            .addAction(0, "Disconnect", act("disconnect", 49)).build()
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
        VoiceAudio.apply(this, VoiceCfg.callStream)
        running = true
        return START_NOT_STICKY
    }
    override fun onDestroy() {
        running = false
        try { wake?.release() } catch (_: Exception) {}; try { wifi?.release() } catch (_: Exception) {}
        VoiceAudio.release(this)
        super.onDestroy()
    }
    companion object {
        @Volatile var running = false
        fun start(c: Context) { try { ContextCompat.startForegroundService(c, Intent(c, VoiceService::class.java)) } catch (_: Exception) {} }
        fun stop(c: Context) { try { c.stopService(Intent(c, VoiceService::class.java)) } catch (_: Exception) {} }
        /** Redraws the notification (channel, mute and deafen changed). */
        fun refresh() { if (running) start(AppState.ctx) }
    }
}

// ---------- screens ----------

/** Hold to talk (or tap, with "tap to toggle"), or the open microphone's state. */
@Composable
fun TalkButton(modifier: Modifier = Modifier, onDark: Boolean = false) {
    val v = NativeVoice
    val active = v.speaking || v.held
    val label = when {
        v.muted -> "Muted"
        VoiceCfg.mode == VoiceCfg.ALWAYS -> "Mic always on"
        v.open -> if (active) "Speaking…" else "Voice activity"
        VoiceCfg.toggle -> if (active) "Talking · tap to stop" else "Tap to talk"
        else -> if (active) "Talking…" else "Hold to talk"
    }
    val bg = if (active) MaterialTheme.colorScheme.primary else if (onDark) Color(0x33FFFFFF) else MaterialTheme.colorScheme.surfaceVariant
    val fg = if (active) MaterialTheme.colorScheme.onPrimary else if (onDark) Color.White else MaterialTheme.colorScheme.onSurfaceVariant
    Row(modifier.clip(RoundedCornerShape(24.dp)).background(bg)
        // 0.8.9: held until the finger lifts, wherever it slides: the press is taken before a
        // scrolling list or the room's screen can claim it, so a small move no longer lets go
        .pointerInput(Unit) {
            awaitEachGesture {
                val down = awaitFirstDown(requireUnconsumed = false); down.consume()
                NativeVoice.talk(true)
                try {
                    do {
                        val e = awaitPointerEvent(androidx.compose.ui.input.pointer.PointerEventPass.Initial)
                        e.changes.forEach { it.consume() }
                    } while (e.changes.any { it.pressed })
                } finally { NativeVoice.talk(false) }
            }
        }
        .padding(horizontal = 16.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.Center) {
        Icon(if (v.muted) Icons.Outlined.MicOff else Icons.Outlined.Mic, null, tint = fg, modifier = Modifier.size(18.dp))
        Spacer(Modifier.width(8.dp))
        Text(label, color = fg, fontSize = 14.sp, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/**
 * Decodes and renders shared screens received over the voice WebSocket (`[FF FF FF FF][session 4][flags 1][data]`).
 */
object ScreenViewer {
    class ScreenState {
        var aspect by mutableFloatStateOf(16f / 9f)
        var live by mutableStateOf(false)
        var err by mutableStateOf("")
        /** The figures of this screen, as the remote screen shows them. */
        var stats by mutableStateOf("")
        val frames = AtomicInteger()
        val bytes = AtomicLong()
        @Volatile var sent: JSONObject? = null
        @Volatile var sentAt = 0L
        @Volatile var w = 0
        @Volatile var h = 0
    }

    private class Packet(val key: Boolean, val data: ByteArray, val hevc: Boolean)

    /** This phone plays H.265 (told to the sharer, who uses it when everyone watching does). */
    val canHevc: Boolean by lazy {
        try { MediaCodecList(MediaCodecList.REGULAR_CODECS).codecInfos.any { i -> !i.isEncoder && i.supportedTypes.any { it.equals(MediaFormat.MIMETYPE_VIDEO_HEVC, true) } } }
        catch (_: Exception) { false }
    }

    private class Slot(val session: Long, var codec: String) {
        val state = ScreenState()
        val queue = LinkedBlockingQueue<Packet>(120)
        @Volatile var surface: Surface? = null
        @Volatile var resetRequested = false
        @Volatile var needKey = false
        @Volatile var running = true
        var thread: Thread? = null
        /** The frames are H.265 now (flag 2), whatever the share is named. */
        @Volatile var hevc = false

        fun start() {
            if (thread != null) return
            thread = Thread({ loop() }, "voice-video-$session").apply { isDaemon = true; start() }
        }

        fun stop() {
            running = false
            queue.clear()
            thread?.interrupt()
            thread = null
        }

        private fun mimeFor(c: String): String = when {
            c.startsWith("avc1", ignoreCase = true) -> MediaFormat.MIMETYPE_VIDEO_AVC
            c.startsWith("vp8", ignoreCase = true) -> MediaFormat.MIMETYPE_VIDEO_VP8
            c.startsWith("vp09", ignoreCase = true) || c.startsWith("vp9", ignoreCase = true) -> MediaFormat.MIMETYPE_VIDEO_VP9
            c.startsWith("hev1", ignoreCase = true) || c.startsWith("hvc1", ignoreCase = true) -> MediaFormat.MIMETYPE_VIDEO_HEVC
            else -> MediaFormat.MIMETYPE_VIDEO_AVC
        }

        private fun createDecoder(mime: String, s: Surface): MediaCodec {
            val fmt = MediaFormat.createVideoFormat(mime, 1920, 1080).apply {
                setInteger(MediaFormat.KEY_MAX_WIDTH, 3840)
                setInteger(MediaFormat.KEY_MAX_HEIGHT, 2160)
                setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, 2_097_152)
                setInteger(MediaFormat.KEY_PRIORITY, 0)
                if (android.os.Build.VERSION.SDK_INT >= 23) {
                    setInteger(MediaFormat.KEY_OPERATING_RATE, 60)
                }
                if (android.os.Build.VERSION.SDK_INT >= 30) {
                    setInteger(MediaFormat.KEY_LOW_LATENCY, 1)
                }
            }
            try {
                return MediaCodec.createDecoderByType(mime).apply {
                    configure(fmt, s, null, 0)
                    start()
                }
            } catch (hwErr: Exception) {
                VLog.w("default decoder failed ($mime), trying software fallback: $hwErr")
            }
            val swName = MediaCodecList(MediaCodecList.REGULAR_CODECS).codecInfos
                .firstOrNull { info ->
                    !info.isEncoder &&
                        info.supportedTypes.any { it.equals(mime, ignoreCase = true) } &&
                        (if (android.os.Build.VERSION.SDK_INT >= 29) info.isSoftwareOnly else info.name.startsWith("OMX.google.", ignoreCase = true) || info.name.startsWith("c2.android.", ignoreCase = true))
                }?.name ?: throw IllegalStateException("No decoder available for $mime")
            return MediaCodec.createByCodecName(swName).apply {
                configure(fmt, s, null, 0)
                start()
            }
        }

        private fun loop() {
            var dec: MediaCodec? = null
            var curSurface: Surface? = null
            var curCodec = ""
            var curHevc = false
            var held: Packet? = null
            var heldSinceMs = 0L
            var waitKey = true
            var lastKeyReqMs = 0L
            var ptsUs = 0L
            val info = MediaCodec.BufferInfo()

            fun releaseDec() {
                try { dec?.stop() } catch (_: Exception) {}
                try { dec?.release() } catch (_: Exception) {}
                dec = null
                curSurface = null
                held = null
                waitKey = true
            }

            try {
                while (running) {
                    val s = surface
                    if (s == null || !s.isValid) {
                        if (dec != null) releaseDec()
                        Thread.sleep(25)
                        continue
                    }
                    if (resetRequested || s !== curSurface || codec != curCodec || hevc != curHevc) {
                        resetRequested = false
                        releaseDec()
                        curSurface = s
                        curCodec = codec
                        curHevc = hevc
                        main.post { state.live = false; state.err = "" }
                        try {
                            dec = createDecoder(if (curHevc) MediaFormat.MIMETYPE_VIDEO_HEVC else mimeFor(curCodec), s)
                            waitKey = true
                            lastKeyReqMs = System.currentTimeMillis()
                            NativeVoice.requestKeyFrame(session)
                        } catch (e: Exception) {
                            VLog.w("screen decoder init failed ($curCodec): $e")
                            main.post { state.err = "Cannot decode this screen ($curCodec)." }
                            releaseDec()
                            Thread.sleep(500)
                            continue
                        }
                    }

                    if (needKey) {
                        needKey = false
                        held = null
                        waitKey = true
                        lastKeyReqMs = System.currentTimeMillis()
                        NativeVoice.requestKeyFrame(session)
                    }

                    if (waitKey) {
                        val now = System.currentTimeMillis()
                        if (now - lastKeyReqMs > 2_000L) {
                            lastKeyReqMs = now
                            NativeVoice.requestKeyFrame(session)
                        }
                    }

                    val pkt = held ?: queue.poll(30, TimeUnit.MILLISECONDS) ?: continue
                    held = null
                    if (pkt.hevc != curHevc) {
                        // the format changes on a key frame: keep it for the new decoder
                        if (pkt.key) { hevc = pkt.hevc; held = pkt; heldSinceMs = System.currentTimeMillis() }
                        continue
                    }
                    val mc = dec ?: continue
                    if (waitKey) {
                        if (!pkt.key) continue
                        waitKey = false
                    }
                    try {
                        val inIdx = mc.dequeueInputBuffer(10_000)
                        if (inIdx >= 0) {
                            val buf = mc.getInputBuffer(inIdx)
                            if (buf != null) {
                                buf.clear()
                                if (pkt.data.size <= buf.capacity()) {
                                    buf.put(pkt.data)
                                    val nowUs = System.nanoTime() / 1_000L
                                    ptsUs = if (ptsUs == 0L || nowUs > ptsUs) nowUs else ptsUs + 1_000L
                                    mc.queueInputBuffer(inIdx, 0, pkt.data.size, ptsUs, if (pkt.key) MediaCodec.BUFFER_FLAG_KEY_FRAME else 0)
                                } else {
                                    VLog.w("screen packet (${pkt.data.size} B) exceeds decoder input buffer (${buf.capacity()} B); resyncing")
                                    mc.queueInputBuffer(inIdx, 0, 0, ptsUs, 0)
                                    waitKey = true
                                    lastKeyReqMs = System.currentTimeMillis()
                                    NativeVoice.requestKeyFrame(session)
                                }
                            }
                        } else {
                            // Never silently drop a frame (missing reference corrupts the rest of the GOP).
                            // Hold it to retry after draining output buffers; if stuck >250 ms, resync on a keyframe.
                            val nowMs = System.currentTimeMillis()
                            if (heldSinceMs == 0L) heldSinceMs = nowMs
                            if (nowMs - heldSinceMs < 250L) {
                                held = pkt
                            } else {
                                VLog.w("screen decoder input stalled >250 ms; resyncing on keyframe")
                                heldSinceMs = 0L
                                waitKey = true
                                lastKeyReqMs = nowMs
                                NativeVoice.requestKeyFrame(session)
                            }
                        }
                        var outIdx = mc.dequeueOutputBuffer(info, 0)
                        while (outIdx >= 0 || outIdx == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                            if (outIdx == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                                val f = mc.outputFormat
                                val w = if (f.containsKey("crop-right") && f.containsKey("crop-left")) {
                                    f.getInteger("crop-right") - f.getInteger("crop-left") + 1
                                } else f.getInteger(MediaFormat.KEY_WIDTH)
                                val h = if (f.containsKey("crop-bottom") && f.containsKey("crop-top")) {
                                    f.getInteger("crop-bottom") - f.getInteger("crop-top") + 1
                                } else f.getInteger(MediaFormat.KEY_HEIGHT)
                                if (w > 0 && h > 0) {
                                    val ratio = w.toFloat() / h.toFloat()
                                    state.w = w; state.h = h
                                    main.post { state.aspect = ratio }
                                }
                            } else if (outIdx >= 0) {
                                mc.releaseOutputBuffer(outIdx, true)
                                state.frames.incrementAndGet()
                                if (!state.live) main.post { state.live = true }
                            }
                            outIdx = mc.dequeueOutputBuffer(info, 0)
                        }
                    } catch (e: Exception) {
                        VLog.w("screen decode error: $e")
                        releaseDec()
                        main.post { state.live = false }
                        NativeVoice.requestKeyFrame(session)
                    }
                }
            } catch (_: InterruptedException) {
            } finally {
                releaseDec()
            }
        }
    }

    private val main = Handler(Looper.getMainLooper())
    private val slots = ConcurrentHashMap<Long, Slot>()

    fun state(session: Long, codec: String): ScreenState {
        val slot = slots.computeIfAbsent(session) { Slot(session, codec).also { it.start() } }
        if (slot.codec != codec) {
            slot.codec = codec
            slot.resetRequested = true
        }
        return slot.state
    }

    fun senderStats(session: Long, o: JSONObject) {
        val slot = slots[session] ?: return
        slot.state.sent = o
        slot.state.sentAt = System.currentTimeMillis()
    }

    private var statAt = 0L
    private val statTick = object : Runnable {
        override fun run() {
            if (slots.isEmpty()) { statAt = 0L; return }
            val now = System.currentTimeMillis()
            val secs = (now - statAt) / 1000.0
            statAt = now
            slots.values.forEach { slot ->
                val st = slot.state
                val fps = st.frames.getAndSet(0) / secs
                val bytes = st.bytes.getAndSet(0) / secs
                if (!st.live) return@forEach
                val o = st.sent?.takeIf { now - st.sentAt < 7_000 }
                val sentFps = o?.optDouble("fps") ?: 0.0
                val lim = shareLimit(o?.optString("lim").orEmpty())
                    .ifEmpty { if (sentFps > 0 && fps < sentFps * 0.75) "held back on the way to this device" else "" }
                st.stats = shareStatLine(if (slot.hevc) "hvc1" else slot.codec, st.w, st.h,
                    "${fps.roundToInt()} fps" + (o?.let { " (sent ${sentFps.roundToInt()}/${it.optInt("want")})" } ?: ""), bytes, lim)
            }
            main.postDelayed(this, 2_000)
        }
    }

    private fun startStats() {
        main.post {
            if (statAt == 0L) { statAt = System.currentTimeMillis(); main.postDelayed(statTick, 2_000) }
        }
    }

    fun sync(active: Map<Long, String>) {
        if (active.isNotEmpty()) startStats()
        slots.keys.filter { it !in active }.forEach { s ->
            slots.remove(s)?.stop()
        }
        active.forEach { (s, codec) ->
            val slot = slots[s]
            if (slot == null) {
                slots[s] = Slot(s, codec).also { it.start() }
            } else if (slot.codec != codec) {
                slot.codec = codec
                slot.resetRequested = true
            }
        }
    }

    fun attachSurface(session: Long, codec: String, surface: Surface) {
        val slot = slots.computeIfAbsent(session) { Slot(session, codec).also { it.start() } }
        val changed = slot.surface !== surface || slot.codec != codec
        slot.codec = codec
        slot.surface = surface
        if (changed) slot.resetRequested = true
    }

    fun detachSurface(session: Long, surface: Surface) {
        val slot = slots[session] ?: return
        if (slot.surface === surface) {
            slot.surface = null
            main.post { slot.state.live = false }
        }
    }

    fun frame(session: Long, key: Boolean, src: ByteArray, off: Int, len: Int, hevc: Boolean = false) {
        val slot = slots[session] ?: return
        if (len <= 0) return
        slot.state.bytes.addAndGet(len.toLong())
        val copy = src.copyOfRange(off, off + len)
        if (!slot.queue.offer(Packet(key, copy, hevc))) {
            // Queue full: never silently drop a P-frame (breaks the rest of the GOP).
            // Clear stale frames and wait for a clean keyframe instead.
            slot.queue.clear()
            if (key) {
                slot.needKey = false
                slot.queue.offer(Packet(true, copy, hevc))
            } else {
                slot.needKey = true
                NativeVoice.requestKeyFrame(session)
            }
        }
    }

    fun stopAll() {
        slots.values.forEach { it.stop() }
        slots.clear()
    }
}

internal fun shareLimit(lim: String) = when (lim) {
    "net" -> "held back by the sharer's upload"
    "enc" -> "held back by the sharer's encoding"
    "still" -> "the screen changed less often"
    else -> ""
}

/** One line of figures for a shared screen, the same words as the web viewer. */
internal fun shareStatLine(codec: String, w: Int, h: Int, fps: String, bytesPerSecond: Double, lim: String): String {
    val name = when {
        codec.startsWith("avc") -> "H.264"
        codec.startsWith("hev") || codec.startsWith("hvc") -> "H.265"
        codec.startsWith("vp8") -> "VP8"
        codec.startsWith("vp09") || codec.startsWith("vp9") -> "VP9"
        else -> codec
    }
    val rate = if (bytesPerSecond >= 1048576) "%.1f MB/s".format(bytesPerSecond / 1048576) else "${(bytesPerSecond / 1024).roundToInt()} KB/s"
    return listOf("through the Cluster Master", name, if (w > 0 && h > 0) "$w×$h" else "", fps, rate, lim).filter { it.isNotEmpty() }.joinToString(" · ")
}

/**
 * A watch room's Voice tab (0.8.7), next to Chat and People: Connect while out of voice; once
 * connected, who is in the room's voice channel (each lights up while talking), the talk
 * button, open microphone, Mute and Leave voice. Tapping a person opens their volume and
 * mute (the same sheet as on the Voice screen).
 */
@Composable
fun RoomVoicePanel(roomId: String, chan: String) {
    val v = NativeVoice
    @Suppress("UNUSED_VARIABLE") val t = v.tick
    val who = "room:$roomId"
    val mine = v.owner == who && v.status != "off"
    var sheet by remember { mutableStateOf(0L) }
    if (sheet != 0L) VoiceUserSheet(sheet) { sheet = 0L }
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
                Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable { sheet = s }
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
