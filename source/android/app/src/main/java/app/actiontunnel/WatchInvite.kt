package app.actiontunnel

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Intent
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Link
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONObject
import java.net.URLEncoder

/**
 * Watch Together guest links, as the web and Windows rooms have them: a link (and its QR code)
 * that lets a friend watch this room from a web browser. Shows the links in force (who is in by
 * each, Remove, End), and makes new ones. Rooms live on the chat holder, so every call goes there.
 */
@Composable
fun WatchInviteDialog(roomId: String, hub: String, close: () -> Unit) {
    val ctx = LocalContext.current
    val dev = AppState.me.s("device")
    val path = "/api/watch/guests?id=${URLEncoder.encode(roomId, "UTF-8")}&device=${URLEncoder.encode(dev, "UTF-8")}"
    var data by remember { mutableStateOf<JSONObject?>(null) }
    var err by remember { mutableStateOf("") }
    var made by remember { mutableStateOf<JSONObject?>(null) }
    var busy by remember { mutableStateOf(false) }
    var hours by remember { mutableStateOf("24") }
    var picked by remember { mutableStateOf<String?>(null) } // untouched: the cluster's own tunnel setting
    var label by remember { mutableStateOf("") }
    var reload by remember { mutableStateOf(0) }
    var endAsk by remember { mutableStateOf("") }
    LaunchedEffect(reload) {
        try { data = AppState.api("GET", path, null, hub); err = "" } catch (e: Exception) { err = e.message ?: "Could not load the guest links" }
    }
    val tunnel = picked ?: data?.s("tunnel")?.ifEmpty { null } ?: "none"
    fun remove(q: String) = AppState.scope.launchSafe {
        try { AppState.api("DELETE", "$path&$q", null, hub); reload++ } catch (e: Exception) { err = e.message ?: "It did not work" }
    }

    val m = made
    if (m != null) {
        val url = m.s("url")
        AppDialog(onDismissRequest = { made = null; reload++ }, title = { Text(if (url.isEmpty()) "No link to share" else "Guest link ready") }, text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                if (url.isEmpty()) Text(m.s("warn").ifEmpty { "No internet address is known for the cluster." }, color = crit(), fontSize = 13.sp)
                else {
                    // a tunnel was asked for and did not start: say so before the code is shared
                    if (m.b("noTunnel")) Text(m.s("warn").ifEmpty { "The tunnel did not start, so this is a direct link." }, color = crit(), fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                    val bmp = remember(url) { Profile.qr(url) }
                    if (bmp != null) Image(bmp, "QR code of the guest link", Modifier.size(240.dp))
                    Text(url, fontSize = 12.sp, color = muted())
                    Text("Friends open it (or scan the code) in Chrome, Edge, Firefox or Safari, type a name and watch along. It works until ${whenStr(m.l("exp"))}, or until the room closes. Copy or share it now: it is shown only this once.", fontSize = 13.sp)
                    if (m.s("warn").isNotEmpty() && !m.b("noTunnel")) Text(m.s("warn"), fontSize = 12.sp, color = warnC())
                    Text("Their browser may warn about the certificate the first time; they can continue.", fontSize = 12.sp, color = muted())
                }
            }
        }, confirmButton = {
            if (url.isNotEmpty()) TextButton({
                val i = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, "Watch with me: $url")
                ctx.startActivity(Intent.createChooser(i, "Share the guest link").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            }) { Text("Share") }
        }, dismissButton = {
            Row {
                if (url.isNotEmpty()) TextButton({
                    ctx.getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText("Guest link", url))
                }) { Text("Copy") }
                TextButton({ made = null; reload++ }) { Text("Done") }
            }
        })
        return
    }

    AppDialog(onDismissRequest = close, title = { Text("Invite guests to this room") }, text = {
        Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text("A link friends open in a web browser to watch this room with you, without Action Tunnel or an account. Only the host plays and pauses.", fontSize = 13.sp, color = muted())
            OutlinedTextField(label, { label = it.take(60) }, Modifier.fillMaxWidth(), singleLine = true, label = { Text("Who it's for (optional)") })
            Text("Lasts", fontSize = 13.sp)
            Tabs(listOf("1" to "1 hour", "4" to "4 hours", "24" to "1 day", "72" to "3 days", "168" to "7 days"), hours) { hours = it }
            Text("Zero-account tunnel", fontSize = 13.sp)
            Tabs(listOf("none" to "Off (direct link)", "cloudflare" to "Cloudflare", "localhostrun" to "localhost.run (slow)"), tunnel) { picked = it }
            Text("Turn a tunnel on if friends can't reach your router port directly.", fontSize = 12.sp, color = muted())
            Button({
                busy = true; err = ""
                AppState.scope.launchSafe {
                    try {
                        val body = jobj("id" to roomId, "device" to dev, "hours" to hours.toDouble(), "label" to label.trim())
                        picked?.let { body.put("tunnel", it != "none").put("tunnelProvider", if (it != "none") it else "") }
                        val asked = tunnel != "none"
                        val res = AppState.api("POST", "/api/watch/guests", body, hub)
                        made = res.put("noTunnel", asked && !res.b("tunnel"))
                        label = ""
                    } catch (e: Exception) { err = e.message ?: "Could not make the link" } finally { busy = false }
                }
            }, enabled = !busy) { Icon(Icons.Outlined.Link, null, Modifier.size(16.dp)); Spacer(Modifier.width(6.dp)); Text(if (busy) "Making…" else "Make a guest link") }
            if (err.isNotEmpty()) Text(err, color = crit(), fontSize = 13.sp)
            val links = data?.a("links")?.objs().orEmpty()
            if (links.isNotEmpty()) {
                HorizontalDivider()
                Text("Links in force", fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                links.forEach { g ->
                    val guests = g.a("guests").objs()
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(g.s("label").ifEmpty { "Guest link" }, fontSize = 14.sp)
                            Text(listOfNotNull("until ${whenStr(g.l("exp"))}", "through the tunnel".takeIf { g.b("tunnel") }, "${guests.size} in now".takeIf { guests.isNotEmpty() },
                                "used ${g.i("uses")}×".takeIf { g.i("uses") > 0 }, "by ${g.s("by")}").joinToString(" · "), fontSize = 12.sp, color = muted())
                        }
                        TextButton({ endAsk = g.s("id") }) { Text("End", color = crit()) }
                    }
                    guests.forEach { x ->
                        Row(Modifier.padding(start = 14.dp), verticalAlignment = Alignment.CenterVertically) {
                            Text("${x.s("name")} (guest)", Modifier.weight(1f), fontSize = 13.sp)
                            TextButton({ remove("guest=${URLEncoder.encode(x.s("sid"), "UTF-8")}") }) { Text("Remove") }
                        }
                    }
                }
            }
        }
    }, confirmButton = { TextButton(close) { Text("Close") } })
    if (endAsk.isNotEmpty()) ConfirmDialog("End this guest link?", "Everyone who came in by it leaves the room.", "End link", danger = true, onDismiss = { endAsk = "" }) {
        remove("link=${URLEncoder.encode(endAsk, "UTF-8")}"); endAsk = ""
    }
}
