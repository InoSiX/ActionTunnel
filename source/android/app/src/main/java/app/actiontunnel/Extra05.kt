@file:OptIn(ExperimentalMaterial3Api::class)

package app.actiontunnel

// 0.5.0: Transfers button, files sent to this phone, This phone in Files, Cloud,
// Deployment, VPN, Remote connections, device version and update.

import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.OpenInNew
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Bolt
import androidx.compose.material.icons.outlined.Cloud
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material.icons.outlined.DeveloperBoard
import androidx.compose.material.icons.outlined.PhoneAndroid
import androidx.compose.material.icons.outlined.Storage
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.material.icons.outlined.Download
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Share
import androidx.compose.material.icons.outlined.Shield
import androidx.compose.material.icons.outlined.SystemUpdate
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.documentfile.provider.DocumentFile
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject

// ---------- Transfers button in the title bar ----------

object Activity {
    var count by mutableStateOf(0)
    var running by mutableStateOf(0)
    var scheduled by mutableStateOf(0)
    var data by mutableStateOf(JSONObject())
    suspend fun poll() {
        try {
            val r = AppState.api("GET", "/api/activity")
            data = r; running = r.a("active").length(); scheduled = r.a("scheduled").length(); count = running + scheduled
        } catch (_: Exception) {}
    }
}

// ---------- files sent to this phone from a PC or the web ----------

object Inbox {
    private val busy = java.util.concurrent.atomic.AtomicBoolean(false)
    suspend fun poll(ctx: Context) {
        val me = AppState.me.s("device")
        if (me.isEmpty() || !busy.compareAndSet(false, true)) return
        try {
            val r = AppState.api("GET", "/api/inbox?device=" + enc(me))
            for (x in r.a("items").objs()) {
                var n = 0
                for (loc in x.a("items").strs()) n += queue(ctx, loc, 0)
                AppState.api("POST", "/api/inbox/done", jobj("id" to x.s("id")))
                if (n > 0) AppState.toast("${x.s("by")} sent $n file${if (n == 1) "" else "s"}: downloading to Downloads › Action Tunnel")
            }
        } catch (_: Exception) {} finally { busy.set(false) }
    }

    /** Queues a file, or every file of a folder, for download. */
    suspend fun queue(ctx: Context, loc: String, depth: Int): Int {
        val parent = loc.substringBeforeLast('/')
        val name = loc.substringAfterLast('/')
        val list = try { AppState.api("GET", "/api/fs/list?loc=" + enc(parent)).a("entries").objs() } catch (_: Exception) { emptyList() }
        val e = list.find { it.s("name") == name }
        if (e == null || !e.b("dir")) { Downloads.add(ctx, loc, name, e?.l("size") ?: 0); return 1 }
        if (depth > 6) return 0
        var n = 0
        val kids = try { AppState.api("GET", "/api/fs/list?loc=" + enc(loc)).a("entries").objs() } catch (_: Exception) { emptyList() }
        for (k in kids) n += if (k.b("dir")) queue(ctx, "$loc/${k.s("name")}", depth + 1) else { Downloads.add(ctx, "$loc/${k.s("name")}", k.s("name"), k.l("size")); 1 }
        return n
    }
}

// ---------- This phone as a source and destination in Files ----------
//
// "p/local/<n>/<path>": a folder of this phone the user picked (Android asks once
// per folder), browsed here; copying from it uploads, copying to this phone downloads
// into Downloads › Action Tunnel. "i/<device>": another phone of the account; copying
// there leaves a delivery note that the phone collects when its app is open.

object PhoneFolders {
    fun list(): List<Pair<String, Uri>> = Store.str("phoneFolders", "[]").let { JSONArray(it) }.let { a ->
        (0 until a.length()).map { a.getJSONObject(it) }.map { it.s("name") to Uri.parse(it.s("uri")) }
    }
    fun add(ctx: Context, uri: Uri) {
        ctx.contentResolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION)
        val name = DocumentFile.fromTreeUri(ctx, uri)?.name ?: "Folder"
        val a = JSONArray(Store.str("phoneFolders", "[]"))
        if ((0 until a.length()).none { a.getJSONObject(it).s("uri") == uri.toString() }) a.put(jobj("name" to name, "uri" to uri.toString()))
        Store.putStr("phoneFolders", a.toString())
    }
    fun remove(uri: String) {
        val a = JSONArray(Store.str("phoneFolders", "[]")); val b = JSONArray()
        (0 until a.length()).map { a.getJSONObject(it) }.filter { it.s("uri") != uri }.forEach { b.put(it) }
        Store.putStr("phoneFolders", b.toString())
    }
    /** The document for "p/local/<index>/<sub/path>". */
    fun resolve(ctx: Context, loc: String): DocumentFile? {
        val p = loc.split("/")
        val idx = p.getOrNull(2)?.toIntOrNull() ?: return null
        var d = list().getOrNull(idx)?.second?.let { DocumentFile.fromTreeUri(ctx, it) } ?: return null
        for (part in p.drop(3)) d = d.findFile(part) ?: return null
        return d
    }
}

const val PHONE_KEY = "p/local"
fun isPhoneLoc(loc: String) = loc.startsWith("p/")
fun isInbox(loc: String) = loc.startsWith("i/")

suspend fun listPhone(ctx: Context, loc: String): List<JSONObject> = withContext(Dispatchers.IO) {
    val d = PhoneFolders.resolve(ctx, loc) ?: throw ApiError(404, "That folder is no longer available. Pick it again.")
    d.listFiles().sortedWith(compareBy({ !it.isDirectory }, { it.name?.lowercase() })).map { f ->
        jobj("name" to (f.name ?: "?"), "dir" to f.isDirectory, "size" to f.length(), "mod" to f.lastModified() / 1000)
    }
}

/** Copies selected phone files (and folders) up to a device or storage location. */
suspend fun uploadFromPhone(ctx: Context, srcLoc: String, names: List<String>, dst: String) {
    val base = PhoneFolders.resolve(ctx, srcLoc) ?: throw ApiError(404, "Folder not available")
    suspend fun up(f: DocumentFile, to: String, depth: Int) {
        if (f.isDirectory) {
            if (depth > 8) return
            try { AppState.api("POST", "/api/fs/op", jobj("op" to "mkdir", "loc" to to, "name" to f.name)) } catch (_: ApiError) {}
            f.listFiles().forEach { up(it, to.trimEnd('/') + "/" + f.name, depth + 1) }
        } else uploadUri(ctx, f.uri, to)
    }
    for (n in names) base.findFile(n)?.let { up(it, dst, 0) }
}

// ---------- Cloud ----------

val CLOUD_SIGNIN = listOf("drive" to "Google Drive", "onedrive" to "Microsoft OneDrive", "dropbox" to "Dropbox", "box" to "Box", "pcloud" to "pCloud", "yandex" to "Yandex Disk")

@Composable
fun CloudScreen() {
    val clouds = AppState.site.a("storage").objs().filter { it.s("type") == "cloud" }
    val space = remember { mutableStateMapOf<String, JSONObject>() }
    var add by remember { mutableStateOf(false) }
    var signing by remember { mutableStateOf("") }
    LaunchedEffect(clouds.size) {
        clouds.forEach { c -> launch { try { space[c.s("id")] = AppState.api("GET", "/api/storage/about?id=" + c.s("id")) } catch (e: Exception) { space[c.s("id")] = jobj("error" to e.message) } } }
    }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        item {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) { Text("Cloud", style = MaterialTheme.typography.titleLarge); Text("Sources and destinations in Files", color = muted(), fontSize = 12.sp) }
                if (AppState.canAny("nas.edit")) Button({ add = true }) { Icon(Icons.Outlined.Add, null, Modifier.size(18.dp)); Gap(); Text("Add") }
            }
        }
        if (signing.isNotEmpty()) item { Banner(signing) }
        items(clouds, key = { it.s("id") }) { c ->
            val sp = space[c.s("id")]
            Card(Modifier.clickable { openInFiles("s/" + c.s("id")) }, padding = 14) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Icon(Icons.Outlined.Cloud, null, tint = MaterialTheme.colorScheme.primary); Gap(10)
                    Column(Modifier.weight(1f)) {
                        Text(c.s("name"), fontWeight = FontWeight.SemiBold)
                        Text(CLOUD_SIGNIN.find { it.first == c.o("opts").s("provider") }?.second ?: c.o("opts").s("provider"), color = muted(), fontSize = 12.sp)
                    }
                    Icon(Icons.Outlined.Folder, "Browse", tint = muted())
                }
                when {
                    sp == null -> Text("Space: checking…", color = muted(), fontSize = 12.sp)
                    sp.s("error").isNotEmpty() && sp.l("total") == 0L -> Text(sp.s("error"), color = muted(), fontSize = 12.sp)
                    else -> {
                        val total = sp.l("total"); val free = sp.l("free")
                        if (total > 0) Bar((total - free).toDouble() / total)
                        Text("${bytes(free)} free${if (total > 0) " of ${bytes(total)}" else ""}", color = muted(), fontSize = 12.sp)
                    }
                }
            }
        }
        if (clouds.isEmpty()) item { Empty(if (AppState.canAny("nas.edit")) "No cloud accounts yet. Tap Add and sign in." else "No cloud accounts yet. Ask the master to add one.") }
    }
    if (add) {
        var prov by remember { mutableStateOf("drive") }
        var name by remember { mutableStateOf("") }
        AlertDialog(onDismissRequest = { add = false }, title = { Text("Add a cloud account") }, text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("Sign in with your account. ${AppState.nodeName(AppState.conn?.nodeId ?: "")} then reaches the service directly; your password is not stored.", fontSize = 13.sp)
                SelectField("Service", prov, CLOUD_SIGNIN) { prov = it }
                androidx.compose.material3.OutlinedTextField(name, { name = it }, label = { Text("Name shown in Files") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            }
        }, confirmButton = { Button({ add = false; AppState.scope.launch { signing = CloudLogin.run(prov, name) { signing = it } } }) { Text("Sign in") } },
            dismissButton = { TextButton({ add = false }) { Text("Cancel") } })
    }
}

fun openInFiles(loc: String) {
    FilesState.src.dev = loc.split("/").take(2).joinToString("/"); FilesState.src.loc = loc; FilesState.src.picking = false
    loadPane(FilesState.src); AppState.go("files")
}

/**
 * Cloud sign-in from the phone: the device starts "rclone authorize", the phone opens
 * the provider's page in the browser, and catches the answer the provider sends to
 * 127.0.0.1:53682 (on the phone) to pass it to the device.
 */
object CloudLogin {
    suspend fun run(provider: String, name: String, status: (String) -> Unit): String {
        val st = try { AppState.api("POST", "/api/cloud/login", jobj("provider" to provider, "name" to name)) } catch (e: ApiError) {
            if (e.data.b("needRclone")) {
                status("Installing rclone (free, from rclone.org) on the device…")
                try { AppState.api("POST", "/api/rclone/install", JSONObject()) } catch (x: Exception) { return "rclone could not be installed: ${x.message}" }
                return run(provider, name, status)
            }
            return e.message ?: "Sign-in failed"
        }
        val id = st.s("id")
        val catcher = withContext(Dispatchers.IO) { try { java.net.ServerSocket(53682, 4, java.net.InetAddress.getByName("127.0.0.1")) } catch (_: Exception) { null } }
        status("Sign in in the browser, then come back here.")
        openUrl(st.s("url"))
        if (catcher != null) AppState.scope.launch(Dispatchers.IO) {
            catcher.soTimeout = 600_000
            try {
                catcher.accept().use { s ->
                    val line = s.getInputStream().bufferedReader().readLine() ?: ""
                    val path = line.split(" ").getOrNull(1) ?: "/"
                    s.getOutputStream().write(("HTTP/1.1 200 OK\r\nContent-Type: text/html; charset=utf-8\r\nConnection: close\r\n\r\n" +
                        "<html><body style=\"font-family:sans-serif;padding:32px\"><h2>Signed in</h2><p>Return to Action Tunnel.</p></body></html>").toByteArray())
                    try { AppState.api("POST", "/api/cloud/login/answer", jobj("id" to id, "url" to "http://127.0.0.1:53682$path")) } catch (_: Exception) {}
                }
            } catch (_: Exception) {} finally { catcher.close() }
        }
        repeat(400) {
            delay(1500)
            val s = try { AppState.api("GET", "/api/cloud/login?id=$id") } catch (_: Exception) { return "The sign-in ended. Try again." }
            when (s.s("state")) {
                "done" -> { catcher?.close(); AppState.refresh(); return "${s.s("name")} added. It is in Files." }
                "error" -> { catcher?.close(); return s.s("error") }
            }
        }
        catcher?.close()
        return "The sign-in timed out."
    }
}

// ---------- Deployment ----------

@Composable
fun DeployScreen() {
    val ctx = LocalContext.current
    var data by remember { mutableStateOf<JSONObject?>(null) }
    var err by remember { mutableStateOf("") }
    LaunchedEffect(Unit) { try { data = AppState.api("GET", "/api/deploy") } catch (e: Exception) { err = e.message ?: "" } }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        item { Text("Install Action Tunnel on another device: download a package here, or share a link that works on the new device for 24 hours.", color = muted(), fontSize = 13.sp) }
        val e = err.ifEmpty { data?.s("error") ?: "" }
        if (e.isNotEmpty()) item { Banner(e, warnC()) }
        if (data == null && e.isEmpty()) item { Empty("Loading the packages…") }
        items(data?.a("items")?.objs() ?: emptyList(), key = { it.s("path") }) { it ->
            val dir = it.s("type") == "dir"; val single = it.b("single")
            Card(padding = 14) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Icon(deployIcon(it.s("icon")), null, tint = MaterialTheme.colorScheme.primary); Gap(10)
                    Column(Modifier.weight(1f)) {
                        Text(it.s("label").ifEmpty { it.s("name") }, fontWeight = FontWeight.SemiBold)
                        Text("${if (dir) "${it.a("files").length()} files · " else ""}${bytes(it.l("size"))}", color = muted(), fontSize = 12.sp)
                    }
                    IconButton({ deployDownload(ctx, it.s("file").ifEmpty { it.s("path") }, it.s("name") + if (dir && !single) ".zip" else "") }) { Icon(Icons.Outlined.Download, if (dir && !single) "Download as zip" else "Download") }
                    IconButton({ deployShare(ctx, it.s("package").ifEmpty { it.s("file").ifEmpty { it.s("path") } }, it.s("label").ifEmpty { it.s("name") }) }) { Icon(Icons.Outlined.Share, "Share a link") }
                }
            }
        }
    }
}

fun deployIcon(k: String): ImageVector = when (k) {
    "android" -> Icons.Outlined.PhoneAndroid
    "nas" -> Icons.Outlined.Storage
    "pi" -> Icons.Outlined.DeveloperBoard
    else -> Icons.Outlined.Computer
}

fun deployDownload(ctx: Context, path: String, name: String) {
    val n = if (name.contains('.')) name else path.substringAfterLast('/')
    Downloads.addRaw(ctx, "/api/deploy/dl?path=" + enc(path), n)
    AppState.toast("Downloading $n to Downloads › Action Tunnel")
}

fun deployShare(ctx: Context, path: String, label: String) = AppState.scope.launchSafe {
    val r = AppState.api("GET", "/api/deploy/link?path=" + enc(path))
    val links = r.a("links").strs()
    val text = "Action Tunnel · $label\n${links.joinToString("\n")}\n(valid for 24 hours)"
    ctx.startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text), "Share the download link")
        .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
}

// ---------- VPN ----------

object Vpn {
    var state by mutableStateOf("off") // off, connecting, on, error
    var detail by mutableStateOf("")
    var info by mutableStateOf(JSONObject())
    var rx by mutableStateOf(0L)
    var tx by mutableStateOf(0L)
    var handshake by mutableStateOf(0L)
    private val backend by lazy { com.wireguard.android.backend.GoBackend(AppState.ctx) }
    private val tunnel = object : com.wireguard.android.backend.Tunnel {
        override fun getName() = "actiontunnel"
        override fun onStateChange(newState: com.wireguard.android.backend.Tunnel.State) {
            state = if (newState == com.wireguard.android.backend.Tunnel.State.UP) "on" else "off"
        }
    }

    private fun keys(): Pair<String, String> {
        // the private key never leaves the phone; kept sealed by the Android Keystore
        var priv = Store.str("vpnPriv", "").let { if (it.isEmpty()) "" else Vault.open(it) ?: "" }
        if (priv.isEmpty()) {
            val kp = com.wireguard.crypto.KeyPair()
            priv = kp.privateKey.toBase64(); Store.putStr("vpnPriv", Vault.seal(priv))
        }
        val pub = com.wireguard.crypto.KeyPair(com.wireguard.crypto.Key.fromBase64(priv)).publicKey.toBase64()
        return priv to pub
    }

    /** Registers this phone's key with the account, takes the current holder's settings and starts the tunnel. */
    suspend fun connect(all: Boolean) {
        state = "connecting"; detail = "Getting the settings…"
        try {
            if (Act.vpn?.invoke() != true) { state = "off"; detail = "Android did not allow the VPN"; return }
            val (priv, pub) = keys()
            val r = AppState.api("POST", "/api/vpn/peer", jobj("pub" to pub, "name" to phoneName(), "all" to all))
            info = r
            // at home the holder's LAN address is used; away, its internet name
            val home = AppState.path == "LAN" && AppState.onWifi()
            val ep = (if (home) r.a("lanEndpoints").strs().firstOrNull() else null) ?: r.s("endpoint").ifEmpty { r.a("lanEndpoints").strs().firstOrNull() ?: "" }
            if (ep.isEmpty()) throw ApiError(0, "The relay holder has no internet name or address. Set it up in Settings › Connection on ${r.s("holderName")}.")
            val conf = "[Interface]\nPrivateKey = $priv\nAddress = ${r.s("address")}\nMTU = ${r.i("mtu", 1280)}\n\n[Peer]\nPublicKey = ${r.s("serverPub")}\n" +
                "AllowedIPs = ${r.a("allowed").strs().joinToString(", ")}\nEndpoint = $ep\nPersistentKeepalive = 25\n"
            val cfg = com.wireguard.config.Config.parse(conf.byteInputStream())
            withContext(Dispatchers.IO) { backend.setState(tunnel, com.wireguard.android.backend.Tunnel.State.UP, cfg) }
            Store.putStr("vpnOn", "1"); Store.putStr("vpnAll", if (all) "1" else "")
            state = "on"; detail = "Connected through ${r.s("holderName")} ($ep)"
        } catch (e: Exception) {
            state = "error"; detail = e.message ?: e.javaClass.simpleName
        }
    }

    suspend fun disconnect() {
        try { withContext(Dispatchers.IO) { backend.setState(tunnel, com.wireguard.android.backend.Tunnel.State.DOWN, null) } } catch (_: Exception) {}
        Store.putStr("vpnOn", ""); state = "off"; detail = ""
    }

    /** While on: traffic counters, and a reconnect when the relay moved to another device. */
    suspend fun watch() {
        if (state != "on") return
        try {
            val s = withContext(Dispatchers.IO) { backend.getStatistics(tunnel) }
            rx = s.totalRx(); tx = s.totalTx()
            val pk = info.s("serverPub")
            if (pk.isNotEmpty()) s.peer(com.wireguard.crypto.Key.fromBase64(pk))?.let { handshake = it.latestHandshakeEpochMillis() }
        } catch (_: Exception) {}
        try {
            val v = AppState.api("GET", "/api/vpn")
            if (v.s("holder").isNotEmpty() && v.s("holder") != info.s("holder")) { detail = "The relay moved to ${v.s("holderName")}: reconnecting…"; connect(Store.str("vpnAll", "").isNotEmpty()) }
        } catch (_: Exception) {}
    }
}

@Composable
fun VpnScreen() {
    var all by remember { mutableStateOf(Store.str("vpnAll", "").isNotEmpty()) }
    var status by remember { mutableStateOf(JSONObject()) }
    val scope = rememberCoroutineScope()
    Every(5000) { Vpn.watch(); try { status = AppState.api("GET", "/api/vpn") } catch (_: Exception) {} }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        item {
            Card(padding = 16) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Icon(Icons.Outlined.Shield, null, Modifier.size(32.dp), tint = if (Vpn.state == "on") good() else muted()); Gap(12)
                    Column(Modifier.weight(1f)) {
                        Text(when (Vpn.state) { "on" -> "Connected"; "connecting" -> "Connecting…"; "error" -> "Not connected"; else -> "Off" }, fontWeight = FontWeight.SemiBold, fontSize = 18.sp)
                        Text(Vpn.detail.ifEmpty { "Your home network, from anywhere, through ${status.s("holderName").ifEmpty { "the relay holder" }}" }, color = if (Vpn.state == "error") crit() else muted(), fontSize = 13.sp)
                    }
                    Switch(Vpn.state == "on" || Vpn.state == "connecting", { on -> scope.launch { if (on) Vpn.connect(all) else Vpn.disconnect() } },
                        enabled = status.b("allowed") || Vpn.state == "on")
                }
                if (Vpn.state == "on") {
                    Spacer(Modifier.size(8.dp))
                    KV("Address", Vpn.info.s("address"))
                    KV("Traffic", "↓ ${bytes(Vpn.rx)}  ↑ ${bytes(Vpn.tx)}")
                    KV("Last handshake", if (Vpn.handshake > 0) ago(Vpn.handshake / 1000) else "waiting…")
                }
            }
        }
        item {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) { Text("Send all traffic through home", fontWeight = FontWeight.Medium); Text("Off: only your home network goes through the VPN.", color = muted(), fontSize = 12.sp) }
                Switch(all, { all = it; if (Vpn.state == "on") scope.launch { Vpn.connect(it) } })
            }
        }
        if (status.b("siteOff")) item { Banner("The VPN is turned off for this site (Settings › Connection).", warnC()) }
        else if (status.has("allowed") && !status.b("allowed")) item { Banner("The VPN is turned off for your account. Ask the master.", warnC()) }
        if (status.has("reachable") && !status.b("reachable")) item { Banner("${status.s("holderName")} has no internet name yet, so the VPN works at home only. Set up Settings › Connection on it.", warnC()) }
        item { Text("Uses WireGuard to ${status.s("holderName").ifEmpty { "the relay holder" }} on UDP ${status.i("port", 47112)}. Your Action Tunnel account is all it needs. If the router does not open the port by itself (UPnP), forward UDP ${status.i("port", 47112)} to that device.", color = muted(), fontSize = 12.sp) }
    }
}

// ---------- Remote connections ----------

@Composable
fun RemoteScreen() {
    val nodes = AppState.nodes().filter { canRemote(it) && AppState.can("remote.desktop", it.s("id")) }
    val webs = AppState.nodes().filter { it.s("webUi").isNotEmpty() }
    var pick by remember { mutableStateOf<JSONObject?>(null) }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        item { Text("The desktop of a PC, or a device's own web page, through Action Tunnel's encrypted connection.", color = muted(), fontSize = 13.sp) }
        items(nodes.chunked(2)) { row ->
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                row.forEach { n ->
                    val on = n.b("online")
                    ShortcutTile(n.s("name"), if (on) "Remote desktop" else "Wake first", if (on) Icons.Outlined.DesktopWindows else Icons.Outlined.Bolt, Modifier.weight(1f)) {
                        if (on) pick = n else wakeNow(n.s("id"), n.s("name"))
                    }
                }
                if (row.size == 1) Spacer(Modifier.weight(1f))
            }
        }
        items(webs.chunked(2)) { row ->
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                row.forEach { n -> ShortcutTile(n.s("name"), if (isNas(n)) "DSM" else "Web page", Icons.AutoMirrored.Outlined.OpenInNew, Modifier.weight(1f)) { openUrl(n.s("webUi")) } }
                if (row.size == 1) Spacer(Modifier.weight(1f))
            }
        }
        if (nodes.isEmpty() && webs.isEmpty()) item { Empty("No device offers remote desktop yet. Turn it on in Settings › General on a PC.") }
        item {
            OutlinedButton({ openUrl("https://play.google.com/store/apps/details?id=com.gaurav.avnc") }, Modifier.fillMaxWidth()) {
                Icon(Icons.Outlined.Download, null, Modifier.size(18.dp)); Gap(); Text("Get a VNC viewer (AVNC, free)")
            }
        }
    }
    pick?.let { n ->
        AlertDialog(onDismissRequest = { pick = null }, title = { Text(n.s("name")) }, text = { Text("Connect with Windows Remote Desktop (Microsoft's app), or VNC if a VNC server runs on the PC.") },
            confirmButton = { Button({ pick = null; remote(n, 3389) }) { Text("Remote Desktop") } },
            dismissButton = { TextButton({ pick = null; remote(n, 5900) }) { Text("VNC") } })
    }
}

@Composable
fun ShortcutTile(title: String, sub: String, icon: ImageVector, modifier: Modifier = Modifier, onClick: () -> Unit) {
    Column(modifier.clip(RoundedCornerShape(14.dp)).background(MaterialTheme.colorScheme.surface)
        .border(1.dp, MaterialTheme.colorScheme.outline, RoundedCornerShape(14.dp)).clickable(onClick = onClick).padding(14.dp)) {
        Icon(icon, null, tint = MaterialTheme.colorScheme.primary)
        Spacer(Modifier.size(8.dp))
        Text(title, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
        Text(sub, color = muted(), fontSize = 12.sp, maxLines = 1)
    }
}

// ---------- device version and update ----------

@Composable
fun UpdateDeviceDialog(n: JSONObject, onDismiss: () -> Unit) {
    val ctx = LocalContext.current
    var u by remember { mutableStateOf<JSONObject?>(null) }
    var err by remember { mutableStateOf("") }
    LaunchedEffect(n.s("id")) { try { u = AppState.api("GET", "/api/update/check", node = n.s("id")) } catch (e: Exception) { err = e.message ?: "" } }
    val latest = u?.s("latest") ?: ""
    val cmd = when {
        n.s("os") == "windows" -> "Download the Windows package (More › Deployment), then right-click Install.cmd › Run as administrator"
        n.s("os") == "synology" -> "Package Center › Manual Install › choose the .spk from More › Deployment"
        n.s("os") == "raspberrypi" || n.s("arch") == "arm64" -> "sudo apt install ./actiontunnel_${latest.ifEmpty { "x.y.z" }}_arm64.deb"
        else -> "sudo apt install ./actiontunnel_${latest.ifEmpty { "x.y.z" }}_amd64.deb"
    }
    AlertDialog(onDismissRequest = onDismiss, title = { Text("Update ${n.s("name")}") }, text = {
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            KV("Installed", n.s("version"))
            KV("Latest", if (u == null && err.isEmpty()) "checking…" else latest.ifEmpty { "–" } + if (u?.b("available") == true) " · update available" else if (latest.isNotEmpty()) " · up to date" else "")
            val e = err.ifEmpty { u?.s("error") ?: "" }
            if (e.isNotEmpty()) Text(e, color = crit(), fontSize = 12.sp)
            Text("Update command (by hand on the device):", fontSize = 13.sp, fontWeight = FontWeight.Medium)
            Text(cmd, fontFamily = FontFamily.Monospace, fontSize = 12.sp, modifier = Modifier.clickable {
                (ctx.getSystemService(Context.CLIPBOARD_SERVICE) as android.content.ClipboardManager).setPrimaryClip(android.content.ClipData.newPlainText("command", cmd)); AppState.toast("Copied")
            })
            Text("Tap the command to copy it.", color = muted(), fontSize = 11.sp)
        }
    }, confirmButton = {
        if (u?.b("available") == true && u?.b("canApply") == true && AppState.can("devices.config", n.s("id")))
            Button({ AppState.scope.launchSafe { val r = AppState.api("POST", "/api/update/apply", JSONObject(), n.s("id")); AppState.toast(r.s("message", "Updating… the device restarts")) }; onDismiss() }) {
                Icon(Icons.Outlined.SystemUpdate, null, Modifier.size(18.dp)); Gap(); Text("Update now")
            }
    }, dismissButton = { TextButton(onDismiss) { Text("Close") } })
}
