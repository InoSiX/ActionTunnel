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
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import okhttp3.Request
import java.util.concurrent.TimeUnit

/**
 * Holds one connection to the site's own push gateway (on a node, or the user's own
 * server outside the home). The gateway only sends a wake-up signal; the alert text is
 * fetched from the site over the pinned, encrypted connection. No third party involved.
 */
class PushService : Service() {
    companion object {
        private const val LISTENING = "Listening"
        private const val KEEP_ALIVE = 200
        @Volatile private var running = false
        // the one notification's content: how the connection is, and the alerts still open
        @Volatile private var state = "Connecting…"
        @Volatile private var why = "" // what the last failed try ran into
        @Volatile private var alerts = emptyList<org.json.JSONObject>()

        /** The app changed the alert list (read, dismissed, acknowledged): redraw the notification. */
        fun show(c: Context, list: List<org.json.JSONObject>) {
            alerts = list
            redraw(c)
        }

        /** An alert that means something needs attention; other info alerts are only listed. */
        private fun isIssue(n: org.json.JSONObject) =
            n.s("level") != "info" || n.s("type") in setOf("filedrop_direct", "rejoin_request", "account_request")

        private fun redraw(c: Context, sound: Boolean = false) {
            if (!running) return
            c.getSystemService(NotificationManager::class.java).notify(3, build(c, sound))
        }

        /**
         * One notification for everything: a single line while all is ok, the open alerts
         * when expanded. It moves to the alerts channel only while something is wrong.
         */
        private fun build(c: Context, sound: Boolean): Notification {
            val (issues, info) = alerts.partition { isIssue(it) }
            val seen = Store.long("notes.seen")
            val recent = info.filter { it.l("t") > maxOf(seen, System.currentTimeMillis() / 1000 - 86400) }
            val title = when {
                state != LISTENING -> state
                issues.isEmpty() -> "All is ok - Listening"
                issues.size == 1 -> "1 issue - Listening"
                else -> "${issues.size} issues - Listening"
            }
            fun line(n: org.json.JSONObject) = "• " + n.s("title") + ": " + n.s("body") +
                n.s("node").let { if (it.isEmpty() || (n.s("title") + n.s("body")).contains(it)) "" else " ($it)" }
            val all = issues + recent
            val open = PendingIntent.getActivity(c, 1, Intent(c, MainActivity::class.java).putExtra("open", "notes")
                .addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
            val b = NotificationCompat.Builder(c, if (issues.isEmpty()) "push" else "alerts").setSmallIcon(R.drawable.ic_stat)
                .setContentTitle(title).setContentIntent(open).setOngoing(true).setShowWhen(false)
                .setOnlyAlertOnce(!sound).setSilent(!sound)
                .setPriority(if (issues.isEmpty()) NotificationCompat.PRIORITY_MIN else NotificationCompat.PRIORITY_HIGH)
            val trouble = if (state == LISTENING) "" else why
            val listed = all.take(8).joinToString("\n") { line(it) } + if (all.size > 8) "\nand ${all.size - 8} more" else ""
            val text = listOf(trouble, listed).filter { it.isNotEmpty() }.joinToString("\n")
            (issues.firstOrNull()?.let { it.s("title") + ": " + it.s("body") } ?: trouble.ifEmpty { null })?.let { b.setContentText(it) }
            if (text.isNotEmpty()) b.setStyle(NotificationCompat.BigTextStyle().bigText(text))
            return b.build()
        }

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
    private var site: SiteConn? = null
    private val fetching = Mutex()

    // Seconds between the gateway's keep-alives. Few wake the radio less; a mobile network
    // that drops a quiet connection sooner makes the phone ask for more of them.
    private var keepAlive = KEEP_ALIVE
    @Volatile private var stream: okhttp3.Call? = null
    @Volatile private var moved = false
    private var network: android.net.Network? = null

    // With so few keep-alives a dead stream would take minutes to notice, so a change of
    // network starts it over at once.
    private val networkWatch = object : android.net.ConnectivityManager.NetworkCallback() {
        override fun onAvailable(n: android.net.Network) {
            val was = network
            network = n
            if (was != null && was != n) { moved = true; keepAlive = KEEP_ALIVE; stream?.cancel() }
        }
    }
    override fun onBind(i: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        running = true
        startForeground(3, build(this, false), ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        if (!started) {
            started = true
            try { getSystemService(android.net.ConnectivityManager::class.java).registerDefaultNetworkCallback(networkWatch) }
            catch (e: Exception) { android.util.Log.w("ActionTunnel", "push: cannot watch the network", e) }
            scope.launch { loop() }
            // alerts dismissed or acknowledged on another device send no signal: look now and then
            scope.launch {
                while (isActive) {
                    delay(10 * 60_000)
                    site?.let {
                        try { fetchAndNotify(it) } catch (_: Exception) {}
                        try { tellAppUpdate(it) } catch (_: Exception) {}
                    }
                }
            }
        }
        return START_STICKY
    }

    private fun setState(s: String) { state = s; redraw(this) }

    private suspend fun loop() {
        var backoff = 5_000L
        var conn: SiteConn? = null
        var extKey = ""
        var extClient: okhttp3.OkHttpClient? = null
        var nodeKey = ""
        var nodeProbe: SiteConn? = null
        var fails = 0
        while (scope.isActive && Store.bool("push", true)) {
            val site = Store.site()
            if (site == null || site.token.isEmpty()) {
                this.site = null; alerts = emptyList(); setState("Signed out - Not listening")
                delay(60_000); continue
            }
            var step = "Asking for the alerts key"
            try {
                val c = conn?.takeIf { it.site === site } ?: SiteConn(site).also { conn = it }
                this.site = c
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
                        u to cl.newBuilder().readTimeout(keepAlive + 40L, TimeUnit.SECONDS).build()
                    }
                    "node" -> {
                        val gw = site.nodes.find { it.id == t.s("node") }
                        if (gw != null) {
                            val k = "${site.id}|${gw.id}"
                            step = "Reaching ${gw.name}"
                            val probe = nodeProbe?.takeIf { nodeKey == k && it.site.token == site.token && it.site.nodes.firstOrNull() == gw }
                                ?: SiteConn(site.copy(lastAddr = "", nodes = listOf(gw)), remember = false).also { nodeKey = k; nodeProbe = it }
                            if (probe.addr.isNotEmpty() || probe.connect()) {
                                "https://${probe.addr}" to probe.longClient.newBuilder().readTimeout(keepAlive + 40L, TimeUnit.SECONDS).build()
                            } else {
                                // The designated alerts gateway failed (e.g. colliding external port or non-cluster cert on :443).
                                // Push tokens are signed with the cluster-wide key and /api/push/stream runs on every node,
                                // so fall back to the already-connected, fingerprint-verified node `c`.
                                if (c.addr.isEmpty() && !c.connect()) throw Exception(probe.failure)
                                Diag.log("push", "Reaching ${gw.name}: ${probe.failure}; falling back to ${c.addr}")
                                "https://${c.addr}" to c.longClient.newBuilder().readTimeout(keepAlive + 40L, TimeUnit.SECONDS).build()
                            }
                        } else {
                            if (c.addr.isEmpty() && !c.connect()) throw Exception("gateway unknown")
                            Diag.log("push", "Alerts gateway ${t.s("node")} unknown; falling back to ${c.addr}")
                            "https://${c.addr}" to c.longClient.newBuilder().readTimeout(keepAlive + 40L, TimeUnit.SECONDS).build()
                        }
                    }
                    else -> {
                        setState("Alerts are off on your site")
                        delay(10 * 60_000); continue
                    }
                }
                step = "Listening at $url"
                val req = Request.Builder().url("$url/api/push/stream?token=${t.s("token")}&ka=$keepAlive").build()
                val call = streamClient.newCall(req)
                stream = call
                call.execute().use { r ->
                    if (!r.isSuccessful) {
                        if (t.s("mode") == "node") nodeProbe?.addr = ""
                        throw Exception("gateway answered ${r.code}")
                    }
                    backoff = 5_000L; fails = 0; why = ""
                    setState(LISTENING)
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
            } catch (e: Exception) {
                nodeProbe?.addr = ""
                if (moved) { moved = false; backoff = 5_000L; delay(1_000); continue }
                // silence for longer than the keep-alive: something on the way drops quiet connections
                if (e is java.net.SocketTimeoutException && state == LISTENING) keepAlive = maxOf(25, keepAlive / 2)
                why = "$step: ${e.message ?: e.javaClass.simpleName}"
                Diag.log("push", why)
                if (++fails >= 2) setState("Not connected - Retrying") // one dropped stream is normal
                delay(backoff); backoff = minOf(backoff * 2, 5 * 60_000L)
            }
        }
        stopSelf()
    }

    /**
     * 1.0.9: a newer app is told about once per version, to any account, also while the app is
     * closed. The cluster's own "Update available" alerts only reach those who manage users.
     * Installing still verifies the signed release, in the app.
     */
    private suspend fun tellAppUpdate(conn: SiteConn) {
        val now = System.currentTimeMillis()
        if (now - Store.long("upd.bg") < 24 * 3600_000L) return
        val latest = conn.call("GET", "/api/update/check?for=android").s("latest")
        Store.putLong("upd.bg", now)
        if (latest.isEmpty() || !newerThan(latest, BuildConfigVersion) || latest == Store.str("upd.told") || latest == Store.str("upd.skip")) return
        val nm = getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(android.app.NotificationChannel("at-updates", "App updates", NotificationManager.IMPORTANCE_DEFAULT))
        val open = packageManager.getLaunchIntentForPackage(packageName) ?: return
        nm.notify(31, Notification.Builder(this, "at-updates").setSmallIcon(R.drawable.ic_stat)
            .setContentTitle("Action Tunnel $latest is available").setContentText("Open the app to install it.").setAutoCancel(true)
            .setContentIntent(android.app.PendingIntent.getActivity(this, 31, open, android.app.PendingIntent.FLAG_IMMUTABLE or android.app.PendingIntent.FLAG_UPDATE_CURRENT))
            .build())
        Store.putStr("upd.told", latest)
        Store.putLong("upd.asked", 0) // the app offers it on the next look, without the six-hour wait
    }

    private suspend fun fetchAndNotify(conn: SiteConn) = fetching.withLock {
        val last = Store.long("push.last")
        val list = Notes.visible(conn.call("GET", "/api/notifications"))
        alerts = list
        val newest = list.maxOfOrNull { it.l("t") } ?: 0L
        // first connection on this phone: old alerts are listed but make no sound
        val sound = last > 0 && list.any { it.l("t") > last && isIssue(it) }
        Store.putLong("push.last", if (last == 0L) maxOf(newest, System.currentTimeMillis() / 1000) else maxOf(last, newest))
        redraw(this, sound)
    }

    override fun onDestroy() { running = false; state = "Connecting…"; try { getSystemService(android.net.ConnectivityManager::class.java).unregisterNetworkCallback(networkWatch) } catch (_: Exception) {}; scope.coroutineContext[kotlinx.coroutines.Job]?.cancel(); super.onDestroy() }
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
