package app.actiontunnel

import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.IBinder
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService
import android.widget.Toast
import androidx.core.app.NotificationCompat
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import okhttp3.Request
import java.util.concurrent.TimeUnit

/**
 * Holds one connection to the site's own push gateway (on a node, or the user's own
 * server outside the home). The gateway only sends a wake-up signal; the alert text is
 * fetched from the site over the pinned, encrypted connection. No third party involved.
 */
class PushService : Service() {
    companion object {
        // on by default since 0.8.9: the Cluster Master runs the gateway, so a signed-in phone
        // connects without anyone turning it on (Settings › Push alerts turns it off)
        fun start(c: Context) {
            try {
                c.startForegroundService(Intent(c, PushService::class.java))
            } catch (e: IllegalStateException) {
                if (android.os.Build.VERSION.SDK_INT >= 31 && e is android.app.ForegroundServiceStartNotAllowedException)
                    android.util.Log.w("ActionTunnel", "push foreground service not allowed", e)
                else android.util.Log.w("ActionTunnel", "push foreground service failed", e)
            } catch (e: Exception) {
                android.util.Log.w("ActionTunnel", "push foreground service failed", e)
            }
        }
    }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var started = false
    override fun onBind(i: Intent?): IBinder? = null

    private fun ongoing(): Notification {
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        return NotificationCompat.Builder(this, "push").setSmallIcon(R.drawable.ic_stat).setContentTitle("Listening for alerts")
            .setContentText("Connected to your own alert gateway").setContentIntent(open).setOngoing(true).setPriority(NotificationCompat.PRIORITY_MIN).build()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        startForeground(3, ongoing(), ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        if (!started) { started = true; scope.launch { loop() } }
        return START_STICKY
    }

    private suspend fun loop() {
        var backoff = 5_000L
        var conn: SiteConn? = null
        var extKey = ""
        var extClient: okhttp3.OkHttpClient? = null
        var nodeKey = ""
        var nodeProbe: SiteConn? = null
        while (scope.isActive && Store.bool("push", true)) {
            val site = Store.site()
            if (site == null || site.token.isEmpty()) { delay(60_000); continue }
            try {
                val c = conn?.takeIf { it.site === site } ?: SiteConn(site).also { conn = it }
                val t = c.call("GET", "/api/push/token")
                val (url, streamClient) = when (t.s("mode")) {
                    "external" -> {
                        val u = t.s("url").trimEnd('/')
                        val k = "${site.id}|$u"
                        val cl = if (extKey == k && extClient != null) extClient!! else {
                            var pin = Store.str("push.fp.${site.id}")
                            pinnedClient({ if (pin.isEmpty()) emptySet() else setOf(pin) }, 70) { pin = it; Store.putStr("push.fp.${site.id}", it) }
                                .also { extKey = k; extClient = it }
                        }
                        u to cl
                    }
                    "node" -> {
                        val gw = site.nodes.find { it.id == t.s("node") } ?: throw Exception("gateway unknown")
                        val k = "${site.id}|${gw.id}"
                        val probe = nodeProbe?.takeIf { nodeKey == k && it.site.token == site.token && it.site.nodes.firstOrNull() == gw }
                            ?: SiteConn(site.copy(lastAddr = "", nodes = listOf(gw))).also { nodeKey = k; nodeProbe = it }
                        if (probe.addr.isEmpty() && !probe.connect()) throw Exception("gateway not reachable")
                        "https://${probe.addr}" to probe.longClient.newBuilder().readTimeout(70, TimeUnit.SECONDS).build()
                    }
                    else -> { delay(10 * 60_000); continue }
                }
                val req = Request.Builder().url("$url/api/push/stream?token=${t.s("token")}").build()
                streamClient.newCall(req).execute().use { r ->
                    if (!r.isSuccessful) {
                        if (t.s("mode") == "node") nodeProbe?.addr = ""
                        throw Exception("gateway answered ${r.code}")
                    }
                    backoff = 5_000L
                    val src = r.body!!.source()
                    var event = ""
                    while (scope.isActive) {
                        val line = src.readUtf8Line() ?: break
                        when {
                            line.startsWith("event:") -> event = line.substringAfter(":").trim()
                            line.isEmpty() -> {
                                when (event) {
                                    // (re)connected, perhaps to a new Cluster Master: show alerts sent meanwhile
                                    "hello" -> fetchAndNotify(c)
                                    "alert" -> fetchAndNotify(c)
                                    // someone looks at this phone on Monitor (0.6.9)
                                    "metrics" -> scope.launch { PhoneStats.maybeReportVia(this@PushService, c) }
                                }
                                event = ""
                            }
                        }
                    }
                }
            } catch (_: Exception) {
                nodeProbe?.addr = ""
                delay(backoff); backoff = minOf(backoff * 2, 5 * 60_000L)
            }
        }
        stopSelf()
    }

    private suspend fun fetchAndNotify(conn: SiteConn) {
        val last = Store.long("push.last")
        val notes = conn.call("GET", "/api/notifications?since=${last + 1}").a("notes").objs().sortedBy { it.l("t") }
        if (last == 0L) { // first connection on this phone: remember where we are, don't replay old alerts
            Store.putLong("push.last", maxOf(notes.maxOfOrNull { it.l("t") } ?: 0L, System.currentTimeMillis() / 1000))
            return
        }
        val nm = getSystemService(NotificationManager::class.java)
        val open = PendingIntent.getActivity(this, 1, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        notes.forEach { n ->
            nm.notify(n.s("id").hashCode(), NotificationCompat.Builder(this, "alerts").setSmallIcon(R.drawable.ic_stat)
                .setContentTitle(n.s("title")).setContentText(n.s("body")).setStyle(NotificationCompat.BigTextStyle().bigText(n.s("body") + "\n" + n.s("node")))
                .setContentIntent(open).setAutoCancel(true).build())
        }
        notes.maxOfOrNull { it.l("t") }?.let { Store.putLong("push.last", it) }
    }

    override fun onDestroy() { scope.coroutineContext[kotlinx.coroutines.Job]?.cancel(); super.onDestroy() }
}

/** Quick Settings tile: wakes the chosen device, from the phone itself on Wi-Fi and through the site. */
class WakeTileService : TileService() {
    override fun onStartListening() {
        qsTile?.let { it.label = Store.str("tile.name", "Wake PC").ifEmpty { "Wake PC" }; it.state = Tile.STATE_INACTIVE; it.updateTile() }
    }

    override fun onClick() {
        if (isLocked) { unlockAndRun { handleClick() }; return }
        handleClick()
    }

    private fun handleClick() {
        val id = Store.str("tile.node")
        if (id.isEmpty()) { Toast.makeText(this, "Choose the device in Action Tunnel › Settings › Wake tile", Toast.LENGTH_LONG).show(); return }
        qsTile?.let { it.state = Tile.STATE_ACTIVE; it.updateTile() }
        CoroutineScope(Dispatchers.Main).launch {
            val msg = try { "Wake sent by " + AppState.wake(id) } catch (e: Exception) { e.message ?: "Could not send" }
            Toast.makeText(this@WakeTileService, msg, Toast.LENGTH_LONG).show()
            qsTile?.let { it.state = Tile.STATE_INACTIVE; it.updateTile() }
        }
    }
}
