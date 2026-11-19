@file:OptIn(ExperimentalLayoutApi::class)

package app.actiontunnel

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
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
import androidx.core.content.FileProvider
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.runtime.LaunchedEffect
import org.json.JSONObject
import java.io.File
import java.security.MessageDigest

// ---------- device states ----------

/** Seen on the network (beacons, outgoing calls) but connections to it fail. */
fun notAnswering(n: JSONObject?) = n != null && !n.b("online") && n.b("seen") && n.has("answering") && !n.b("answering")

@Composable
fun NotAnsweringDialog(n: JSONObject, onDismiss: () -> Unit) {
    AppDialog(onDismissRequest = onDismiss, title = { Text("${n.s("name")} is not answering") }, text = {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("It sends signs of life (last ${ago(n.l("lastSeen"))}), but connections to it fail. Until it answers, it is shown as offline and nothing is sent to it.", fontSize = 14.sp)
            if (n.s("netWarn").isNotEmpty()) Text(n.s("netWarn"), fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
            Text("Usual causes:", fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
            Text("• Windows treats the network as Public. Action Tunnel accepts connections on Private networks only. On the PC: Settings › Network & internet › the network › Private.\n" +
                "• It has just woken up and the service is still starting. Wait a minute.\n" +
                "• A firewall or antivirus blocks TCP port ${n.i("port", 47110)}.", fontSize = 13.sp)
            Text("You can keep using the other devices, and sign out, as usual.", color = muted(), fontSize = 12.sp)
        }
    }, confirmButton = { TextButton(onDismiss) { Text("OK") } })
}

// ---------- relay holder changes ----------

@Composable
fun RelayBanner() {
    val c = AppState.site.optJSONObject("relayChange") ?: return
    var seen by remember { mutableStateOf(Store.long("relay.seen", 0)) }
    if (c.l("time") <= seen) return
    Banner("Relay holder changed: ${c.s("fromName")} → ${c.s("toName")}, because ${c.s("why")}. Connections from outside the home move there and may drop for a moment.", warnC()) {
        TextButton({ Store.putLong("relay.seen", c.l("time")); seen = c.l("time") }) { Text("OK") }
    }
}

// ---------- PawnIO ----------

@Composable
fun PawnBanner(onInfo: (JSONObject) -> Unit) {
    val miss = AppState.nodes().filter { it.s("pawnio") == "missing" && AppState.can("metrics.view", it.s("id")) }
    if (miss.isEmpty()) return
    Banner((if (miss.size == 1) "${miss[0].s("name")} has" else miss.joinToString(", ") { it.s("name") } + " have") +
        " no PawnIO driver: temperatures and fans are missing there.", warnC()) {
        miss.forEach { n -> IconButton({ onInfo(n) }, Modifier.size(32.dp)) { Icon(Icons.Outlined.Info, "Details for ${n.s("name")}", Modifier.size(18.dp)) } }
    }
}

@Composable
fun PawnDialog(n: JSONObject, onDismiss: () -> Unit) {
    val canInstall = AppState.can("devices.config", n.s("id")) && n.b("online")
    var busy by remember { mutableStateOf(false) }
    var msg by remember { mutableStateOf("") }
    AppDialog(onDismissRequest = onDismiss, title = { Text("PawnIO on ${n.s("name")}") }, text = {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("Temperatures, fan speeds, GPU data and disk activity on Windows come from LibreHardwareMonitor, which needs the PawnIO driver: a small signed driver installed separately. Without it, CPU, memory, disks and network still work.", fontSize = 14.sp)
            Text(if (canInstall) "Install starts the official installer on ${n.s("name")}; Windows asks someone at that PC to confirm." else "On ${n.s("name")}, download the installer from pawnio.eu and run it.", fontSize = 13.sp)
            if (msg.isNotEmpty()) Text(msg, fontSize = 13.sp, color = muted())
        }
    }, confirmButton = {
        if (canInstall) Button({
            busy = true
            AppState.scope.launchSafe {
                msg = try { AppState.api("POST", "/api/sensors/pawnio", JSONObject(), n.s("id")).s("message") } catch (e: Exception) { e.message ?: "Failed" }
                busy = false
            }
        }, enabled = !busy) { Text("Install") }
    }, dismissButton = {
        Row {
            TextButton({ openUrl("https://pawnio.eu") }) { Text("pawnio.eu") }
            TextButton(onDismiss) { Text("Close") }
        }
    })
}

// ---------- units ----------

@Composable
fun UnitsCard() {
    var tick by remember { mutableStateOf(0) }
    fun set(k: String, v: String) {
        AppState.prefs = JSONObject(AppState.prefs.put(k, v).toString()); AppState.savePrefs(); tick++
    }
    Card(padding = 12) {
        Text("Units", fontWeight = FontWeight.SemiBold)
        Text("Saved with your account: the web and Windows app show the same.", color = muted(), fontSize = 12.sp)
        @Suppress("UNUSED_EXPRESSION") tick
        UnitRow("Temperature", listOf("C" to "°C", "F" to "°F"), unit("units_temp", "C")) { set("units_temp", it) }
        UnitRow("Network speed", listOf("bits" to "Mb/s", "bytes" to "MB/s"), unit("units", "bits")) { set("units", it) }
        UnitRow("Sizes", listOf("bin" to "1024", "si" to "1000"), unit("units_size", "bin")) { set("units_size", it) }
        UnitRow("Clock", listOf("" to "Phone", "24" to "24 h", "12" to "12 h"), unit("units_clock", "")) { set("units_clock", it) }
    }
}

@Composable
fun UnitRow(label: String, opts: List<Pair<String, String>>, cur: String, onPick: (String) -> Unit) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Text(label, Modifier.weight(1f), fontSize = 14.sp)
        opts.forEach { (k, l) -> FilterChip(cur == k, { onPick(k) }, { Text(l, fontSize = 12.sp) }, Modifier.padding(start = 6.dp)) }
    }
}

// ---------- profile import / export ----------

@Composable
fun ProfileCard() {
    val ctx = LocalContext.current
    val save = rememberLauncherForActivityResult(ActivityResultContracts.CreateDocument("application/json")) { uri ->
        if (uri != null) AppState.scope.launchSafe {
            val j = jobj("type" to "actiontunnel-profile", "version" to 1, "theme" to jobj("mode" to Theme.mode, "pal" to Theme.pal, "sync" to Theme.sync), "layout" to AppState.prefs)
            withContext(Dispatchers.IO) { ctx.contentResolver.openOutputStream(uri)?.use { it.write(j.toString(2).toByteArray()) } }
            AppState.toast("Profile exported")
        }
    }
    val open = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri != null) AppState.scope.launchSafe {
            val txt = withContext(Dispatchers.IO) { ctx.contentResolver.openInputStream(uri)?.use { it.readBytes().toString(Charsets.UTF_8) } } ?: ""
            val j = try { JSONObject(txt) } catch (_: Exception) { null }
            if (j == null || j.s("type") != "actiontunnel-profile") { AppState.toast("That file isn't an Action Tunnel profile."); return@launchSafe }
            j.optJSONObject("layout")?.let { AppState.prefs = it }
            j.optJSONObject("theme")?.let { Theme.fromServer(it) }
            AppState.api("POST", "/api/me/prefs", jobj("layout" to AppState.prefs, "theme" to j.optJSONObject("theme")))
            AppState.toast("Profile imported")
        }
    }
    Card(padding = 12) {
        Text("Profile", fontWeight = FontWeight.SemiBold)
        Text("Theme, units, Home and Monitor layout, folded sections and fan names, as a file. The same file works in the web and Windows app.", color = muted(), fontSize = 12.sp)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            OutlinedButton({ save.launch("ActionTunnel-profile-${AppState.me.s("user")}.json") }) { Text("Export", fontSize = 13.sp) }
            OutlinedButton({ open.launch(arrayOf("application/json", "text/plain", "*/*")) }) { Text("Import", fontSize = 13.sp) }
        }
    }
}

// ---------- app updates from the Action Tunnel GitHub project ----------

/**
 * The phone asks a device of the site, which reads the signed release manifest from
 * GitHub (with the site's token if the repository is private). The APK is fetched
 * through that device and checked against the SHA-256 in the signed manifest; Android
 * itself then checks that it is signed with the same key as the installed app.
 */
object AppUpdate {
    suspend fun check(): JSONObject = AppState.api("GET", "/api/update/check?for=android")

    suspend fun download(ctx: Context, pkg: JSONObject, progress: (Float) -> Unit): File = withContext(Dispatchers.IO) {
        val c = AppState.conn ?: throw ApiError(0, "Not connected")
        val dir = File(ctx.cacheDir, "updates").apply { mkdirs(); listFiles()?.forEach { it.delete() } }
        val f = File(dir, pkg.s("file").ifEmpty { "ActionTunnel.apk" }.replace(Regex("[^A-Za-z0-9._-]"), "_"))
        c.rawGet("/api/update/download?key=" + Uri.encode(pkg.s("key"))).use { r ->
            if (!r.isSuccessful) throw ApiError(r.code, "The download failed (${r.code})")
            val body = r.body ?: throw ApiError(0, "Empty download")
            val total = body.contentLength().takeIf { it > 0 } ?: pkg.s("size").toLongOrNull() ?: -1
            val md = MessageDigest.getInstance("SHA-256")
            var got = 0L
            body.byteStream().use { inp -> f.outputStream().use { out ->
                val buf = ByteArray(64 * 1024)
                while (true) { val n = inp.read(buf); if (n < 0) break; out.write(buf, 0, n); md.update(buf, 0, n); got += n; if (total > 0) progress(got.toFloat() / total) }
            } }
            val hex = md.digest().joinToString("") { "%02x".format(it) }
            if (!hex.equals(pkg.s("sha256"), true)) { f.delete(); throw ApiError(0, "The download does not match the signed release. Nothing was installed.") }
        }
        f
    }

    fun install(ctx: Context, f: File) {
        if (Build.VERSION.SDK_INT >= 26 && !ctx.packageManager.canRequestPackageInstalls()) {
            AppState.toast("Android needs your OK first: allow Action Tunnel to install apps, then tap Install again.")
            ctx.startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:" + ctx.packageName)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            return
        }
        val uri = FileProvider.getUriForFile(ctx, ctx.packageName + ".files", f)
        ctx.startActivity(Intent(Intent.ACTION_VIEW).setDataAndType(uri, "application/vnd.android.package-archive")
            .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK))
    }
}

@Composable
fun UpdateCard() {
    val ctx = LocalContext.current
    var res by remember { mutableStateOf<JSONObject?>(null) }
    var busy by remember { mutableStateOf(false) }
    var prog by remember { mutableStateOf(-1f) }
    var file by remember { mutableStateOf<File?>(null) }
    var err by remember { mutableStateOf("") }
    var lastCheck by remember { mutableStateOf(0L) }
    var now by remember { mutableStateOf(System.currentTimeMillis()) }
    // a second check waits 10 seconds (0.6.3); the button counts down meanwhile
    val wait = ((lastCheck + 10_000 - now) / 1000).coerceAtLeast(0)
    LaunchedEffect(lastCheck) { while (System.currentTimeMillis() < lastCheck + 10_000) { now = System.currentTimeMillis(); kotlinx.coroutines.delay(250) }; now = System.currentTimeMillis() }
    Card(padding = 12) {
        // the check button sits opposite the title, barely taller than the title text
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Text("App updates", fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
            OutlinedButton({
                busy = true; err = ""; lastCheck = System.currentTimeMillis(); now = lastCheck
                AppState.scope.launchSafe { try { res = AppUpdate.check() } catch (e: Exception) { err = e.message ?: "Failed" } finally { busy = false } }
            }, enabled = !busy && wait == 0L, modifier = Modifier.heightIn(min = 28.dp).height(28.dp),
                contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 12.dp, vertical = 0.dp)) {
                Text(when { busy -> "Checking…"; wait > 0 -> "Check again in ${wait}s"; else -> "Check for updates" }, fontSize = 12.sp)
            }
        }
        Text("This app is $BuildConfigVersion. Releases come from the Action Tunnel project on GitHub and are signed.", color = muted(), fontSize = 12.sp)
        val r = res
        val pkg = r?.a("packages")?.objs()?.find { it.s("key") == "pkg-android" }
        val newer = r != null && pkg != null && newerThan(r.s("latest"), BuildConfigVersion)
        when {
            err.isNotEmpty() -> Text(err, color = crit(), fontSize = 13.sp)
            r == null -> {}
            r.s("error").isNotEmpty() -> Text(r.s("error"), color = warnC(), fontSize = 13.sp)
            newer -> Text("Version ${r.s("latest")} is available.${if (r.s("notes").isNotEmpty()) " " + r.s("notes") else ""}", fontSize = 13.sp)
            else -> Text("Up to date (newest: ${r.s("latest")}).", color = good(), fontSize = 13.sp)
        }
        if (prog >= 0f) LinearProgressIndicator({ prog }, Modifier.fillMaxWidth())
        if (newer && pkg != null) Button({
            val f = file
            if (f != null && f.exists()) { AppUpdate.install(ctx, f); return@Button }
            busy = true; err = ""; prog = 0f
            AppState.scope.launchSafe {
                try { file = AppUpdate.download(ctx, pkg) { prog = it }; file?.let { AppUpdate.install(ctx, it) } }
                catch (e: Exception) { err = e.message ?: "Failed" } finally { busy = false; prog = -1f }
            }
        }, enabled = !busy, modifier = Modifier.fillMaxWidth()) { Text("Download and install ${r?.s("latest") ?: ""}") }
    }
}

fun newerThan(a: String, b: String): Boolean {
    val pa = a.split("."); val pb = b.split(".")
    for (i in 0 until 3) {
        val x = pa.getOrNull(i)?.toIntOrNull() ?: 0; val y = pb.getOrNull(i)?.toIntOrNull() ?: 0
        if (x != y) return x > y
    }
    return false
}

@Composable
fun WarnIcon() = Icon(Icons.Outlined.WarningAmber, "Warning", Modifier.size(16.dp), tint = warnC())

@Composable
fun Gap(w: Int = 6) = Spacer(Modifier.width(w.dp))
