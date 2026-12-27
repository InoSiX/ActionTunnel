package app.actiontunnel

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import kotlin.concurrent.thread

/**
 * Playing videos and music from Files inside the app (0.7.6), in PlayerActivity (Media3 ExoPlayer).
 *
 * The player fetches plain URLs, but the cluster wants the session on every request and the
 * phone may be reaching it through the relay. So a tiny server on 127.0.0.1 hands the player
 * a one-time address and passes each request (with its Range, for seeking) to the cluster.
 */
object MediaPlay {
    val VIDEO = setOf("mp4", "m4v", "mkv", "webm", "mov", "avi", "ts", "m2ts", "3gp", "wmv", "flv")
    val AUDIO = setOf("mp3", "m4a", "aac", "flac", "ogg", "opus", "wav", "wma")
    fun playable(name: String) = name.substringAfterLast('.', "").lowercase().let { it in VIDEO || it in AUDIO }

    var cur by mutableStateOf<Pair<String, String>?>(null) // loc to name
    var owner: Any? = null // the player window that shows it
    var list: List<Pair<String, String>> = emptyList() // the folder's videos and music: Previous and Next step through them

    private const val ROUTE_IDLE_MS = 6 * 3600_000L
    private class Route(val loc: String, @Volatile var touched: Long = System.currentTimeMillis())

    private var server: ServerSocket? = null
    private val routes = java.util.concurrent.ConcurrentHashMap<String, Route>()

    fun play(loc: String, name: String, folder: List<Pair<String, String>> = emptyList()) {
        list = folder.filter { playable(it.second) }
        cur = loc to name
        AppState.ctx.startActivity(android.content.Intent(AppState.ctx, PlayerActivity::class.java).addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK))
    }

    /** A local address for loc that lives until the player is closed or idle for 6 hours. */
    fun url(loc: String): String {
        val now = System.currentTimeMillis()
        routes.entries.removeIf { now - it.value.touched > ROUTE_IDLE_MS }
        val s = server ?: ServerSocket(0, 50, InetAddress.getByName("127.0.0.1")).also { sv ->
            server = sv
            thread(isDaemon = true, name = "at-media") { while (!sv.isClosed) try { val c = sv.accept(); thread(isDaemon = true) { serve(c) } } catch (_: Exception) {} }
        }
        val id = randomId()
        routes[id] = Route(loc, now)
        val ext = loc.substringAfterLast('.', "bin")
        return "http://127.0.0.1:${s.localPort}/$id.$ext"
    }

    fun forget() { routes.clear() }

    private fun randomId(): String { val b = ByteArray(16); java.security.SecureRandom().nextBytes(b); return b.joinToString("") { "%02x".format(it) } }

    private fun serve(sock: Socket) = sock.use { s ->
        try {
            val inp = s.getInputStream().bufferedReader(Charsets.ISO_8859_1)
            val first = inp.readLine() ?: return
            var from = 0L
            while (true) { val l = inp.readLine() ?: break; if (l.isEmpty()) break
                if (l.startsWith("range:", true)) Regex("bytes=(\\d+)-").find(l)?.let { from = it.groupValues[1].toLong() } }
            val path = first.split(" ").getOrNull(1) ?: return
            val id = path.trimStart('/').substringBefore('.')
            val route = routes[id]
            val now = System.currentTimeMillis()
            val loc = if (route != null && now - route.touched <= ROUTE_IDLE_MS) {
                route.touched = now
                route.loc
            } else {
                if (route != null) routes.remove(id, route)
                null
            }
            val out = s.getOutputStream()
            val c = AppState.conn
            if (loc == null || c == null) { out.write("HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\nConnection: close\r\n\r\n".toByteArray()); return }
            c.rawGet("/api/fs/read?preview=1&loc=" + java.net.URLEncoder.encode(loc, "UTF-8"), from).use { r ->
                val sb = StringBuilder("HTTP/1.1 ${r.code} ${if (r.code == 206) "Partial Content" else if (r.isSuccessful) "OK" else "Error"}\r\n")
                listOf("Content-Type", "Content-Length", "Content-Range", "Accept-Ranges").forEach { h -> r.header(h)?.let { sb.append("$h: $it\r\n") } }
                if (r.header("Accept-Ranges") == null) sb.append("Accept-Ranges: bytes\r\n")
                sb.append("Connection: close\r\n\r\n")
                out.write(sb.toString().toByteArray(Charsets.ISO_8859_1))
                if (!first.startsWith("HEAD")) r.body?.byteStream()?.copyTo(out, 256 shl 10)
                out.flush()
            }
        } catch (_: Exception) { }
    }
}
