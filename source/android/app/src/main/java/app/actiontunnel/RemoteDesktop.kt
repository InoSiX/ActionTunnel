package app.actiontunnel

import android.content.Intent
import android.net.Uri
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.InputStream
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.ServerSocket
import java.net.Socket
import java.security.SecureRandom
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLSocket
import kotlin.concurrent.thread

/**
 * Remote desktop from the phone: a port on the phone itself (127.0.0.1) leads, through
 * the site's encrypted connection, to the Remote Desktop or VNC port of a PC. The
 * Microsoft Remote Desktop app (or any VNC viewer) connects to that local port.
 */
object RemoteDesktop {
    private class Open(val server: ServerSocket, val node: String, val port: Int)
    private val open = mutableMapOf<String, Open>()

    /** Starts (or reuses) the local port for [node]; returns it. */
    suspend fun start(conn: SiteConn, node: String, port: Int): Int = withContext(Dispatchers.IO) {
        if (conn.addr.isEmpty() && !conn.connect()) throw ApiError(0, "Cannot reach ${conn.site.name}")
        val key = "$node:$port"
        open[key]?.let { if (!it.server.isClosed) return@withContext it.server.localPort }
        // check that the PC answers before handing a port to the desktop app
        tunnel(conn, node, port).close()
        // the same local port for a PC every time (0.8.3): Windows App keys what it
        // remembers (accepted certificate, recent PCs) on the address, so a new random port
        // each time made every connection look like a new PC
        val loop = InetAddress.getByName("127.0.0.1")
        val pk = "port:$key"
        val want = prefs.getInt(pk, 0)
        val ss = ServerSocket().apply { reuseAddress = true }
        try { ss.bind(InetSocketAddress(loop, want)) }
        catch (_: Exception) { ss.close(); return@withContext bindNew(loop).also { startAccept(it, conn, node, port, key); prefs.edit().putInt(pk, it.localPort).apply() }.localPort }
        if (want == 0) prefs.edit().putInt(pk, ss.localPort).apply()
        startAccept(ss, conn, node, port, key)
        ss.localPort
    }

    private fun bindNew(loop: InetAddress) = ServerSocket().apply { reuseAddress = true; bind(InetSocketAddress(loop, 0)) }

    private fun startAccept(ss: ServerSocket, conn: SiteConn, node: String, port: Int, key: String) {
        open[key] = Open(ss, node, port)
        thread(name = "rdp-$key", isDaemon = true) {
            while (!ss.isClosed) {
                val local = try { ss.accept() } catch (_: Exception) { break }
                thread(isDaemon = true) {
                    try {
                        val up = tunnel(conn, node, port)
                        pipe(local, up)
                    } catch (_: Exception) { local.close() }
                }
            }
        }
    }

    private val prefs get() = AppState.ctx.getSharedPreferences("rdp", android.content.Context.MODE_PRIVATE)

    /** The Windows user name to put in Windows App for this PC; null = never asked, "" = left empty. */
    fun user(node: String): String? = prefs.getString("user:$node", null)
    fun setUser(node: String, u: String) = prefs.edit().putString("user:$node", u.trim()).apply()

    /** The saved Windows password for this PC, sealed with the Android Keystore (Vault); never shown. */
    fun pass(node: String): String? = prefs.getString("pass:$node", null)?.let { Vault.open(it) }?.takeIf { it.isNotEmpty() }
    fun hasPass(node: String) = prefs.contains("pass:$node")
    fun setPass(node: String, p: String) = prefs.edit().apply { if (p.isEmpty()) remove("pass:$node") else putString("pass:$node", Vault.seal(p)) }.apply()

    /** Puts the password on the clipboard marked sensitive (hidden from the clipboard preview), and clears it after a minute. */
    fun copyPass(p: String) {
        val cb = AppState.ctx.getSystemService(android.content.ClipboardManager::class.java) ?: return
        val clip = android.content.ClipData.newPlainText("Password", p)
        clip.description.extras = android.os.PersistableBundle().apply {
            putBoolean(if (android.os.Build.VERSION.SDK_INT >= 33) android.content.ClipDescription.EXTRA_IS_SENSITIVE else "android.content.extra.IS_SENSITIVE", true)
        }
        cb.setPrimaryClip(clip)
        android.os.Handler(android.os.Looper.getMainLooper()).postDelayed({
            runCatching {
                val now = cb.primaryClip
                // in the background Android hides the clipboard (null): clear it then too
                if (now == null || now.description.label == "Password" && now.itemCount > 0 && now.getItemAt(0).text?.toString() == p) cb.clearPrimaryClip()
            }
        }, 60_000)
    }

    /** The PC whose RDP user name is being asked for before Windows App opens (shown by RdpUserDialog). */
    var ask by androidx.compose.runtime.mutableStateOf<org.json.JSONObject?>(null)

    fun stopAll() { open.values.forEach { runCatching { it.server.close() } }; open.clear() }

    /** One tunnel: TLS to the connected device (pinned), HTTP/1.1 upgrade, then raw bytes. */
    private fun tunnel(conn: SiteConn, node: String, port: Int): Socket {
        val pins = conn.site.nodes.flatMap { listOf(it.fp, it.nextFp) }.filter { it.isNotEmpty() }.toSet()
        val ctx = SSLContext.getInstance("TLS").apply { init(null, arrayOf(PinnedTrust({ pins })), SecureRandom()) }
        val host = conn.addr.substringBeforeLast(":").trim('[', ']')
        val p = conn.addr.substringAfterLast(":").toIntOrNull() ?: 47110
        val s = ctx.socketFactory.createSocket() as SSLSocket
        s.connect(InetSocketAddress(host, p), 6000)
        s.soTimeout = 15000
        s.startHandshake()
        val req = buildString {
            append("GET /api/tunnel?port=$port HTTP/1.1\r\nHost: ${conn.addr}\r\nUpgrade: at-tunnel\r\nConnection: Upgrade\r\nX-AT: 1\r\n")
            append("Authorization: Bearer ${conn.site.token}\r\n")
            if (node != conn.nodeId) append("X-AT-Node: $node\r\n")
            append("\r\n")
        }
        s.outputStream.write(req.toByteArray()); s.outputStream.flush()
        val head = readHead(s.inputStream)
        val status = head.lineSequence().first().split(" ").getOrNull(1)?.toIntOrNull() ?: 0
        if (status != 101) {
            val body = runCatching { ByteArray(2000).let { b -> val n = s.inputStream.read(b); if (n > 0) String(b, 0, n) else "" } }.getOrDefault("")
            s.close()
            val msg = Regex("\"error\":\"([^\"]*)\"").find(body)?.groupValues?.get(1) ?: "the PC refused the connection ($status)"
            throw ApiError(status, msg)
        }
        s.soTimeout = 0
        return s
    }

    private fun readHead(i: InputStream): String {
        val b = StringBuilder()
        while (!b.endsWith("\r\n\r\n")) {
            val c = i.read()
            if (c < 0 || b.length > 16384) break
            b.append(c.toChar())
        }
        return b.toString()
    }

    private fun pipe(a: Socket, b: Socket) {
        val close = { runCatching { a.close() }; runCatching { b.close() } }
        thread(isDaemon = true) { try { a.getInputStream().copyTo(b.getOutputStream()) } catch (_: Exception) {}; close() }
        try { b.getInputStream().copyTo(a.getOutputStream()) } catch (_: Exception) {}
        close()
    }

    /** Opens the desktop app on the local port: Microsoft Remote Desktop (rdp://) or a VNC viewer (vnc://). */
    fun launch(localPort: Int, port: Int, name: String, user: String = ""): Boolean {
        // Windows App's rdp:// link takes the user name but has no password field
        // (learn.microsoft.com .../clients/remote-desktop-uri), so it still asks for that
        val uri = if (port == 5900) Uri.parse("vnc://127.0.0.1:$localPort")
        else Uri.parse("rdp://full%20address=s:127.0.0.1:$localPort" + (if (user.isNotBlank()) "&username=s:" + Uri.encode(user) else ""))
        return try {
            AppState.ctx.startActivity(Intent(Intent.ACTION_VIEW, uri).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            true
        } catch (_: Exception) { false }
    }
}
