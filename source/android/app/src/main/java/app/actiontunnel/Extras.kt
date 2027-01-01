@file:OptIn(ExperimentalLayoutApi::class)

package app.actiontunnel

import android.content.Context
import android.content.pm.PackageInfo
import android.content.pm.PackageInstaller
import android.content.pm.PackageManager
import android.content.BroadcastReceiver
import android.app.PendingIntent
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import android.util.Base64
import android.util.Log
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
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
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
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.rememberScrollState
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.runtime.LaunchedEffect
import org.json.JSONObject
import java.io.File
import java.security.KeyFactory
import java.security.MessageDigest
import java.security.NoSuchAlgorithmException
import java.security.Signature
import java.security.spec.X509EncodedKeySpec

// ---------- device states ----------

/** Seen on the network (beacons, outgoing calls) but connections to it fail. */
fun notAnswering(n: JSONObject?) = n != null && !n.b("online") && n.b("seen") && n.has("answering") && !n.b("answering")

/** Addresses and messages without their port numbers. */
private fun noPort(s: String) = s.replace(Regex("\\[([0-9a-fA-F:]+)]:\\d+"), "$1").replace(Regex("([\\w-]+\\.[\\w.-]+):\\d+"), "$1")
    .replace(Regex(" on (?:TCP |UDP )?port \\d+", RegexOption.IGNORE_CASE), "").replace(Regex("\\bport \\d+", RegexOption.IGNORE_CASE), "its port")
    .replace(Regex("\\b(TCP|UDP) \\d+(?![\\d.])"), "$1").replace(Regex(" \\(e\\.g\\. \\d{4,5}\\)"), "")

/** "Why can't I reach it?": each way to the device from this phone, then as the connected device sees it. */
@Composable
fun WhyNotDialog(n: JSONObject, onDismiss: () -> Unit) {
    val id = n.s("id")
    var mine by remember { mutableStateOf<List<SiteConn.Way>?>(null) }
    var theirs by remember { mutableStateOf<JSONObject?>(null) }
    var failed by remember { mutableStateOf("") }
    androidx.compose.runtime.LaunchedEffect(id) {
        val c = AppState.conn
        val entry = c?.site?.nodes?.find { it.id == id }
        mine = if (c != null && entry != null) c.tryWays(entry) else emptyList()
        try { theirs = AppState.api("GET", "/api/diag/node?id=" + Uri.encode(id)) } catch (e: Exception) { failed = e.message ?: "no answer" }
    }
    @Composable
    fun line(what: String, ok: Boolean, detail: String) = Column {
        Row { Text(what, Modifier.weight(1f), fontSize = 13.sp, fontWeight = FontWeight.SemiBold); Text(if (ok) "Works" else "Fails", color = if (ok) good() else crit(), fontSize = 13.sp) }
        Text(noPort(detail), color = muted(), fontSize = 12.sp)
    }
    AppDialog(onDismissRequest = onDismiss, title = { Text("Why can't I reach ${n.s("name")}?") }, text = {
        Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("From this phone" + if (AppState.atHome()) ", on the home network" else ", away from home (home network addresses are not expected to work)", fontSize = 13.sp)
            val m = mine
            if (m == null) Text("Trying…", color = muted(), fontSize = 13.sp)
            else if (m.isEmpty()) Text("It has not reported an address to try.", color = muted(), fontSize = 13.sp)
            else m.forEach { line(it.kind, it.ok, it.address + if (it.ok) "" else " · " + it.result) }
            val t = theirs
            if (failed.isNotEmpty()) Text("Could not ask the cluster: $failed", color = crit(), fontSize = 13.sp)
            else if (t == null) Text("Asking the cluster…", color = muted(), fontSize = 13.sp)
            else {
                Text("From ${t.s("checkedBy")}, which this phone is connected to", fontSize = 13.sp)
                t.a("probes").objs().forEach { p ->
                    val kind = when (p.s("kind")) { "lan" -> "Home network"; "ddns" -> "Internet name"; else -> "Public address" }
                    line(kind, p.b("ok"), p.s("addr") + if (p.b("ok")) "" else " · " + p.s("result"))
                }
                t.a("advice").strs().forEach { Text(noPort(it), fontSize = 13.sp, fontWeight = FontWeight.SemiBold) }
            }
        }
    }, confirmButton = { TextButton(onDismiss) { Text("Close") } })
}

@Composable
fun NotAnsweringDialog(n: JSONObject, onDismiss: () -> Unit) {
    var check by remember { mutableStateOf(false) }
    if (check) { WhyNotDialog(n, onDismiss); return }
    AppDialog(onDismissRequest = onDismiss, title = { Text("${n.s("name")} is not answering") }, text = {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("It sends signs of life (last ${ago(n.l("lastSeen"))}), but connections to it fail. Until it answers, it is shown as offline and nothing is sent to it.", fontSize = 14.sp)
            if (n.s("netWarn").isNotEmpty()) Text(n.s("netWarn"), fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
            Text("Usual causes:", fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
            Text("• Windows treats the network as Public. Action Tunnel accepts connections on Private networks only. On the PC: Settings › Network & internet › the network › Private.\n" +
                "• It has just woken up and the service is still starting. Wait a minute.\n" +
                "• A firewall or antivirus blocks TCP port ${n.i("port", 47110)}.", fontSize = 13.sp)
            Text("You can keep using the other Cluster Nodes, and sign out, as usual.", color = muted(), fontSize = 12.sp)
        }
    }, confirmButton = { TextButton(onDismiss) { Text("OK") } }, dismissButton = { TextButton({ check = true }) { Text("Why can't I reach it?") } })
}

// ---------- removed devices asking to rejoin ----------

/** 1.0.9: old data is never shown as if it were live. */
@Composable
fun StaleBanner() {
    if (!AppState.stale) return
    val since = if (AppState.freshAt > 0) " from ${ago(AppState.freshAt)}" else " this phone saved earlier"
    Banner("Can't reach ${Store.site()?.name ?: "the cluster"}. You are seeing old data$since.", warnC()) {
        TextButton({ AppState.scope.launchSafe { AppState.conn?.connect(); AppState.refresh() } }) { Text("Retry") }
    }
}

/** 1.0.9: the device this phone is talking to is refused by the rest of the cluster: what it shows is old. */
@Composable
fun CutOffBanner() {
    if (AppState.site.optJSONObject("stranded") == null) return
    val name = AppState.nodeName(AppState.conn?.nodeId ?: "")
    Banner("$name is cut off from the cluster, so this is an old copy. Shared services are paused on it.", crit()) {
        TextButton({ AppState.scope.launchSafe { AppState.conn?.connect(); AppState.refresh() } }) { Text("Use another") }
    }
}

/** A device that was removed from the cluster asks to be let back in; the server lists these only for those who may pair devices. */
@Composable
fun RejoinBanner() {
    CutOffBanner()
    StaleBanner()
    AppState.site.a("rejoins").objs().forEach { r ->
        fun answer(what: String) = AppState.scope.launchSafe {
            if (what == "approve" && !AppState.confirmBiometric("Let ${r.s("name")} rejoin, code ${r.s("code")}")) return@launchSafe
            AppState.api("POST", "/api/rejoin/$what", jobj("id" to r.s("id"), "code" to r.s("code")))
            AppState.refresh()
        }
        Banner("${r.s("name")} asks to rejoin (from ${r.s("ip")}${if (r.s("version").isNotEmpty()) ", version ${r.s("version")}" else ""}). Approve only if it shows the code ${r.s("code")}." +
            (if (r.b("revoked")) " A Master Recovery revoked it: make sure you still have this device." else ""), warnC()) {
            TextButton({ answer("approve") }) { Text("Approve") }
            TextButton({ answer("deny") }) { Text("Deny") }
        }
    }
}

// ---------- relay holder changes ----------

@Composable
fun RelayBanner() {
    var seen by remember { mutableStateOf(Store.long("relay.seen", 0)) }
    val c = AppState.site.optJSONObject("relayChange")
    if (c == null || c.l("time") <= seen) { HoldBackBanner(); return }
    Banner("Cluster Master changed: ${c.s("fromName")} → ${c.s("toName")}, because ${c.s("why")}. Connections from outside the home move there and may drop for a moment.", warnC()) {
        TextButton({ Store.putLong("relay.seen", c.l("time")); seen = c.l("time") }) { Text("OK") }
    }
}

// the Cluster Master pair between two releases (pairupdate.go)
@Composable
fun PairUpdateBanner() {
    val u = AppState.site.optJSONObject("pairUpdate") ?: return
    var hidden by remember { mutableStateOf("") }
    if (hidden == u.s("key")) return
    Banner(u.s("text"), MaterialTheme.colorScheme.primary) {
        TextButton({ hidden = u.s("key") }) { Text("Hide") }
    }
}

// 0.8.7: the preferred Cluster Master is kept out of the role, and why
@Composable
private fun HoldBackBanner() {
    val h = AppState.site.optJSONObject("holdBack") ?: return
    val k = h.s("primary") + h.s("holder") + h.s("kind")
    var hidden by remember { mutableStateOf("") }
    if (h.s("kind") == "settling" || h.s("kind") == "confirming" || hidden == k) return
    Banner("${h.s("holderName")} is the Cluster Master, not ${h.s("primaryName")}: ${h.s("why")}." + (if (h.s("fix").isNotEmpty()) " " + h.s("fix") else ""), warnC()) {
        TextButton({ hidden = k }) { Text("Hide") }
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
    // Public half of the Action Tunnel release signing key (from source/node/releasekey.go).
    private const val RELEASE_PUBLIC_KEY = "ci0/ZNmyOJ8MonF/BXJWwbNwPtgwzaveg73H9CTlZjQ="
    private val ED25519_SPKI_PREFIX = byteArrayOf(0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x70, 0x03, 0x21, 0x00)

    suspend fun check(): JSONObject {
        val r = AppState.api("GET", "/api/update/check?for=android")
        if (r.has("signed") && !r.isNull("signed")) {
            val signed = r.optJSONObject("signed") ?: throw ApiError(0, "The update release signature is invalid. Update refused.")
            verifySigned(r, signed)
        }
        return r
    }

    private fun verifySigned(r: JSONObject, signed: JSONObject) {
        val payloadB64 = signed.s("payload")
        val sigB64 = signed.s("sig")
        if (payloadB64.isEmpty() || sigB64.isEmpty()) throw ApiError(0, "The update manifest signature is missing. Update refused.")
        val payloadBytes = try { Base64.decode(payloadB64, Base64.DEFAULT) } catch (_: Exception) { throw ApiError(0, "The update manifest payload could not be decoded. Update refused.") }
        val sigBytes = try { Base64.decode(sigB64, Base64.DEFAULT) } catch (_: Exception) { throw ApiError(0, "The update manifest signature could not be decoded. Update refused.") }
        if (Build.VERSION.SDK_INT >= 33) {
            val ok = try {
                val rawKey = Base64.decode(RELEASE_PUBLIC_KEY, Base64.DEFAULT)
                val pub = KeyFactory.getInstance("Ed25519").generatePublic(X509EncodedKeySpec(ED25519_SPKI_PREFIX + rawKey))
                Signature.getInstance("Ed25519").run { initVerify(pub); update(payloadBytes); verify(sigBytes) }
            } catch (e: NoSuchAlgorithmException) {
                Log.w("ActionTunnel", "Ed25519 unavailable on API ${Build.VERSION.SDK_INT}; skipping release signature check", e)
                true
            } catch (_: Exception) {
                throw ApiError(0, "The update manifest is not signed by the Action Tunnel release key. Update refused.")
            }
            if (!ok) throw ApiError(0, "The update manifest is not signed by the Action Tunnel release key. Update refused.")
        } else {
            Log.i("ActionTunnel", "Ed25519 unavailable on API ${Build.VERSION.SDK_INT}; skipping release signature check")
        }
        val payload = try { JSONObject(String(payloadBytes, Charsets.UTF_8)) } catch (_: Exception) {
            throw ApiError(0, "The signed update manifest could not be read. Update refused.")
        }
        val exp = payload.optLong("expires", 0L)
        if (exp <= System.currentTimeMillis() / 1000L) throw ApiError(0, "The signed update manifest has expired. Update refused.")
        val ver = payload.s("version")
        if (ver.isEmpty()) throw ApiError(0, "The signed update manifest is missing a version. Update refused.")
        r.put("latest", ver)
        if (payload.has("notes")) r.put("notes", payload.s("notes"))
        val signedSha = payload.optJSONObject("files")?.optJSONObject("pkg-android")?.s("sha256") ?: ""
        val pkgs = r.optJSONArray("packages")
        if (pkgs != null) {
            for (i in 0 until pkgs.length()) {
                val p = pkgs.optJSONObject(i) ?: continue
                if (p.s("key") == "pkg-android") {
                    if (signedSha.isEmpty()) throw ApiError(0, "The signed update manifest has no checksum for the Android app. Update refused.")
                    p.put("sha256", signedSha)
                }
            }
        }
    }

    private fun signingCerts(pi: PackageInfo): Set<String> {
        if (Build.VERSION.SDK_INT < 28) return emptySet()
        val si = pi.signingInfo ?: return emptySet()
        val sigs = if (si.hasMultipleSigners()) si.apkContentsSigners else (si.apkContentsSigners ?: si.signingCertificateHistory)
        return sigs?.map { sha256Hex(it.toByteArray()) }?.toSet() ?: emptySet()
    }

    private fun verifyApk(ctx: Context, f: File) {
        val pm = ctx.packageManager
        val flags = if (Build.VERSION.SDK_INT >= 28) PackageManager.GET_SIGNING_CERTIFICATES else 0
        @Suppress("DEPRECATION")
        val archive = (if (Build.VERSION.SDK_INT >= 33) pm.getPackageArchiveInfo(f.absolutePath, PackageManager.PackageInfoFlags.of(flags.toLong()))
        else pm.getPackageArchiveInfo(f.absolutePath, flags))
            ?: throw ApiError(0, "The downloaded file is not a valid Android package. Nothing was installed.")
        if (archive.packageName != ctx.packageName) {
            throw ApiError(0, "The downloaded update is for a different app (${archive.packageName}). Nothing was installed.")
        }
        @Suppress("DEPRECATION")
        val installed = if (Build.VERSION.SDK_INT >= 33) pm.getPackageInfo(ctx.packageName, PackageManager.PackageInfoFlags.of(flags.toLong()))
        else pm.getPackageInfo(ctx.packageName, flags)
        if (archive.longVersionCode <= installed.longVersionCode) {
            throw ApiError(0, "The downloaded update is not newer than the installed app. Downgrades are refused.")
        }
        if (Build.VERSION.SDK_INT >= 28) {
            val want = signingCerts(installed)
            val got = signingCerts(archive)
            if (want.isEmpty() || got != want) {
                throw ApiError(0, "The downloaded update is not signed with the same certificate as this app. Nothing was installed.")
            }
        }
    }

    suspend fun download(ctx: Context, pkg: JSONObject, progress: (Float) -> Unit): File = withContext(Dispatchers.IO) {
        val c = AppState.conn ?: throw ApiError(0, "Not connected")
        val wantSha = pkg.s("sha256")
        if (wantSha.isEmpty()) throw ApiError(0, "The release checksum is missing. Nothing was installed.")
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
            if (!hex.equals(wantSha, true)) { f.delete(); throw ApiError(0, "The download does not match the signed release. Nothing was installed.") }
        }
        try { verifyApk(ctx, f) } catch (e: Exception) { f.delete(); throw e }
        f
    }

    /** A checked download waiting for Android's "install unknown apps" OK; installed once it is given. */
    @Volatile var pending: File? = null

    /**
     * Installs the downloaded update straight from the app (0.7.0), with Android's package
     * installer session: Android shows its own "Update this app?" confirmation over the app,
     * nothing to find in Settings. The one thing Android insists on is the "install unknown
     * apps" permission for Action Tunnel, given once: its screen opens, and the install
     * continues by itself when the person comes back with it on.
     */
    fun install(ctx: Context, f: File) {
        try { verifyApk(ctx, f) } catch (e: Exception) {
            f.delete(); pending = null
            AppState.toast(e.message ?: "The update could not be verified. Nothing was installed.")
            return
        }
        if (Build.VERSION.SDK_INT >= 26 && !ctx.packageManager.canRequestPackageInstalls()) {
            pending = f
            AppState.scope.launchSafe {
                if (Explain.ask("Installing updates", Explain.INSTALL, "Open the setting"))
                    ctx.startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:" + ctx.packageName)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            }
            return
        }
        pending = null
        try {
            val pi = ctx.packageManager.packageInstaller
            val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL)
            params.setAppPackageName(ctx.packageName)
            if (Build.VERSION.SDK_INT >= 31) params.setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED)
            val id = pi.createSession(params)
            pi.openSession(id).use { s ->
                s.openWrite("ActionTunnel.apk", 0, f.length()).use { out -> f.inputStream().use { it.copyTo(out) }; s.fsync(out) }
                val flags = PendingIntent.FLAG_UPDATE_CURRENT or (if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0)
                val cb = PendingIntent.getBroadcast(ctx, id, Intent(ctx, InstallReceiver::class.java).setPackage(ctx.packageName), flags)
                s.commit(cb.intentSender)
            }
        } catch (e: Exception) {
            // the classic way, through Android's installer screen
            val uri = FileProvider.getUriForFile(ctx, ctx.packageName + ".files", f)
            ctx.startActivity(Intent(Intent.ACTION_VIEW).setDataAndType(uri, "application/vnd.android.package-archive")
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK))
        }
    }

    /** Back in the app after the permission screen: go on with the waiting update. */
    fun resume(ctx: Context) {
        val f = pending ?: return
        if (Build.VERSION.SDK_INT >= 26 && !ctx.packageManager.canRequestPackageInstalls()) return
        if (f.exists()) install(ctx, f) else pending = null
    }

    /** When the app opens: is there a newer app (asked at most every 6 hours)? */
    suspend fun offer(): JSONObject? {
        val now = System.currentTimeMillis()
        if (now - Store.long("upd.asked") < 6 * 3600_000L) return null
        Store.putLong("upd.asked", now)
        val r = try { check() } catch (_: Exception) { return null }
        val pkg = r.a("packages").objs().find { it.s("key") == "pkg-android" } ?: return null
        if (!newerThan(r.s("latest"), BuildConfigVersion) || Store.str("upd.skip") == r.s("latest")) return null
        return jobj("latest" to r.s("latest"), "notes" to r.s("notes"), "pkg" to pkg)
    }
}

/** The package installer's answers: its confirmation screen when it needs one, or the outcome. */
class InstallReceiver : BroadcastReceiver() {
    override fun onReceive(c: Context, i: Intent) {
        when (i.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                @Suppress("DEPRECATION") val confirm = if (Build.VERSION.SDK_INT >= 33) i.getParcelableExtra(Intent.EXTRA_INTENT, Intent::class.java) else i.getParcelableExtra(Intent.EXTRA_INTENT)
                confirm?.let { c.startActivity(it.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
            }
            PackageInstaller.STATUS_SUCCESS -> {}
            PackageInstaller.STATUS_FAILURE_ABORTED -> UpdateJobs.appFailed("The update was not installed")
            else -> UpdateJobs.appFailed("The update could not be installed: " + (i.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE) ?: "unknown reason"))
        }
    }
}

/** Shown when the app opens and a newer version exists (0.7.0): download and install from here. */
@Composable
fun UpdateOffer() {
    val ctx = LocalContext.current
    var offer by remember { mutableStateOf<JSONObject?>(null) }
    LaunchedEffect(AppState.conn) { if (AppState.conn != null) { kotlinx.coroutines.delay(4000); offer = AppUpdate.offer() } }
    val o = offer ?: return
    AlertDialog(onDismissRequest = { offer = null },
        title = { Text("Action Tunnel ${o.s("latest")} is available") },
        text = { Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("This app is $BuildConfigVersion.${if (o.s("notes").isNotEmpty()) " " + o.s("notes") else ""}", fontSize = 13.sp)
            Text("It is downloaded through your cluster, checked against the signed release, and installed by Android. You stay signed in.", fontSize = 12.sp, color = muted())
        } },
        confirmButton = { Button({ UpdateJobs.app(ctx, o.optJSONObject("pkg")); offer = null }) { Text("Download and install") } },
        dismissButton = { Row {
            TextButton({ Store.putStr("upd.skip", o.s("latest")); offer = null }) { Text("Skip this version") }
            TextButton({ offer = null }) { Text("Later") }
        } })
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
                AppState.scope.launchSafe { try { res = AppUpdate.check(); if (res?.s("error")?.isEmpty() == true) { AppState.refresh(); Updates.checked() } } catch (e: Exception) { err = e.message ?: "Failed" } finally { busy = false } }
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
