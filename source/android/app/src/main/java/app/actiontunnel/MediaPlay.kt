package app.actiontunnel

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.layout.systemBars
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Pause
import androidx.compose.material.icons.outlined.PlayArrow
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Slider
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import io.github.kdroidfilter.composemediaplayer.VideoPlayerSurface
import io.github.kdroidfilter.composemediaplayer.rememberVideoPlayerState
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import kotlin.concurrent.thread

/**
 * Playing videos and music from Files inside the app (0.7.6), with ComposeMediaPlayer.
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

    private var server: ServerSocket? = null
    private val routes = java.util.concurrent.ConcurrentHashMap<String, String>()

    fun play(loc: String, name: String) { cur = loc to name }

    /** A local address for loc that lives until the player is closed. */
    fun url(loc: String): String {
        val s = server ?: ServerSocket(0, 50, InetAddress.getByName("127.0.0.1")).also { sv ->
            server = sv
            thread(isDaemon = true, name = "at-media") { while (!sv.isClosed) try { val c = sv.accept(); thread(isDaemon = true) { serve(c) } } catch (_: Exception) {} }
        }
        val id = randomId()
        routes[id] = loc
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
            val loc = routes[path.trimStart('/').substringBefore('.')]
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

/** The player, over everything, while something plays. */
@Composable
fun MediaPlayerHost() {
    val (loc, name) = MediaPlay.cur ?: return
    Dialog({ MediaPlay.cur = null }, DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        val st = rememberVideoPlayerState()
        LaunchedEffect(loc) { st.openUri(MediaPlay.url(loc)) }
        DisposableEffect(Unit) { onDispose { MediaPlay.forget() } }
        val audio = name.substringAfterLast('.', "").lowercase() in MediaPlay.AUDIO
        Column(Modifier.fillMaxSize().background(Color.Black).windowInsetsPadding(androidx.compose.foundation.layout.WindowInsets.systemBars)) {
            Row(Modifier.fillMaxWidth().padding(8.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(name, color = Color.White, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f).padding(start = 8.dp))
                IconButton({ MediaPlay.cur = null }) { Icon(Icons.Outlined.Close, "Close", tint = Color.White) }
            }
            Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                VideoPlayerSurface(st, Modifier.fillMaxSize())
                if (audio) Text("♪", color = Color.White, fontSize = 72.sp)
                if (st.isLoading) CircularProgressIndicator(color = Color.White)
                st.error?.let { e -> Text("Cannot play this file: $e", color = Color.White, modifier = Modifier.padding(24.dp)) }
            }
            Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Slider(st.sliderPos, { st.userDragging = true; st.sliderPos = it }, onValueChangeFinished = { st.userDragging = false; st.seekTo(st.sliderPos) }, valueRange = 0f..1000f)
                Row(verticalAlignment = Alignment.CenterVertically) {
                    IconButton({ if (st.isPlaying) st.pause() else st.play() }) {
                        Icon(if (st.isPlaying) Icons.Outlined.Pause else Icons.Outlined.PlayArrow, if (st.isPlaying) "Pause" else "Play", tint = Color.White, modifier = Modifier.size(32.dp))
                    }
                    Text("${st.positionText} / ${st.durationText}", color = Color.White, fontSize = 13.sp)
                }
            }
        }
    }
}
