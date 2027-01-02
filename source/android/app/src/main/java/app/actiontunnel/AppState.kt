package app.actiontunnel

import android.content.Context
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.net.wifi.WifiManager
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.coroutines.launch
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress

enum class Screen { Sites, Pair, Login, Reset, Main }

object AppState {
    lateinit var ctx: Context
    // an error nobody caught in background work is logged and shown, instead of closing the app
    val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main + kotlinx.coroutines.CoroutineExceptionHandler { _, e ->
        android.util.Log.e("ActionTunnel", "background task failed", e)
        message = e.message ?: e.javaClass.simpleName
    })

    var screen by mutableStateOf(Screen.Sites)
    var conn: SiteConn? by mutableStateOf(null)
    var me by mutableStateOf(JSONObject())
    var site by mutableStateOf(JSONObject())
    var node by mutableStateOf("")
    var path by mutableStateOf("")
    var message by mutableStateOf("")
    var notesUnseen by mutableStateOf(0)
    var prefs by mutableStateOf(JSONObject())
    var tab by mutableStateOf("home")
    var sub by mutableStateOf("")
    var biometric: (suspend (String) -> Boolean)? = null
    /** where the user came from, so Back returns there */
    val history = androidx.compose.runtime.mutableStateListOf<Pair<String, String>>()

    fun go(t: String, s: String = "") {
        // the remote screens are a tab of their own when they are in the bottom bar
        if (t == "more" && s == "remote" && remoteInBar()) return go("remote")
        if (t == tab && s == sub) return
        history.add(tab to sub)
        if (history.size > 30) history.removeAt(0)
        tab = t; sub = s
    }

    fun back(): Boolean {
        val last = history.removeLastOrNull() ?: return false
        tab = last.first; sub = last.second
        return true
    }

    fun init(c: Context) {
        ctx = c.applicationContext
        Store.init(ctx)
        Store.loadError?.let { message = it }
        Theme.load()
        val s = Store.site()
        screen = when {
            s == null -> Screen.Sites
            s.token.isEmpty() -> Screen.Login
            else -> Screen.Main
        }
        if (s != null) {
            conn = SiteConn(s)
            if (s.token.isNotEmpty()) scope.launch { refresh() }
        }
        watchNetwork()
        Vpn.startLoop()
    }

    /** Wi-Fi to mobile data or back: find the best address again (LAN at home, the DNS name away). */
    private fun watchNetwork() {
        val cm = ctx.getSystemService(ConnectivityManager::class.java)
        var lastLocal: Boolean? = null
        var lastNet: android.net.Network? = null
        try {
            cm.registerDefaultNetworkCallback(object : ConnectivityManager.NetworkCallback() {
                override fun onCapabilitiesChanged(n: android.net.Network, caps: NetworkCapabilities) {
                    val local = caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) || caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET)
                    if (lastLocal != null && lastLocal != local) scope.launch {
                        conn?.let { c -> c.addr = ""; c.onResume(Long.MAX_VALUE) }
                        if (screen == Screen.Main) { kotlinx.coroutines.delay(1500); refresh() }
                        Vpn.onNetworkChanged()
                    }
                    lastLocal = local
                }
                // another Wi-Fi, or mobile data after Wi-Fi was lost: a different network, same kind
                override fun onAvailable(n: android.net.Network) {
                    if (lastNet != null && lastNet != n && lastLocal != null) scope.launch {
                        // 0.7.6: home Wi-Fi to another Wi-Fi is a change too: pick the address again
                        conn?.let { c -> c.addr = ""; c.onResume(Long.MAX_VALUE) }
                        Vpn.onNetworkChanged()
                    }
                    lastNet = n
                }
            })
        } catch (_: Exception) {}
    }

    fun toast(m: String) { Diag.log("shown", m); if (!quiet()) message = m }

    // ---------- app switching ----------
    // Android freezes the network of an app in the background and closes its sockets.
    // Coming back, the first requests can fail for a few seconds while the phone
    // reconnects: those are retried quietly instead of showing "Cannot reach".
    var foreground by mutableStateOf(true)
    @Volatile var resumedAt = 0L
    private var backgroundAt = 0L
    fun quiet() = System.currentTimeMillis() - resumedAt < 12_000

    /** True in the background and for 5 seconds after coming back: a check that would end in an
     *  error ("didn't wake up after 90 seconds") waits, because the phone's network was paused (0.6.2). */
    fun settling(): Boolean = !foreground || System.currentTimeMillis() - resumedAt < 5_000

    /**
     * Waits until [ok] is true, for up to [totalMs] of time in the foreground. Time in the
     * background does not count, and after coming back the status is checked for 5 seconds
     * before anything is reported as failed.
     */
    suspend fun waitFor(totalMs: Long, step: Long = 5000, ok: suspend () -> Boolean): Boolean {
        var left = totalMs
        while (true) {
            val t0 = System.currentTimeMillis()
            kotlinx.coroutines.delay(step)
            val away = !foreground || resumedAt > t0
            if (!foreground) androidx.compose.runtime.snapshotFlow { foreground }.first { it }
            if (try { ok() } catch (_: Exception) { false }) return true
            if (away || settling()) {
                // just came back: give the network 5 seconds and look again before giving up
                val until = resumedAt + 5_000
                while (System.currentTimeMillis() < until) { kotlinx.coroutines.delay(1000); if (try { ok() } catch (_: Exception) { false }) return true }
            } else left -= System.currentTimeMillis() - t0
            if (left <= 0) return false
        }
    }

    fun onBackground() { foreground = false; backgroundAt = System.currentTimeMillis() }
    fun onForeground() {
        val away = System.currentTimeMillis() - backgroundAt
        foreground = true
        if (Store.loadError != null && Store.reload()) {
            Store.site()?.let { selectSite(it) }
        }
        AppUpdate.resume(ctx) // back from "install unknown apps": the update goes on (0.7.0)
        if (backgroundAt == 0L) return
        resumedAt = System.currentTimeMillis()
        val c = conn
        scope.launch {
            // Closing pooled TLS sockets writes close_notify to the network, which Android
            // forbids on the main thread (NetworkOnMainThreadException), so it runs on IO.
            if (c != null) kotlinx.coroutines.withContext(Dispatchers.IO) { c.onResume(away) }
            if (screen == Screen.Main) { kotlinx.coroutines.delay(400); refresh() }
        }
    }

    fun closeProxies() {
        RemoteDesktop.stopAll()
        MediaPlay.cur = null
        MediaPlay.forget()
    }

    fun selectSite(s: SiteEntry) {
        closeProxies()
        Store.current = s.id
        conn = SiteConn(s)
        me = JSONObject(); site = JSONObject(); node = ""
        stale = false; freshAt = 0
        screen = if (s.token.isEmpty()) Screen.Login else Screen.Main
        if (s.token.isNotEmpty()) scope.launch { refresh() }
    }

    suspend fun api(method: String, p: String, body: JSONObject? = null, node: String? = null): JSONObject {
        val c = conn ?: throw ApiError(0, "No cluster")
        try {
            return c.call(method, p, body, node)
        } catch (e: ApiError) {
            // 423 (0.8.5): the cluster is in Lockdown; every session ended, the phone stays paired
            if (e.code == 423) closeProxies()
            if ((e.code == 401 || e.code == 423) && !p.startsWith("/api/login")) {
                Diag.signOut("$method ${p.substringBefore('?')} at ${c.addr} → ${e.code} ${e.message}" +
                    if (c.signInFailure.isNotEmpty()) "; saved key sign-in failed: ${c.signInFailure}" else "")
                closeProxies()
                c.site.token = ""; Store.upsert(c.site)
                screen = Screen.Login
            }
            throw e
        }
    }

    suspend fun nodeApi(method: String, p: String, body: JSONObject? = null) = api(method, p, body, node)

    suspend fun login(user: String, pass: String, totp: String): JSONObject {
        val c = conn ?: throw ApiError(0, "No cluster")
        // sessions belong to the device that issued them: sign in through the always-on
        // agent (relay holder) when it answers, so the session survives PCs going to sleep
        c.connect(preferRelay = true)
        val r = c.call("POST", "/api/login", jobj("user" to user, "password" to pass, "totp" to totp, "kind" to "app"), null,
            mapOf("X-AT-Device" to "${c.site.deviceId}:${c.site.deviceSecret}") +
                Store.str("signout.unsent").let { if (it.isEmpty()) emptyMap() else mapOf("X-AT-Signout" to it) })
        Store.putStr("signout.unsent", "")
        c.site.token = r.s("token"); c.site.user = user; c.site.keySeed = r.s("keySeed"); c.site.keyCert = ""; c.site.keyUntil = 0
        Store.upsert(c.site)
        refresh()
        screen = Screen.Main
        return r
    }

    /** True for the text of a sign-in QR code (Profile › QR codes, or Admin › Users on a PC). */
    fun isSigninCode(t: String) = t.trim().let { it.startsWith("atsignin:") || it.contains("#/qrlogin/") }

    /**
     * 0.8.3: signs in with a sign-in QR code instead of the password. The phone must already be
     * paired. It keeps the code's delegated key, so it can sign in again on any device of the
     * cluster until its sign-in time ends (0.8.5: the code's login length) or the code is revoked.
     */
    suspend fun loginQr(code: String): JSONObject {
        val c = conn ?: throw ApiError(0, "No cluster")
        c.connect(preferRelay = true)
        val r = c.call("POST", "/api/login/qr", jobj("code" to code.trim(), "kind" to "app"), null,
            mapOf("X-AT-Device" to "${c.site.deviceId}:${c.site.deviceSecret}"))
        if (r.s("token").isEmpty()) throw ApiError(0, "${c.site.name} runs an older version of Action Tunnel that can't sign a phone in with a QR code yet. Update it, or sign in with your password.")
        c.site.token = r.s("token"); c.site.user = r.s("user"); c.site.keySeed = r.s("keySeed"); c.site.keyCert = r.s("keyCert")
        c.site.keyUntil = r.l("until")
        Store.upsert(c.site)
        refresh()
        screen = Screen.Main
        if (c.site.keyUntil > 0) toast("Signed in until ${Profile.whenText(c.site.keyUntil)}. You will be signed out then.")
        return r
    }

    /** Signs out at once on the phone, even when no device answers; the session is ended on the device in the background. */
    suspend fun logout() {
        Diag.signOut("you chose Sign out")
        closeProxies()
        val c = conn
        val token = c?.site?.token ?: ""
        c?.site?.let { it.token = ""; it.keySeed = ""; it.keyCert = ""; it.keyUntil = 0; Store.upsert(it) }
        me = JSONObject(); site = JSONObject(); node = ""
        screen = Screen.Login
        if (c != null && token.isNotEmpty()) scope.launch(Dispatchers.IO) { c.endSession(token) }
    }

    /** 1.0.9: what is on screen is no longer being updated; [freshAt] is when it last was. */
    var stale by mutableStateOf(false)
    var freshAt by mutableStateOf(0L)

    /** Loads the user, the site and every device's addresses, and stores them for offline use (e.g. waking while all PCs sleep). */
    suspend fun refresh() {
        try {
            val m = api("GET", "/api/me")
            val s = api("GET", "/api/site")
            me = m; site = s
            // kept for waking while the cluster does not answer ("-": no device)
            Store.putStr("wakeOk.${Store.current}", if (m.b("master")) "*" else (m.o("perms").optJSONArray("power.wake")?.strs()?.joinToString(",") ?: "").ifEmpty { "-" })
            stale = false; freshAt = System.currentTimeMillis() / 1000
            path = conn?.path ?: ""
            prefs = (m.optJSONObject("layout") ?: JSONObject())
            m.optJSONObject("theme")?.let { Theme.fromServer(it) }
            if (node.isEmpty() || nodes().none { it.s("id") == node }) node = m.s("node")
            // The chosen device stopped answering (asleep, or seen but unreachable): show one
            // that answers instead of leaving every screen waiting for it.
            val cur = nodeObj(node)
            if (cur != null && !cur.b("online")) {
                val alt = nodes().find { it.s("id") == conn?.nodeId && it.b("online") } ?: nodes().find { it.b("online") }
                if (alt != null && alt.s("id") != node) {
                    toast(if (notAnswering(cur)) "${cur.s("name")} is not answering. Showing ${alt.s("name")}." else "${cur.s("name")} is offline. Showing ${alt.s("name")}.")
                    node = alt.s("id")
                }
            }
            conn?.site?.let { st ->
                val dir = s.a("nodes").objs().map { n ->
                    val nets = n.a("nets").objs()
                    val port = n.i("port", 47110)
                    val pub = mutableListOf<String>()
                    // the router's outside port can differ (UPnP picks a free one when another device has it, 0.6.2)
                    val outside = n.i("pubPort", port).takeIf { it > 0 } ?: port
                    // 0.8.8: only an outside address that leads to this device ("ext"; older devices do not say)
                    if (n.optBoolean("ext", true)) {
                        if (n.s("ddns").isNotEmpty()) pub += "${n.s("ddns")}:$outside"
                        else if (n.s("publicIp").isNotEmpty()) pub += "${n.s("publicIp")}:$outside" // the IP only without a name
                    }
                    // 0.8.9: the Cluster Master's front door (port 443, a certificate the phone trusts for that name):
                    // one more way in, tried with the others, for routers that forward only that port
                    n.s("front").takeIf { it.isNotEmpty() && it !in pub }?.let { pub += it }
                    val macs = n.a("wakeMacs").objs().map { it.s("mac") to it.s("broadcast") }
                    // a laptop away from home is not on the home network: only its own address works (0.6.3)
                    val lanAddrs = if (n.optBoolean("atHome", true)) nets.map { "${it.s("ip")}:$port" } else emptyList()
                    NodeEntry(n.s("id"), n.s("name"), n.s("kind"), lanAddrs, pub, n.s("fp"),
                        macs.firstOrNull()?.first ?: nets.firstOrNull()?.s("mac") ?: "", macs.firstOrNull()?.second ?: nets.firstOrNull()?.s("broadcast") ?: "",
                        n.b("relay"), macs)
                }
                st.nodes = dir
                st.name = s.s("site", st.name)
                Store.upsert(st)
            }
            conn?.let { c -> scope.launch { c.failBack() } } // 0.8.6: off a stand-in, back to the Cluster Master
            WolWidget.refreshAll(ctx) // the Wake-on-LAN widgets show who is awake now
            VpnQuick.refresh(ctx) // and the VPN widget the cluster's current name
        } catch (e: ApiError) {
            if (e.code == 0 && !quiet()) stale = true
            if (e.code != 401) toast(e.message ?: "Cannot reach the cluster")
        }
    }

    fun nodes(): List<JSONObject> = site.a("nodes").objs()
    fun nodeObj(id: String = node): JSONObject? = nodes().find { it.s("id") == id }
    /** 0.9.2: a device removed from the cluster is named "SiX-ROG (removed)", not by its ID. */
    fun nodeName(id: String) = nodeObj(id)?.s("name") ?: Store.site()?.nodes?.find { it.id == id }?.name
        ?: site.optJSONObject("gone")?.takeIf { it.has(id) }?.optString(id)?.let { if (it.isEmpty()) "Removed device" else "$it (removed)" } ?: id

    fun can(perm: String, n: String = node): Boolean {
        if (me.b("master")) return true
        val l = me.o("perms").optJSONArray(perm) ?: return false
        val s = l.strs()
        return "*" in s || n in s
    }

    fun canAny(perm: String) = me.b("master") || me.o("perms").has(perm)

    /** Features that every account had before user roles: a device on an older version says nothing. */
    fun allows(perm: String) = !me.b("roles2") || canAny(perm)

    fun roleName(r: String) = when (r) { "power" -> "Power User"; "operator", "" -> "Custom"; else -> r.replaceFirstChar { it.uppercase() } }

    fun hidden(k: String) = prefs.o("hidden").b(k)

    fun savePrefs() = scope.launch { try { api("POST", "/api/me/prefs", jobj("layout" to prefs)) } catch (_: Exception) {} }

    /**
     * On the home network (0.7.6): Wi-Fi or Ethernet *and* in the same subnet as one of the
     * cluster's devices. Another Wi-Fi (a café, a friend's) counts as away, so the app goes
     * straight to the internet name instead of waiting for home addresses that cannot answer.
     */
    fun atHome(): Boolean {
        if (!onWifi()) return false
        val nodes = Store.site()?.nodes ?: return true
        val lan = nodes.flatMap { it.addrs }.mapNotNull { a -> try { java.net.InetAddress.getByName(a.substringBeforeLast(":").trim('[', ']')) } catch (_: Exception) { null } }
        if (lan.isEmpty()) return true
        val cm = ctx.getSystemService(ConnectivityManager::class.java)
        val lp = cm.getLinkProperties(cm.activeNetwork) ?: return true
        val mine = lp.linkAddresses
        if (mine.isEmpty()) return true
        val lan4 = lan.filterIsInstance<java.net.Inet4Address>()
        val mine4 = mine.filter { it.address is java.net.Inet4Address }
        if (lan4.isNotEmpty() && mine4.isNotEmpty()) {
            fun toInt(a: java.net.InetAddress) = a.address.fold(0) { acc, b -> (acc shl 8) or (b.toInt() and 0xff) }
            if (mine4.any { la ->
                val bits = la.prefixLength.coerceIn(8, 32)
                val mask = if (bits == 32) -1 else ((-1) shl (32 - bits))
                lan4.any { (toInt(it) and mask) == (toInt(la.address) and mask) }
            }) return true
        }
        val lan6 = lan.filterIsInstance<java.net.Inet6Address>().filter { !it.isLinkLocalAddress }
        val mine6 = mine.filter { it.address is java.net.Inet6Address && !it.address.isLinkLocalAddress }
        if (lan6.isNotEmpty() && mine6.isNotEmpty()) {
            fun samePrefix(a: ByteArray, b: ByteArray, bits: Int): Boolean {
                val full = bits / 8
                for (i in 0 until full) if (a[i] != b[i]) return false
                val rem = bits % 8
                if (rem == 0) return true
                val mask = (0xff shl (8 - rem)) and 0xff
                return (a[full].toInt() and mask) == (b[full].toInt() and mask)
            }
            return mine6.any { la ->
                val bits = la.prefixLength.coerceIn(16, 128)
                lan6.any { samePrefix(it.address, la.address.address, bits) }
            }
        }
        return false
    }

    fun onWifi(): Boolean {
        val cm = ctx.getSystemService(ConnectivityManager::class.java)
        val caps = cm.getNetworkCapabilities(cm.activeNetwork) ?: return false
        return caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) || caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET)
    }

    /**
     * Wake: the site is asked first, and it sends from every awake device. On the LAN the phone also sends the magic
     * packet itself: after the site agrees, or, when the site gives no answer (everything asleep), if the last
     * permissions seen allow it (1.0.9). A refusal sends nothing.
     */
    /** The answer to the last wake-up sent from here: "avg" and "typical" say how long it usually takes (0.10.0). */
    var lastWake = JSONObject()

    suspend fun wake(id: String): String {
        val senders = mutableListOf<String>()
        val entry = Store.site()?.nodes?.find { it.id == id }
        val wd = site.a("wakeDevices").objs().find { it.s("id") == id }
        // every remembered adapter: a PC last seen on Wi-Fi still has its wired card
        val targets = (entry?.macs ?: emptyList()).ifEmpty { listOf((entry?.mac ?: wd?.s("mac") ?: "") to (entry?.broadcast ?: wd?.s("broadcast") ?: "")) }
            .filter { it.first.isNotEmpty() }
        lastWake = JSONObject()
        val ask = scope.async { runCatching { api("POST", "/api/wake", jobj("id" to id)) } }
        var answer = withTimeoutOrNull(6000) { ask.await() }
        if (answer == null && !onWifi()) answer = ask.await() // away from home only the site can send
        val err = answer?.exceptionOrNull()
        if (err is ApiError && err.code in 400..499) throw err
        val ok = answer?.getOrNull()
        if (ok != null) lastWake = ok
        if (ok == null && !savedMayWake(id)) throw ApiError(403, "your account may not wake this device")
        if (onWifi() && targets.map { sendMagic(it.first, it.second) }.any { it }) senders += "this phone"
        if (ok != null) senders += ok.a("senders").strs()
        else if (senders.isEmpty()) throw err ?: ApiError(0, "Could not send the wake")
        else reportSent(id)
        return senders.joinToString(", ")
    }

    /**
     * The phone sent the packet and no device confirmed the wake: tell the site as soon as one
     * answers (the woken PC itself, perhaps), or that PC warns that it woke up by itself.
     */
    private fun reportSent(id: String) = scope.launch {
        val start = android.os.SystemClock.elapsedRealtime()
        repeat(24) {
            delay(5000)
            val ago = (android.os.SystemClock.elapsedRealtime() - start) / 1000
            if (runCatching { api("POST", "/api/wake/sent", jobj("id" to id, "ago" to ago)) }.isSuccess) return@launch
        }
    }

    /** By the account on screen, or the one saved at the last refresh; true when neither is known. */
    private fun savedMayWake(id: String): Boolean {
        if (me.length() > 0) return can("power.wake", id)
        val s = Store.str("wakeOk.${Store.current}")
        return s.isEmpty() || s.split(",").any { it == "*" || it == id }
    }

    suspend fun sendMagic(mac: String, bcast: String): Boolean = withContext(Dispatchers.IO) {
        try {
            val hw = mac.split(":", "-").map { it.toInt(16).toByte() }
            if (hw.size != 6) return@withContext false
            val pkt = ByteArray(6) { 0xFF.toByte() } + (1..16).flatMap { hw }.toByteArray()
            val wifi = ctx.getSystemService(WifiManager::class.java)
            val lock = wifi?.createMulticastLock("at-wake")?.apply { acquire() }
            try {
                DatagramSocket().use { s ->
                    s.broadcast = true
                    val targets = mutableSetOf("255.255.255.255")
                    if (bcast.isNotEmpty()) targets += bcast
                    repeat(3) { for (t in targets) for (port in listOf(9, 7)) s.send(DatagramPacket(pkt, pkt.size, InetAddress.getByName(t), port)) }
                }
            } finally {
                if (lock?.isHeld == true) try { lock.release() } catch (_: Exception) {}
            }
            true
        } catch (_: Exception) { false }
    }

    /** Destructive actions ask for fingerprint, face or the screen lock first. */
    suspend fun confirmBiometric(what: String): Boolean {
        if (!Store.bool("biometric", true)) return true
        return biometric?.invoke(what) ?: false
    }

    fun jsonArr(l: List<String>) = JSONArray(l)
}
