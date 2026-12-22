package app.actiontunnel

import android.accessibilityservice.AccessibilityService
import android.accessibilityservice.GestureDescription
import android.app.Activity
import android.app.AlertDialog
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.graphics.Bitmap
import android.graphics.Path
import android.graphics.PixelFormat
import android.hardware.display.DisplayManager
import android.hardware.display.VirtualDisplay
import android.media.ImageReader
import android.media.projection.MediaProjection
import android.media.projection.MediaProjectionManager
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.HandlerThread
import android.os.IBinder
import android.provider.Settings
import android.util.DisplayMetrics
import android.view.WindowManager
import android.view.accessibility.AccessibilityEvent
import android.view.accessibility.AccessibilityNodeInfo
import androidx.core.app.NotificationCompat
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.util.concurrent.atomic.AtomicReference

/**
 * This phone's screen, seen and controlled from Action Tunnel (0.6.9).
 *
 * Someone asks on Remote Desktop › Phones. The phone learns it from the site (the push
 * channel, or the once-a-minute check while the app is open) and asks the person holding it.
 * If they allow it, Android's own "start recording or casting" prompt follows; then the
 * screen is captured (MediaProjection), sent as JPEG pictures to the device that holds the
 * session, and the viewer's taps, swipes and keys come back. Control needs the Action Tunnel
 * accessibility service, turned on once in Android's settings; without it the screen is
 * only shown. A notification with "Stop" stays while the screen is shared.
 */
object ScreenShare {
    private var handled = ""
    @Volatile var active: String = ""

    /** The site's answer to /api/phone/want: start the question when a new request is in it. */
    fun onWant(c: Context, want: JSONObject) {
        val q = want.optJSONObject("screen") ?: return
        val sid = q.s("sid")
        if (sid.isEmpty() || sid == handled || sid == active) return
        handled = sid
        val i = Intent(c, ScreenAskActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            .putExtra("sid", sid).putExtra("node", q.s("node")).putExtra("user", q.s("user"))
            .putExtra("codec", q.s("codec")).putExtra("mode", q.s("mode"))
        // in the foreground the question opens at once; otherwise a notification opens it
        if (AppState.foreground) try { c.startActivity(i); return } catch (_: Exception) {}
        val nm = c.getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel("screen", "Screen sharing requests", NotificationManager.IMPORTANCE_HIGH))
        val pi = PendingIntent.getActivity(c, sid.hashCode(), i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        nm.notify(7001, NotificationCompat.Builder(c, "screen").setSmallIcon(R.drawable.ic_stat)
            .setContentTitle("${q.s("user")} asks to see this phone's screen").setContentText("Tap to allow or decline")
            .setPriority(NotificationCompat.PRIORITY_HIGH).setCategory(NotificationCompat.CATEGORY_CALL)
            .setContentIntent(pi).setFullScreenIntent(pi, true).setAutoCancel(true).setTimeoutAfter(75_000).build())
    }

    fun conn(): SiteConn? = AppState.conn ?: Store.site()?.let { SiteConn(it) }

    /** video: what the phone sends ("h264", "h265", or "jpeg"); enc: the encoder, for the viewer's tip. */
    /** sound (after 1.0.4): "on" or "off" (swhy: why), "" when not known. */
    suspend fun answer(sid: String, node: String, ok: Boolean, why: String = "", w: Int = 0, h: Int = 0, video: String = "", enc: String = "", vwhy: String = "", sound: String = "", swhy: String = "") {
        try {
            conn()?.call("POST", "/api/phonertc/answer", jobj("sid" to sid, "ok" to ok, "why" to why, "control" to (ControlService.instance != null), "w" to w, "h" to h,
                "video" to video, "enc" to enc, "vwhy" to vwhy, "sound" to sound, "swhy" to swhy), node)
        } catch (_: Exception) {}
    }

    @Volatile private var addedControl = false

    fun canEnableControl(c: Context): Boolean =
        c.checkSelfPermission("android.permission.WRITE_SECURE_SETTINGS") == android.content.pm.PackageManager.PERMISSION_GRANTED

    /**
     * 0.7.9: control is on by default where Android lets an app turn it on: with the
     * WRITE_SECURE_SETTINGS permission (granted once over adb, or on managed phones) the
     * accessibility service is switched on only after consent, and turned back off afterwards.
     */
    fun ensureControl(c: Context): Boolean {
        if (controlEnabled(c)) return true
        if (!canEnableControl(c)) return false
        return try {
            val want = ComponentName(c, ControlService::class.java).flattenToString()
            val on = Settings.Secure.getString(c.contentResolver, Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES) ?: ""
            Settings.Secure.putString(c.contentResolver, Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES, if (on.isBlank()) want else "$on:$want")
            Settings.Secure.putString(c.contentResolver, Settings.Secure.ACCESSIBILITY_ENABLED, "1")
            addedControl = true
            true
        } catch (_: Exception) { false }
    }

    /** Removes ControlService from enabled_accessibility_services if this app added it. */
    fun restoreControl(c: Context) {
        if (!addedControl) return
        addedControl = false
        if (!canEnableControl(c)) return
        try {
            val want = ComponentName(c, ControlService::class.java).flattenToString()
            val wantShort = ComponentName(c, ControlService::class.java).flattenToShortString()
            val on = Settings.Secure.getString(c.contentResolver, Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES) ?: ""
            val kept = on.split(':').filter { it.isNotBlank() && !it.equals(want, true) && !it.equals(wantShort, true) }
            Settings.Secure.putString(c.contentResolver, Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES, kept.joinToString(":"))
            if (kept.isEmpty()) Settings.Secure.putString(c.contentResolver, Settings.Secure.ACCESSIBILITY_ENABLED, "0")
        } catch (_: Exception) {}
    }

    fun controlEnabled(c: Context): Boolean {
        val want = ComponentName(c, ControlService::class.java).flattenToString()
        val wantShort = ComponentName(c, ControlService::class.java).flattenToShortString()
        val on = Settings.Secure.getString(c.contentResolver, Settings.Secure.ENABLED_ACCESSIBILITY_SERVICES) ?: ""
        return on.split(':').any { it.equals(want, true) || it.equals(wantShort, true) }
    }
}

/** Asks the person holding the phone, then Android's own capture prompt. */
class ScreenAskActivity : Activity() {
    private var sid = ""; private var node = ""; @Volatile private var codec = ""; @Volatile private var mode = ""
    private val reqCapture = 41
    private var startedService = false

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        sid = intent.getStringExtra("sid") ?: ""; node = intent.getStringExtra("node") ?: ""
        codec = intent.getStringExtra("codec") ?: ""; mode = intent.getStringExtra("mode") ?: ""
        // the device the phone is connected to may be older and drop the codec: ask the session's device
        if (codec.isEmpty() && node.isNotEmpty()) {
            val s0 = sid; val n0 = node
            AppState.scope.launch(Dispatchers.IO) {
                try {
                    // on the input route: an older device in between forwards only routes it knows
                    val j = ScreenShare.conn()?.call("GET", "/api/phonertc/input?sid=$s0&want=1", null, n0) ?: return@launch
                    val c = j.s("codec")
                    VLog.i("phone screen: the viewer chose ${c.ifEmpty { "pictures" }} ${j.s("mode")}")
                    if (c == "h264" || c == "h265") { codec = c; mode = j.s("mode") }
                } catch (e: Exception) { VLog.w("phone screen: could not ask for the codec: $e") }
            }
        }
        val user = intent.getStringExtra("user") ?: "Someone"
        getSystemService(NotificationManager::class.java).cancel(7001)
        val control = ControlService.instance != null || ScreenShare.controlEnabled(this) || ScreenShare.canEnableControl(this)
        AlertDialog.Builder(this)
            .setTitle("Share this phone's screen?")
            .setMessage("$user asks to see this phone's screen through Action Tunnel" +
                (if (control) " and to control it (taps, swipes and typing)." else " and to control it. Control needs Action Tunnel turned on in Android's accessibility settings (once): Turn on control opens them; Watch only shares the screen without it.") +
                "\n\nYou can stop at any time from the notification.")
            .setPositiveButton(if (control) "Allow" else "Watch only") { _, _ ->
                if (control) ScreenShare.ensureControl(this)
                val mpm = getSystemService(MediaProjectionManager::class.java)
                @Suppress("DEPRECATION") startActivityForResult(mpm.createScreenCaptureIntent(), reqCapture)
            }
            .setNegativeButton("Decline") { _, _ -> decline("The person on the phone declined.") }
            .apply { if (!control) setNeutralButton("Turn on control") { _, _ -> startActivity(Intent(Settings.ACTION_ACCESSIBILITY_SETTINGS)); decline("Not now: the phone is turning on control first. Ask again in a moment.") } }
            .setOnCancelListener { decline("The person on the phone declined.") }
            .show()
    }

    private fun decline(why: String) {
        ScreenShare.restoreControl(this)
        val s = sid; val n = node
        AppState.scope.launch(Dispatchers.IO) { ScreenShare.answer(s, n, false, why) }
        finish()
    }

    @Deprecated("startActivityForResult is enough here")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        @Suppress("DEPRECATION") super.onActivityResult(requestCode, resultCode, data)
        if (requestCode != reqCapture) return
        if (resultCode != RESULT_OK || data == null) { decline("Android's screen capture was not allowed on the phone."); return }
        val i = Intent(this, ScreenShareService::class.java).putExtra("sid", sid).putExtra("node", node)
            .putExtra("code", resultCode).putExtra("data", data).putExtra("codec", codec).putExtra("mode", mode)
        try {
            startForegroundService(i)
            startedService = true
        } catch (e: Exception) {
            decline("Android would not start screen sharing (${e.message ?: e.javaClass.simpleName}).")
            return
        }
        finish()
    }

    override fun onDestroy() {
        if (!startedService) ScreenShare.restoreControl(this)
        super.onDestroy()
    }
}

/** Captures the screen and sends it; brings the viewer's input back. */
class ScreenShareService : Service() {
    private var scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var projection: MediaProjection? = null
    private var display: VirtualDisplay? = null
    private var reader: ImageReader? = null
    private lateinit var thread: HandlerThread
    private var sid = ""; private var node = ""
    private val latest = AtomicReference<ByteArray?>(null)
    @Volatile private var maxW = 720; @Volatile private var quality = 60; @Volatile private var fps = 8
    @Volatile private var capW = 0; @Volatile private var capH = 0
    @Volatile private var stopping = false
    @Volatile private var lastEncAt = 0L
    // after 1.0.3: Fast capture (ScreenDup): video straight from the screen to the hardware encoder
    @Volatile private var dup: ScreenDup? = null
    private var vcodec = ""; private var vmode = ""
    private class VFrame(val data: ByteArray, val key: Boolean, val durUs: Int)
    private val vq = java.util.concurrent.ConcurrentLinkedDeque<VFrame>()
    @Volatile private var vqBytes = 0L
    @Volatile private var lastPts = 0L
    @Volatile private var waitKey = false
    @Volatile private var target = 0
    // after 1.0.4: what the phone plays, sent beside the picture as "ATA1" batches of Opus
    @Volatile private var sound: PhoneSound? = null
    private val sq = java.util.concurrent.ConcurrentLinkedDeque<ByteArray>()
    @Volatile private var soundState = ""; @Volatile private var soundWhy = ""

    override fun onBind(i: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == "stop") { stopAll(true); return START_NOT_STICKY }
        // after 1.0.4: a new request while one is shared (the viewer reconnected): Android has ended
        // the old capture with the new permission; drop it here and start again cleanly
        if (projection != null || stopping) teardown()
        sid = intent?.getStringExtra("sid") ?: ""; node = intent?.getStringExtra("node") ?: ""
        vcodec = intent?.getStringExtra("codec") ?: ""; vmode = intent?.getStringExtra("mode") ?: ""
        VLog.i("phone screen: starting with ${vcodec.ifEmpty { "pictures" }} $vmode")
        val nm = getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel("sharing", "Screen sharing", NotificationManager.IMPORTANCE_LOW))
        val stop = PendingIntent.getService(this, 2, Intent(this, ScreenShareService::class.java).setAction("stop"), PendingIntent.FLAG_IMMUTABLE)
        val n = NotificationCompat.Builder(this, "sharing").setSmallIcon(R.drawable.ic_stat).setContentTitle("Sharing this phone's screen")
            .setContentText("Through Action Tunnel").setOngoing(true).addAction(0, "Stop", stop).build()
        startForeground(8, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PROJECTION)
        val code = intent?.getIntExtra("code", 0) ?: 0
        @Suppress("DEPRECATION") val data: Intent? = intent?.getParcelableExtra("data")
        if (data == null || sid.isEmpty()) { ScreenShare.restoreControl(this); stopForeground(STOP_FOREGROUND_REMOVE); stopSelf(); return START_NOT_STICKY }
        ScreenShare.active = sid
        val mp = try { getSystemService(MediaProjectionManager::class.java)?.getMediaProjection(code, data) } catch (_: Exception) { null }
        if (mp == null) {
            val s = sid; val n2 = node
            AppState.toast("Could not start screen sharing.")
            AppState.scope.launch(Dispatchers.IO) { ScreenShare.answer(s, n2, false, "Android could not start screen capture on the phone.") }
            ScreenShare.active = ""
            ScreenShare.restoreControl(this)
            stopForeground(STOP_FOREGROUND_REMOVE)
            stopSelf()
            return START_NOT_STICKY
        }
        projection = mp
        thread = HandlerThread("capture").also { it.start() }
        mp.registerCallback(object : MediaProjection.Callback() { override fun onStop() { if (projection === mp) stopAll(true) } }, Handler(thread.looper))
        startSound(mp)
        var vwhy = ""
        if (vcodec == "h264" || vcodec == "h265") {
            if (startVideo()) {
                val d = dup!!
                scope.launch { ScreenShare.answer(sid, node, true, w = d.w, h = d.h, video = vcodec, enc = d.encoderName + (if (d.hardware) "" else " (software)"), sound = soundState, swhy = soundWhy) }
                scope.launch { videoSendLoop() }
                scope.launch { inputLoop() }
                return START_NOT_STICKY
            }
            vwhy = dupWhy
        }
        try { startCapture() } catch (e: Exception) {
            VLog.w("phone screen: capture would not start: $e")
            val s = sid; val n2 = node
            AppState.scope.launch(Dispatchers.IO) { ScreenShare.answer(s, n2, false, "Android ended the screen capture on the phone (${e.message ?: e.javaClass.simpleName}). Try again.") }
            stopAll(false)
            return START_NOT_STICKY
        }
        scope.launch { ScreenShare.answer(sid, node, true, w = capW, h = capH, video = "jpeg", vwhy = vwhy, sound = soundState, swhy = soundWhy) }
        scope.launch { sendLoop() }
        scope.launch { inputLoop() }
        scope.launch { watchRotation() }
        return START_NOT_STICKY
    }

    private fun realSize(): Pair<Int, Int> {
        val wm = getSystemService(WindowManager::class.java)
        return if (Build.VERSION.SDK_INT >= 30) wm.currentWindowMetrics.bounds.let { it.width() to it.height() }
        else DisplayMetrics().also { @Suppress("DEPRECATION") wm.defaultDisplay.getRealMetrics(it) }.let { it.widthPixels to it.heightPixels }
    }

    private fun startCapture() {
        val (rw, rh) = realSize()
        val k = minOf(1f, maxW.toFloat() / minOf(rw, rh).coerceAtLeast(1))
        capW = (rw * k).toInt() / 2 * 2; capH = (rh * k).toInt() / 2 * 2
        lastEncAt = 0L
        val r = ImageReader.newInstance(capW, capH, PixelFormat.RGBA_8888, 2)
        r.setOnImageAvailableListener({ ir ->
            val img = try { ir.acquireLatestImage() } catch (_: Exception) { null } ?: return@setOnImageAvailableListener
            try {
                val now = android.os.SystemClock.elapsedRealtime()
                if (now - lastEncAt < 1000L / fps.coerceAtLeast(1)) return@setOnImageAvailableListener
                lastEncAt = now
                val p = img.planes[0]; val rowPad = p.rowStride - p.pixelStride * img.width
                val bmp = Bitmap.createBitmap(img.width + rowPad / p.pixelStride, img.height, Bitmap.Config.ARGB_8888)
                bmp.copyPixelsFromBuffer(p.buffer)
                val crop = if (rowPad > 0) Bitmap.createBitmap(bmp, 0, 0, img.width, img.height) else bmp
                val out = ByteArrayOutputStream(64 shl 10)
                crop.compress(Bitmap.CompressFormat.JPEG, quality, out)
                latest.set(out.toByteArray())
                if (crop !== bmp) crop.recycle(); bmp.recycle()
            } catch (_: Exception) {} finally { img.close() }
        }, Handler(thread.looper))
        val dpi = resources.displayMetrics.densityDpi
        if (display == null) display = projection?.createVirtualDisplay("ActionTunnel", capW, capH, dpi, DisplayManager.VIRTUAL_DISPLAY_FLAG_AUTO_MIRROR, r.surface, null, null)
        else { display?.resize(capW, capH, dpi); display?.surface = r.surface }
        reader?.close(); reader = r
    }

    private var dupWhy = ""

    /** Ends the capture in hand without ending the service (a new request replaces it). */
    private fun teardown() {
        scope.cancel()
        try { sound?.stop() } catch (_: Exception) {}
        sound = null; sq.clear()
        try { dup?.stop() } catch (_: Exception) {}
        dup = null
        try { display?.release() } catch (_: Exception) {}
        display = null
        try { reader?.close() } catch (_: Exception) {}
        reader = null
        val old = projection; projection = null
        try { old?.stop() } catch (_: Exception) {}
        if (::thread.isInitialized) thread.quitSafely()
        vq.clear(); vqBytes = 0; lastPts = 0; waitKey = false; latest.set(null)
        scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        stopping = false
    }

    private fun dupOpts(maxSide: Int = 1920, fpsAsk: Int = 0): ScreenDup.Opts {
        val eco = vmode == "eco"
        val top = if (eco) 30 else 60
        val f = if (fpsAsk in 1 until top) fpsAsk else top
        return ScreenDup.Opts(codec = vcodec, fps = f, floor = if (eco) minOf(30, f) else f, maxSide = maxSide, name = "ActionTunnel")
    }

    /** Fast capture: false when this phone's encoder would not start (then JPEG pictures, as before). */
    private fun startVideo(): Boolean {
        val mp = projection ?: return false
        val d = ScreenDup(this, mp, dupOpts()) { data, key, pts ->
            val dur = if (lastPts == 0L) 1_000_000 / 60 else (pts - lastPts).coerceIn(1_000, 1_000_000).toInt()
            lastPts = pts
            if (waitKey && !key) return@ScreenDup // behind: everything up to the next key frame is dropped
            if (key) waitKey = false
            vq.add(VFrame(data, key, dur)); vqBytes += data.size
        }
        d.onResize = { w, h -> capW = w; capH = h; scope.launch { ScreenShare.answer(sid, node, true, w = w, h = h, video = vcodec, enc = d.encoderName, sound = soundState, swhy = soundWhy) } }
        d.onEnd = { why -> VLog.w("phone screen: $why"); stopAll(true) }
        if (!d.start()) { dupWhy = "Fast capture did not start (${d.lastError}); sending pictures."; return false }
        dup = d; capW = d.w; capH = d.h; target = d.bitrate
        return true
    }

    /**
     * The encoded frames, in order, as few requests as the path allows: each PUT carries every
     * frame made since the last one (one frame on the home network, a few through the relay),
     * so the frame rate does not depend on the round trip. A long queue (the path is slower
     * than the video) drops to the next key frame and lowers the bitrate; the viewer's lost
     * packets (its RTCP reports, passed back by the device) lower it too.
     */
    private suspend fun videoSendLoop() {
        val conn = ScreenShare.conn() ?: return stopAll(false)
        val bin = "application/octet-stream".toMediaType()
        var fails = 0; var calmSince = System.currentTimeMillis()
        val d = dup ?: return
        while (scope.isActive && !stopping) {
            if (vq.isEmpty()) { delay(4); continue }
            // more than half a second waiting: start again from a fresh key frame
            if (vq.size > (d.opts.fps / 2).coerceAtLeast(8)) {
                vq.clear(); vqBytes = 0; waitKey = true; d.keyFrame()
                target = (target * 0.7).toInt(); d.setBitrate(target); calmSince = System.currentTimeMillis()
                continue
            }
            val out = ByteArrayOutputStream((vqBytes.coerceIn(4096, 8L shl 20)).toInt() + 64)
            out.write("ATV1".toByteArray())
            var n = 0
            while (n < 30) {
                val f = vq.poll() ?: break
                vqBytes -= f.data.size
                out.write(if (f.key) 1 else 0)
                writeInt(out, f.durUs); writeInt(out, f.data.size); out.write(f.data); n++
            }
            try {
                conn.rawPut("/api/phonertc/frame?sid=$sid&node=$node", out.toByteArray().toRequestBody(bin)).use { r ->
                    if (r.code == 410 || r.code == 403) { stopAll(false); return }
                    val j = try { JSONObject(r.body?.string() ?: "{}") } catch (_: Exception) { JSONObject() }
                    fails = if (r.isSuccessful) 0 else fails + 1
                    val loss = j.optInt("loss", 0) // 0…255, the viewer's last report
                    val now = System.currentTimeMillis()
                    if (loss > 12 || j.optBoolean("busy")) { target = (target * 0.8).toInt().coerceAtLeast(400_000); d.setBitrate(target); calmSince = now }
                    else if (now - calmSince > 3000 && target < d.bitrate.coerceAtLeast(ScreenDup.autoRate(d.w, d.h, d.opts.fps, vcodec))) {
                        target = (target * 1.1).toInt(); d.setBitrate(target); calmSince = now
                    }
                }
            } catch (_: Exception) { fails++; delay(200) }
            if (fails > 20) { stopAll(true); return }
        }
    }

    /** after 1.0.4: the phone's sound; the viewer hears why when there is none. */
    private fun startSound(mp: MediaProjection) {
        sq.clear()
        val ps = PhoneSound { pk -> sq.add(pk); while (sq.size > 25) sq.pollFirst() } // half a second at most
        val why = ps.start(this, mp)
        if (why.isNotEmpty()) { soundState = "off"; soundWhy = why; return }
        sound = ps; soundState = "on"; soundWhy = ""
        scope.launch { soundSendLoop() }
    }

    // a batch about every 60 ms: [length 2][Opus] records
    private suspend fun soundSendLoop() {
        val conn = ScreenShare.conn() ?: return
        val bin = "application/octet-stream".toMediaType()
        var fails = 0
        while (scope.isActive && !stopping && sound != null) {
            if (sq.size < 3) { delay(20); continue }
            val out = ByteArrayOutputStream(1024)
            out.write("ATA1".toByteArray())
            var n = 0
            while (n < 25) { val p = sq.poll() ?: break; out.write(p.size ushr 8); out.write(p.size and 0xFF); out.write(p); n++ }
            try {
                conn.rawPut("/api/phonertc/frame?sid=$sid&node=$node", out.toByteArray().toRequestBody(bin)).use { r ->
                    if (r.code == 410 || r.code == 403) return
                    val j = try { JSONObject(r.body?.string() ?: "{}") } catch (_: Exception) { JSONObject() }
                    // the viewer turned sound off, or the device holding the session is older (no "ATA1")
                    if (r.isSuccessful && !j.optBoolean("sound", false)) { VLog.i("phone screen: the viewer takes no sound"); sound?.stop(); sound = null; sq.clear(); return }
                    fails = if (r.isSuccessful) 0 else fails + 1
                }
            } catch (_: Exception) { fails++; delay(200) }
            if (fails > 5) { VLog.w("phone screen: sound not accepted, stopped"); sound?.stop(); sound = null; sq.clear(); return }
        }
    }

    private fun writeInt(o: ByteArrayOutputStream, v: Int) { o.write(v ushr 24); o.write(v ushr 16); o.write(v ushr 8); o.write(v) }

    /** Turning the phone (or a new quality) makes a new capture size. */
    private suspend fun watchRotation() {
        var last = realSize()
        while (scope.isActive && !stopping) {
            delay(1500)
            val now = realSize()
            if (now != last) { last = now; Handler(thread.looper).post { startCapture(); scope.launch { ScreenShare.answer(sid, node, true, w = capW, h = capH) } } }
        }
    }

    /** The newest picture, at most fps a second; nothing is sent while the screen does not change. */
    private suspend fun sendLoop() {
        val conn = ScreenShare.conn() ?: return stopAll(false)
        val jpeg = "image/jpeg".toMediaType()
        var fails = 0
        var last: ByteArray? = null; var lastAt = 0L
        while (scope.isActive && !stopping) {
            val t0 = System.currentTimeMillis()
            // a still screen makes no new pictures: send the last one again now and then, so the
            // viewer does not take the quiet for a lost connection
            val b = latest.getAndSet(null) ?: last?.takeIf { t0 - lastAt > 2000 }
            if (b != null) { last = b; lastAt = t0 }
            if (b != null) {
                try {
                    conn.rawPut("/api/phonertc/frame?sid=$sid&node=$node", b.toRequestBody(jpeg)).use { r ->
                        if (r.code == 410 || r.code == 403) { stopAll(false); return }
                        val busy = r.isSuccessful && (r.body?.string() ?: "").contains("\"busy\":true")
                        if (busy) delay(400)
                        fails = if (r.isSuccessful) 0 else fails + 1
                    }
                } catch (_: Exception) { fails++ }
                if (fails > 20) { stopAll(true); return }
            }
            delay(maxOf(20L, 1000L / fps - (System.currentTimeMillis() - t0)))
        }
    }

    private suspend fun inputLoop() {
        val conn = ScreenShare.conn() ?: return
        var down: Pair<Float, Float>? = null; var downAt = 0L
        val path = ArrayList<Pair<Float, Float>>()
        while (scope.isActive && !stopping) {
            val r = try { conn.call("GET", "/api/phonertc/input?sid=$sid", null, node) } catch (e: ApiError) { if (e.code == 410 || e.code == 403) { stopAll(false); return }; delay(1000); continue } catch (_: Exception) { delay(1000); continue }
            if (r.optBoolean("done")) { stopAll(false); return }
            val ev = r.optJSONArray("events") ?: continue
            val (rw, rh) = realSize()
            for (i in 0 until ev.length()) {
                val e = ev.optJSONObject(i) ?: continue
                val x = (e.optDouble("x", 0.0) * rw).toFloat(); val y = (e.optDouble("y", 0.0) * rh).toFloat()
                val ctl = ControlService.instance
                when (e.s("t")) {
                    "d" -> { down = x to y; downAt = System.currentTimeMillis(); path.clear(); path.add(x to y) }
                    "m" -> if (down != null) path.add(x to y)
                    "u" -> {
                        val d0 = down ?: continue
                        path.add(x to y); down = null
                        val dt = System.currentTimeMillis() - downAt
                        val moved = Math.hypot((x - d0.first).toDouble(), (y - d0.second).toDouble()) > 24
                        ctl?.gesture(if (moved) path.toList() else listOf(d0), if (moved) dt.coerceIn(80, 3000) else if (dt > 500) 700 else 60)
                    }
                    "w" -> ctl?.let { c ->
                        val dy = e.optDouble("dy", 0.0); val cx = rw / 2f; val cy = rh / 2f; val len = rh / 4f * (if (dy > 0) -1 else 1)
                        c.gesture(listOf(cx to cy, cx to cy + len), 250)
                    }
                    "g" -> ctl?.global(e.s("a"))
                    "k" -> if (e.optBoolean("down")) ctl?.key(e.s("key"), e.s("code"))
                    "q" -> dup?.let { d -> d.change(dupOpts(e.optInt("width", 1920).coerceIn(720, 2560), e.optInt("fpsAsk", 0))) } ?: run {
                        maxW = (e.optInt("width", 1600) / 2).coerceIn(360, 1080); quality = e.optInt("quality", 60).coerceIn(25, 90); fps = e.optInt("fps", 8).coerceIn(2, 15)
                        Handler(thread.looper).post { startCapture() } }
                    "kf" -> dup?.keyFrame() // the viewer lost a picture (its PLI)
                    "bye" -> { stopAll(false); return }
                }
            }
        }
    }

    private fun stopAll(tell: Boolean) {
        if (stopping) return
        stopping = true
        val s = sid; val n = node
        if (tell) CoroutineScope(Dispatchers.IO).launch { try { ScreenShare.conn()?.call("POST", "/api/phonertc/stop", jobj("sid" to s), n) } catch (_: Exception) {} }
        ScreenShare.active = ""
        ScreenShare.restoreControl(this)
        try { sound?.stop() } catch (_: Exception) {}
        sound = null
        try { dup?.stop() } catch (_: Exception) {}
        dup = null
        try { display?.release() } catch (_: Exception) {}
        try { reader?.close() } catch (_: Exception) {}
        try { projection?.stop() } catch (_: Exception) {}
        scope.cancel()
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    override fun onDestroy() { stopAll(false); if (::thread.isInitialized) thread.quitSafely(); super.onDestroy() }
}

/**
 * Taps, swipes, Back, Home and typing from the viewer (0.6.9). Android lets an app act on
 * the screen only through an accessibility service the person turns on themselves
 * (Settings › Accessibility › Action Tunnel). It acts only while the screen is shared.
 */
class ControlService : AccessibilityService() {
    companion object { @Volatile var instance: ControlService? = null }

    override fun onServiceConnected() { instance = this }
    override fun onUnbind(intent: Intent?): Boolean { instance = null; return super.onUnbind(intent) }
    override fun onDestroy() { instance = null; super.onDestroy() }
    override fun onAccessibilityEvent(event: AccessibilityEvent?) {}
    override fun onInterrupt() {}

    private fun sharing() = ScreenShare.active.isNotEmpty()

    fun gesture(points: List<Pair<Float, Float>>, ms: Long) {
        if (!sharing() || points.isEmpty()) return
        val p = Path().apply { moveTo(points[0].first, points[0].second); points.drop(1).forEach { lineTo(it.first, it.second) } }
        try { dispatchGesture(GestureDescription.Builder().addStroke(GestureDescription.StrokeDescription(p, 0, ms.coerceAtLeast(1))).build(), null, null) } catch (_: Exception) {}
    }

    fun global(a: String) {
        if (!sharing()) return
        performGlobalAction(when (a) {
            "back" -> GLOBAL_ACTION_BACK; "home" -> GLOBAL_ACTION_HOME; "recents" -> GLOBAL_ACTION_RECENTS
            "notifications" -> GLOBAL_ACTION_NOTIFICATIONS; "lock" -> GLOBAL_ACTION_LOCK_SCREEN; else -> return
        })
    }

    /** A key from the viewer's keyboard: letters go into the focused field, a few keys act. */
    fun key(key: String, code: String) {
        if (!sharing()) return
        when (code) {
            "Escape" -> { global("back"); return }
            "Home" -> { global("home"); return }
        }
        val f = rootInActiveWindow?.findFocus(AccessibilityNodeInfo.FOCUS_INPUT) ?: return
        if (!f.isEditable) return
        val cur = f.text?.toString() ?: ""
        val shown = if (f.isShowingHintText) "" else cur
        val next = when {
            key == "Backspace" -> shown.dropLast(1)
            key == "Enter" -> { if (Build.VERSION.SDK_INT >= 30) f.performAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_IME_ENTER.id); return }
            key.length == 1 -> shown + key
            else -> return
        }
        f.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, Bundle().apply { putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, next) })
    }
}
