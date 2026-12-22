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
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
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
import androidx.compose.material.icons.outlined.PersonAdd
import androidx.compose.material3.RadioButton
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

    /** Queues a file, or every file of a folder, for download (into [dest], a phone folder, or Downloads › Action Tunnel). */
    suspend fun queue(ctx: Context, loc: String, depth: Int, dest: String = ""): Int {
        val parent = loc.substringBeforeLast('/')
        val name = loc.substringAfterLast('/')
        val list = try { AppState.api("GET", "/api/fs/list?loc=" + enc(parent)).a("entries").objs() } catch (_: Exception) { emptyList() }
        val e = list.find { it.s("name") == name }
        if (e == null || !e.b("dir")) { Downloads.add(ctx, loc, name, e?.l("size") ?: 0, dest); return 1 }
        if (depth > 6) return 0
        var n = 0
        val kids = try { AppState.api("GET", "/api/fs/list?loc=" + enc(loc)).a("entries").objs() } catch (_: Exception) { emptyList() }
        val sub = if (dest.isEmpty()) "" else "$dest/$name"
        for (k in kids) n += if (k.b("dir")) queue(ctx, "$loc/${k.s("name")}", depth + 1, sub) else { Downloads.add(ctx, "$loc/${k.s("name")}", k.s("name"), k.l("size"), sub); 1 }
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
    /** Index of the whole phone storage in locations ("p/local/all/..."), when all-files access is on. */
    const val ALL = "all"

    /** Android 11+: "Allow access to manage all files". Android 10: the storage permission. */
    fun allAccess(ctx: Context): Boolean = if (android.os.Build.VERSION.SDK_INT >= 30) android.os.Environment.isExternalStorageManager()
        else androidx.core.content.ContextCompat.checkSelfPermission(ctx, android.Manifest.permission.WRITE_EXTERNAL_STORAGE) == android.content.pm.PackageManager.PERMISSION_GRANTED

    /** Explains, then opens Android's page where the user allows it (the app cannot switch it on by itself). */
    fun askAllAccess(ctx: Context) = AppState.scope.launchSafe {
        if (android.os.Build.VERSION.SDK_INT >= 30) { if (Explain.ask("Access to this phone's files", Explain.ALL_FILES, "Open the setting")) askAllAccessNow(ctx) }
        else askAllAccessNow(ctx)
    }
    fun askAllAccessNow(ctx: Context) {
        if (android.os.Build.VERSION.SDK_INT >= 30) {
            val i = Intent(android.provider.Settings.ACTION_MANAGE_APP_ALL_FILES_ACCESS_PERMISSION, Uri.parse("package:" + ctx.packageName))
            try { ctx.startActivity(i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) } catch (_: Exception) {
                ctx.startActivity(Intent(android.provider.Settings.ACTION_MANAGE_ALL_FILES_ACCESS_PERMISSION).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            }
        } else Act.storage?.let { AppState.scope.launchSafe { it() } }
    }

    fun list(): List<Pair<String, Uri>> = Store.str("phoneFolders", "[]").let { JSONArray(it) }.let { a ->
        (0 until a.length()).map { a.getJSONObject(it) }.map { it.s("name") to Uri.parse(it.s("uri")) }
    }
    fun add(ctx: Context, uri: Uri) {
        // read and write: a picked folder can be copied from and copied into
        try { ctx.contentResolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_WRITE_URI_PERMISSION) }
        catch (_: SecurityException) { ctx.contentResolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION) }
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
        var d = if (p.getOrNull(2) == ALL) { if (!allAccess(ctx)) return null; DocumentFile.fromFile(android.os.Environment.getExternalStorageDirectory()) }
        else { val idx = p.getOrNull(2)?.toIntOrNull() ?: return null; list().getOrNull(idx)?.second?.let { DocumentFile.fromTreeUri(ctx, it) } ?: return null }
        for (part in p.drop(3)) d = d.findFile(part) ?: return null
        return d
    }
}

const val PHONE_KEY = "p/local"
fun isPhoneLoc(loc: String) = loc.startsWith("p/")
fun isInbox(loc: String) = loc.startsWith("i/")

suspend fun listPhone(ctx: Context, loc: String): List<JSONObject> = withContext(Dispatchers.IO) {
    val d = PhoneFolders.resolve(ctx, loc) ?: throw ApiError(404, "That folder is no longer available. Pick it again.")
    d.listFiles().filter { !(it.name ?: "").startsWith(".") }.sortedWith(compareBy({ !it.isDirectory }, { it.name?.lowercase() })).map { f ->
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
/** services that sign in with an email and password instead of a browser page (0.6.2: MEGA) */
val CLOUD_PASSWORD = listOf("mega" to "MEGA (end-to-end encrypted)")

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
                        Text((CLOUD_SIGNIN + CLOUD_PASSWORD).find { it.first == c.o("opts").s("provider") }?.second ?: c.o("opts").s("provider"), color = muted(), fontSize = 12.sp)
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
        var own by remember { mutableStateOf(false) }
        var cid by remember { mutableStateOf("") }
        var csec by remember { mutableStateOf("") }
        var user by remember { mutableStateOf("") }
        var pass by remember { mutableStateOf("") }
        var perr by remember { mutableStateOf("") }
        var pbusy by remember { mutableStateOf(false) }
        val pw = CLOUD_PASSWORD.any { it.first == prov }
        AppDialog(onDismissRequest = { add = false }, title = { Text("Add a cloud account") }, text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                SelectField("Service", prov, CLOUD_SIGNIN + CLOUD_PASSWORD) { prov = it; perr = "" }
                if (pw) Text("MEGA encrypts every file on ${AppState.nodeName(AppState.conn?.nodeId ?: "")} before it is uploaded, with a key made from your password; MEGA itself cannot read them. " +
                    "The password is saved with the cluster's storage settings on your devices, like other storage passwords. Accounts with two-factor sign-in: turn it off for this account, or use a second MEGA account.", fontSize = 13.sp)
                else Text("Sign in with your account on the provider's own page. ${AppState.nodeName(AppState.conn?.nodeId ?: "")} then talks to the service directly. Your password isn't stored anywhere.", fontSize = 13.sp)
                androidx.compose.material3.OutlinedTextField(name, { name = it }, label = { Text("Name shown in Files") }, singleLine = true, modifier = Modifier.fillMaxWidth())
                if (pw) {
                    androidx.compose.material3.OutlinedTextField(user, { user = it.trim() }, label = { Text("Email") }, singleLine = true, modifier = Modifier.fillMaxWidth())
                    androidx.compose.material3.OutlinedTextField(pass, { pass = it }, label = { Text("Password") }, singleLine = true, modifier = Modifier.fillMaxWidth(),
                        visualTransformation = androidx.compose.ui.text.input.PasswordVisualTransformation())
                    if (perr.isNotEmpty()) Text(perr, color = crit(), fontSize = 12.sp)
                } else Text(if (own) "Hide app registration" else "Sign-in page says \"rclone\"?", color = MaterialTheme.colorScheme.primary, fontSize = 13.sp,
                    modifier = Modifier.clickable { own = !own }.padding(vertical = 4.dp))
                if (own) {
                    Text("The provider's page names the app asking for access. Action Tunnel signs in through rclone, a free open-source tool, so it says rclone. " +
                        "To see your own name (for example \"Action Tunnel\"), register an app with the provider and enter its ID and secret here.", color = muted(), fontSize = 12.sp)
                    androidx.compose.material3.OutlinedTextField(cid, { cid = it.trim() }, label = { Text("App (client) ID") }, singleLine = true, modifier = Modifier.fillMaxWidth())
                    androidx.compose.material3.OutlinedTextField(csec, { csec = it.trim() }, label = { Text("App secret") }, singleLine = true, modifier = Modifier.fillMaxWidth())
                }
            }
        }, confirmButton = { if (pw) Button({
                pbusy = true; perr = ""
                AppState.scope.launch {
                    try {
                        val nm = name.ifEmpty { "MEGA" }
                        val r = AppState.api("POST", "/api/storage", jobj("id" to "", "name" to nm, "type" to "cloud", "user" to user, "pass" to pass, "opts" to jobj("provider" to prov)))
                        val id = r.s("id")
                        if (id.isNotEmpty()) {
                            val t = try { AppState.api("POST", "/api/storage/test", jobj("id" to id)) } catch (e: Exception) { jobj("ok" to false, "error" to e.message) }
                            if (!t.b("ok")) { perr = "Saved, but signing in to MEGA failed: ${t.s("error")}. Check the email and password, then edit or remove it in Admin › Storage." }
                        }
                        AppState.refresh()
                        if (perr.isEmpty()) { add = false; AppState.toast("$nm was added. You'll find it in Files.") }
                    } catch (e: Exception) { perr = e.message ?: "" } finally { pbusy = false }
                }
            }, enabled = !pbusy && user.contains('@') && pass.isNotEmpty()) { Text(if (pbusy) "Checking…" else "Add") }
            else Button({ add = false; val nm = name.ifEmpty { CLOUD_SIGNIN.find { it.first == prov }?.second ?: "" }
            AppState.scope.launch { signing = CloudLogin.run(prov, nm, if (own) cid else "", if (own) csec else "") { signing = it } } }) { Text("Sign in") } },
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
    suspend fun run(provider: String, name: String, clientId: String = "", clientSecret: String = "", status: (String) -> Unit): String {
        val st = try { AppState.api("POST", "/api/cloud/login", jobj("provider" to provider, "name" to name, "clientId" to clientId, "clientSecret" to clientSecret)) } catch (e: ApiError) {
            if (e.data.b("needRclone")) {
                status("Getting the cloud tool ready on ${AppState.nodeName(AppState.conn?.nodeId ?: "")}…")
                try { AppState.api("POST", "/api/rclone/install", JSONObject()) } catch (x: Exception) { return "Couldn't set up cloud storage on that device: ${x.message}" }
                return run(provider, name, clientId, clientSecret, status)
            }
            return e.message ?: "The sign-in didn't start"
        }
        val id = st.s("id")
        // the sign-in runs on the device that started it: always ask that one
        val node = st.s("node").ifEmpty { AppState.conn?.nodeId ?: "" }
        val catcher = withContext(Dispatchers.IO) { try { java.net.ServerSocket(53682, 4, java.net.InetAddress.getByName("127.0.0.1")) } catch (_: Exception) { null } }
        status("Sign in on the page that opened, then come back here.")
        openUrl(st.s("url"))
        if (catcher != null) AppState.scope.launch(Dispatchers.IO) {
            catcher.soTimeout = 600_000
            try {
                catcher.accept().use { s ->
                    val line = s.getInputStream().bufferedReader().readLine() ?: ""
                    val path = line.split(" ").getOrNull(1) ?: "/"
                    val ok = !path.contains("error=")
                    s.getOutputStream().write(("HTTP/1.1 200 OK\r\nContent-Type: text/html; charset=utf-8\r\nConnection: close\r\n\r\n" +
                        "<html><head><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"></head><body style=\"font-family:sans-serif;padding:32px;text-align:center\">" +
                        (if (ok) "<h2>You're signed in</h2><p>Go back to Action Tunnel to finish.</p>" else "<h2>The sign-in didn't finish</h2><p>Go back to Action Tunnel and try again.</p>") +
                        "</body></html>").toByteArray())
                    // the phone may still be waking its network: try for a while
                    repeat(10) { n ->
                        try { AppState.api("POST", "/api/cloud/login/answer", jobj("id" to id, "url" to "http://127.0.0.1:53682$path"), node); return@use } catch (e: ApiError) {
                            if (e.code == 404 || e.code == 400) return@use
                        }
                        delay(1500L * (n + 1))
                    }
                }
            } catch (_: Exception) {} finally { catcher.close() }
        }
        // Android pauses the app's network while the browser is in front, so failed checks
        // are normal for a while: only the device saying the sign-in is gone ends it.
        var failingSince = 0L
        repeat(500) {
            delay(1500)
            val s = try { AppState.api("GET", "/api/cloud/login?id=$id", node = node).also { failingSince = 0 } } catch (e: ApiError) {
                if (e.data.b("ended")) { catcher?.close(); AppState.refresh()
                    // finished while the app was away? then it is in the list now
                    return if (AppState.site.a("storage").objs().any { it.s("name") == name && name.isNotEmpty() }) "$name was added. You'll find it in Files." else "The sign-in ended before it finished. Try again." }
                if (failingSince == 0L || AppState.settling()) failingSince = System.currentTimeMillis() // background time does not count
                if (System.currentTimeMillis() - failingSince > 180_000) { catcher?.close(); return "Lost contact with ${AppState.nodeName(node)} during the sign-in. Check Cloud in a minute: it may have finished anyway." }
                status("Waiting for the sign-in to finish…")
                null
            } ?: return@repeat
            when (s.s("state")) {
                "done" -> { catcher?.close(); AppState.refresh(); return "${s.s("name")} was added. You'll find it in Files." }
                "error" -> { catcher?.close(); return cap(s.s("error")) }
                "saving" -> status("Signed in. Saving…")
            }
        }
        catcher?.close()
        return "The sign-in took too long. Try again."
    }
}

// ---------- Deployment ----------

@Composable
fun DeployScreen() {
    val ctx = LocalContext.current
    var data by remember { mutableStateOf<JSONObject?>(null) }
    var err by remember { mutableStateOf("") }
    LaunchedEffect(Unit) { try { data = AppState.api("GET", "/api/deploy") } catch (e: Exception) { err = e.message ?: "" } }
    DeploySigninDialog()
    if (deployQr.isNotEmpty()) ProfileQrDialog(deployQr) { deployQr = "" }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        item { Text("Setting up another device? Download its package here, or share a link and open it on the new device. Links work for 24 hours.", color = muted(), fontSize = 13.sp) }
        val e = err.ifEmpty { data?.s("error") ?: "" }
        if (e.isNotEmpty()) item { Banner(e, warnC()) }
        // 0.8.9: shortcuts to the QR codes a new device needs: the site's address, a sign-in
        // code (the master and admins choose the account) and the join code
        item {
            Card(padding = 14) {
                Text("QR codes", fontWeight = FontWeight.SemiBold)
                Text("After installing, the new device needs the cluster's address and someone to sign in.", color = muted(), fontSize = 12.sp)
                androidx.compose.foundation.layout.FlowRow(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedButton({ deployQr = "site" }) { Text("Site address") }
                    OutlinedButton({ deployQr = "login" }) { Text("Sign in as a user") }
                    if (AppState.canAny("devices.pair")) OutlinedButton({ deployQr = "pair" }) { Text("Join a device") }
                }
            }
        }
        if (data == null && e.isEmpty()) item { Empty("Loading the packages…") }
        items(data?.a("items")?.objs() ?: emptyList(), key = { it.s("path") }) { it ->
            val dir = it.s("type") == "dir"; val single = it.b("single")
            Card(padding = 14) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Icon(deployIcon(it.s("icon")), null, tint = MaterialTheme.colorScheme.primary); Gap(10)
                    Column(Modifier.weight(1f)) {
                        Text(it.s("label").ifEmpty { it.s("name") }, fontWeight = FontWeight.SemiBold)
                        Text("${if (dir) "${it.a("files").length().let { c -> if (c == 1) "1 file" else "$c files" }} · " else ""}${bytes(it.l("size"))}", color = muted(), fontSize = 12.sp)
                    }
                    IconButton({ deployDownload(ctx, it.s("file").ifEmpty { it.s("path") }, it.s("name") + if (dir && !single) ".zip" else "") }) { Icon(Icons.Outlined.Download, if (dir && !single) "Download as zip" else "Download") }
                    IconButton({ deployShare(ctx, it.s("package").ifEmpty { it.s("file").ifEmpty { it.s("path") } }, it.s("label").ifEmpty { it.s("name") }) }) { Icon(Icons.Outlined.Share, "Share a link") }
                    // 0.7.2: a link that also signs the new device in, for the master and user managers
                    if (AppState.can("users.manage", "*")) IconButton({ signinPick = it.s("package").ifEmpty { it.s("file").ifEmpty { it.s("path") } } to it.s("label").ifEmpty { it.s("name") } }) {
                        Icon(Icons.Outlined.PersonAdd, "Share a link that signs in") }
                }
            }
        }
    }
}

private var signinPick by mutableStateOf<Pair<String, String>?>(null)
private var deployQr by mutableStateOf("")

/** Who the sign-in link signs in as; then the usual share sheet. */
@Composable
fun DeploySigninDialog() {
    val pick = signinPick ?: return
    val ctx = LocalContext.current
    var users by remember { mutableStateOf(listOf<String>()) }
    var who by remember { mutableStateOf(AppState.me.s("user")) }
    LaunchedEffect(Unit) { try { users = AppState.api("GET", "/api/users").a("users").objs().filter { it.s("status", "active") == "active" }.map { it.s("name") } } catch (_: Exception) {} }
    AppDialog(onDismissRequest = { signinPick = null }, title = { Text("A link that signs in") }, text = {
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text("The link downloads ${pick.second} and signs the new device's browser in once, as the account you choose. It works once, for 24 hours. Made for your own account it can use every device.", color = muted(), fontSize = 13.sp)
            users.forEach { u -> Row(verticalAlignment = Alignment.CenterVertically) { RadioButton(who == u, { who = u }); Text(u + if (u == AppState.me.s("user")) " (you)" else "") } }
        }
    }, confirmButton = { Button({ val p = pick; signinPick = null; deployShare(ctx, p.first, p.second, who) }, enabled = who.isNotEmpty()) { Text("Share") } },
        dismissButton = { TextButton({ signinPick = null }) { Text("Cancel") } })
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

fun deployShare(ctx: Context, path: String, label: String, asUser: String = "") = AppState.scope.launchSafe {
    val r = AppState.api("GET", "/api/deploy/link?path=" + enc(path) + if (asUser.isNotEmpty()) "&as=" + enc(asUser) else "")
    val links = r.a("links").strs()
    val text = "Action Tunnel · $label\n${links.joinToString("\n")}\n" + if (asUser.isNotEmpty()) "(signs in as $asUser once; valid for 24 hours)" else "(valid for 24 hours)"
    ctx.startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text), "Share the download link")
        .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
}

// ---------- Remote connections ----------

@Composable
fun RemoteScreen() {
    val nodes = AppState.nodes().filter { canRemote(it) && AppState.can("remote.desktop", it.s("id")) }
    val webs = AppState.nodes().filter { it.s("webUi").isNotEmpty() }
    var pick by remember { mutableStateOf<JSONObject?>(null) }
    var usbFor by remember { mutableStateOf("") }
    // looked at again whenever the screen comes back (AVNC may have been installed meanwhile)
    val hasViewer = remember(AppState.foreground) { RemoteDesktop.vncViewerInstalled() }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        item { Text("Open a PC's desktop or a device's own web page. Everything goes through Action Tunnel's encrypted connection.", color = muted(), fontSize = 13.sp) }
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
                row.forEach { n -> ShortcutTile(n.s("name"), if (isNas(n)) "DSM" else "Web page", Icons.AutoMirrored.Outlined.OpenInNew, Modifier.weight(1f)) { openWebUI(n) } }
                if (row.size == 1) Spacer(Modifier.weight(1f))
            }
        }
        if (nodes.isEmpty() && webs.isEmpty()) item { Empty("No device offers remote desktop yet. Turn it on in Settings › General on a PC.") }
        // 0.8.8: only while no VNC viewer is installed on the phone
        if (!hasViewer) item {
            OutlinedButton({ openUrl("https://play.google.com/store/apps/details?id=com.gaurav.avnc") }, Modifier.fillMaxWidth()) {
                Icon(Icons.Outlined.Download, null, Modifier.size(18.dp)); Gap(); Text("Get a VNC viewer (AVNC, free)")
            }
        }
    }
    // 0.7.8: one button per way in, all the same size: WebRTC (the screen inside the app,
    // nothing to install), Windows Remote Desktop, VNC
    pick?.let { n ->
        val win = n.s("os") == "windows"
        AppDialog(onDismissRequest = { pick = null }, title = { Text(n.s("name")) }, text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (win) {
                    Button({ pick = null; openRtc(n.s("id")) }, Modifier.fillMaxWidth()) { Text("WebRTC") }
                    OutlinedButton({ pick = null; remote(n, 3389) }, Modifier.fillMaxWidth()) { Text("Microsoft Remote Desktop") }
                    if (RemoteDesktop.user(n.s("id")) != null) TextButton({ pick = null; RemoteDesktop.ask = n }, Modifier.fillMaxWidth()) { Text("Remote Desktop user name: " + RemoteDesktop.user(n.s("id")).orEmpty().ifEmpty { "none" }) }
                }
                OutlinedButton({ pick = null; remote(n, 5900) }, Modifier.fillMaxWidth()) { Text("VNC") }
                // after 1.0.3: USB devices from the other devices plugged in to this one (USB over IP)
                OutlinedButton({ pick = null; usbFor = n.s("id") }, Modifier.fillMaxWidth()) { Text("USB devices…") }
                // 0.8.8: Raspberry Pi Connect, in the browser (connect.raspberrypi.com)
                if (n.optJSONObject("vnc")?.optBoolean("pi") == true && n.optJSONObject("vnc")?.optString("piConnect") == "on")
                    OutlinedButton({ pick = null; openUrl("https://connect.raspberrypi.com/devices") }, Modifier.fillMaxWidth()) { Text("Raspberry Pi Connect") }
                Text(if (win) "WebRTC needs nothing installed. Remote Desktop needs Windows Pro on the PC; VNC needs a VNC server on it." else "VNC needs a VNC server on the device.", fontSize = 12.sp, color = muted())
            }
        }, confirmButton = { TextButton({ pick = null }) { Text("Cancel") } })
    }
    if (usbFor.isNotEmpty()) UsbPicker(usbFor, { usbFor = "" }) { AppState.toast(it) }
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
    var busy by remember { mutableStateOf(false) }
    LaunchedEffect(n.s("id")) {
        val lat = AppState.site.s("latest")
        // asleep: it cannot answer; the site knows the newest release
        if (AppState.nodeObj(n.s("id"))?.b("online") == false && lat.isNotEmpty()) u = jobj("latest" to lat, "available" to newerThan(lat, n.s("version")), "canApply" to true)
        else try { u = AppState.api("GET", "/api/update/check", node = n.s("id")) } catch (e: Exception) { err = e.message ?: "" }
    }
    val latest = u?.s("latest") ?: ""
    val avail = u?.b("available") == true
    // installing right now (0.6.2): show it, and offer nothing to press until it is done
    var installing by remember { mutableStateOf(n.s("updating")) }
    LaunchedEffect(u) { u?.s("installing")?.takeIf { it.isNotEmpty() }?.let { installing = it } }
    LaunchedEffect(installing) {
        if (installing.isNotEmpty()) while (true) {
            kotlinx.coroutines.delay(5000)
            try { AppState.refresh(); val x = AppState.nodeObj(n.s("id")); if (x != null && x.s("updating").isEmpty() && x.b("online") && x.s("version") != n.s("version")) { installing = ""; AppState.toast("${n.s("name")} now runs ${x.s("version")}"); onDismiss(); break } } catch (_: Exception) {}
        }
    }
    val canRemote = avail && installing.isEmpty() && u?.b("canApply") == true && AppState.can("devices.config", n.s("id"))
    // asleep (0.6.3): it cannot check or install; offer to wake it first (and, on Windows, to put it back to sleep after)
    val asleep = !(AppState.nodeObj(n.s("id"))?.b("online") ?: n.b("online"))
    val canWake = asleep && AppState.can("power.wake", n.s("id")) && AppState.can("devices.config", n.s("id"))
    val win = n.s("os").contains("windows", true)
    fun wakeInstall(sleepAfter: Boolean) {
        busy = true; err = ""
        AppState.scope.launchSafe {
            try {
                val id = n.s("id"); val name = n.s("name")
                installing = "the update"
                AppState.wake(id)
                AppState.toast("Waking $name to update it…")
                // 0.10.0: a PC that just woke may have no internet for a few seconds; its failed
                // check read as "up to date" and it stayed awake. Ask again until it answers,
                // wait as long as this device usually takes to wake, and let the device go
                // back to sleep by itself after the restart.
                suspend fun backToSleep(why: String) {
                    if (!sleepAfter) return
                    try { AppState.api("POST", "/api/power", jobj("action" to "sleep"), id); AppState.toast("$why $name is going back to sleep.") }
                    catch (e: Exception) { AppState.toast("$why $name could not be put back to sleep: ${e.message}") }
                }
                val wakeMs = maxOf(300_000L, (AppState.nodeObj(id)?.i("wakeAvg") ?: 0) * 2000L + 60_000L)
                if (!AppState.waitFor(wakeMs) { AppState.refresh(); AppState.nodeObj(id)?.b("online") == true }) { err = "$name didn't wake up within ${wakeMs / 60_000} minutes."; installing = ""; return@launchSafe }
                var chk: JSONObject? = null; var lastErr = ""
                val t0 = System.currentTimeMillis()
                while (System.currentTimeMillis() - t0 < 180_000) {
                    try {
                        val c = AppState.api("GET", "/api/update/check", node = id)
                        if (c.b("available") || c.s("error").isEmpty()) { chk = c; break }
                        lastErr = c.s("error")
                    } catch (e: Exception) { lastErr = e.message ?: "no answer" }
                    kotlinx.coroutines.delay(10_000)
                }
                if (chk == null) { err = "$name is awake but could not check for the update: $lastErr"; installing = ""; backToSleep("Update not installed."); return@launchSafe }
                if (!chk.b("available")) { installing = ""; AppState.toast("$name is already up to date"); backToSleep("Nothing to install."); return@launchSafe }
                var r: JSONObject? = null
                for (k in 0 until 3) {
                    try { r = AppState.api("POST", "/api/update/apply", jobj("sleepAfter" to sleepAfter), id); break }
                    catch (e: Exception) { lastErr = e.message ?: "failed"; if (lastErr.contains("already installing", true)) break; kotlinx.coroutines.delay(10_000) }
                }
                if (r == null) { err = "Installing on $name failed: $lastErr"; installing = ""; backToSleep("Update not installed."); return@launchSafe }
                installing = r.s("version", chk.s("latest"))
                AppState.toast(r.s("message", "Installing on $name") + if (sleepAfter && r.b("sleepAfter")) " It goes back to sleep by itself afterwards." else "")
                if (sleepAfter && !r.b("sleepAfter")) {
                    // an older version on the device: this app sends the sleep once it runs the new one
                    val target = installing
                    if (AppState.waitFor(300_000) { AppState.refresh(); AppState.nodeObj(id)?.let { it.b("online") && it.s("version") == target } == true }) {
                        kotlinx.coroutines.delay(5000)
                        AppState.api("POST", "/api/power", jobj("action" to "sleep"), id)
                        AppState.toast("$name runs $target and is going back to sleep")
                    } else AppState.toast("$name didn't come back on $target within 5 minutes, so it was left awake.")
                }
            } catch (e: Exception) { err = e.message ?: "Failed"; installing = "" } finally { busy = false }
        }
    }
    val cmd = when {
        n.s("os") == "windows" -> "Run ActionTunnel-Setup.exe on the PC (download it from More › Deployment)"
        n.s("os") == "synology" -> "Package Center › Manual Install, then choose the .spk from More › Deployment"
        n.s("os") == "raspberrypi" || n.s("arch") == "arm64" -> "sudo apt install ./actiontunnel_${latest.ifEmpty { "x.y.z" }}_arm64.deb"
        else -> "sudo apt install ./actiontunnel_${latest.ifEmpty { "x.y.z" }}_amd64.deb"
    }
    val e = err.ifEmpty { u?.s("error") ?: "" }
    AppDialog(onDismissRequest = onDismiss, title = { Text("Update ${n.s("name")}") }, text = {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            // both versions in one column, so they line up
            Rows {
                KV("Installed", n.s("version"), if (avail) warnC() else if (latest.isNotEmpty()) good() else androidx.compose.ui.graphics.Color.Unspecified)
                KV("Latest", if (u == null && err.isEmpty()) "checking…" else latest.ifEmpty { "–" }, if (avail) MaterialTheme.colorScheme.primary else androidx.compose.ui.graphics.Color.Unspecified)
            }
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                when {
                    e.isNotEmpty() -> Pill("Couldn't check", crit())
                    avail -> Pill("Update available", warnC())
                    latest.isNotEmpty() -> Pill("Up to date", good())
                }
            }
            if (installing.isNotEmpty()) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    androidx.compose.material3.CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp); Gap()
                    Text("Installing ${installing} on ${n.s("name")}. It restarts by itself; this closes when it is back.", fontSize = 13.sp)
                }
            } else if (e.isNotEmpty()) Text(e, color = crit(), fontSize = 12.sp)
            if (asleep && installing.isEmpty()) Text("${n.s("name")} is asleep. Wake it to check for and install the update" +
                if (win) ", and choose whether it goes back to sleep afterwards." else ".", fontSize = 13.sp, color = warnC())
            if (installing.isNotEmpty() || asleep) Unit else if (avail && !canRemote) {
                Text("To update it by hand on the device:", fontSize = 13.sp, fontWeight = FontWeight.Medium)
                Text(cmd, fontFamily = FontFamily.Monospace, fontSize = 12.sp, modifier = Modifier.clip(RoundedCornerShape(8.dp))
                    .background(MaterialTheme.colorScheme.surfaceVariant).clickable {
                        (ctx.getSystemService(Context.CLIPBOARD_SERVICE) as android.content.ClipboardManager).setPrimaryClip(android.content.ClipData.newPlainText("command", cmd)); AppState.toast("Copied")
                    }.padding(10.dp))
                Text("Tap it to copy.", color = muted(), fontSize = 11.sp)
            } else if (canRemote) Text("${n.s("name")} downloads the update, checks its signature, installs it and restarts. You stay signed in.", fontSize = 13.sp, color = muted())
        }
    }, confirmButton = {
        // all the buttons in one column (0.7.7): side by side with "Not now" they overlapped on a phone
        if (canWake && installing.isEmpty()) Column(horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Button({ wakeInstall(false) }, enabled = !busy) { Text("Wake › Install") }
            if (win) OutlinedButton({ wakeInstall(true) }, enabled = !busy) { Text("Wake › Install › Sleep") }
            TextButton(onDismiss) { Text("Not now") }
        } else if (canRemote)
            Button({
                busy = true
                AppState.scope.launchSafe { try { val r = AppState.api("POST", "/api/update/apply", JSONObject(), n.s("id")); AppState.toast(r.s("message", "Updating… ${n.s("name")} restarts in a moment")); installing = r.s("version", latest) } finally { busy = false } }
            }, enabled = !busy) { Icon(Icons.Outlined.SystemUpdate, null, Modifier.size(18.dp)); Gap(); Text("Update now") }
        else TextButton(onDismiss) { Text("Close") }
    }, dismissButton = { if (canRemote && !(canWake && installing.isEmpty())) TextButton(onDismiss) { Text("Not now") } })
}

/** Makes (or finds) the folder [sub] ("a/b") inside a phone location, for downloads into it. */
fun phoneDir(ctx: Context, loc: String, sub: String): DocumentFile? {
    var d = PhoneFolders.resolve(ctx, loc) ?: return null
    for (part in sub.split("/").filter { it.isNotEmpty() }) d = d.findFile(part)?.takeIf { it.isDirectory } ?: d.createDirectory(part) ?: return null
    return d
}

// ---------- the update button in the title bar (0.6.3) ----------

object Updates {
    /** This app and every device behind the newest release; empty when all are current. */
    fun pending(): List<JSONObject> {
        val latest = AppState.site.s("latest")
        if (latest.isEmpty()) return emptyList()
        val out = mutableListOf<JSONObject>()
        if (newerThan(latest, BuildConfigVersion)) out += jobj("id" to "", "name" to "This app", "version" to BuildConfigVersion)
        AppState.nodes().filter { it.s("version").isNotEmpty() && newerThan(latest, it.s("version")) && AppState.can("devices.config", it.s("id")) }.forEach { out += it }
        return out
    }
}

@Composable
fun UpdatesDialog(onDismiss: () -> Unit) {
    var dev by remember { mutableStateOf<JSONObject?>(null) }
    val latest = AppState.site.s("latest")
    val ctx = LocalContext.current
    // this app: download and install from here (0.7.7), no trip through Settings to check again
    var prog by remember { mutableStateOf(-1f) }
    var appErr by remember { mutableStateOf("") }
    fun installApp() {
        appErr = ""; prog = 0f
        AppState.scope.launchSafe {
            try {
                val r = AppUpdate.check()
                val pkg = r.a("packages").objs().find { it.s("key") == "pkg-android" } ?: throw ApiError(0, "The release has no Android app.")
                val f = AppUpdate.download(ctx, pkg) { prog = it }
                AppUpdate.install(ctx, f)
            } catch (e: Exception) { appErr = e.message ?: "Failed" } finally { prog = -1f }
        }
    }
    AppDialog(onDismissRequest = onDismiss, title = { Text("Action Tunnel $latest is available") }, text = {
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Updates.pending().forEach { n ->
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text(n.s("name"), fontWeight = FontWeight.Medium)
                        Text("${n.s("version")} → $latest" + if (n.s("id").isNotEmpty() && !n.b("online")) " · asleep" else "", color = muted(), fontSize = 12.sp)
                    }
                    if (n.s("id").isEmpty()) {
                        if (prog >= 0f) androidx.compose.material3.CircularProgressIndicator(progress = { prog }, modifier = Modifier.size(22.dp), strokeWidth = 2.5.dp)
                        else TextButton({ installApp() }) { Icon(Icons.Outlined.Download, null, Modifier.size(18.dp)); Gap(4); Text("Download › Install") }
                    } else TextButton({ dev = n }) { Text("Update…") }
                }
                if (n.s("id").isEmpty() && prog >= 0f) Text("Downloading ${(prog * 100).toInt()}%… Android asks to confirm the update when it is ready.", color = muted(), fontSize = 12.sp)
                if (n.s("id").isEmpty() && appErr.isNotEmpty()) Text(appErr, color = crit(), fontSize = 12.sp)
            }
            if (Updates.pending().isEmpty()) Text("Everything is up to date.", color = good())
        }
    }, confirmButton = { TextButton(onDismiss) { Text("Close") } })
    dev?.let { n -> UpdateDeviceDialog(n) { dev = null } }
}
