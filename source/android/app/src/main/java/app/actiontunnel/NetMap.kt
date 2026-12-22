package app.actiontunnel

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.ui.Alignment
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONObject
import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.hypot
import kotlin.math.sin

// The site's network map (0.6.5): the encrypted network, not each device's own internet link.
// Apps away from home come in at the site address; the router passes the ports to the relay
// holder, which passes commands on to the devices at home, unless a device has its own open
// port. The Cluster Master also serves the VPN and hands out 100.88.x.x addresses. Tap a device
// for the path a command takes to it; tap a line for what travels over it and what is wrong.

@Composable
fun NetMapScreen() {
    var data by remember { mutableStateOf<JSONObject?>(null) }
    var sel by remember { mutableStateOf<Pair<String, String>?>(null) } // ("node", id) or ("link", index)
    var err by remember { mutableStateOf("") }
    // pinch to zoom, drag to move, double-tap to reset (0.6.6)
    var zScale by remember { mutableStateOf(1f) }
    var zOff by remember { mutableStateOf(Offset.Zero) }
    Every(15000, Unit) { try { data = AppState.api("GET", "/api/netmap"); err = "" } catch (e: Exception) { err = e.message ?: "" } }
    val d = data
    val nodes = d?.a("nodes")?.objs() ?: emptyList()
    val links = d?.a("links")?.objs() ?: emptyList()
    val holder = d?.s("holder") ?: ""
    // 0.7.3: the primary stays left of the Cluster Master while another device stands in for it
    // (offline: a red "?"); the secondary waits on its right until it is needed
    val primary = d?.s("primary")?.takeIf { it.isNotEmpty() && it != holder } ?: ""
    val secondary = d?.s("secondary")?.takeIf { it.isNotEmpty() && it != holder && it != primary } ?: ""
    val good = good(); val warn = warnC(); val bad = crit(); val line = MaterialTheme.colorScheme.outline
    val accent = MaterialTheme.colorScheme.primary; val text = MaterialTheme.colorScheme.onSurface; val mut = muted()
    val surface = MaterialTheme.colorScheme.surface
    val tm = rememberTextMeasurer()
    fun nm(id: String) = nodes.find { it.s("id") == id }?.s("name") ?: id
    fun stc(s: String) = when (s) { "bad" -> bad; "warn" -> warn; "off" -> mut; else -> text }
    val selNode = if (sel?.first == "node") nodes.find { it.s("id") == sel!!.second } else null
    val hot = mutableSetOf<String>()
    selNode?.a("paths")?.objs()?.forEach { p -> p.a("hops").strs().zipWithNext().forEach { (a, b) -> hot += "$a>$b"; hot += "$b>$a" } }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        item { Text("How commands travel through your cluster's encrypted network. Tap a device or a line; pinch to zoom, double-tap to reset. 🔒 marks lines inside the VPN tunnel.", color = mut, fontSize = 13.sp) }
        if (err.isNotEmpty()) item { Banner(err, crit()) }
        if (d != null) item {
            val homeDev = nodes.filter { it.s("group") == "home" && it.s("id") !in setOf(holder, primary, secondary) }
            val rows = maxOf(1, (homeDev.size + 2) / 3)
            val hDp = 372 + rows * 110 // room for two-line names in the last row
            Canvas(Modifier.fillMaxWidth().height(hDp.dp).clipToBounds()
                .pointerInput(Unit) { detectTransformGestures { c, pan, zoom, _ -> val ns = (zScale * zoom).coerceIn(0.6f, 4f); zOff = (zOff - c) * (ns / zScale) + c + pan; zScale = ns } }
                .pointerInput(nodes, links) {
                detectTapGestures(onDoubleTap = { zScale = 1f; zOff = Offset.Zero }) { p0 ->
                    val p = (p0 - zOff) / zScale
                    val pos = mapPositions(nodes, holder, primary, secondary, size.width.toFloat(), density)
                    nodes.forEach { n -> pos[n.s("id")]?.let { if ((it - p).getDistance() < 30 * density) { sel = if (sel == "node" to n.s("id")) null else "node" to n.s("id"); return@detectTapGestures } } }
                    var best = -1; var bd = 18 * density
                    links.forEachIndexed { i, l -> val a = pos[l.s("from")]; val b = pos[l.s("to")]; if (a != null && b != null) { val dd = segDist(p, a, b); if (dd < bd) { bd = dd; best = i } } }
                    sel = if (best >= 0) "link" to best.toString() else null
                }
            }) {
                val pos = mapPositions(nodes, holder, primary, secondary, size.width, density)
                val px = density
                withTransform({ translate(zOff.x, zOff.y); scale(zScale, zScale, Offset.Zero) }) {
                drawRoundRect(line, topLeft = Offset(4 * px, 4 * px), size = androidx.compose.ui.geometry.Size(size.width - 8 * px, 96 * px),
                    cornerRadius = androidx.compose.ui.geometry.CornerRadius(12 * px), style = Stroke(1 * px, pathEffect = PathEffect.dashPathEffect(floatArrayOf(8f, 8f))))
                drawText(tm, "AWAY FROM HOME", Offset(12 * px, 8 * px), TextStyle(fontSize = 9.sp, color = mut))
                drawText(tm, "CLUSTER ADDRESS", Offset(size.width / 2 + 30 * px, 140 * px), TextStyle(fontSize = 9.sp, color = mut))
                drawRoundRect(line, topLeft = Offset(4 * px, 196 * px), size = androidx.compose.ui.geometry.Size(size.width - 8 * px, size.height - 200 * px),
                    cornerRadius = androidx.compose.ui.geometry.CornerRadius(12 * px), style = Stroke(1 * px))
                drawText(tm, "AT HOME (BEHIND THE ROUTER)", Offset(12 * px, 200 * px), TextStyle(fontSize = 9.sp, color = mut))
                links.forEachIndexed { i, l ->
                    val a = pos[l.s("from")] ?: return@forEachIndexed; val b = pos[l.s("to")] ?: return@forEachIndexed
                    val h = "${l.s("from")}>${l.s("to")}" in hot || sel == ("link" to i.toString())
                    val st = l.s("state")
                    val c = when { h -> accent; l.s("kind") == "vpn" && st == "ok" -> accent; st == "bad" -> bad; st == "warn" -> warn; st == "off" -> line; else -> good }
                    val w = when (l.s("kind")) { "entry" -> 4f; "relay", "direct" -> 3f; "vpn" -> 2.5f; else -> 1.5f } * px * (if (h) 1.8f else 1f)
                    val eff = when { l.s("kind") == "direct" -> PathEffect.dashPathEffect(floatArrayOf(20f, 10f)); l.s("kind") == "vpn" -> PathEffect.dashPathEffect(floatArrayOf(4f, 10f)); st == "off" -> PathEffect.dashPathEffect(floatArrayOf(10f, 10f)); else -> null }
                    arrow(a, b, c, w, eff, 26 * px)
                    if (l.b("tunnel")) { // inside the VPN tunnel (0.6.6)
                        val m = Offset((a.x + b.x) / 2 - 14 * px, (a.y + b.y) / 2)
                        drawCircle(surface, 10 * px, m); drawCircle(accent, 10 * px, m, style = Stroke(1.5f * px))
                        val lk = tm.measure("🔒", TextStyle(fontSize = 10.sp)); drawText(lk, topLeft = Offset(m.x - lk.size.width / 2, m.y - lk.size.height / 2))
                    }
                    if (l.s("issue").isNotEmpty()) { val mo = Offset((a.x + b.x) / 2, (a.y + b.y) / 2); drawCircle(if (st == "bad") bad else warn, 8 * px, mo)
                        val ex = tm.measure("!", TextStyle(fontSize = 11.sp, fontWeight = FontWeight.ExtraBold, color = androidx.compose.ui.graphics.Color.White)); drawText(ex, topLeft = Offset(mo.x - ex.size.width / 2, mo.y - ex.size.height / 2)) }
                }
                // path legs that are not links (an app on the home Wi-Fi straight to a device)
                selNode?.a("paths")?.objs()?.forEach { p -> p.a("hops").strs().zipWithNext().forEach { (a, b) ->
                    if (links.none { (it.s("from") == a && it.s("to") == b) || (it.s("from") == b && it.s("to") == a) })
                        pos[a]?.let { pa -> pos[b]?.let { pb -> arrow(pa, pb, accent, 4 * px, PathEffect.dashPathEffect(floatArrayOf(16f, 8f)), 26 * px) } }
                } }
                nodes.forEach { n ->
                    val p = pos[n.s("id")] ?: return@forEach
                    val iss = n.a("issues").length() > 0
                    val isH = n.s("id") == holder
                    val r = (if (isH) 26 else 20) * px
                    val on = selNode?.a("paths")?.objs()?.any { n.s("id") in it.a("hops").strs() } == true
                    if (isH) drawCircle(accent, r + 6 * px, p, style = Stroke(1 * px, pathEffect = PathEffect.dashPathEffect(floatArrayOf(6f, 8f))))
                    drawCircle(surface, r, p)
                    val lost = n.s("id") == primary && !n.b("online")
                    drawCircle(when { on || selNode?.s("id") == n.s("id") -> accent; lost -> bad; iss -> warn; n.b("online") -> good; else -> line }, r, p,
                        style = Stroke(if (on) 3 * px else 2 * px, pathEffect = if (lost) PathEffect.dashPathEffect(floatArrayOf(10f, 8f)) else null))
                    val glyph = when (n.s("kind")) { "entry" -> "◎"; "phone", "apps" -> "▯"; "agent" -> "▤"; "laptop" -> "⌨"; "vpn" -> "⚿"; else -> "▭" }.let { if (isH) "✳" else it }
                    val g = tm.measure(glyph, TextStyle(fontSize = 15.sp, color = if (n.b("online") || n.b("seen")) text else mut))
                    drawText(g, topLeft = Offset(p.x - g.size.width / 2, p.y - g.size.height / 2))
                    // a name is as wide as the room beside its neighbours allows, on two lines if needed
                    val near = pos.values.filter { it != p && kotlin.math.abs(it.y - p.y) < 60 * px }.minOfOrNull { kotlin.math.abs(it.x - p.x) } ?: (160 * px)
                    val room = androidx.compose.ui.unit.Constraints(maxWidth = (near - 10 * px).coerceIn(60 * px, 160 * px).toInt())
                    val mid = androidx.compose.ui.text.style.TextAlign.Center; val dots = androidx.compose.ui.text.style.TextOverflow.Ellipsis
                    val lb = tm.measure(n.s("name").substringBefore(" (").take(32) + if (n.b("asleep")) " zzz" else "", TextStyle(fontSize = 11.sp, lineHeight = 13.sp, fontWeight = FontWeight.SemiBold, color = text, textAlign = mid), overflow = dots, maxLines = 2, constraints = room)
                    val under = p.y + r + 3 * px + lb.size.height
                    drawRoundRect(surface.copy(alpha = 0.85f), Offset(p.x - lb.size.width / 2 - 3 * px, p.y + r + 2 * px), androidx.compose.ui.geometry.Size(lb.size.width + 6 * px, lb.size.height.toFloat()), androidx.compose.ui.geometry.CornerRadius(4 * px))
                    drawText(lb, topLeft = Offset(p.x - lb.size.width / 2, p.y + r + 2 * px))
                    val sub = when {
                        isH -> if (primary.isNotEmpty()) "CLUSTER MASTER (STAND-IN)" else "CLUSTER MASTER"
                        n.s("id") == primary -> if (lost) "PRIMARY · OFFLINE" else "PRIMARY · RETURNING"
                        n.s("id") == secondary -> "SECONDARY · STANDBY"
                        n.s("kind") == "entry" -> n.s("addr").ifEmpty { "no address" }
                        // 0.8.6: a phone on the home Wi-Fi is not in the tunnel, even when it has a VPN address
                        n.s("kind") == "phone" && n.s("group") == "home" -> "home Wi-Fi"
                        n.s("vpnIp").isNotEmpty() -> "VPN ${n.s("vpnIp")}"
                        else -> mapOf("relay" to "via Cluster Master", "direct" to "own open port", "own" to "own address", "none" to "not reachable away")[n.s("reach")] ?: ""
                    }
                    if (sub.isNotEmpty()) { val sb = tm.measure(sub, TextStyle(fontSize = 9.sp, color = if (isH) accent else if (lost) bad else mut, fontWeight = if (isH || lost) FontWeight.Bold else FontWeight.Normal, textAlign = mid), overflow = dots, maxLines = 2, constraints = room)
                        drawRoundRect(surface.copy(alpha = 0.85f), Offset(p.x - sb.size.width / 2 - 3 * px, under), androidx.compose.ui.geometry.Size(sb.size.width + 6 * px, sb.size.height.toFloat()), androidx.compose.ui.geometry.CornerRadius(4 * px)); drawText(sb, topLeft = Offset(p.x - sb.size.width / 2, under)) }
                    if (lost) {
                        val c = Offset(p.x + r - 3 * px, p.y - r + 3 * px)
                        drawCircle(bad, 9 * px, c)
                        val q = tm.measure("?", TextStyle(fontSize = 12.sp, fontWeight = FontWeight.ExtraBold, color = androidx.compose.ui.graphics.Color.White))
                        drawText(q, topLeft = Offset(c.x - q.size.width / 2, c.y - q.size.height / 2))
                    } else if (iss) drawCircle(warn, 6 * px, Offset(p.x + r - 4 * px, p.y - r + 4 * px))
                }
                }
            }
        }
        if (d != null) item {
            Card(padding = 12) {
                when {
                    sel?.first == "link" -> links.getOrNull(sel!!.second.toInt())?.let { l ->
                        Text("${nm(l.s("from"))} → ${nm(l.s("to"))}", fontWeight = FontWeight.SemiBold)
                        Text(l.s("text"), fontSize = 13.sp)
                        if (l.s("issue").isNotEmpty()) { Text(l.s("issue"), color = if (l.s("state") == "bad") bad else warn, fontSize = 13.sp); if (l.s("fix").isNotEmpty()) Text("Fix: ${l.s("fix")}", fontSize = 12.sp, color = mut) }
                        else if (l.s("state") == "ok") Text("Works.", color = good, fontSize = 13.sp)
                    }
                    selNode != null -> {
                        val n = selNode
                        Text(n.s("name"), fontWeight = FontWeight.SemiBold)
                        Text(listOf(n.s("addr"), if (n.s("vpnIp").isNotEmpty()) "VPN ${n.s("vpnIp")}" else "", if (n.s("kind") in listOf("entry", "apps")) "" else if (n.b("online")) "online" else if (n.b("seen")) "on, not answering" else if (n.b("asleep")) "asleep (zzz)" else "asleep or offline").filter { it.isNotEmpty() }.joinToString(" · "), color = mut, fontSize = 12.sp)
                        n.a("roles").strs().forEach { Text("• $it", fontSize = 13.sp) }
                        n.a("paths").objs().forEach { p ->
                            HorizontalDivider(Modifier.padding(vertical = 6.dp))
                            SmallTitle(if (p.s("from") == "away") "A command from away" else "A command from home")
                            Text(p.a("hops").strs().joinToString(" → ") { nm(it) }, color = stc(p.s("state")), fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                            Text(p.s("text"), fontSize = 13.sp)
                            if (p.s("fix").isNotEmpty()) Text("Fix: ${p.s("fix")}", color = mut, fontSize = 12.sp)
                        }
                        n.a("issues").strs().forEach { Text(it, color = warn, fontSize = 13.sp) }
                    }
                    else -> Text("Tap a device for the path a command takes to it, or a line for what travels over it.", color = mut, fontSize = 13.sp)
                }
            }
        }
        if (d != null) item {
            Card(padding = 12) {
                Text("How commands reach each device", fontWeight = FontWeight.SemiBold)
                nodes.filter { it.a("paths").length() > 0 }.forEach { n ->
                    Column(Modifier.fillMaxWidth().clickable { sel = "node" to n.s("id") }.padding(vertical = 6.dp)) {
                        Text(n.s("name") + if (n.s("id") == holder) " · Cluster Master" else "", fontWeight = FontWeight.SemiBold, fontSize = 13.sp)
                        n.a("paths").objs().forEach { p -> Text((if (p.s("from") == "away") "Away: " else "Home: ") + p.a("hops").strs().joinToString(" → ") { nm(it) }, color = stc(p.s("state")), fontSize = 12.sp) }
                    }
                }
                HorizontalDivider(Modifier.padding(vertical = 6.dp))
                val v = d.optJSONObject("vpn") ?: JSONObject()
                Rows {
                    KV("Cluster address", d.s("entry").ifEmpty { "none" }, if (d.s("entry").isEmpty()) bad else Color.Unspecified)
                    KV("Cluster Master", d.s("holderName"))
                    KV("VPN", when {
                        v.b("off") -> "Turned off for the cluster"
                        v.b("running") -> "Running on ${d.s("holderName")}: hands out ${v.s("net")} (${v.i("clients", 0)} registered)"
                        v.b("known") -> "Not running" + if (v.s("err").isNotEmpty()) ": ${v.s("err")}" else ""
                        else -> "Unknown"
                    }, if (v.b("running")) good else if (v.b("off")) Color.Unspecified else warn)
                }
            }
        }
        val cf = d?.a("conflicts")?.objs() ?: emptyList()
        if (cf.isNotEmpty()) item {
            Card(padding = 12) {
                Text("Clashing configurations (${cf.size})", fontWeight = FontWeight.SemiBold)
                cf.forEach { c -> Text(c.s("text"), color = if (c.s("level") == "bad") bad else warn, fontSize = 13.sp); if (c.s("fix").isNotEmpty()) Text("Fix: ${c.s("fix")}", color = mut, fontSize = 12.sp) }
            }
        }
        // 0.7.6: what the lines, colours and "!" marks mean (the Android map had no legend)
        if (d != null) item {
            Card(padding = 12) {
                Text("Legend", fontWeight = FontWeight.SemiBold)
                @Composable fun lg(c: Color, dash: FloatArray?, w: Float, label: String) = Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(vertical = 2.dp)) {
                    Canvas(Modifier.size(34.dp, 12.dp)) { drawLine(c, Offset(0f, size.height / 2), Offset(size.width, size.height / 2), w * density, pathEffect = dash?.let { PathEffect.dashPathEffect(it) }) }
                    Spacer(Modifier.width(8.dp)); Text(label, fontSize = 12.sp) }
                lg(good, null, 4f, "Cluster address: the way in from outside")
                lg(good, null, 3f, "Relayed through the Cluster Master")
                lg(good, floatArrayOf(20f, 10f), 3f, "Direct: the device's own open port")
                lg(accent, floatArrayOf(4f, 10f), 2.5f, "Action Tunnel VPN")
                lg(good, null, 1.5f, "Home network")
                lg(good, null, 3f, "Green: working")
                lg(warn, null, 3f, "Amber: needs attention")
                lg(bad, null, 3f, "Red: not working")
                lg(line, floatArrayOf(10f, 10f), 3f, "Grey dashed: off / not connected")
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(vertical = 2.dp)) {
                    Box(Modifier.size(16.dp).background(bad, CircleShape), contentAlignment = Alignment.Center) { Text("!", color = Color.White, fontSize = 11.sp, fontWeight = FontWeight.ExtraBold) }
                    Spacer(Modifier.width(8.dp)); Text("A problem on that line. Tap the line to see what is wrong and how to fix it; all of them are listed below.", fontSize = 12.sp) }
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(vertical = 2.dp)) {
                    Box(Modifier.size(12.dp).background(warn, CircleShape)); Spacer(Modifier.width(12.dp)); Text("Amber dot on a device: it has a problem (tap it)", fontSize = 12.sp) }
            }
        }
        if (d != null) item {
            Card(padding = 12) {
                val seen = mutableSetOf<String>()
                val all = (nodes.flatMap { n -> n.a("issues").strs().map { n.s("name") to it } } +
                    links.filter { it.s("issue").isNotEmpty() }.map { l -> "${nm(l.s("from"))} → ${nm(l.s("to"))}" to (l.s("issue") + if (l.s("fix").isNotEmpty()) " Fix: ${l.s("fix")}" else "") })
                    .filter { seen.add(it.second.substringBefore(" Fix:")) }
                Text(if (all.isEmpty()) "No problems found." else "Problems (${all.size})", fontWeight = FontWeight.SemiBold, color = if (all.isEmpty()) good else text)
                all.forEach { (w, x) -> Text("$w: $x", fontSize = 12.sp) }
            }
        }
    }
}

/** A line from a to b that stops short of both circles, with an arrow head at b. */
private fun DrawScope.arrow(a: Offset, b: Offset, c: Color, w: Float, eff: PathEffect?, r: Float) {
    val dx = b.x - a.x; val dy = b.y - a.y; val len = hypot(dx, dy).coerceAtLeast(1f)
    val s = Offset(a.x + dx / len * r, a.y + dy / len * r); val e = Offset(b.x - dx / len * r, b.y - dy / len * r)
    drawLine(c, s, e, strokeWidth = w, pathEffect = eff)
    val ang = atan2(dy, dx); val hs = 10 * density
    val path = Path().apply {
        moveTo(e.x, e.y)
        lineTo(e.x - hs * cos(ang - 0.45f), e.y - hs * sin(ang - 0.45f))
        lineTo(e.x - hs * cos(ang + 0.45f), e.y - hs * sin(ang + 0.45f))
        close()
    }
    drawPath(path, c)
}

/** Where each node sits, in pixels: away on top, the site address, the Cluster Master in the middle
 *  (the primary on its left while it stands in, the secondary on its right), then home in rows of three. */
private fun mapPositions(nodes: List<JSONObject>, holder: String, primary: String, secondary: String, w: Float, px: Float): Map<String, Offset> {
    val out = mutableMapOf<String, Offset>()
    val row0 = setOf(holder, primary, secondary)
    fun row(l: List<JSONObject>, y: Float) = l.forEachIndexed { i, n -> out[n.s("id")] = Offset(w * (i + 1) / (l.size + 1), y) }
    row(nodes.filter { it.s("group") == "away" && it.s("id") !in row0 }, 52 * px)
    out["entry"] = Offset(w / 2, 150 * px)
    out[holder] = Offset(w / 2, 262 * px)
    val gap = (w * 0.3f).coerceAtMost(150 * px)
    if (primary.isNotEmpty()) out[primary] = Offset(w / 2 - gap, 262 * px)
    if (secondary.isNotEmpty()) out[secondary] = Offset(w / 2 + gap, 262 * px)
    nodes.filter { it.s("group") == "home" && it.s("id") !in row0 }.chunked(3).forEachIndexed { r, l -> row(l, (380 + r * 110) * px) }
    return out
}

private fun segDist(p: Offset, a: Offset, b: Offset): Float {
    val ab = b - a; val len = ab.getDistanceSquared()
    if (len == 0f) return (p - a).getDistance()
    val t = (((p.x - a.x) * ab.x + (p.y - a.y) * ab.y) / len).coerceIn(0f, 1f)
    return (p - Offset(a.x + ab.x * t, a.y + ab.y * t)).getDistance()
}
