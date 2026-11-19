package app.actiontunnel

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONObject

// The site's network map (0.6.3): devices away on top, the internet, the home router and the
// devices at home. Problem links are coloured and can be tapped; picking who asks and who
// answers draws the route a request takes.

@Composable
fun NetMapScreen() {
    var data by remember { mutableStateOf<JSONObject?>(null) }
    var from by remember { mutableStateOf("") }
    var to by remember { mutableStateOf("") }
    var sel by remember { mutableStateOf<Pair<String, Int>?>(null) } // ("node", index) or ("link", index)
    var err by remember { mutableStateOf("") }
    Every(15000, "$from>$to") {
        val q = if (from.isNotEmpty() && to.isNotEmpty()) "?from=${enc(from)}&to=${enc(to)}" else ""
        try { data = AppState.api("GET", "/api/netmap$q"); err = "" } catch (e: Exception) { err = e.message ?: "" }
    }
    val d = data
    val nodes = d?.a("nodes")?.objs() ?: emptyList()
    val links = d?.a("links")?.objs() ?: emptyList()
    val route = d?.optJSONObject("route")?.a("path")?.strs() ?: emptyList()
    val pick = nodes.filter { it.s("kind") != "internet" && it.s("kind") != "gateway" }
    val good = good(); val warn = warnC(); val bad = crit(); val line = MaterialTheme.colorScheme.outline
    val accent = MaterialTheme.colorScheme.primary; val text = MaterialTheme.colorScheme.onSurface; val mut = muted()
    val surface = MaterialTheme.colorScheme.surface
    val tm = rememberTextMeasurer()
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        item {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) { SelectField("Request from", from, listOf("" to "—") + pick.map { it.s("id") to it.s("name").substringBefore(" (") }) { from = it } }
                Column(Modifier.weight(1f)) { SelectField("To", to, listOf("" to "—") + pick.map { it.s("id") to it.s("name").substringBefore(" (") }) { to = it } }
            }
            if (from.isNotEmpty() || to.isNotEmpty()) OutlinedButton({ from = ""; to = ""; sel = null }) { Text("Clear") }
        }
        if (err.isNotEmpty()) item { Banner(err, crit()) }
        if (d != null) item {
            // layout in dp units, scaled to the width
            val away = nodes.filter { it.s("group") == "away" }
            val home = nodes.filter { it.s("group") == "home" && it.s("kind") != "gateway" }
            val per = 3
            val rows = maxOf(1, (home.size + per - 1) / per)
            val hDp = 300 + rows * 100
            Canvas(Modifier.fillMaxWidth().height(hDp.dp).pointerInput(nodes, links) {
                detectTapGestures { p ->
                    val pos = mapPositions(nodes, size.width.toFloat(), density)
                    nodes.forEachIndexed { i, n -> pos[n.s("id")]?.let { if ((it - p).getDistance() < 34 * density) { sel = "node" to i; return@detectTapGestures } } }
                    var best = -1; var bd = 18 * density
                    links.forEachIndexed { i, l -> val a = pos[l.s("from")]; val b = pos[l.s("to")]; if (a != null && b != null) { val dd = segDist(p, a, b); if (dd < bd) { bd = dd; best = i } } }
                    sel = if (best >= 0) "link" to best else null
                }
            }) {
                val pos = mapPositions(nodes, size.width, density)
                val px = density
                // the two areas
                drawRoundRect(line, topLeft = Offset(4 * px, 4 * px), size = androidx.compose.ui.geometry.Size(size.width - 8 * px, 92 * px),
                    cornerRadius = androidx.compose.ui.geometry.CornerRadius(12 * px), style = Stroke(1 * px, pathEffect = PathEffect.dashPathEffect(floatArrayOf(8f, 8f))))
                drawText(tm, "AWAY", Offset(12 * px, 8 * px), TextStyle(fontSize = 9.sp, color = mut))
                val gy = pos["gateway"]?.y ?: (230 * px)
                drawRoundRect(line, topLeft = Offset(4 * px, gy - 34 * px), size = androidx.compose.ui.geometry.Size(size.width - 8 * px, size.height - gy + 30 * px),
                    cornerRadius = androidx.compose.ui.geometry.CornerRadius(12 * px), style = Stroke(1 * px))
                drawText(tm, "AT HOME", Offset(12 * px, gy - 30 * px), TextStyle(fontSize = 9.sp, color = mut))
                fun onRoute(a: String, b: String) = route.zipWithNext().any { (x, y) -> (x == a && y == b) || (x == b && y == a) }
                links.forEachIndexed { i, l ->
                    val a = pos[l.s("from")] ?: return@forEachIndexed; val b = pos[l.s("to")] ?: return@forEachIndexed
                    val c = when { onRoute(l.s("from"), l.s("to")) -> accent; l.s("state") == "bad" -> bad; l.s("state") == "warn" -> warn; l.s("state") == "off" -> line; else -> good }
                    drawLine(c, a, b, strokeWidth = if (onRoute(l.s("from"), l.s("to")) || sel == ("link" to i)) 5 * px else 2 * px,
                        pathEffect = if (l.s("state") == "off") PathEffect.dashPathEffect(floatArrayOf(10f, 10f)) else null)
                    if (l.s("issue").isNotEmpty()) { val m = Offset((a.x + b.x) / 2, (a.y + b.y) / 2); drawCircle(if (l.s("state") == "bad") bad else warn, 8 * px, m) }
                }
                // route legs not on a link (through the internet or the relay)
                route.zipWithNext().forEach { (a, b) ->
                    if (links.none { (it.s("from") == a && it.s("to") == b) || (it.s("from") == b && it.s("to") == a) })
                        pos[a]?.let { p -> pos[b]?.let { q -> drawLine(accent, p, q, 5 * px, pathEffect = PathEffect.dashPathEffect(floatArrayOf(16f, 8f))) } }
                }
                nodes.forEachIndexed { i, n ->
                    val p = pos[n.s("id")] ?: return@forEachIndexed
                    val iss = n.a("issues").length() > 0
                    drawCircle(surface, 22 * px, p)
                    drawCircle(when { n.s("id") in route || sel == ("node" to i) -> accent; iss -> warn; n.b("online") -> good; else -> line }, 22 * px, p, style = Stroke(if (n.s("id") in route) 4 * px else 2 * px))
                    val glyph = when (n.s("kind")) { "internet" -> "◎"; "gateway" -> "⇄"; "phone" -> "▯"; "agent" -> "▤"; "laptop" -> "⌨"; else -> "▭" }
                    val g = tm.measure(glyph, TextStyle(fontSize = 16.sp, color = if (n.b("online")) text else mut))
                    drawText(g, topLeft = Offset(p.x - g.size.width / 2, p.y - g.size.height / 2))
                    val lb = tm.measure(n.s("name").substringBefore(" (").take(18), TextStyle(fontSize = 11.sp, fontWeight = FontWeight.SemiBold, color = text))
                    drawText(lb, topLeft = Offset(p.x - lb.size.width / 2, p.y + 25 * px))
                    if (iss) drawCircle(warn, 7 * px, Offset(p.x + 17 * px, p.y - 17 * px))
                }
            }
        }
        // what was tapped, the route, and every problem
        if (d != null) item {
            Card(padding = 12) {
                d.optJSONObject("route")?.a("steps")?.objs()?.takeIf { it.isNotEmpty() }?.let { steps ->
                    Text("Route", fontWeight = FontWeight.SemiBold)
                    steps.forEachIndexed { i, s ->
                        Text("${i + 1}. ${s.s("text")}", fontSize = 13.sp, color = when (s.s("state")) { "bad" -> bad; "warn" -> warn; else -> text })
                        if (s.s("fix").isNotEmpty()) Text("Fix: ${s.s("fix")}", fontSize = 12.sp, color = mut)
                    }
                }
                when (sel?.first) {
                    "link" -> links.getOrNull(sel!!.second)?.let { l ->
                        if (l.s("issue").isNotEmpty()) { Text(l.s("issue"), color = if (l.s("state") == "bad") bad else warn, fontSize = 13.sp); if (l.s("fix").isNotEmpty()) Text("Fix: ${l.s("fix")}", fontSize = 12.sp, color = mut) }
                        else Text("This link works (${l.s("label").ifEmpty { l.s("kind") }}).", color = good, fontSize = 13.sp)
                    }
                    "node" -> nodes.getOrNull(sel!!.second)?.let { n ->
                        Text(n.s("name"), fontWeight = FontWeight.SemiBold)
                        Text(listOf(if (n.s("group") == "home") "At home" else if (n.s("group") == "away") "Away" else "", n.s("addr"), if (n.b("online")) "online" else "asleep or offline").filter { it.isNotEmpty() }.joinToString(" · "), color = mut, fontSize = 12.sp)
                        n.a("issues").strs().forEach { Text(it, color = warn, fontSize = 13.sp) }
                    }
                }
                val all = nodes.flatMap { n -> n.a("issues").strs().map { n.s("name") to it } } +
                    links.filter { it.s("issue").isNotEmpty() }.map { l -> "${nodes.find { it.s("id") == l.s("from") }?.s("name")} → ${nodes.find { it.s("id") == l.s("to") }?.s("name")}" to (l.s("issue") + " " + l.s("fix")).trim() }
                Text(if (all.isEmpty()) "No problems found." else "Problems (${all.size})", fontWeight = FontWeight.SemiBold, color = if (all.isEmpty()) good else text)
                all.forEach { (w, x) -> Text("$w: $x", fontSize = 12.sp) }
            }
        }
    }
}

/** Where each node sits, in pixels: away on top, then the internet, the router, and home in rows of three. */
private fun mapPositions(nodes: List<JSONObject>, w: Float, px: Float): Map<String, Offset> {
    val out = mutableMapOf<String, Offset>()
    fun row(l: List<JSONObject>, y: Float) = l.forEachIndexed { i, n -> out[n.s("id")] = Offset(w * (i + 1) / (l.size + 1), y) }
    row(nodes.filter { it.s("group") == "away" }, 52 * px)
    out["internet"] = Offset(w / 2, 140 * px)
    out["gateway"] = Offset(w / 2, 232 * px)
    val home = nodes.filter { it.s("group") == "home" && it.s("kind") != "gateway" }
    home.chunked(3).forEachIndexed { r, l -> row(l, (330 + r * 100) * px) }
    return out
}

private fun segDist(p: Offset, a: Offset, b: Offset): Float {
    val ab = b - a; val len = ab.getDistanceSquared()
    if (len == 0f) return (p - a).getDistance()
    val t = (((p.x - a.x) * ab.x + (p.y - a.y) * ab.y) / len).coerceIn(0f, 1f)
    return (p - Offset(a.x + ab.x * t, a.y + ab.y * t)).getDistance()
}
