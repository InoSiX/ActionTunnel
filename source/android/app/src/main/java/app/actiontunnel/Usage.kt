package app.actiontunnel

import kotlinx.coroutines.delay
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import org.json.JSONObject

// Disk usage on the phone (0.6.6): what fills a published folder, in MB. A donut for the
// summary and squares sized by what each item holds. Tap a folder to go into it, tap a file
// for its properties; a long press stands in for right-click: open, properties, delete.

/** 0.7.8: MB below 1 GB, GB below 1000 GB, TB above */
fun mb(n: Double): String {
    val g = 1073741824.0
    return when {
        n < g -> { val v = n / 1048576.0; if (v >= 100) "%,d MB".format(v.toLong()) else "%.1f MB".format(v) }
        n < 1000 * g -> { val v = n / g; if (v >= 100) "%.1f GB".format(v) else "%.2f GB".format(v) }
        else -> "%.2f TB".format(n / (1024 * g))
    }
}

private data class TRect(val i: Int, val x: Float, val y: Float, val w: Float, val h: Float)

/** squarified treemap of values (largest first) into w × h */
private fun squarify(vals: List<Pair<Int, Double>>, w0: Float, h0: Float): List<TRect> {
    val out = mutableListOf<TRect>(); var x = 0f; var y = 0f; var w = w0; var h = h0
    var rest = vals
    fun worst(row: List<Pair<Int, Double>>, s: Float): Double {
        val sum = row.sumOf { it.second }; val mx = row.maxOf { it.second }; val mn = row.minOf { it.second }
        return maxOf(s * s * mx / (sum * sum), sum * sum / (s * s * mn))
    }
    while (rest.isNotEmpty() && w > 0.5f && h > 0.5f) {
        val s = minOf(w, h); val row = mutableListOf(rest[0]); var i = 1
        while (i < rest.size && worst(row + rest[i], s) <= worst(row, s)) { row.add(rest[i]); i++ }
        val sum = row.sumOf { it.second }.toFloat()
        if (w >= h) { val cw = sum / h; var cy = y; row.forEach { val rh = it.second.toFloat() / cw; out.add(TRect(it.first, x, cy, cw, rh)); cy += rh }; x += cw; w -= cw }
        else { val rh = sum / w; var cx = x; row.forEach { val rw = it.second.toFloat() / rh; out.add(TRect(it.first, cx, y, rw, rh)); cx += rw }; y += rh; h -= rh }
        rest = rest.drop(i)
    }
    return out
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
fun UsageDialog(root: String, title: String, onDismiss: () -> Unit) {
    val stack = remember { mutableStateListOf<String>() }
    var data by remember { mutableStateOf<JSONObject?>(null) }
    var err by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var reload by remember { mutableStateOf(0) }
    var fresh by remember { mutableStateOf(false) }
    var menu by remember { mutableStateOf<JSONObject?>(null) }
    var props by remember { mutableStateOf<JSONObject?>(null) }
    var del by remember { mutableStateOf<JSONObject?>(null) }
    val loc = root + stack.joinToString("") { "/$it" }
    LaunchedEffect(loc, reload) {
        busy = true; err = ""
        try { data = AppState.api("GET", "/api/fs/usage?loc=" + enc(loc) + if (fresh) "&fresh=1" else "") } catch (e: Exception) { err = e.message ?: "" }
        busy = false; fresh = false
        // the saved sizes are on screen; while the device checks them, ask again
        var n = 0
        while (n++ < 40 && data?.optBoolean("updating") == true) {
            delay(1500)
            data = try { AppState.api("GET", "/api/fs/usage?loc=" + enc(loc)) } catch (e: Exception) { break }
        }
    }
    Dialog(onDismiss, DialogProperties(usePlatformDefaultWidth = false)) {
        Surface(Modifier.fillMaxSize(), color = MaterialTheme.colorScheme.background) {
            Column(Modifier.fillMaxSize().padding(12.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    IconButton({ if (stack.isNotEmpty()) stack.removeAt(stack.lastIndex) else onDismiss() }) { Icon(Icons.AutoMirrored.Outlined.ArrowBack, "Back") }
                    Column(Modifier.weight(1f)) {
                        Text("Disk usage", fontWeight = FontWeight.SemiBold, fontSize = 17.sp)
                        Row(Modifier.horizontalScroll(rememberScrollState())) { Text(title + stack.joinToString("") { " / $it" }, color = muted(), fontSize = 12.sp, maxLines = 1) }
                    }
                    IconButton({ fresh = true; reload++ }) { Icon(Icons.Outlined.Refresh, "Measure again") }
                    IconButton(onDismiss) { Icon(Icons.Outlined.Close, "Close") }
                }
                if (err.isNotEmpty()) Banner(err, crit())
                val d = data
                if (busy && d == null) Text("Measuring… large folders take a while.", color = muted())
                if (d != null) {
                    val items = d.a("items").objs()
                    val top = items.filter { it.l("size") > 0 }.take(7)
                    val other = items.drop(top.size).sumOf { it.l("size") }.toDouble()
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        Donut(top.mapIndexed { i, it -> it.l("size").toDouble() to PIE_COLORS[i % PIE_COLORS.size] } + if (other > 0) listOf(other to Color.Gray) else emptyList(), 96.dp, mb(d.l("total").toDouble()))
                        Column(Modifier.weight(1f)) {
                            top.forEachIndexed { i, it ->
                                Row(Modifier.fillMaxWidth().tableRow(i).padding(vertical = 3.dp), verticalAlignment = Alignment.CenterVertically) {
                                    Box(Modifier.size(9.dp).clip(RoundedCornerShape(2.dp)).background(PIE_COLORS[i % PIE_COLORS.size])); Spacer(Modifier.width(6.dp))
                                    Text(it.s("name"), fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f)); Text(mb(it.l("size").toDouble()), fontSize = 12.sp, color = muted())
                                }
                            }
                        }
                    }
                    if (d.l("volTotal") > 0) {
                        val vt = d.l("volTotal").toDouble(); val vf = d.l("volFree").toDouble()
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                            Donut(listOf(vt - vf to MaterialTheme.colorScheme.primary, vf to Color.Transparent), 56.dp, "${(100 * (vt - vf) / vt).toInt()}%")
                            Column { Text("Disk: ${mb(vt - vf)} used of ${mb(vt)}", fontSize = 13.sp); Text("${mb(vf)} available", fontSize = 13.sp, color = muted()) }
                        }
                    }
                    Text("${d.l("files")} files in ${d.l("dirs")} folders" + (if (d.b("partial")) " · stopped early: sizes are at least this much" else "") + ". Tap a folder to open it; long-press for more.",
                        fontSize = 11.sp, color = if (d.b("partial")) warnC() else muted())
                    val pos = items.mapIndexed { i, it -> i to it.l("size").toDouble() }.filter { it.second > 0 }.take(150)
                    BoxWithConstraints(Modifier.fillMaxWidth().weight(1f).clip(RoundedCornerShape(10.dp)).border(1.dp, MaterialTheme.colorScheme.outline, RoundedCornerShape(10.dp))) {
                        val dens = LocalDensity.current
                        val W = with(dens) { maxWidth.toPx() }; val H = with(dens) { maxHeight.toPx() }
                        val sum = pos.sumOf { it.second }
                        if (sum <= 0) Text("Nothing here takes any space.", Modifier.padding(12.dp), color = muted())
                        else squarify(pos.map { it.first to it.second * W * H / sum }, W, H).forEach { r ->
                            val it = items[r.i]; val c = if (r.i < 7) PIE_COLORS[r.i % PIE_COLORS.size] else Color(0xFF7C8A99)
                            with(dens) {
                                Box(Modifier.offset(r.x.toDp(), r.y.toDp()).size(r.w.toDp(), r.h.toDp()).padding(1.dp).clip(RoundedCornerShape(4.dp))
                                    .background(c.copy(alpha = if (it.b("dir")) 0.75f else 0.5f))
                                    .combinedClickable(onClick = { if (it.b("dir")) stack.add(it.s("name")) else props = it }, onLongClick = { menu = it }).padding(4.dp)) {
                                    if (r.w > 64 * density && r.h > 30 * density) Column {
                                        Text((if (it.b("dir")) "▸ " else "") + it.s("name"), fontSize = 11.sp, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                        Text(mb(it.l("size").toDouble()), fontSize = 10.sp)
                                    }
                                }
                            }
                        }
                        menu?.let { m ->
                            DropdownMenu(true, { menu = null }, Modifier.menuBorder()) {
                                Text(m.s("name"), Modifier.padding(horizontal = 14.dp, vertical = 6.dp), fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                if (m.b("dir")) DropdownMenuItem(text = { Text("Open") }, onClick = { menu = null; stack.add(m.s("name")) })
                                DropdownMenuItem(text = { Text("Properties") }, onClick = { menu = null; props = m })
                                if (AppState.can("files.write", root.split("/").getOrElse(1) { "" })) DropdownMenuItem(text = { Text("Delete…", color = crit()) }, onClick = { menu = null; del = m })
                            }
                        }
                    }
                }
            }
        }
    }
    props?.let { p ->
        AppDialog(onDismissRequest = { props = null }, title = { Text(p.s("name")) }, text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                Rows {
                    KV("Type", if (p.b("dir")) "Folder" else "File"); KV("Where", title + stack.joinToString("") { " / $it" })
                    KV("Size", "${mb(p.l("size").toDouble())} · ${"%,d".format(p.l("size"))} bytes")
                    if (p.b("dir")) KV("Contains", "${p.l("files")} files")
                    data?.l("total")?.takeIf { it > 0 }?.let { KV("Share of this folder", "%.1f%%".format(100.0 * p.l("size") / it)) }
                    if (p.l("mod") > 0) KV("Modified", whenStr(p.l("mod")))
                }
            }
        }, confirmButton = { TextButton({ props = null }) { Text("Close") } })
    }
    del?.let { x ->
        ConfirmDialog("Delete ${x.s("name")}?", (if (x.b("dir")) "The folder and everything in it (${x.l("files")} files, ${mb(x.l("size").toDouble())})" else "This file (${mb(x.l("size").toDouble())})") + " will be deleted. This cannot be undone.",
            "Delete", true, onDismiss = { del = null }) {
            if (!AppState.confirmBiometric("Delete ${x.s("name")}")) return@ConfirmDialog
            AppState.api("POST", "/api/fs/op", jobj("op" to "delete", "loc" to loc + "/" + x.s("name"))); AppState.toast("${x.s("name")} deleted"); del = null; fresh = true; reload++
        }
    }
}
