package app.actiontunnel

import android.os.Build
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import org.json.JSONObject
import java.io.IOException
import java.net.InetAddress
import java.security.MessageDigest
import java.security.SecureRandom
import java.security.cert.X509Certificate
import java.util.concurrent.TimeUnit
import javax.net.ssl.SSLContext
import javax.net.ssl.X509TrustManager

class ApiError(val code: Int, msg: String, val data: JSONObject = JSONObject()) : Exception(msg)

fun sha256Hex(b: ByteArray): String = MessageDigest.getInstance("SHA-256").digest(b).joinToString("") { "%02x".format(it) }

/**
 * What the app accepts besides the pinned device certificates (0.7.6). Normally every device's
 * fingerprint is obtained automatically from the cluster and nothing else is trusted. When the
 * internet name ends at something else (a router or reverse proxy with its own certificate,
 * or an imported certificate that ran out), these let the VPN and the app connect anyway.
 */
object CertPolicy {
    /** A certificate signed by a public authority (Let's Encrypt and so on) for the name dialled. */
    var publicCa: Boolean get() = Store.bool("certPublic", true); set(v) = Store.putBool("certPublic", v)
    /** A self-signed certificate that is not one of the cluster's: learned the first time (trust on first use). */
    var selfSigned: Boolean get() = Store.bool("certSelf", false); set(v) = Store.putBool("certSelf", v)
    /** A certificate past its end date. */
    var expired: Boolean get() = Store.bool("certExpired", false); set(v) = Store.putBool("certExpired", v)
    /** Whatever the server sends (remembered, so a later change is noticed in the list). */
    var any: Boolean get() = Store.bool("certAny", false); set(v) = Store.putBool("certAny", v)
    /** Fingerprints accepted under these options, shown in the VPN screen (and removable). */
    var learned: Set<String> get() = Store.str("certLearned", "").split(",").filter { it.isNotBlank() }.toSet()
        set(v) = Store.putStr("certLearned", v.joinToString(","))
    fun learn(fp: String) { if (fp !in learned) learned = learned + fp }

    private val system: X509TrustManager by lazy {
        val f = javax.net.ssl.TrustManagerFactory.getInstance(javax.net.ssl.TrustManagerFactory.getDefaultAlgorithm())
        f.init(null as java.security.KeyStore?); f.trustManagers.filterIsInstance<X509TrustManager>().first()
    }

    /** null when accepted, else why not. */
    fun judge(chain: Array<out X509Certificate>, authType: String?, host: String?): String? {
        val leaf = chain[0]; val fp = sha256Hex(leaf.encoded)
        if (fp in learned) return null
        if (any) { learn(fp); return null }
        val expiredNow = try { leaf.checkValidity(); false } catch (_: java.security.cert.CertificateExpiredException) { true } catch (_: java.security.cert.CertificateNotYetValidException) { true }
        if (expiredNow && !expired) return "the server's certificate has expired"
        if (publicCa && host != null && !isIpLiteral("$host:0")) {
            val ok = try { system.checkServerTrusted(chain, authType ?: "RSA"); true }
                catch (e: java.security.cert.CertificateException) { expiredNow && expired && (e.cause is java.security.cert.CertificateExpiredException || e.message?.contains("expired", true) == true) }
            if (ok && hostMatches(leaf, host)) return null
        }
        val selfSignedCert = chain.size == 1 && leaf.subjectX500Principal == leaf.issuerX500Principal
        if (selfSignedCert && selfSigned) { learn(fp); return null }
        return "certificate does not match the cluster (pinned fingerprint)"
    }

    private fun hostMatches(c: X509Certificate, host: String): Boolean {
        val names = (c.subjectAlternativeNames ?: emptyList()).filter { it[0] == 2 }.map { it[1].toString().lowercase() }
        val h = host.lowercase()
        return names.any { n -> n == h || (n.startsWith("*.") && h.endsWith(n.substring(1)) && h.count { it == '.' } == n.count { it == '.' }) }
    }
}

/** Accepts a server if its certificate's SHA-256 is one of the site's pinned device fingerprints (or CertPolicy allows it). */
class PinnedTrust(private val pins: () -> Set<String>, private val tofu: ((String) -> Unit)? = null) : javax.net.ssl.X509ExtendedTrustManager() {
    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) {}
    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?, socket: java.net.Socket?) {}
    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?, engine: javax.net.ssl.SSLEngine?) {}
    override fun checkServerTrusted(chain: Array<out X509Certificate>, authType: String?) = check(chain, authType, null)
    override fun checkServerTrusted(chain: Array<out X509Certificate>, authType: String?, socket: java.net.Socket?) =
        check(chain, authType, (socket as? javax.net.ssl.SSLSocket)?.handshakeSession?.peerHost)
    override fun checkServerTrusted(chain: Array<out X509Certificate>, authType: String?, engine: javax.net.ssl.SSLEngine?) =
        check(chain, authType, engine?.peerHost)
    private fun check(chain: Array<out X509Certificate>, authType: String?, host: String?) {
        if (chain.isEmpty()) throw java.security.cert.CertificateException("no certificate")
        val fp = sha256Hex(chain[0].encoded)
        val p = pins()
        if (p.isEmpty() && tofu != null) { tofu.invoke(fp); return }
        if (fp in p) return
        // 0.7.6: what the person allowed (public, self-signed, expired, or anything)
        CertPolicy.judge(chain, authType, host)?.let { throw java.security.cert.CertificateException(it) }
    }
    override fun getAcceptedIssuers(): Array<X509Certificate> = arrayOf()
}

private val sharedOkHttp by lazy { OkHttpClient() }

fun pinnedClient(pins: () -> Set<String>, timeoutSec: Long = 20, base: OkHttpClient = sharedOkHttp, tofu: ((String) -> Unit)? = null): OkHttpClient {
    val tm = PinnedTrust(pins, tofu)
    val ctx = SSLContext.getInstance("TLS").apply { init(null, arrayOf(tm), SecureRandom()) }
    return base.newBuilder()
        .sslSocketFactory(ctx.socketFactory, tm)
        .hostnameVerifier { _, _ -> true } // identity is the pinned certificate, not the name
        .connectTimeout(4, TimeUnit.SECONDS)
        .readTimeout(timeoutSec, TimeUnit.SECONDS)
        .retryOnConnectionFailure(true)
        .build()
}

/** "1.2.3.4:47110" or "[::1]:47110": an address, not a name. */
fun isIpLiteral(hostPort: String): Boolean {
    val h = hostPort.substringBeforeLast(':').trim('[', ']')
    return h.isNotEmpty() && (h.all { it.isDigit() || it == '.' } || h.contains(':'))
}

fun isPrivate(host: String): Boolean {
    if (!isIpLiteral(host)) return false
    return try {
        val a = InetAddress.getByName(host.substringBeforeLast(":").trim('[', ']'))
        val b = a.address
        a.isSiteLocalAddress || a.isLoopbackAddress || a.isLinkLocalAddress ||
            (b.size == 4 && (b[0].toInt() and 0xff) == 100 && (b[1].toInt() and 0xc0) == 64) ||
            (b.size == 16 && (b[0].toInt() and 0xfe) == 0xfc) // IPv6 ULA (fc00::/7)
    } catch (_: Exception) { false }
}

private val JSON = "application/json".toMediaType()

/** One connection to a site: picks the first path that answers (LAN, then direct, then relay). */
/** [remember] false: a throwaway connection over a cut-down [site], which must never replace the saved one. */
class SiteConn(val site: SiteEntry, private val remember: Boolean = true) {
    private fun keep() { if (remember) Store.upsert(site) }
    /** Why the last [connect] found no address, for the alerts notification. */
    var failure = ""
        private set
    var addr = ""
    var nodeId = ""
    var path = ""
    private val pins: () -> Set<String> = { site.nodes.flatMap { listOf(it.fp, it.nextFp) }.filter { it.isNotEmpty() }.toSet() }
    val client: OkHttpClient = pinnedClient(pins)
    val longClient: OkHttpClient = client.newBuilder().readTimeout(0, TimeUnit.SECONDS).build()
    /** 0.8.2: for long polls ("wait=1", up to 20 s on the device): the usual 20 s would time out and mark a good path bad */
    private val waitClient: OkHttpClient = client.newBuilder().readTimeout(45, TimeUnit.SECONDS).build()

    /** Addresses that just failed are tried last for two minutes, so one stuck device does not hold up the app. */
    private val bad = java.util.concurrent.ConcurrentHashMap<String, Long>()
    private fun isBad(a: String) = (bad[a] ?: 0L) > System.currentTimeMillis()
    fun markBad(a: String) { if (a.isNotEmpty()) bad[a] = System.currentTimeMillis() + 120_000 }

    /** Back from the background: sockets opened before are dead, so drop them.
     *  Closes sockets (network I/O): never call on the main thread. */
    fun onResume(awayMs: Long) {
        try { client.connectionPool.evictAll() } catch (_: Exception) {}
        if (awayMs > 60_000) bad.clear() // the network may have changed (Wi-Fi to mobile)
    }

    /** Ends a session on the device that issued it; best effort, a few seconds at most. */
    fun endSession(token: String) {
        if (addr.isEmpty()) return
        val quick = client.newBuilder().connectTimeout(3, TimeUnit.SECONDS).readTimeout(4, TimeUnit.SECONDS).build()
        try {
            quick.newCall(Request.Builder().url("https://$addr/api/logout").post("{}".toRequestBody(JSON)).header("Authorization", "Bearer $token").header("X-AT", "1").build()).execute().close()
        } catch (_: Exception) {}
    }

    suspend fun connect(preferRelay: Boolean = false): Boolean = withContext(Dispatchers.IO) {
        // At home (Wi-Fi or Ethernet) the devices' LAN addresses come first. On mobile data
        // they cannot answer, so they are skipped (unless the VPN is on, which reaches the
        // home network), and the dynamic DNS name is used, then the public address.
        // The app keeps out of its own VPN (0.6.2), so the VPN no longer makes LAN addresses reachable to it.
        // 0.7.6: "local" means the home network itself, not any Wi-Fi: elsewhere the internet name goes first
        val local = AppState.atHome()
        val lanOk = local || (AppState.onWifi() && site.nodes.none { it.pub.isNotEmpty() })
        val byRelay = site.nodes.sortedBy { if (it.relay) 0 else 1 }
        val lan = byRelay.flatMap { n -> n.addrs.map { it to n.id } }.filter { lanOk }
        // Away from home a device is reached by its dynamic DNS name; its public IP is used only
        // when it has no name (the address changes, and the name is what the router keeps current).
        fun named(n: NodeEntry) = n.pub.filter { !isIpLiteral(it) }.ifEmpty { n.pub }
        val pub = byRelay.flatMap { n -> named(n).map { it to n.id } }
        val cands = mutableListOf<Pair<String, String>>() // address, expected node
        if (preferRelay) site.nodes.filter { it.relay || it.kind == "agent" }.forEach { n ->
            (if (lanOk) n.addrs else emptyList()).forEach { cands += it to n.id }; named(n).forEach { cands += it to n.id } }
        // 0.8.6: the last address goes first only when it is the Cluster Master's. A device that stood in
        // while the Cluster Master restarted (an update) would otherwise keep the app for good.
        val holderId = site.nodes.find { it.relay }?.id
        val last = site.lastAddr.takeIf { it.isNotEmpty() && (isPrivate(it) == local || (lanOk && isPrivate(it))) &&
            (isPrivate(it) || pub.any { p -> p.first == it }) && // a public IP saved earlier is not used once the device has a name
            (holderId == null || site.lastNode == holderId) }
        if (local) { if (last != null && isPrivate(last)) cands += last to site.lastNode; cands += lan; cands += pub }
        else { if (last != null) cands += last to site.lastNode; cands += pub; cands += lan }
        val probe = client.newBuilder().connectTimeout(2500, TimeUnit.MILLISECONDS).readTimeout(4, TimeUnit.SECONDS).build()
        val distinct = cands.distinctBy { it.first }.sortedBy { if (isBad(it.first)) 1 else 0 }
        val errors = java.util.concurrent.ConcurrentHashMap<String, String>()
        val calls = java.util.concurrent.ConcurrentLinkedQueue<okhttp3.Call>()
        val found = if (distinct.isEmpty()) null else coroutineScope {
            val ch = kotlinx.coroutines.channels.Channel<Triple<String, String, Int>?>(distinct.size)
            val jobs = distinct.mapIndexed { idx, (a, _) ->
                async {
                    val res = try {
                        probe.newCall(Request.Builder().url("https://$a/api/status").build()).also { calls.add(it) }.execute().use { r ->
                            val o = JSONObject(r.body?.string() ?: "{}")
                            // a device cut off from the cluster (1.0.9) is taken only when no other answers
                            if (o.s("siteId") == site.id) Triple(a, o.s("node"), idx + if (o.b("cutOff")) 1000 else 0)
                            else { errors[a] = "something else answered (${r.code})"; null }
                        }
                    } catch (e: Exception) { errors[a] = e.message ?: e.javaClass.simpleName; null }
                    ch.send(res)
                }
            }
            var best: Triple<String, String, Int>? = null
            var remaining = distinct.size
            var deadline = Long.MAX_VALUE
            while (remaining > 0) {
                val waitMs = if (best == null) Long.MAX_VALUE else (deadline - System.currentTimeMillis()).coerceAtLeast(0L)
                val got = if (waitMs == Long.MAX_VALUE) ch.receive() else kotlinx.coroutines.withTimeoutOrNull(waitMs) { ch.receive() }
                if (got == null && best != null && System.currentTimeMillis() >= deadline) break
                if (got != null) {
                    if (best == null || got.third < best.third) best = got
                    if (best.third == 0) break
                    if (deadline == Long.MAX_VALUE) deadline = System.currentTimeMillis() + 250L
                }
                remaining--
                if (best != null && (0 until minOf(best.third, distinct.size)).all { jobs[it].isCompleted }) break
            }
            jobs.forEach { it.cancel() }
            calls.forEach { it.cancel() } // a blocking probe ignores coroutine cancel: the scope would wait it out
            best
        }
        if (found == null) {
            failure = if (distinct.isEmpty()) "no address to try from this network"
                else distinct.joinToString("; ") { (a, _) -> "$a: ${errors[a] ?: "no answer"}" }
            return@withContext false
        }
        failure = ""
        addr = found.first; nodeId = found.second
        val n = site.nodes.find { it.id == nodeId }
        path = when { isPrivate(addr) -> "LAN"; n?.relay == true && site.nodes.size > 1 -> "relay"; else -> "direct" }
        site.lastAddr = addr; site.lastNode = nodeId
        keep()
        true
    }

    /** One way to a device, tried from this phone. */
    data class Way(val kind: String, val address: String, val ok: Boolean, val result: String)

    /** "Why can't I reach it?": every address of [n], tried from this phone with the pinned certificates. */
    suspend fun tryWays(n: NodeEntry): List<Way> = withContext(Dispatchers.IO) {
        val probe = client.newBuilder().connectTimeout(3000, TimeUnit.MILLISECONDS).readTimeout(4, TimeUnit.SECONDS).build()
        val cands = (n.addrs.map { "Home network" to it } + n.pub.map { "Over the internet" to it }).distinctBy { it.second }
        coroutineScope {
            cands.map { (kind, a) ->
                async {
                    try {
                        probe.newCall(Request.Builder().url("https://$a/api/status").build()).execute().use { r ->
                            val o = JSONObject(r.body?.string() ?: "{}")
                            val ok = o.s("siteId") == site.id && o.s("node") == n.id
                            Way(kind, a, ok, if (ok) "Answers" else "Something else answered")
                        }
                    } catch (e: Exception) { Way(kind, a, false, e.message ?: e.javaClass.simpleName) }
                }
            }.map { it.await() }
        }
    }

    private var failBackAt = 0L

    /**
     * 0.8.6: back to the Cluster Master once it answers again. When it restarts (an update), the app
     * moves to whichever device answers and, while that one keeps answering, would stay there:
     * the network map then showed the phone attached to the secondary. Checks at most once a minute.
     */
    suspend fun failBack(): Boolean = withContext(Dispatchers.IO) {
        val holder = site.nodes.find { it.relay } ?: return@withContext false
        if (addr.isEmpty() || nodeId == holder.id || site.nodes.size < 2) return@withContext false
        val now = System.currentTimeMillis()
        if (now - failBackAt < 60_000) return@withContext false
        failBackAt = now
        val local = AppState.atHome()
        val lanOk = local || (AppState.onWifi() && site.nodes.none { it.pub.isNotEmpty() })
        val lan = if (lanOk) holder.addrs else emptyList()
        val named = holder.pub.filter { !isIpLiteral(it) }.ifEmpty { holder.pub }
        val probe = client.newBuilder().connectTimeout(2500, TimeUnit.MILLISECONDS).readTimeout(4, TimeUnit.SECONDS).build()
        for (a in (if (local) lan + named else named + lan).distinct()) {
            val ok = try {
                probe.newCall(Request.Builder().url("https://$a/api/status").build()).execute().use { r ->
                    val o = JSONObject(r.body?.string() ?: "{}")
                    o.s("siteId") == site.id && o.s("node") == holder.id
                }
            } catch (_: Exception) { false }
            if (!ok) continue
            addr = a; nodeId = holder.id
            path = if (isPrivate(a)) "LAN" else "relay"
            site.lastAddr = a; site.lastNode = holder.id
            keep()
            return@withContext true
        }
        false
    }

    private fun build(method: String, p: String, body: RequestBody?, node: String?, auth: Boolean = true): Request {
        val b = Request.Builder().url("https://$addr$p").method(method, body)
        if (auth && site.token.isNotEmpty()) b.header("Authorization", "Bearer ${site.token}")
        if (node != null && node.isNotEmpty() && node != nodeId) b.header("X-AT-Node", node)
        b.header("X-AT", "1")
        b.header("X-AT-App", BuildConfigVersion) // shown with the phone on the overview (0.6.3)
        installId().takeIf { it.isNotEmpty() }?.let { b.header("X-AT-HW", it) } // one entry per app install (0.8.3)
        phoneId().takeIf { it.isNotEmpty() }?.let { b.header("X-AT-Phone", it) } // one entry per phone (0.9.2)
        return b.build()
    }

    /** A WebSocket to the device this connection reached (0.8.7: voice chat in the app). */
    /**
     * ping=false (0.8.7, voice): no WebSocket pings. The devices answer a ping from their
     * reading side while the writing side may be sending voice, and the two writes can mix on
     * the TLS stream: the phone then sees a corrupt record (BAD_DECRYPT) and the socket dies,
     * exactly one ping interval after connecting. Voice keeps the line busy with its own
     * {"t":"ping"} messages instead.
     */
    suspend fun openWs(p: String, l: okhttp3.WebSocketListener, ping: Boolean = true): okhttp3.WebSocket = withContext(Dispatchers.IO) {
        if (addr.isEmpty() && !connect()) throw ApiError(0, "Can't reach ${site.name} right now. Check your connection, or wake one of your devices.")
        (if (ping) longClient.newBuilder().pingInterval(20, TimeUnit.SECONDS).build() else longClient).newWebSocket(build("GET", p, null, null), l)
    }

    /** A device's refusals are JSON with the reason; a plain-text 403 is some other service on that port. */
    private fun notFromCluster(r: Response) = r.code == 403 && !r.peekBody(1).string().startsWith("{")

    suspend fun call(method: String, p: String, body: JSONObject? = null, node: String? = null, extraHeaders: Map<String, String> = emptyMap()): JSONObject =
        withContext(Dispatchers.IO) {
            if (addr.isEmpty() && !connect()) throw ApiError(0, "Can't reach ${site.name} right now. Check your connection, or wake one of your devices.")
            val rb = body?.toString()?.toRequestBody(JSON) ?: if (method == "POST" || method == "PUT") "{}".toRequestBody(JSON) else null
            val cl = if (p.contains("wait=1")) waitClient else client
            fun makeReq(): Request {
                val q = build(method, p, rb, node)
                return if (extraHeaders.isEmpty()) q else q.newBuilder().apply { extraHeaders.forEach { (k, v) -> header(k, v) } }.build()
            }
            val resp = try { cl.newCall(makeReq()).execute() } catch (e: IOException) {
                // the path went away (left home Wi-Fi, device slept or stopped answering, or
                // the app was in the background): find another and retry. Right after the app
                // comes back, the phone's network may need a few seconds, so keep trying for
                // up to ten seconds before giving up.
                markBad(addr)
                var r: Response? = null
                var last: Exception = e
                val until = System.currentTimeMillis() + if (AppState.quiet()) 10_000 else 2_500
                var wait = 500L
                while (r == null) {
                    try {
                        if (connect()) r = cl.newCall(makeReq()).execute()
                    } catch (x: IOException) { last = x }
                    if (r == null) {
                        if (System.currentTimeMillis() + wait > until) { Diag.log("request", "$method ${p.substringBefore('?')} failed: ${last.message}"); throw ApiError(0, "Cannot reach ${site.name}: ${last.message}") }
                        kotlinx.coroutines.delay(wait); wait = minOf(wait * 2, 3000)
                    }
                }
                r!!
            }
            // the port now leads to something else (the router's ports move, and a device's web
            // interface relay answered on one): no reply to our request, so look for the cluster again
            var reply = resp
            if (notFromCluster(reply)) {
                reply.close()
                val was = addr
                markBad(was)
                Diag.log("request", "$method ${p.substringBefore('?')}: another service answered")
                val lost = "Cannot reach ${site.name}: another service answered at its address"
                if (!connect() || addr == was) throw ApiError(0, lost)
                reply = try { cl.newCall(makeReq()).execute() } catch (e: IOException) { throw ApiError(0, "Cannot reach ${site.name}: ${e.message}") }
            }
            val first = reply.use { r ->
                val txt = r.body?.string() ?: ""
                val o = try { if (txt.startsWith("{")) JSONObject(txt) else JSONObject() } catch (_: Exception) { JSONObject() }
                if (r.code == 401 && !p.startsWith("/api/login")) {
                    Diag.log("signin", "$method ${p.substringBefore('?')} at $addr → 401 ${o.optString("error")}; signing in again with the saved key")
                }
                if (r.code == 401 && !p.startsWith("/api/login") && deviceLogin()) null
                else if (!r.isSuccessful) { Diag.log("request", "$method ${p.substringBefore('?')} → ${r.code} ${o.optString("error")}"); throw ApiError(r.code, o.s("error", "Request failed (${r.code})"), o) }
                else o
            }
            first ?: cl.newCall(makeReq())
                .execute().use { r ->
                    val txt = r.body?.string() ?: ""
                    val o = try { if (txt.startsWith("{")) JSONObject(txt) else JSONObject() } catch (_: Exception) { JSONObject() }
                    if (!r.isSuccessful) throw ApiError(r.code, o.s("error", when (r.code) {
                        // the device does not know this request: an older version (0.6.2 explains it instead of "Request failed (405)")
                        404, 405 -> (node?.let { n -> site.nodes.find { it.id == n }?.name } ?: "The device") +
                            " runs an older version of Action Tunnel that can't do this yet. Update it (tap its name on Home › Action Tunnel › Update…) and try again."
                        else -> "Request failed (${r.code})"
                    }), o)
                    o
                }
        }

    /**
     * 1.0.9: asks the device in reach whether this phone is still paired, without signing in.
     * Null when nothing answers, or the device runs a version that can't say.
     */
    suspend fun check(): JSONObject? = withContext(Dispatchers.IO) {
        try {
            if (!connect()) return@withContext null
            val req = Request.Builder().url("https://$addr/api/device/check")
                .header("X-AT-Device", "${site.deviceId}:${site.deviceSecret}").build()
            client.newCall(req).execute().use { r -> if (r.isSuccessful) JSONObject(r.body?.string() ?: "{}") else null }
        } catch (_: Exception) { null }
    }

    /** A revoked or removed phone keeps nothing it could sign in with. */
    fun forgetSignIn() {
        site.token = ""; site.keySeed = ""; site.keyCert = ""; site.keyUntil = 0
        keep()
    }

    /**
     * The session belongs to the device that issued it. When that device is asleep and
     * another one answers, sign in there with the account key kept from the last password
     * sign-in (the phone must still be paired). Returns true when a new session was made.
     */
    /** A new sign-in from this phone's key, for a connection that was refused (voice). */
    suspend fun signInAgain(): Boolean = withContext(Dispatchers.IO) { deviceLogin() }

    /** Why the last sign-in with the saved key did not work. */
    var signInFailure = ""
        private set

    private fun signInFailed(why: String): Boolean {
        signInFailure = why
        Diag.log("signin", "saved key sign-in at $addr failed: $why")
        return false
    }

    private fun deviceLogin(): Boolean {
        signInFailure = ""
        if (site.keySeed.isEmpty() || site.user.isEmpty()) return signInFailed("no saved key")
        // 0.8.5: a QR sign-in whose login length has ended does not sign in again
        if (site.keyUntil > 0 && System.currentTimeMillis() / 1000 >= site.keyUntil) { site.keySeed = ""; site.keyCert = ""; site.keyUntil = 0; keep(); return signInFailed("the QR sign-in time ended") }
        val body = jobj("user" to site.user, "seed" to site.keySeed, "cert" to site.keyCert, "until" to site.keyUntil).toString().toRequestBody(JSON)
        val req = Request.Builder().url("https://$addr/api/login/device").post(body).header("X-AT", "1")
            .header("X-AT-Device", "${site.deviceId}:${site.deviceSecret}").header("X-AT-App", BuildConfigVersion).build()
        return try {
            client.newCall(req).execute().use { r ->
                val o = JSONObject(r.body?.string() ?: "{}")
                if (!r.isSuccessful) { if (r.code == 401) { site.keySeed = ""; site.keyCert = ""; site.keyUntil = 0; keep() }; return signInFailed("${r.code} ${o.optString("error")}") }
                site.token = o.s("token"); keep(); true
            }
        } catch (e: Exception) { signInFailed(e.message ?: e.javaClass.simpleName) }
    }

    fun rawGet(p: String, rangeFrom: Long = 0): Response {
        val b = build("GET", p, null, null).newBuilder()
        if (rangeFrom > 0) b.header("Range", "bytes=$rangeFrom-")
        return longClient.newCall(b.build()).execute()
    }

    fun rawPut(p: String, body: RequestBody): Response = longClient.newCall(build("PUT", p, body, null)).execute()
    /** A body that is not JSON (a file for the chat, 0.7.1), to a chosen device. */
    fun rawPost(p: String, body: RequestBody, node: String?): Response = longClient.newCall(build("POST", p, body, node)).execute()
}

object Pairing {
    /** Payload of the QR code shown by a node ("actiontunnel:{json}"). */
    data class Payload(val site: String, val siteName: String, val node: String, val name: String, val addrs: List<String>, val pub: List<String>, val fp: String, val code: String)

    /** Compact form "AT1|code|fingerprint(base64url)|addr,addr" (0.3), or the older JSON form. */
    fun parse(text: String): Payload? = try {
        val t = text.trim()
        if (t.startsWith("AT1|")) {
            val p = t.split("|")
            val fp = android.util.Base64.decode(p[2], android.util.Base64.URL_SAFE or android.util.Base64.NO_PADDING or android.util.Base64.NO_WRAP)
                .joinToString("") { "%02x".format(it) }
            val addrs = p.getOrElse(3) { "" }.split(",").filter { it.isNotBlank() }
            Payload("", "", "", "", addrs.filter { isPrivate(it.substringBeforeLast(":")) }, addrs.filter { !isPrivate(it.substringBeforeLast(":")) }, fp, p[1])
        } else {
            val o = JSONObject(t.removePrefix("actiontunnel:"))
            Payload(o.s("site"), o.s("siteName"), o.s("node"), o.s("name"), o.a("addrs").strs(), o.a("pub").strs(), o.s("fp"), o.s("code"))
        }
    } catch (_: Exception) { null }

    /** Pairs this phone. With a typed code (no QR) the first certificate seen is trusted and shown to the user. */
    suspend fun pair(p: Payload, onFingerprint: (String) -> Unit = {}): SiteEntry = withContext(Dispatchers.IO) {
        var seen = ""
        val cl = pinnedClient({ if (p.fp.isNotEmpty()) setOf(p.fp) else emptySet() }, 20) { seen = it; onFingerprint(it) }
        var last: Exception? = null
        for (a in (p.addrs + p.pub).distinct()) {
            try {
                val body = jobj("code" to p.code, "name" to phoneName(), "kind" to "android", "hw" to installId(), "phone" to phoneId(),
                    "test" to AppState.ctx.packageName.endsWith(".test")).toString().toRequestBody(JSON)
                cl.newCall(Request.Builder().url("https://$a/api/pair").post(body).header("X-AT", "1").build()).execute().use { r ->
                    val o = JSONObject(r.body?.string() ?: "{}")
                    if (!r.isSuccessful) throw ApiError(r.code, o.s("error", "Pairing didn't work"))
                    var nodes = o.a("nodes").objs().map { NodeEntry.from(it) }
                    if (p.fp.isEmpty() && seen.isNotEmpty()) nodes = nodes.map { if (it.fp.isEmpty()) it.copy(fp = seen) else it }
                    val s = SiteEntry(o.s("site"), o.s("siteName"), nodes, o.s("device"), o.s("secret"), lastAddr = a, lastNode = p.node)
                    Store.upsert(s)
                    Store.current = s.id
                    return@withContext s
                }
            } catch (e: ApiError) { throw e } catch (e: Exception) { last = e }
        }
        throw ApiError(0, "Could not reach the device: ${last?.message ?: "no address answered"}")
    }
}

/** The name the owner gave this phone (Settings › About phone), else maker and model. */
fun phoneName(): String {
    val cr = AppState.ctx.contentResolver
    val named = listOf(
        { android.provider.Settings.Global.getString(cr, android.provider.Settings.Global.DEVICE_NAME) },
        { android.provider.Settings.Secure.getString(cr, "bluetooth_name") },
        { android.provider.Settings.System.getString(cr, "device_name") },
    ).firstNotNullOfOrNull { f -> runCatching { f() }.getOrNull()?.trim()?.takeIf { it.isNotEmpty() } }
    val model = (if (Build.MODEL.startsWith(Build.MANUFACTURER, true)) Build.MODEL else "${Build.MANUFACTURER.replaceFirstChar { it.uppercase() }} ${Build.MODEL}").trim()
    return when {
        named == null -> model
        named.equals(Build.MODEL, true) || named.equals(model, true) -> model
        else -> "$named ($model)".take(60)
    }
}

/**
 * This app install, as the cluster knows it (0.8.3): a hash of Android's ID for this app's
 * signing key and the package. Reinstalling the same app keeps it, so pairing again replaces
 * the phone's old entry instead of adding one; a test build beside the real app differs.
 */
fun installId(): String = cachedInstallId ?: runCatching {
    val aid = android.provider.Settings.Secure.getString(AppState.ctx.contentResolver, android.provider.Settings.Secure.ANDROID_ID).orEmpty()
    if (aid.isEmpty()) "" else MessageDigest.getInstance("SHA-256").digest("$aid:${AppState.ctx.packageName}".toByteArray())
        .take(16).joinToString("") { "%02x".format(it) }
}.getOrDefault("").also { cachedInstallId = it }

private var cachedInstallId: String? = null

/**
 * The phone itself (0.9.2), whatever build of the app is installed: a hash of the phone's
 * Widevine DRM ID, which stays the same when the app is installed again or signed with
 * another key (the install ID does not). Empty when the phone has no Widevine. The cluster
 * also knows a phone by its name and the account that paired it; this tells two phones with
 * the same name apart.
 */
fun phoneId(): String = cachedPhoneId ?: runCatching {
    val widevine = java.util.UUID.fromString("edef8ba9-79d6-4ace-a3c8-27dcd51d21ed")
    val drm = android.media.MediaDrm(widevine)
    val id = try { drm.getPropertyByteArray(android.media.MediaDrm.PROPERTY_DEVICE_UNIQUE_ID) } finally { drm.close() }
    if (id.isEmpty()) "" else MessageDigest.getInstance("SHA-256").digest("actiontunnel-phone:".toByteArray() + id)
        .take(16).joinToString("") { "%02x".format(it) }
}.getOrDefault("").also { cachedPhoneId = it }

private var cachedPhoneId: String? = null
