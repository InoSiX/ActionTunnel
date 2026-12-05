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
import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.DisposableEffect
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
    suspend fun connect(ctx: Context, channel: String = ""): String {
        val j = try { AppState.api("GET", "/api/mumble/mumla") } catch (e: Exception) { return e.message ?: "The cluster did not answer." }
        // 0.7.6: each target has its own port; the internet name uses the router's outside port
        val targets = j.a("targets").objs().map { it.s("host") to it.i("port", 64738) }
            .ifEmpty { j.a("hosts").strs().map { it to j.i("port", 64738) } }
        val (host, port) = withContext(Dispatchers.IO) {
            val local = AppState.atHome()
            // away from home the LAN addresses cannot answer: try the internet name first
            targets.sortedBy { (h, _) -> if (local == isPrivate(h)) 0 else 1 }
                .firstOrNull { (h, p) -> try { Socket().use { it.connect(InetSocketAddress(h, p), 2500) }; true } catch (_: Exception) { false } }
        } ?: return if (j.s("ddns").isNotEmpty()) "The voice server on ${j.s("server")} did not answer at home, on the VPN or at ${j.s("ddns")}. If you forwarded the voice port to a different outside number, set it in Settings › Connection › Outside ports."
            else if (j.b("vpn")) "The voice server on ${j.s("server")} is reachable only on the home network or with the Action Tunnel VPN on, because the cluster has no internet name. Turn on the VPN (More › VPN) and try again, or use voice in the app."
            else "The voice server on ${j.s("server")} is reachable only on the home network. Set the cluster's internet name (Settings › Connection) to use it from outside."
        val enc = { s: String -> URLEncoder.encode(s, "UTF-8").replace("+", "%20") }
        // 0.8.2: a media room opens Mumla in its voice channel (the path is the channel)
        val url = "mumble://${enc(j.s("user"))}:${enc(j.s("ticket"))}@$host:$port/${enc(channel)}?version=1.2.0&title=${enc(j.s("server"))}"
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
    // 0.7.6: voice sounds from the phone, the speaker or Bluetooth (by default Bluetooth when connected, else the speaker)
    DisposableEffect(Unit) { VoiceAudio.apply(ctx, false); onDispose { } }
    if (inApp) { DisposableEffect("inApp") { VoiceAudio.apply(ctx, true); onDispose { VoiceAudio.release(ctx) } }; Column(Modifier.fillMaxSize()) { Box(Modifier.padding(horizontal = 12.dp)) { VoiceOutputPicker() }; Box(Modifier.weight(1f)) { WebFullScreen("activities/voice") } }; return }
    // installed: straight to Mumla. Not installed: explain, and wait for the person to come back with it
    LaunchedEffect(Unit) { if (Mumla.installed(ctx)) go() else ask = true }
    if (ask) LaunchedEffect("wait") { while (!Mumla.installed(ctx)) delay(1500); ask = false; go() }
    Column(Modifier.fillMaxSize().padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text("Voice chat opens in Mumla, a Mumble app for Android, connected to your cluster's voice server. Your account signs in by itself; the link lasts 12 hours.", fontSize = 14.sp)
        VoiceOutputPicker()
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
