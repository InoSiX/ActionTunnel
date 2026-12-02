package app.actiontunnel

import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import java.net.InetSocketAddress
import java.net.Socket
import java.net.URLEncoder

/**
 * Voice chat through Mumla (0.7.4). Mumla is a separate, GPL-licensed Mumble app, so it is
 * not built in: Action Tunnel hands it a mumble:// link with a 12-hour ticket for this phone,
 * and Mumla connects straight to the cluster's voice server. When Mumla is not installed, a
 * dialog explains and links to it; coming back with it installed connects at once.
 */
object Mumla {
    const val PKG = "se.lublin.mumla"
    fun installed(ctx: Context) = try { ctx.packageManager.getPackageInfo(PKG, 0); true } catch (_: Exception) { false }

    fun openStore(ctx: Context) {
        val market = Intent(Intent.ACTION_VIEW, Uri.parse("market://details?id=$PKG")).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        try { ctx.startActivity(market) } catch (_: Exception) {
            ctx.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse("https://f-droid.org/packages/$PKG/")).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        }
    }

    /** Asks the cluster for a ticket, finds an address that answers, and opens Mumla. Returns an error to show, or "". */
    suspend fun connect(ctx: Context): String {
        val j = try { AppState.api("GET", "/api/mumble/mumla") } catch (e: Exception) { return e.message ?: "The cluster did not answer." }
        val port = j.i("port", 64738)
        val host = withContext(Dispatchers.IO) {
            j.a("hosts").strs().firstOrNull { h -> try { Socket().use { it.connect(InetSocketAddress(h, port), 1500) }; true } catch (_: Exception) { false } }
        } ?: return if (j.b("vpn")) "The voice server on ${j.s("server")} is reachable only on the home network or with the Action Tunnel VPN on. Turn on the VPN (More › VPN) and try again, or use voice in the app."
            else "The voice server on ${j.s("server")} is reachable only on the home network. Away from home, use voice in the app."
        val enc = { s: String -> URLEncoder.encode(s, "UTF-8").replace("+", "%20") }
        val url = "mumble://${enc(j.s("user"))}:${enc(j.s("ticket"))}@$host:$port/?version=1.2.0&title=${enc(j.s("server"))}"
        return try {
            ctx.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url)).setPackage(PKG).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)); ""
        } catch (_: Exception) { "Mumla could not be opened." }
    }
}

@Composable
fun VoiceScreen() {
    var inApp by remember { mutableStateOf(false) }
    var ask by remember { mutableStateOf(false) }
    var err by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    val ctx = AppState.ctx
    val go = { AppState.scope.launchSafe { busy = true; err = Mumla.connect(ctx); busy = false } }
    if (inApp) { WebFullScreen("activities/voice"); return }
    // installed: straight to Mumla. Not installed: explain, and wait for the person to come back with it
    LaunchedEffect(Unit) { if (Mumla.installed(ctx)) go() else ask = true }
    if (ask) LaunchedEffect("wait") { while (!Mumla.installed(ctx)) delay(1500); ask = false; go() }
    Column(Modifier.fillMaxSize().padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text("Voice chat opens in Mumla, a Mumble app for Android, connected to your cluster's voice server. Your account signs in by itself; the link lasts 12 hours.", fontSize = 14.sp)
        if (busy) Text("Connecting…", color = muted())
        if (err.isNotEmpty()) Banner(err, warnC())
        Button({ if (Mumla.installed(ctx)) go() else ask = true }) { Text(if (Mumla.installed(ctx)) "Open Mumla" else "Get Mumla") }
        OutlinedButton({ inApp = true }) { Text("Use voice in the app instead") }
    }
    if (ask) AppDialog(onDismissRequest = { ask = false }, title = { Text("Mumla is not installed") },
        text = { Text("Voice chat uses Mumla, a free Mumble app for Android (it is a separate app because of its licence). Install it from the store, then come back to Action Tunnel: it connects by itself.\n\nYou can also talk in the app without Mumla, while the app stays open.") },
        confirmButton = { TextButton({ Mumla.openStore(ctx) }) { Text("Get Mumla") } },
        dismissButton = { TextButton({ ask = false; inApp = true }) { Text("Voice in the app") } })
}
