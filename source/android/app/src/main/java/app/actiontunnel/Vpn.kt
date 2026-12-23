package app.actiontunnel

import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.foundation.clickable
import android.content.Intent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Shield
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material3.Icon
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wireguard.android.backend.GoBackend
import com.wireguard.android.backend.Tunnel
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import org.json.JSONObject

/** The VPN's own choices, kept on the phone. */
object VpnPrefs {
    /** route internet traffic through the relay holder, not only the home network */
    var all: Boolean get() = Store.str("vpnAll", "").isNotEmpty(); set(v) = Store.putStr("vpnAll", if (v) "1" else "")
    var tcp: Boolean get() = Store.bool("vpnTcp", true); set(v) = Store.putBool("vpnTcp", v)
    var udp: Boolean get() = Store.bool("vpnUdp", true); set(v) = Store.putBool("vpnUdp", v)
    /** connect over TCP instead of UDP, for networks that block UDP */
    var overTcp: Boolean get() = Store.bool("vpnOverTcp", false); set(v) = Store.putBool("vpnOverTcp", v)
    /** the user wants it on (it comes back after the app restarts) */
    var wanted: Boolean get() = Store.str("vpnOn", "") == "1"; set(v) = Store.putStr("vpnOn", if (v) "1" else "")
}

object Vpn {
    var state by mutableStateOf("off") // off, connecting, on, error
    var detail by mutableStateOf("")
    var warning by mutableStateOf("")
    var info by mutableStateOf(JSONObject())
    var rx by mutableStateOf(0L)
    var tx by mutableStateOf(0L)
    var handshake by mutableStateOf(0L)
    var endpoint by mutableStateOf("")

    private val lock = Mutex()
    /** bumped by every connect and disconnect: a connect that finishes after the user switched off is undone */
    @Volatile private var gen = 0
    /** false once disconnect() is called, checked under lock before bringing the tunnel back up */
    @Volatile private var wanted = false
    private var upAt = 0L
    private var tried = mutableListOf<String>()
    private var priv = ""
    private var relay: VpnTcpRelay? = null
    /** "UDP" or "TCP": how the tunnel up now reaches the Cluster Master */
    private val proto get() = if (relay != null) "TCP" else "UDP"

    private val backend by lazy { GoBackend(AppState.ctx) }
    private val tunnel = object : Tunnel {
        override fun getName() = "actiontunnel"
        override fun onStateChange(newState: Tunnel.State) {
            // a switch to another address goes down and up again: only report the end state
            if (newState == Tunnel.State.DOWN && !lock.isLocked) { state = "off"; handshake = 0 }
        }
    }

    private fun keys(): Pair<String, String> {
        // the private key never leaves the phone; kept sealed by the Android Keystore
        var p = Store.str("vpnPriv", "").let { if (it.isEmpty()) "" else Vault.open(it) ?: "" }
        if (p.isEmpty()) {
            val kp = com.wireguard.crypto.KeyPair()
            p = kp.privateKey.toBase64(); Store.putStr("vpnPriv", Vault.seal(p))
        }
        val pub = com.wireguard.crypto.KeyPair(com.wireguard.crypto.Key.fromBase64(p)).publicKey.toBase64()
        return p to pub
    }

    /** Addresses to try, best first: at home the holder's LAN address, away its internet name, then the rest.
     *  A guess from what the app knows; [ordered] replaces it with a test before each connect. */
    private fun candidates(r: JSONObject): List<String> {
        val lan = r.a("lanEndpoints").strs()
        val pub = r.a("endpoints").strs().ifEmpty { listOf(r.s("endpoint")).filter { it.isNotEmpty() } }
        val home = AppState.atHome() && (AppState.path == "LAN" || AppState.conn?.addr?.let { isPrivate(it) } == true)
        return (if (home) lan + pub else pub + lan).distinct()
    }

    /** The order worked out by [ordered] for the current network; what watch() walks through. */
    private var order = listOf<String>()
    fun orderNow(): List<String> = order
    private fun next(): String? = order.ifEmpty { candidates(info) }.firstOrNull { it !in tried }
    private fun best(): String? = order.ifEmpty { candidates(info) }.firstOrNull()

    /**
     * 0.9.10: test, don't guess. The first try used to fail and the second work: the order came
     * from how the app happened to reach the site (path "LAN" or a private address). At home,
     * after a switch from mobile data or with the app connected by the internet name, it tried
     * the internet name first, which a home router often doesn't loop back for UDP; away, with
     * a stale path, it tried the home address first. Each wrong guess cost 15 to 30 seconds.
     *
     * Now, on Wi-Fi or Ethernet, the Cluster Master's own port is asked at each of its home
     * addresses (the app is outside the tunnel, so it sees the real network). Addresses that
     * answer go first, the one on the phone's own network before one behind a router; if none
     * answers the phone is away and the internet name goes first. On mobile data the internet
     * name goes first. Takes at most 1.5 seconds.
     */
    private suspend fun ordered(r: JSONObject): List<String> {
        val lan = r.a("lanEndpoints").strs()
        val web = r.a("lanWeb").strs()
        val pub = r.a("endpoints").strs().ifEmpty { listOf(r.s("endpoint")).filter { it.isNotEmpty() } }
        if (!AppState.onWifi() || lan.isEmpty()) return (pub + lan).distinct()
        val cl = AppState.conn?.client ?: return candidates(r)
        if (web.size != lan.size) return candidates(r) // a Cluster Master before 0.9.10
        val probe = cl.newBuilder().connectTimeout(1500, java.util.concurrent.TimeUnit.MILLISECONDS)
            .readTimeout(1500, java.util.concurrent.TimeUnit.MILLISECONDS).callTimeout(1800, java.util.concurrent.TimeUnit.MILLISECONDS).build()
        val site = r.s("siteId")
        val answered = withContext(Dispatchers.IO) {
            kotlinx.coroutines.coroutineScope {
                web.mapIndexed { i, w ->
                    async {
                        try {
                            probe.newCall(okhttp3.Request.Builder().url("https://$w/api/status").build()).execute().use { res ->
                                val o = JSONObject(res.body?.string() ?: "{}")
                                if (res.isSuccessful && (site.isEmpty() || o.s("siteId") == site)) i else null
                            }
                        } catch (_: Exception) { null }
                    }
                }.awaitAll().filterNotNull()
            }
        }
        if (answered.isEmpty()) return (pub + lan).distinct()
        val ok = answered.map { lan[it] }.sortedBy { if (sameNet(it)) 0 else 1 }
        return (ok + pub + lan).distinct()
    }

    /** The address is on a network the phone is on itself (no router between). */
    private fun sameNet(hostPort: String): Boolean = try {
        val a = java.net.InetAddress.getByName(hostPort.substringBeforeLast(':').trim('[', ']'))
        val cm = AppState.ctx.getSystemService(android.net.ConnectivityManager::class.java)
        val lp = cm.getLinkProperties(cm.activeNetwork)
        fun toInt(x: java.net.InetAddress) = x.address.fold(0) { acc, b -> (acc shl 8) or (b.toInt() and 0xff) }
        lp?.linkAddresses?.any { la ->
            val bits = la.prefixLength.coerceIn(8, 32)
            val mask = if (bits == 32) -1 else ((-1) shl (32 - bits))
            la.address is java.net.Inet4Address && a is java.net.Inet4Address && (toInt(la.address) and mask) == (toInt(a) and mask)
        } == true
    } catch (_: Exception) { false }

    /** Registers this phone's key with the account, takes the current holder's settings and starts the tunnel.
     *  Any failure takes the tunnel down again: before 0.6.2 a failed reconnect left Android's VPN up
     *  (all traffic captured, nothing passing) while the screen said "Not connected" with the switch off. */
    suspend fun connect(auto: Boolean = false) = lock.withLock {
        if (auto && (!wanted || !VpnPrefs.wanted)) return@withLock
        if (!auto) wanted = true
        val my = ++gen
        state = "connecting"; detail = "Getting the settings…"; warning = ""; tried.clear()
        try {
            // from the app the permission is asked in its window; from the tile or widget it was given already
            val allowed = Act.vpn?.invoke() ?: (android.net.VpnService.prepare(AppState.ctx) == null)
            if (!allowed) { down(); state = "off"; detail = "Android didn't allow the VPN"; return@withLock }
            val (p, pub) = keys(); priv = p
            val r = AppState.api("POST", "/api/vpn/peer", jobj("pub" to pub, "name" to phoneName(), "all" to VpnPrefs.all,
                "tcp" to VpnPrefs.tcp, "udp" to VpnPrefs.udp))
            if (my != gen || !wanted) return@withLock
            info = r
            if (VpnPrefs.overTcp && !r.b("tcpTransport"))
                throw ApiError(0, "Update Action Tunnel on ${r.s("holderName")} to connect over TCP, or choose UDP below.")
            detail = "Finding the best way to ${r.s("holderName").ifEmpty { "the Cluster Master" }}…"
            order = ordered(r)
            if (my != gen || !wanted) return@withLock
            val ep = order.firstOrNull()
                ?: throw ApiError(0, "${r.s("holderName")} has no internet name or address yet. Set it up in Settings › Connection on ${r.s("holderName")}.")
            up(ep)
            if (my != gen || !wanted) { down(); return@withLock }
            VpnPrefs.wanted = true
            state = "on"; detail = "Trying ${r.s("holderName")} at $ep…"
        } catch (e: Exception) {
            if (my == gen) { down(); state = "error"; detail = e.message ?: e.javaClass.simpleName; handshake = 0; endpoint = "" }
        } finally { VpnQuick.refresh(AppState.ctx) }
    }

    /** True while Android's VPN is up for this app, whatever the screen thinks. */
    fun isUp(): Boolean = try { backend.getState(tunnel) == Tunnel.State.UP } catch (_: Exception) { false }

    private suspend fun up(ep: String) {
        val r = info
        // DNS: the holder answers name lookups inside the tunnel (0.6.2). The app itself stays out of
        // the tunnel, so it can always reach the site to reconnect or switch off.
        val dns = r.s("dns").ifEmpty { "100.88.0.1" }
        relay?.close(); relay = null
        if (VpnPrefs.overTcp) relay = withContext(Dispatchers.IO) { VpnTcpRelay(ep) }
        val to = relay?.let { "127.0.0.1:${it.port}" } ?: ep
        val conf = "[Interface]\nPrivateKey = $priv\nAddress = ${r.s("address")}\nDNS = $dns\nMTU = ${r.i("mtu", 1280)}\n" +
            "ExcludedApplications = ${AppState.ctx.packageName}\n\n[Peer]\nPublicKey = ${r.s("serverPub")}\n" +
            "AllowedIPs = ${r.a("allowed").strs().joinToString(", ")}\nEndpoint = $to\nPersistentKeepalive = 25\n"
        val cfg = com.wireguard.config.Config.parse(conf.byteInputStream())
        withContext(Dispatchers.IO) { backend.setState(tunnel, Tunnel.State.UP, cfg) }
        endpoint = ep; tried += ep; upAt = System.currentTimeMillis(); handshake = 0; rx = 0; tx = 0
    }

    private suspend fun down() {
        relay?.close(); relay = null
        try { withContext(Dispatchers.IO) { backend.setState(tunnel, Tunnel.State.DOWN, null) } } catch (_: Exception) {}
        // make sure Android's VPN (the key icon) is gone, even if the library kept its service
        try { AppState.ctx.stopService(Intent(AppState.ctx, GoBackend.VpnService::class.java)) } catch (_: Exception) {}
    }

    /** Switches off at once, and stays off until switched on again. */
    suspend fun disconnect() {
        wanted = false
        gen++
        VpnPrefs.wanted = false
        down() // at once, even while a connect is still waiting for the site
        lock.withLock {
            wanted = false
            VpnPrefs.wanted = false
            down()
            state = "off"; detail = ""; warning = ""; handshake = 0; endpoint = ""
        }
        VpnQuick.refresh(AppState.ctx)
    }

    /** A handshake older than this means the path is gone. WireGuard renews it every 2 minutes
     *  while traffic or keepalives flow, so an older one is from before the network changed (0.7.5). */
    private const val STALE_MS = 180_000L
    private fun fresh() = handshake > 0 && System.currentTimeMillis() - handshake < STALE_MS
    private var retryAt = 0L
    private var failures = 0
    @Volatile private var changedAt = 0L
    private var loop: kotlinx.coroutines.Job? = null

    /**
     * Runs for as long as the VPN is wanted, in the app's own scope, so it keeps working with no
     * screen open (0.7.5). Before, the watch ran only on the VPN screen or the main window, and a
     * failed connect ("error") was never retried: after Wi-Fi to mobile data the tunnel stayed
     * pointed at the home address.
     */
    fun startLoop() {
        if (loop?.isActive == true) return
        wanted = VpnPrefs.wanted
        loop = AppState.scope.launch {
            while (true) {
                try {
                    when {
                        !VpnPrefs.wanted || !wanted -> {}
                        state == "on" -> watch()
                        (state == "off" || state == "error") && Store.site()?.token?.isNotEmpty() == true &&
                            System.currentTimeMillis() >= retryAt -> {
                            connect(auto = true)
                            if (state == "error") { failures++; retryAt = System.currentTimeMillis() + minOf(300_000L, 10_000L shl minOf(failures, 5)) }
                            else { failures = 0; retryAt = 0 }
                        }
                    }
                } catch (_: Exception) {}
                // 0.9.10: while waiting for the first handshake, look every 2 s
                kotlinx.coroutines.delay(if (state == "on" && !fresh() && wanted && VpnPrefs.wanted) 2_000 else 10_000)
            }
        }
    }

    /** The phone moved to another network: take the best address for the new one at once. */
    suspend fun onNetworkChanged() {
        if (!wanted || !VpnPrefs.wanted) return
        val now = System.currentTimeMillis()
        if (now - changedAt < 5_000) return // the kind and the network change together: once is enough
        changedAt = now
        failures = 0; retryAt = 0
        val my = gen
        if (state != "on") { if (state == "error") connect(auto = true); return }
        kotlinx.coroutines.delay(2000) // let the new network settle
        lock.withLock {
            if (!wanted || !VpnPrefs.wanted || my != gen || state != "on") return@withLock
            tried.clear()
            order = ordered(info)
            val best = best() ?: return@withLock
            detail = "The network changed. Reconnecting to ${info.s("holderName").ifEmpty { "the Cluster Master" }} at $best…"
            try { up(best) } catch (e: Exception) { detail = e.message ?: "" }
        }
    }

    private var repairAt = 0L
    private var relayCheckAt = 0L

    /**
     * 0.9.4: no handshake from the internet address. A handshake the router drops never reaches
     * the Cluster Master, so it can't see that its port forward is gone (a router restart, or a
     * UPnP lease that ran out). The site's HTTPS still works, so tell it there: the Cluster Master
     * checks its UPnP mapping for UDP 47112 and makes it again. WireGuard keeps retrying, so the
     * tunnel comes up by itself once the port is open. At most once a minute.
     */
    private fun askToOpenPort() {
        val now = System.currentTimeMillis()
        if (now - repairAt < 60_000 || endpoint !in info.a("endpoints").strs()) return
        repairAt = now
        val holder = info.s("holder")
        AppState.scope.launch {
            try {
                val r = AppState.api("POST", "/api/vpn/repair", null, node = holder.ifEmpty { null })
                if (r.optBoolean("remapped") && state == "on" && !fresh())
                    detail = "${info.s("holderName").ifEmpty { "The Cluster Master" }} opened port ${info.i("port", 47112)} on the router again. Retrying…"
            } catch (_: Exception) {}
        }
    }

    /** Applies a changed option: a quick reconnect when on. */
    suspend fun reapply() { if (wanted && (state == "on" || state == "connecting")) connect(auto = true) }

    /**
     * While on: traffic counters, a switch to the next address when the holder does not
     * answer, and a reconnect when the relay moved to another device.
     */
    suspend fun watch() {
        if (!wanted || !VpnPrefs.wanted || state != "on" || lock.isLocked) return
        val my = gen
        try {
            val s = withContext(Dispatchers.IO) { backend.getStatistics(tunnel) }
            rx = s.totalRx(); tx = s.totalTx()
            val pk = info.s("serverPub")
            if (pk.isNotEmpty()) s.peer(com.wireguard.crypto.Key.fromBase64(pk))?.let { handshake = it.latestHandshakeEpochMillis() }
        } catch (_: Exception) {}
        val holderName = info.s("holderName").ifEmpty { "the Cluster Master" }
        if (AppState.settling()) upAt = maxOf(upAt, System.currentTimeMillis() - 10_000) // just came back: 5 more seconds
        val waited = System.currentTimeMillis() - upAt
        // 0.9.10: 10 s, checked every 2 s (was 15 s checked every 10 s, so 20 to 30 s): WireGuard
        // sends its first handshake at once and tries again after 5 s
        if (!fresh() && waited > 10_000) {
            askToOpenPort()
            val next = next()
            val holder = info.s("holderName").ifEmpty { "the Cluster Master" }
            val port = info.i("port", 47112)
            if (next != null) lock.withLock {
                if (!wanted || !VpnPrefs.wanted || my != gen || state != "on") return@withLock
                detail = "No answer at $endpoint. Trying $next…"
                try { up(next) } catch (e: Exception) { detail = e.message ?: "" }
            } else {
                warning = "$holder isn't answering on $proto $port at any address. Away from home, the router has to pass $proto $port to $holder " +
                    "(port forwarding, or UPnP on the router; behind two routers, on both). On a Synology, also allow it in Control Panel › Security › Firewall. " +
                    "Diagnostics below shows whether anything arrives at $holder." +
                    if (relay == null) " If this network blocks UDP, choose TCP under Connect over." else ""
                // back to the best address (the internet name away from home) and start over in a minute
                if (System.currentTimeMillis() - upAt > 60_000) lock.withLock {
                    if (!wanted || !VpnPrefs.wanted || my != gen || state != "on") return@withLock
                    tried.clear()
                    order = ordered(info) // the network may have changed in that minute
                    val first = best() ?: return@withLock
                    try { up(first); detail = "Trying $holder at $first again…" } catch (e: Exception) { detail = e.message ?: "" }
                }
            }
        } else if (fresh()) { warning = ""; detail = "Connected through $holderName ($endpoint)"; VpnQuick.refresh(AppState.ctx) }
        // the relay check below asks the site: every 10 s, not on each quick look while connecting
        val now = System.currentTimeMillis()
        if (now - relayCheckAt < 9_000) return
        relayCheckAt = now
        try {
            val v = AppState.api("GET", "/api/vpn")
            if (!wanted || !VpnPrefs.wanted || my != gen) return
            if (v.s("holder").isNotEmpty() && info.s("holder").isNotEmpty() && v.s("holder") != info.s("holder")) {
                detail = "The relay moved to ${v.s("holderName")}. Reconnecting…"; connect(auto = true)
            }
            // 0.8.6: a Master Recovery gave the Cluster Master a new VPN key
            else if (v.s("serverPub").isNotEmpty() && info.s("serverPub").isNotEmpty() && v.s("serverPub") != info.s("serverPub")) {
                detail = "The Cluster Master has a new VPN key. Reconnecting…"; connect(auto = true)
            }
        } catch (_: Exception) {}
    }
}

/** Everything needed to tell why the VPN connects but reaches nothing: the phone's side and the holder's. */
suspend fun vpnDiagnostics(): String {
    val sb = StringBuilder()
    sb.append("Action Tunnel VPN diagnostics  ").append(java.text.DateFormat.getDateTimeInstance().format(java.util.Date())).append('\n')
    sb.append("app ").append(BuildConfigVersion).append(", Android ").append(android.os.Build.VERSION.RELEASE)
        .append(", ").append(android.os.Build.MANUFACTURER).append(' ').append(android.os.Build.MODEL).append('\n')
    sb.append("\n[phone]\nstate=").append(Vpn.state).append(" androidVpnUp=").append(Vpn.isUp()).append(" wanted=").append(VpnPrefs.wanted).append('\n')
    sb.append("detail=").append(Vpn.detail).append('\n')
    if (Vpn.warning.isNotEmpty()) sb.append("warning=").append(Vpn.warning).append('\n')
    sb.append("order=").append(Vpn.orderNow()).append('\n')
    sb.append("endpoint=").append(Vpn.endpoint).append(" handshake=").append(if (Vpn.handshake > 0) ago(Vpn.handshake / 1000) else "none")
        .append(" rx=").append(Vpn.rx).append(" tx=").append(Vpn.tx).append('\n')
    sb.append("allTraffic=").append(VpnPrefs.all).append(" tcp=").append(VpnPrefs.tcp).append(" udp=").append(VpnPrefs.udp).append(" overTcp=").append(VpnPrefs.overTcp).append('\n')
    sb.append("onWifi=").append(AppState.onWifi()).append(" path=").append(AppState.path).append(" siteAddr=").append(AppState.conn?.addr ?: "").append('\n')
    try {
        val cm = AppState.ctx.getSystemService(android.net.ConnectivityManager::class.java)
        cm.allNetworks.forEach { n ->
            val lp = cm.getLinkProperties(n); val nc = cm.getNetworkCapabilities(n)
            val kind = when {
                nc == null -> "?"; nc.hasTransport(android.net.NetworkCapabilities.TRANSPORT_VPN) -> "vpn"
                nc.hasTransport(android.net.NetworkCapabilities.TRANSPORT_WIFI) -> "wifi"
                nc.hasTransport(android.net.NetworkCapabilities.TRANSPORT_CELLULAR) -> "mobile"; else -> "other" }
            sb.append("net ").append(kind).append(' ').append(lp?.interfaceName ?: "").append(" addrs=")
                .append(lp?.linkAddresses?.joinToString(",") ?: "").append(" dns=").append(lp?.dnsServers?.joinToString(",") { it.hostAddress ?: "" } ?: "")
                .append(" privateDns=").append(if (lp?.isPrivateDnsActive == true) (lp.privateDnsServerName ?: "auto") else "off").append('\n')
        }
    } catch (e: Exception) { sb.append("networks: ").append(e.message).append('\n') }
    val i = Vpn.info
    if (i.length() > 0) sb.append("config address=").append(i.s("address")).append(" dns=").append(i.s("dns")).append(" allowed=").append(i.a("allowed").strs())
        .append(" endpoints=").append(i.a("endpoints").strs()).append(" lan=").append(i.a("lanEndpoints").strs()).append(" mtu=").append(i.i("mtu", 0)).append('\n')
    val holder = i.s("holder").ifEmpty { try { AppState.api("GET", "/api/vpn").s("holder") } catch (_: Exception) { "" } }
    sb.append("\n[Cluster Master]\n")
    try {
        val d = AppState.api("GET", "/api/vpn/diag", node = holder.ifEmpty { null })
        sb.append(d.toString(2)).append('\n')
    } catch (e: Exception) { sb.append("could not ask the holder: ").append(e.message).append('\n') }
    return sb.toString()
}

@Composable
fun VpnDiagDialog(onDone: () -> Unit) {
    val ctx = androidx.compose.ui.platform.LocalContext.current
    var text by remember { mutableStateOf("") }
    androidx.compose.runtime.LaunchedEffect(Unit) { text = try { vpnDiagnostics() } catch (e: Exception) { "Failed: ${e.message}" } }
    AppDialog(onDone, confirmButton = {
        androidx.compose.material3.TextButton({
            val i = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_SUBJECT, "Action Tunnel VPN diagnostics").putExtra(Intent.EXTRA_TEXT, text)
            ctx.startActivity(Intent.createChooser(i, "Share the diagnostics").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        }, enabled = text.isNotEmpty()) { Text("Share") }
    }, dismissButton = {
        Row {
            androidx.compose.material3.TextButton({
                val cb = ctx.getSystemService(android.content.ClipboardManager::class.java)
                cb.setPrimaryClip(android.content.ClipData.newPlainText("VPN diagnostics", text))
            }, enabled = text.isNotEmpty()) { Text("Copy") }
            androidx.compose.material3.TextButton(onDone) { Text("Close") }
        }
    }, title = { Text("VPN diagnostics") }, text = {
        if (text.isEmpty()) Text("Asking the phone and the Cluster Master…", color = muted())
        else Column(Modifier.heightIn(max = 420.dp).verticalScroll(rememberScrollState())) {
            SelectionContainer { Text(text, fontSize = 11.sp, fontFamily = androidx.compose.ui.text.font.FontFamily.Monospace) }
        }
    })
}

@Composable
fun VpnScreen() {
    var all by remember { mutableStateOf(VpnPrefs.all) }
    var tcp by remember { mutableStateOf(VpnPrefs.tcp) }
    var udp by remember { mutableStateOf(VpnPrefs.udp) }
    var overTcp by remember { mutableStateOf(VpnPrefs.overTcp) }
    var certs by remember { mutableStateOf(false) } // rolled up on every visit
    var status by remember { mutableStateOf(JSONObject()) }
    var diag by remember { mutableStateOf(false) }
    var up by remember { mutableStateOf(false) }
    Every(5000) { Vpn.watch(); up = Vpn.isUp(); try { status = AppState.api("GET", "/api/vpn") } catch (_: Exception) {} }
    if (diag) VpnDiagDialog { diag = false }
    var dnsFix by remember { mutableStateOf(false) }
    if (dnsFix) DnsFixDialog { dnsFix = false }
    val holder = status.s("holderName").ifEmpty { Vpn.info.s("holderName").ifEmpty { "the Cluster Master" } }
    fun apply() = AppState.scope.launchSafe { Vpn.reapply() }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        item {
            Card(padding = 16) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Icon(Icons.Outlined.Shield, null, Modifier.size(32.dp), tint = when {
                        Vpn.state == "on" && Vpn.handshake > 0 -> good(); Vpn.state == "on" -> warnC(); else -> muted() }); Gap(12)
                    Column(Modifier.weight(1f)) {
                        Text(when {
                            Vpn.state == "on" && Vpn.handshake == 0L -> "Waiting for $holder"
                            Vpn.state == "on" -> "Connected"; Vpn.state == "connecting" -> "Connecting…"; Vpn.state == "error" -> "Not connected"; else -> "Off"
                        }, fontWeight = FontWeight.SemiBold, fontSize = 18.sp)
                        Text(Vpn.detail.ifEmpty { "Use Action Tunnel and reach your home devices from anywhere, through $holder." }, color = if (Vpn.state == "error") crit() else muted(), fontSize = 13.sp)
                    }
                    // on while Android's VPN is up in any state, so switching off always takes it down
                    val isOn = Vpn.state == "on" || Vpn.state == "connecting" || up
                    Switch(isOn, { on -> AppState.scope.launchSafe { if (on) Vpn.connect() else { Vpn.disconnect(); up = Vpn.isUp() } } },
                        enabled = status.b("allowed") || isOn || Vpn.state != "off")
                }
                if (Vpn.state == "on") {
                    Spacer(Modifier.size(8.dp))
                    Rows {
                        KV("Address", Vpn.info.s("address"))
                        KV("Server", Vpn.endpoint)
                        KV("Traffic", "↓ ${bytes(Vpn.rx)}   ↑ ${bytes(Vpn.tx)}")
                        KV("Last handshake", if (Vpn.handshake > 0) ago(Vpn.handshake / 1000) else "none yet", if (Vpn.handshake > 0) good() else warnC())
                    }
                }
            }
        }
        if (Vpn.warning.isNotEmpty()) item { Banner(Vpn.warning, warnC()) }
        item {
            Card(padding = 14) {
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text("Connect over", fontWeight = FontWeight.Medium)
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        fun pick(t: Boolean) { if (t != overTcp) { overTcp = t; VpnPrefs.overTcp = t; apply() } }
                        FilterChip(!overTcp, { pick(false) }, { Text("UDP") })
                        FilterChip(overTcp, { pick(true) }, { Text("TCP") })
                    }
                    Text(if (overTcp) "TCP: for networks that block UDP. Slower, so go back to UDP when you can."
                        else "UDP: the faster way. Choose TCP if the VPN won't connect on a network, such as some hotel or work Wi-Fi.",
                        color = muted(), fontSize = 12.sp)
                }
            }
        }
        item {
            Card(padding = 14) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        // what the switch does, in plain words (0.6.6)
                        Text("Send all internet traffic through $holder", fontWeight = FontWeight.Medium)
                        Text(if (all) "On: everything this phone sends (browsing, other apps) goes through the tunnel and out to the internet from home, as if you were there. Useful on public Wi-Fi; slower, and it uses your home upload."
                            else "Off: only Action Tunnel and your home devices (their home addresses) go through the tunnel. Browsing and other apps use this phone's own connection, as usual.",
                            color = muted(), fontSize = 12.sp)
                    }
                    Gap(12)
                    Switch(all, { all = it; VpnPrefs.all = it; apply() })
                }
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text("Traffic allowed inside the tunnel", fontWeight = FontWeight.Medium)
                    Text("What your apps send, whichever way you connect. Action Tunnel itself always needs TCP.", color = muted(), fontSize = 12.sp)
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        FilterChip(tcp, { if (udp || !tcp) { tcp = !tcp; VpnPrefs.tcp = tcp; apply() } }, { Text("TCP") })
                        FilterChip(udp, { if (tcp || !udp) { udp = !udp; VpnPrefs.udp = udp; apply() } }, { Text("UDP") })
                    }
                    Text(when {
                        tcp && udp -> "Both: Action Tunnel, web pages, file shares, games and calls all work."
                        tcp -> "TCP only: Action Tunnel, web pages, file shares and remote desktop work; calls, games and streaming that need UDP don't. Name lookups still pass."
                        else -> "UDP only: calls, games and streaming work; Action Tunnel's commands and transfers, web pages and file shares don't go through the tunnel."
                    }, color = muted(), fontSize = 12.sp)
                }
            }
        }
        if (status.b("siteOff")) item { Banner("The VPN is off for this cluster (Settings › Connection).", warnC()) }
        else if (status.has("allowed") && !status.b("allowed")) item { Banner("The VPN is off for your account. Ask the master to turn it on.", warnC()) }
        if (status.has("reachable") && !status.b("reachable")) item { Banner("$holder doesn't have an internet name yet, so the VPN only connects at home. Set it up in Settings › Connection on $holder.", warnC()) }
        // 0.7.9: the two checks side by side, one size, short names
        item {
            androidx.compose.foundation.layout.Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                IconLabelButton(Icons.Outlined.Shield, "Diagnostics", Modifier.weight(1f)) { diag = true }
                IconLabelButton(Icons.Outlined.Dns, "DNS & certificate", Modifier.weight(1f)) { dnsFix = true }
            }
        }
        item { CertPolicyCard(certs) { certs = !certs } }
        item {
            Text("The VPN uses WireGuard to $holder on port ${status.i("port", 47112)}, and signs in with your Action Tunnel account. " +
                "If your router doesn't open the port by itself (UPnP), forward ${status.i("port", 47112)} (UDP and TCP) to $holder.", color = muted(), fontSize = 12.sp)
        }
    }
}


/**
 * Certificates (0.7.6): what the VPN and the app accept when the cluster's address answers with
 * a certificate that is not one of its devices' own (fingerprints are obtained from the cluster
 * automatically, and those always work).
 */
@Composable
fun CertPolicyCard(open: Boolean, toggle: () -> Unit) {
    var pub by remember { mutableStateOf(CertPolicy.publicCa) }
    var self by remember { mutableStateOf(CertPolicy.selfSigned) }
    var exp by remember { mutableStateOf(CertPolicy.expired) }
    var any by remember { mutableStateOf(CertPolicy.any) }
    var learned by remember { mutableStateOf(CertPolicy.learned) }
    Card(padding = 16) {
        Row(Modifier.fillMaxWidth().clickable(onClick = toggle), verticalAlignment = Alignment.CenterVertically) {
            Text("Certificates", fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
            Icon(if (open) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore, if (open) "Roll up" else "Open", tint = muted())
        }
        if (!open) return@Card
        Text("Your devices' own certificates are obtained from the cluster automatically and always work. These are for an internet name that ends somewhere else first (a router or a reverse proxy) or a certificate that ran out.", color = muted(), fontSize = 12.sp)
        @Composable fun opt(v: Boolean, label: String, set: (Boolean) -> Unit) = Row(verticalAlignment = Alignment.CenterVertically) {
            androidx.compose.material3.Checkbox(v, { set(it) }); Text(label, fontSize = 13.sp, modifier = Modifier.weight(1f)) }
        opt(pub, "Accept a certificate from a public authority (such as Let's Encrypt) for the name") { pub = it; CertPolicy.publicCa = it }
        opt(self, "Accept a self-signed certificate (remembered the first time)") { self = it; CertPolicy.selfSigned = it }
        opt(exp, "Accept an expired certificate") { exp = it; CertPolicy.expired = it }
        opt(any, "Accept whatever certificate the server sends (remembered)") { any = it; CertPolicy.any = it }
        if (self || exp || any) Text("The connection stays encrypted, but the app can no longer tell for sure that it reaches your own cluster. Use these only for a server you control.", color = warnC(), fontSize = 12.sp)
        if (learned.isNotEmpty()) {
            Text("Accepted so far", fontSize = 12.sp, fontWeight = FontWeight.Medium)
            learned.forEach { f -> Row(verticalAlignment = Alignment.CenterVertically) {
                Text(f.take(16) + "…" + f.takeLast(8), fontSize = 11.sp, fontFamily = androidx.compose.ui.text.font.FontFamily.Monospace, modifier = Modifier.weight(1f))
                androidx.compose.material3.TextButton({ CertPolicy.learned = CertPolicy.learned - f; learned = CertPolicy.learned }) { Text("Forget", fontSize = 12.sp) } } }
        }
    }
}
