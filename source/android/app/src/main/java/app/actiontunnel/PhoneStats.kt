package app.actiontunnel

import android.annotation.SuppressLint
import android.app.ActivityManager
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.net.TrafficStats
import android.net.wifi.WifiManager
import android.os.BatteryManager
import android.os.Build
import android.os.Environment
import android.os.PowerManager
import android.os.StatFs
import android.os.SystemClock
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import org.json.JSONObject

// This phone's own numbers (0.6.5): battery, storage, memory, network, VPN and how it reaches the
// site. Shown on Monitor in the app, and sent once a minute while the app is open, so the web
// interface and the Windows app show the phone too. Nothing that needs an extra permission
// (no location, no phone number, no network name).

object PhoneStats {
    var last by mutableStateOf<JSONObject?>(null)
    private var prevRx = -1L; private var prevTx = -1L; private var prevAt = 0L

    @SuppressLint("MissingPermission")
    @Suppress("DEPRECATION")
    fun sample(c: Context): JSONObject {
        val o = JSONObject()
        // device
        o.put("model", "${Build.MANUFACTURER} ${Build.MODEL}".trim()).put("android", Build.VERSION.RELEASE).put("sdk", Build.VERSION.SDK_INT)
            .put("app", BuildConfigVersion).put("uptime", SystemClock.elapsedRealtime() / 1000).put("cores", Runtime.getRuntime().availableProcessors())
        // battery
        c.registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED))?.let { b ->
            val lvl = b.getIntExtra(BatteryManager.EXTRA_LEVEL, -1); val scale = b.getIntExtra(BatteryManager.EXTRA_SCALE, 100)
            val st = b.getIntExtra(BatteryManager.EXTRA_STATUS, -1)
            val plug = b.getIntExtra(BatteryManager.EXTRA_PLUGGED, 0)
            o.put("battery", JSONObject().put("percent", if (lvl >= 0 && scale > 0) lvl * 100 / scale else -1)
                .put("charging", st == BatteryManager.BATTERY_STATUS_CHARGING || st == BatteryManager.BATTERY_STATUS_FULL)
                .put("plug", when (plug) { BatteryManager.BATTERY_PLUGGED_AC -> "charger"; BatteryManager.BATTERY_PLUGGED_USB -> "USB"; BatteryManager.BATTERY_PLUGGED_WIRELESS -> "wireless"; else -> "" })
                .put("temp", b.getIntExtra(BatteryManager.EXTRA_TEMPERATURE, 0) / 10.0)
                .put("voltage", b.getIntExtra(BatteryManager.EXTRA_VOLTAGE, 0) / 1000.0)
                .put("health", when (b.getIntExtra(BatteryManager.EXTRA_HEALTH, 0)) { BatteryManager.BATTERY_HEALTH_GOOD -> "good"; BatteryManager.BATTERY_HEALTH_OVERHEAT -> "overheating"; BatteryManager.BATTERY_HEALTH_DEAD -> "dead"; BatteryManager.BATTERY_HEALTH_COLD -> "cold"; BatteryManager.BATTERY_HEALTH_OVER_VOLTAGE -> "over voltage"; else -> "unknown" }))
        }
        // storage and memory
        try { val s = StatFs(Environment.getDataDirectory().path); o.put("storage", JSONObject().put("total", s.totalBytes).put("free", s.availableBytes)) } catch (_: Exception) {}
        (c.getSystemService(Context.ACTIVITY_SERVICE) as? ActivityManager)?.let { am ->
            val mi = ActivityManager.MemoryInfo(); am.getMemoryInfo(mi)
            o.put("memory", JSONObject().put("total", mi.totalMem).put("available", mi.availMem).put("low", mi.lowMemory))
        }
        // power
        (c.getSystemService(Context.POWER_SERVICE) as? PowerManager)?.let { pm ->
            o.put("powerSave", pm.isPowerSaveMode).put("screenOn", pm.isInteractive)
                .put("thermal", when (pm.currentThermalStatus) { PowerManager.THERMAL_STATUS_NONE -> "normal"; PowerManager.THERMAL_STATUS_LIGHT -> "light"; PowerManager.THERMAL_STATUS_MODERATE -> "moderate"; PowerManager.THERMAL_STATUS_SEVERE -> "severe"; PowerManager.THERMAL_STATUS_CRITICAL -> "critical"; else -> "shutdown" })
        }
        // network
        val net = JSONObject()
        (c.getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager)?.let { cm ->
            cm.getNetworkCapabilities(cm.activeNetwork)?.let { nc ->
                net.put("type", when {
                    nc.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "Wi-Fi"
                    nc.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "Mobile data"
                    nc.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> "Ethernet"
                    else -> "Other"
                }).put("vpn", nc.hasTransport(NetworkCapabilities.TRANSPORT_VPN)).put("metered", !nc.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED))
                    .put("downKbps", nc.linkDownstreamBandwidthKbps).put("upKbps", nc.linkUpstreamBandwidthKbps)
                    .put("validated", nc.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED))
                // With the VPN on, the active network is the VPN and does not say Wi-Fi: look for the
                // Wi-Fi network under it, so Monitor still shows the signal and link speed
                @Suppress("DEPRECATION")
                val wifiCaps = if (nc.hasTransport(NetworkCapabilities.TRANSPORT_WIFI)) nc
                    else cm.allNetworks.mapNotNull { cm.getNetworkCapabilities(it) }.firstOrNull { it.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) && !it.hasTransport(NetworkCapabilities.TRANSPORT_VPN) }
                if (wifiCaps != null) {
                    if (!nc.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) && !nc.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR)) net.put("type", "Wi-Fi")
                    @Suppress("DEPRECATION")
                    val w = (wifiCaps.transportInfo as? android.net.wifi.WifiInfo)?.takeIf { it.rssi > -127 }
                        ?: (c.applicationContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager)?.connectionInfo
                    if (w != null && w.rssi > -127) {
                        net.put("rssi", w.rssi).put("ghz", if (w.frequency > 5900) "6" else if (w.frequency > 4900) "5" else if (w.frequency > 0) "2.4" else "")
                        if (w.linkSpeed > 0) net.put("linkMbps", w.linkSpeed)
                        if (w.rxLinkSpeedMbps > 0) net.put("rxMbps", w.rxLinkSpeedMbps)
                    }
                    if (wifiCaps.signalStrength != NetworkCapabilities.SIGNAL_STRENGTH_UNSPECIFIED && !net.has("rssi")) net.put("rssi", wifiCaps.signalStrength)
                }
            } ?: net.put("type", "None")
        }
        val rx = TrafficStats.getTotalRxBytes(); val tx = TrafficStats.getTotalTxBytes(); val now = System.currentTimeMillis()
        if (prevAt > 0 && rx >= prevRx && tx >= prevTx && now > prevAt) { val s = (now - prevAt) / 1000.0; net.put("rx", (rx - prevRx) / s).put("tx", (tx - prevTx) / s) }
        prevRx = rx; prevTx = tx; prevAt = now
        val uid = android.os.Process.myUid()
        net.put("appRx", TrafficStats.getUidRxBytes(uid)).put("appTx", TrafficStats.getUidTxBytes(uid))
        o.put("network", net)
        // after 1.0.3: what Fast capture can send from this phone (viewers offer only that)
        try { o.put("capture", ScreenDup.caps()) } catch (_: Exception) {}
        // how it reaches the site
        o.put("site", JSONObject().put("path", AppState.path).put("via", AppState.conn?.nodeId?.let { AppState.nodeName(it) } ?: "")
            .put("vpn", Vpn.state))
        return o
    }

    /** Samples and sends the report; quiet when it cannot. */
    suspend fun report() {
        val s = try { sample(AppState.ctx) } catch (_: Exception) { return }
        last = s
        try { AppState.api("POST", "/api/phone/metrics", s) } catch (_: Exception) {}
    }

    /**
     * Reports only when somebody looks at this phone on Monitor (0.6.9): every 10 minutes
     * while they do, or at once after "Update now". Asked once a minute while the app is open;
     * in the background the site's push channel asks instead (see PushService).
     */
    suspend fun maybeReport() {
        val want = try { AppState.api("GET", "/api/phone/want") } catch (_: Exception) { return }
        ScreenShare.onWant(AppState.ctx, want)
        PhoneFs.onWant(AppState.ctx, want, AppState.conn)
        if (want.optBoolean("send")) report()
    }

    /**
     * While the app is open (0.7.0): waits at the site for a request (up to 15 s at a time), so
     * someone asking for this phone's screen gets the question on the phone at once. Before,
     * the app asked once a minute and the viewer could wait that long.
     */
    suspend fun watchLoop() {
        while (true) {
            if (!AppState.foreground || AppState.conn == null) { kotlinx.coroutines.delay(2000); continue }
            val t0 = System.currentTimeMillis()
            val want = try { AppState.api("GET", "/api/phone/want?wait=1") } catch (_: Exception) { kotlinx.coroutines.delay(10_000); continue }
            ScreenShare.onWant(AppState.ctx, want)
            PhoneFs.onWant(AppState.ctx, want, AppState.conn)
            if (want.optBoolean("send")) try { report() } catch (_: Exception) {}
            // a device older than 0.7.0 answers at once: do not ask in a tight loop
            val took = System.currentTimeMillis() - t0
            if (took < 5000) kotlinx.coroutines.delay(10_000 - took)
        }
    }

    /** The same from the push service, which has its own connection to the site. */
    suspend fun maybeReportVia(c: Context, conn: SiteConn) {
        try {
            val want = conn.call("GET", "/api/phone/want")
            ScreenShare.onWant(c, want)
            PhoneFs.onWant(c, want, conn)
            if (!want.optBoolean("send")) return
            val s = sample(c); last = s
            conn.call("POST", "/api/phone/metrics", s)
        } catch (_: Exception) {}
    }
}
