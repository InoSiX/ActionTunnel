package app.actiontunnel

import android.graphics.BitmapFactory
import android.net.Uri
import android.util.Base64
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.PowerSettingsNew
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.io.InputStream

// ---------- OctoPrint: a 3D printer's own screen ----------

private const val GCODE_MAX = 64 * 1024 * 1024 // the file travels inside the request, so it is held in memory

/** What OctoPrint accepts in the printer's current state: the same rules as the web interface (views-octo.js). */
private class OctoState(r: JSONObject) {
    private val st = r.s("state")
    private val fl = r.o("flags")
    val cancelling = fl.b("cancelling") || st.startsWith("Cancelling")
    val finishing = fl.b("finishing") || st.startsWith("Finishing")
    val pausing = fl.b("pausing") || st.startsWith("Pausing")
    val paused = fl.b("paused") || st.startsWith("Paus")
    val busy = fl.b("printing") || paused || cancelling || finishing || Regex("^(Printing|Starting|Resuming|Transferring)").containsMatchIn(st)
    val ready = !busy && (fl.b("operational") || st.startsWith("Operational"))
    private val linked = ready || busy
    val connecting = !linked && Regex("connecting|detecting|opening", RegexOption.IGNORE_CASE).containsMatchIn(st)
    /** null when Power On (PSU Control) is not set up on OctoPrint */
    val psu: Boolean? = if (r.has("psu") && !r.isNull("psu")) r.b("psu") else null
    val canConnect = !linked && !connecting && psu != false
    val hot = r.o("temps").let { t -> t.keys().asSequence().any { t.o(it).d("target") > 0 } }
}

/**
 * The printer's power, for the title bar: green when on, red when off, one press switches it.
 * Draws nothing when OctoPrint has no Power On set up.
 */
@Composable
fun OctoPower(c: JSONObject, view: JSONObject, refresh: () -> Unit) {
    var ask by remember { mutableStateOf(false) }
    if (view.s("status") != "connected" || !view.has("raw")) return
    val s = OctoState(view.o("raw"))
    val on = s.psu ?: return
    val host = c.s("host")
    val may = AppState.can("connectors.control", host) && AppState.nodeObj(host)?.b("online") != false
    suspend fun switch(to: Boolean) {
        octoAct(c, if (to) "psuOn" else "psuOff")
        AppState.toast(if (to) "Printer power on" else "Printer power off"); refresh()
    }
    IconButton({ if (on) ask = true else AppState.scope.launchSafe { switch(true) } }, enabled = may) {
        Icon(Icons.Outlined.PowerSettingsNew, if (on) "Printer power is on. Turn off" else "Printer power is off. Turn on",
            tint = if (on) good() else crit())
    }
    if (ask) ConfirmDialog("Turn the printer's power off?", if (s.busy) "A print is running and will be lost." else "", "Turn off", danger = true,
        onDismiss = { ask = false }) { switch(false) }
}

private suspend fun octoAct(c: JSONObject, action: String, args: JSONObject = JSONObject(), items: List<String> = emptyList()) {
    AppState.api("POST", "/api/connector/action", jobj("id" to c.s("id"), "action" to action, "args" to args, "items" to AppState.jsonArr(items)), c.s("host"))
}

private class OctoBtn(val label: String, val primary: Boolean = false, val danger: Boolean = false, val onClick: () -> Unit)

/** Every button the same size, two to a row; an odd last one keeps its half. */
@Composable
private fun OctoButtons(list: List<OctoBtn>) {
    Column(Modifier.padding(horizontal = 16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        list.chunked(2).forEach { row ->
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                row.forEach { b ->
                    val m = Modifier.weight(1f).height(48.dp)
                    val shape = RoundedCornerShape(12.dp)
                    val pad = PaddingValues(horizontal = 8.dp)
                    val label: @Composable () -> Unit = { FitText(b.label, 14f) }
                    if (b.primary) Button(b.onClick, m, shape = shape, contentPadding = pad) { label() }
                    else OutlinedButton(b.onClick, m, shape = shape, contentPadding = pad,
                        colors = if (b.danger) ButtonDefaults.outlinedButtonColors(contentColor = crit()) else ButtonDefaults.outlinedButtonColors()) { label() }
                }
                if (row.size == 1) Spacer(Modifier.weight(1f))
            }
        }
    }
}

@Composable
fun OctoScreen(c: JSONObject, view: JSONObject, refresh: () -> Unit) {
    val ctx = LocalContext.current
    val host = c.s("host")
    val node = AppState.nodeObj(host)
    val online = node?.b("online") != false
    val connected = view.s("status") == "connected" && view.has("raw")
    val r = view.o("raw")
    val s = OctoState(r)
    val ctl = online && connected && AppState.can("connectors.control", host)
    var filesOpen by rememberSaveable(c.s("id")) { mutableStateOf(false) }
    var confirm by remember { mutableStateOf<Triple<String, String, suspend () -> Unit>?>(null) } // title, button, what
    var preheat by remember { mutableStateOf(false) }
    var fileMenu by remember { mutableStateOf<JSONObject?>(null) }
    var upload by remember { mutableStateOf<Uri?>(null) }
    val pick = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { upload = it }
    val frame = octoCamera(c, online && connected && r.b("webcam"), r.b("stream"))

    fun run(action: String, done: String = "Done", items: List<String> = emptyList()) =
        AppState.scope.launchSafe { octoAct(c, action, items = items); AppState.toast(done); refresh() }

    val actions = mutableListOf<OctoBtn>()
    if (ctl) {
        if (s.busy && !s.paused && !s.cancelling && !s.finishing) actions += OctoBtn("Pause") { run("pause") }
        if (s.paused && !s.pausing && !s.cancelling) actions += OctoBtn("Resume", primary = true) { run("resume") }
        if (s.busy && !s.cancelling && !s.finishing) actions += OctoBtn("Cancel print", danger = true) {
            confirm = Triple("Cancel the print in progress?", "Cancel print") { octoAct(c, "cancel") } }
        if (s.ready && r.s("file").isNotEmpty()) actions += OctoBtn("Print again", primary = true) {
            confirm = Triple("Start printing ${r.s("file")}?", "Print") { octoAct(c, "start") } }
        if (s.ready) actions += OctoBtn("Preheat") { preheat = true }
        if (s.ready && s.hot) actions += OctoBtn("Cool down") { run("cool") }
        if (s.ready || (s.paused && !s.pausing && !s.cancelling)) actions += OctoBtn("Home axes") { run("home") }
        actions += OctoBtn("Upload G-code") { pick.launch(arrayOf("*/*")) }
        if (s.ready || s.connecting) actions += OctoBtn("Disconnect") { run("disconnect", "Disconnected") }
        if (s.canConnect) actions += OctoBtn("Connect printer", primary = true) { run("connect", "Connecting the printer…") }
    }
    if (online && connected && view.a("actions").objs().any { it.s("id") == "webui" } && AppState.can("connectors.control", host))
        actions += OctoBtn("Open OctoPrint") { WebPage.addon(c) }

    val files = view.a("items").objs()
    LazyColumn(Modifier.fillMaxSize().then(if (online) Modifier else Modifier.alpha(0.6f)),
        contentPadding = PaddingValues(bottom = 16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        // the camera sits right under the title, from one edge of the screen to the other
        frame?.let { f -> item(key = "cam") { Image(f, "Printer camera", Modifier.fillMaxWidth(), contentScale = ContentScale.FillWidth) } }
        if (node != null && !online) item {
            Box(Modifier.padding(horizontal = 16.dp)) {
                Banner("${node.s("name")} runs ${c.s("name")} and is ${offLabel(node).lowercase()}, so ${c.s("name")} can't be reached.", warnC()) {
                    if (AppState.can("power.wake", host)) TextButton({ wakeNow(host, node.s("name")) }) { Text("Wake") }
                }
            }
        }
        if (view.s("error").isNotEmpty()) item {
            Column(Modifier.padding(horizontal = 16.dp)) {
                Text(view.s("error"), color = crit(), fontSize = 13.sp)
                Text("Fix its address or key in the web interface (Addons).", color = muted(), fontSize = 12.sp)
            }
        }
        if (!connected) return@LazyColumn
        if (r.s("printerError").isNotEmpty() && !s.ready && !s.busy) item {
            Box(Modifier.padding(horizontal = 16.dp)) { Banner(r.s("printerError"), warnC()) }
        }
        item {
            val t = r.o("temps")
            val tiles = mutableListOf("State" to r.s("state", "?"))
            listOf("tool0" to "Hotend", "bed" to "Bed", "chamber" to "Chamber").forEach { (k, l) ->
                if (t.has(k)) { val x = t.o(k); tiles += l to temp(x.d("actual")) + if (x.d("target") > 0) " / " + temp(x.d("target")) else "" }
            }
            if (r.d("total") > 0) tiles += "Free storage" to bytes(r.d("free"))
            Column(Modifier.padding(horizontal = 16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                tiles.chunked(2).forEach { row -> Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    row.forEach { Tile(it.first, it.second, Modifier.weight(1f)) }
                    if (row.size == 1) Spacer(Modifier.weight(1f))
                } }
            }
        }
        if (r.s("file").isNotEmpty()) item {
            Box(Modifier.padding(horizontal = 16.dp)) {
                Card(padding = 12) {
                    Row { Text(r.s("file"), Modifier.weight(1f), fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis); Text(String.format("%.1f%%", r.d("progress"))) }
                    Bar(r.d("progress") / 100, 2.0)
                    val left = r.d("left").toLong(); val est = r.d("estimated").toLong()
                    Text("Printing for ${dur(r.d("elapsed").toLong())}" + when {
                        left > 0 -> " · ${dur(left)} left"
                        est > 0 -> " · about ${dur(est)} in all"
                        else -> ""
                    }, color = muted(), fontSize = 12.sp)
                }
            }
        }
        if (actions.isNotEmpty()) item { OctoButtons(actions) }
        // the files on OctoPrint, rolled up until asked for
        item {
            Row(Modifier.fillMaxWidth().clickable { filesOpen = !filesOpen }.heightIn(min = 48.dp).padding(horizontal = 16.dp), verticalAlignment = Alignment.CenterVertically) {
                Text("Print files (${files.size})", Modifier.weight(1f), style = MaterialTheme.typography.titleMedium)
                Icon(if (filesOpen) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore, if (filesOpen) "Roll up" else "Show", tint = muted())
            }
        }
        if (filesOpen) {
            if (files.isEmpty()) item { Empty("No files on OctoPrint") }
            items(files, key = { it.s("id") }) { f ->
                val cells = f.o("cells")
                val canOpen = ctl && (s.ready || !(s.busy && cells.s("name") == r.s("filePath")))
                Box(Modifier.padding(horizontal = 16.dp)) {
                    Card(if (canOpen) Modifier.clickable { fileMenu = f } else Modifier, padding = 12) {
                        Text(cells.s("name"), fontWeight = FontWeight.SemiBold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                        val est = f.o("raw").d("est").toLong()
                        Text(listOf(cells.s("size"), if (est > 0) dur(est) else "", cells.s("date")).filter { it.isNotEmpty() }.joinToString(" · "), color = muted(), fontSize = 12.sp)
                    }
                }
            }
        }
    }

    confirm?.let { (title, ok, what) -> ConfirmDialog(title, "", ok, danger = ok != "Print", onDismiss = { confirm = null }) { what(); refresh() } }
    if (preheat) FormDialog("Preheat", listOf(Field("tool", "Hotend (°C)", "number", "200"), Field("bed", "Bed (°C)", "number", "60")), "Preheat",
        onDismiss = { preheat = false }) { v -> octoAct(c, "preheat", JSONObject(v)); refresh() }
    fileMenu?.let { f ->
        // Print and Load need an idle printer; the file being printed cannot be deleted
        val name = f.o("cells").s("name")
        val acts = (if (s.ready) listOf("print" to "Print", "select" to "Load") else emptyList()) +
            (if (s.busy && name == r.s("filePath")) emptyList() else listOf("delete" to "Delete"))
        FormDialog(name, listOf(Field("act", "Action", "select", acts.firstOrNull()?.first ?: "", acts)), "Apply", onDismiss = { fileMenu = null }) { v ->
            val act = v["act"].orEmpty()
            if (acts.none { it.first == act }) return@FormDialog
            if (act == "delete" && !AppState.confirmBiometric("Delete $name")) return@FormDialog
            octoAct(c, act, items = listOf(f.s("id"))); AppState.toast("Done"); refresh()
        }
    }
    upload?.let { uri ->
        val name = remember(uri) { fileName(ctx, uri) }
        FormDialog("Upload to ${c.s("name")}", if (s.ready) listOf(Field("print", "Start printing it once uploaded", "check", "false")) else emptyList(), "Upload", name,
            onDismiss = { upload = null }) { v ->
            if (!Regex("\\.(gcode|gco|g|bgcode)$", RegexOption.IGNORE_CASE).containsMatchIn(name)) throw ApiError(0, "Choose a .gcode file")
            val data = withContext(Dispatchers.IO) {
                ctx.contentResolver.openInputStream(uri)?.use { input ->
                    val out = ByteArrayOutputStream(); val buf = ByteArray(64 * 1024)
                    while (true) { val n = input.read(buf); if (n < 0) break; out.write(buf, 0, n); if (out.size() > GCODE_MAX) throw ApiError(0, "The file is larger than 64 MB") }
                    Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP)
                } ?: throw ApiError(0, "Can't open the file")
            }
            octoAct(c, "upload", jobj("file" to data, "name" to name, "print" to (v["print"] == "true").toString())); AppState.toast("Uploaded"); refresh()
        }
    }
}

private fun fileName(ctx: android.content.Context, uri: Uri): String =
    ctx.contentResolver.query(uri, arrayOf(android.provider.OpenableColumns.DISPLAY_NAME), null, null, null)?.use { if (it.moveToFirst()) it.getString(0) else null }
        ?: uri.lastPathSegment?.substringAfterLast('/') ?: "upload.gcode"

/**
 * The webcam's latest picture, or null while there is none: the live stream where OctoPrint
 * has one, otherwise a still every few seconds. It runs only while the screen is visible.
 */
@Composable
private fun octoCamera(c: JSONObject, available: Boolean, live: Boolean): ImageBitmap? {
    val id = c.s("id"); val host = c.s("host")
    var frame by remember(id) { mutableStateOf<ImageBitmap?>(null) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(id, host, available, live) {
        if (!available) { frame = null; return@LaunchedEffect }
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            var stream = live
            while (isActive) {
                try {
                    if (stream) withContext(Dispatchers.IO) {
                        val conn = AppState.conn ?: return@withContext
                        conn.rawGet("/api/connector/stream?id=${enc(id)}&node=${enc(host)}").use { resp ->
                            val input = resp.body?.byteStream()?.buffered()
                            if (!resp.isSuccessful || input == null) { stream = false; return@use } // stills instead
                            while (isActive) {
                                val jpg = nextJpeg(input) ?: break
                                decodeFrame(jpg)?.let { frame = it }
                            }
                        }
                    } else {
                        val d = AppState.api("GET", "/api/connector/detail?id=${enc(id)}&tab=snapshot", null, host).o("data")
                        withContext(Dispatchers.Default) { decodeFrame(Base64.decode(d.s("data"), Base64.DEFAULT)) }?.let { frame = it }
                    }
                } catch (e: kotlinx.coroutines.CancellationException) { throw e } catch (_: Exception) { frame = null }
                delay(if (stream) 1000 else 3000)
            }
        }
    }
    return frame
}

/** The next picture of an MJPEG stream: by its part's Content-Length when given, else up to the JPEG end marker. */
private fun nextJpeg(input: InputStream): ByteArray? {
    val head = StringBuilder()
    var prev = 0
    while (true) { // the part's headers, up to the JPEG start marker FF D8
        val b = input.read(); if (b < 0) return null
        if (prev == 0xFF && b == 0xD8) break
        head.append(b.toChar()); prev = b
        if (head.length > 8192) head.delete(0, head.length - 4096)
    }
    val len = Regex("Content-Length:\\s*(\\d+)", RegexOption.IGNORE_CASE).findAll(head).lastOrNull()?.groupValues?.get(1)?.toIntOrNull() ?: 0
    if (len in 3..(8 shl 20)) {
        val out = ByteArray(len); out[0] = 0xFF.toByte(); out[1] = 0xD8.toByte()
        var at = 2
        while (at < len) { val n = input.read(out, at, len - at); if (n < 0) return null; at += n }
        return out
    }
    val out = ByteArrayOutputStream(); out.write(0xFF); out.write(0xD8)
    prev = 0
    while (out.size() < (8 shl 20)) {
        val b = input.read(); if (b < 0) return null
        out.write(b)
        if (prev == 0xFF && b == 0xD9) return out.toByteArray()
        prev = b
    }
    return null
}

/** Decoded no larger than a phone needs. */
private fun decodeFrame(jpg: ByteArray): ImageBitmap? {
    val size = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    BitmapFactory.decodeByteArray(jpg, 0, jpg.size, size)
    var sample = 1
    while (size.outWidth / (sample * 2) >= 1080) sample *= 2
    return BitmapFactory.decodeByteArray(jpg, 0, jpg.size, BitmapFactory.Options().apply { inSampleSize = sample })?.asImageBitmap()
}
