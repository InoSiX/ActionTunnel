package app.actiontunnel

import android.content.Intent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Shield
import androidx.compose.material3.FilterChip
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
    private var upAt = 0L
    private var tried = mutableListOf<String>()
    private var priv = ""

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

    /** Addresses to try, best first: at home the holder's LAN address, away its internet name, then the rest. */
    private fun candidates(r: JSONObject): List<String> {
        val lan = r.a("lanEndpoints").strs()
        val pub = r.a("endpoints").strs().ifEmpty { listOf(r.s("endpoint")).filter { it.isNotEmpty() } }
        val home = AppState.onWifi() && (AppState.path == "LAN" || AppState.conn?.addr?.let { isPrivate(it) } == true)
        return (if (home) lan + pub else pub + lan).distinct()
    }

    /** Registers this phone's key with the account, takes the current holder's settings and starts the tunnel. */
    suspend fun connect() = lock.withLock {
        val my = ++gen
        state = "connecting"; detail = "Getting the settings…"; warning = ""; tried.clear()
        try {
            if (Act.vpn?.invoke() != true) { state = "off"; detail = "Android didn't allow the VPN"; return@withLock }
            val (p, pub) = keys(); priv = p
            val r = AppState.api("POST", "/api/vpn/peer", jobj("pub" to pub, "name" to phoneName(), "all" to VpnPrefs.all,
                "tcp" to VpnPrefs.tcp, "udp" to VpnPrefs.udp))
            if (my != gen) return@withLock
            info = r
            val ep = candidates(r).firstOrNull()
                ?: throw ApiError(0, "${r.s("holderName")} has no internet name or address yet. Set it up in Settings › Connection on ${r.s("holderName")}.")
            up(ep)
            if (my != gen) { down(); return@withLock }
            VpnPrefs.wanted = true
            state = "on"; detail = "Connected through ${r.s("holderName")} ($ep)"
        } catch (e: Exception) {
            if (my == gen) { state = "error"; detail = e.message ?: e.javaClass.simpleName }
        }
    }

    private suspend fun up(ep: String) {
        val r = info
        val conf = "[Interface]\nPrivateKey = $priv\nAddress = ${r.s("address")}\nMTU = ${r.i("mtu", 1280)}\n\n[Peer]\nPublicKey = ${r.s("serverPub")}\n" +
            "AllowedIPs = ${r.a("allowed").strs().joinToString(", ")}\nEndpoint = $ep\nPersistentKeepalive = 25\n"
        val cfg = com.wireguard.config.Config.parse(conf.byteInputStream())
        withContext(Dispatchers.IO) { backend.setState(tunnel, Tunnel.State.UP, cfg) }
        endpoint = ep; tried += ep; upAt = System.currentTimeMillis(); handshake = 0; rx = 0; tx = 0
    }

    private suspend fun down() {
        try { withContext(Dispatchers.IO) { backend.setState(tunnel, Tunnel.State.DOWN, null) } } catch (_: Exception) {}
        // make sure Android's VPN (the key icon) is gone, even if the library kept its service
        try { AppState.ctx.stopService(Intent(AppState.ctx, GoBackend.VpnService::class.java)) } catch (_: Exception) {}
    }

    /** Switches off at once, and stays off until switched on again. */
    suspend fun disconnect() {
        gen++
        VpnPrefs.wanted = false
        lock.withLock {
            down()
            state = "off"; detail = ""; warning = ""; handshake = 0; endpoint = ""
        }
    }

    /** Applies a changed option: a quick reconnect when on. */
    suspend fun reapply() { if (state == "on" || state == "connecting") connect() }

    /**
     * While on: traffic counters, a switch to the next address when the holder does not
     * answer, and a reconnect when the relay moved to another device.
     */
    suspend fun watch() {
        if (state != "on" || lock.isLocked) return
        try {
            val s = withContext(Dispatchers.IO) { backend.getStatistics(tunnel) }
            rx = s.totalRx(); tx = s.totalTx()
            val pk = info.s("serverPub")
            if (pk.isNotEmpty()) s.peer(com.wireguard.crypto.Key.fromBase64(pk))?.let { handshake = it.latestHandshakeEpochMillis() }
        } catch (_: Exception) {}
        val waited = System.currentTimeMillis() - upAt
        if (handshake == 0L && waited > 15_000) {
            val next = candidates(info).firstOrNull { it !in tried }
            val holder = info.s("holderName").ifEmpty { "the relay holder" }
            val port = info.i("port", 47112)
            if (next != null) lock.withLock {
                detail = "No answer at $endpoint. Trying $next…"
                try { up(next); detail = "Connected through $holder ($next)" } catch (e: Exception) { detail = e.message ?: "" }
            } else warning = "$holder isn't answering on UDP $port. Away from home, the router has to pass UDP $port to $holder " +
                "(port forwarding, or UPnP on the router). On a Synology, also allow it in Control Panel › Security › Firewall."
        } else if (handshake > 0) warning = ""
        try {
            val v = AppState.api("GET", "/api/vpn")
            if (v.s("holder").isNotEmpty() && info.s("holder").isNotEmpty() && v.s("holder") != info.s("holder")) {
                detail = "The relay moved to ${v.s("holderName")}. Reconnecting…"; connect()
            }
        } catch (_: Exception) {}
    }
}

@Composable
fun VpnScreen() {
    var all by remember { mutableStateOf(VpnPrefs.all) }
    var tcp by remember { mutableStateOf(VpnPrefs.tcp) }
    var udp by remember { mutableStateOf(VpnPrefs.udp) }
    var status by remember { mutableStateOf(JSONObject()) }
    Every(5000) { Vpn.watch(); try { status = AppState.api("GET", "/api/vpn") } catch (_: Exception) {} }
    val holder = status.s("holderName").ifEmpty { Vpn.info.s("holderName").ifEmpty { "the relay holder" } }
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
                        Text(Vpn.detail.ifEmpty { "Reach your home network from anywhere, through $holder." }, color = if (Vpn.state == "error") crit() else muted(), fontSize = 13.sp)
                    }
                    Switch(Vpn.state == "on" || Vpn.state == "connecting", { on -> AppState.scope.launchSafe { if (on) Vpn.connect() else Vpn.disconnect() } },
                        enabled = status.b("allowed") || Vpn.state != "off")
                }
                if (Vpn.state == "on") {
                    Spacer(Modifier.size(8.dp))
                    KV("Address", Vpn.info.s("address"))
                    KV("Server", Vpn.endpoint)
                    KV("Traffic", "↓ ${bytes(Vpn.rx)}   ↑ ${bytes(Vpn.tx)}")
                    KV("Last handshake", if (Vpn.handshake > 0) ago(Vpn.handshake / 1000) else "none yet", if (Vpn.handshake > 0) good() else warnC())
                }
            }
        }
        if (Vpn.warning.isNotEmpty()) item { Banner(Vpn.warning, warnC()) }
        item {
            Card(padding = 14) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text("Internet through $holder", fontWeight = FontWeight.Medium)
                        Text(if (all) "All your traffic goes out from home, as if you were there." else "Only your home network goes through the VPN. Everything else uses this phone's own connection.",
                            color = muted(), fontSize = 12.sp)
                    }
                    Gap(12)
                    Switch(all, { all = it; VpnPrefs.all = it; apply() })
                }
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text("Traffic allowed through the VPN", fontWeight = FontWeight.Medium)
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        FilterChip(tcp, { if (udp || !tcp) { tcp = !tcp; VpnPrefs.tcp = tcp; apply() } }, { Text("TCP") })
                        FilterChip(udp, { if (tcp || !udp) { udp = !udp; VpnPrefs.udp = udp; apply() } }, { Text("UDP") })
                    }
                    Text(when {
                        tcp && udp -> "Both: web pages, file shares, games and calls all work."
                        tcp -> "TCP only: web pages, file shares and remote desktop work; calls, games and streaming that need UDP don't. Name lookups still pass."
                        else -> "UDP only: calls, games and streaming work; web pages and file shares don't."
                    }, color = muted(), fontSize = 12.sp)
                }
            }
        }
        if (status.b("siteOff")) item { Banner("The VPN is off for this site (Settings › Connection).", warnC()) }
        else if (status.has("allowed") && !status.b("allowed")) item { Banner("The VPN is off for your account. Ask the master to turn it on.", warnC()) }
        if (status.has("reachable") && !status.b("reachable")) item { Banner("$holder doesn't have an internet name yet, so the VPN only works at home. Set it up in Settings › Connection on $holder.", warnC()) }
        item {
            Text("The VPN uses WireGuard to $holder on UDP ${status.i("port", 47112)}, and signs in with your Action Tunnel account. " +
                "If your router doesn't open the port by itself (UPnP), forward UDP ${status.i("port", 47112)} to $holder.", color = muted(), fontSize = 12.sp)
        }
    }
}
