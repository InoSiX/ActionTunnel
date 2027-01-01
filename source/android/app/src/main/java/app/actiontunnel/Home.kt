@file:OptIn(ExperimentalMaterial3Api::class, ExperimentalFoundationApi::class, ExperimentalLayoutApi::class)

package app.actiontunnel

import androidx.compose.ui.res.vectorResource
import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.basicMarquee
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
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
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.PhoneAndroid
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Bedtime
import androidx.compose.material.icons.outlined.Bolt
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material.icons.outlined.DesktopAccessDisabled
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.Lock
import androidx.compose.material.icons.automirrored.outlined.Logout
import androidx.compose.material.icons.outlined.MoreHoriz
import androidx.compose.material.icons.outlined.PowerSettingsNew
import androidx.compose.material.icons.outlined.RestartAlt
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Tune
import androidx.compose.material.icons.outlined.HealthAndSafety
import androidx.compose.material.icons.outlined.AcUnit
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.drawscope.rotate
import androidx.compose.animation.core.animateFloat
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import org.json.JSONArray
import org.json.JSONObject

data class Sample(val cpu: Double, val mem: Double, val net: Double, val temp: Double)

object Metrics {
    val cache = mutableStateMapOf<String, JSONObject>()
    /** recent samples per device, for the live graph tiles */
    val hist = mutableStateMapOf<String, List<Sample>>()
    fun sensors(m: JSONObject?, kind: String) = m?.a("sensors")?.objs()?.filter { it.s("kind") == kind } ?: emptyList()
    fun cpuTemp(m: JSONObject?): Double? {
        val t = sensors(m, "temp")
        val rx = Regex("package|tctl|tdie|cpu", RegexOption.IGNORE_CASE)
        return (t.find { rx.containsMatchIn(it.s("name")) && Regex("cpu|intel|amd|ryzen|core|soc", RegexOption.IGNORE_CASE).containsMatchIn(it.s("hw") + " " + it.s("name")) }
            ?: t.find { Regex("cpu|core|soc|k10temp|coretemp", RegexOption.IGNORE_CASE).containsMatchIn(it.s("hw") + " " + it.s("name")) })?.d("value")
    }
    fun fan(m: JSONObject?): Double? = sensors(m, "fan").let { f -> (f.firstOrNull { it.d("value") > 0 } ?: f.firstOrNull())?.d("value") }
    fun memPct(m: JSONObject?) = if (m == null || m.d("memTotal") == 0.0) 0.0 else 100 * m.d("memUsed") / m.d("memTotal")
    fun diskPct(m: JSONObject?) = m?.a("disks")?.objs()?.maxOfOrNull { if (it.d("total") > 0) 100 * (it.d("total") - it.d("free")) / it.d("total") else 0.0 }
    /** 0.7.4: each device's drives as last seen, kept on the phone so its tile still shows storage while it is off. */
    private val diskSaved = mutableMapOf<String, Long>()
    fun keepDisks(id: String, m: JSONObject) {
        val now = System.currentTimeMillis()
        if (now - (diskSaved[id] ?: 0) < 60_000) return
        diskSaved[id] = now
        val d = JSONArray(m.a("disks").objs().filter { it.d("total") > 0 }.map { jobj("name" to it.s("name"), "label" to it.s("label"), "total" to it.d("total"), "free" to it.d("free")) })
        if (d.length() > 0) Store.putStr("disks.$id", jobj("t" to now, "disks" to d).toString())
    }
    fun lastDisks(id: String): JSONObject? = Store.str("disks.$id").takeIf { it.isNotEmpty() }?.let { try { JSONObject(it) } catch (_: Exception) { null } }
    suspend fun fetch(ids: List<String>) = coroutineScope {
        ids.map { id ->
            async {
                try {
                    val m = AppState.api("GET", "/api/metrics", null, id)
                    cache[id] = m
                    keepDisks(id, m)
                    hist[id] = ((hist[id] ?: emptyList()) + Sample(m.d("cpu"), memPct(m), m.d("rx") + m.d("tx"), cpuTemp(m) ?: 0.0)).takeLast(60)
                } catch (_: Exception) {}
            }
        }.awaitAll()
    }
}

/** Temperature sensors sorted into the groups shown on Monitor. */
fun tempGroup(s: JSONObject): String {
    val t = (s.s("hw") + " " + s.s("name")).lowercase()
    return when {
        Regex("gpu|nvidia|radeon|geforce|arc ").containsMatchIn(t) -> "GPU"
        Regex("nvme|ssd|hdd|disk|drive|sata|wdc|samsung|crucial|seagate|toshiba|sd[a-z]\\b").containsMatchIn(t) -> "Disks"
        Regex("cpu|core|package|tctl|tdie|k10temp|coretemp|ryzen|intel|soc").containsMatchIn(t) -> "CPU"
        Regex("board|chipset|pch|vrm|system|motherboard|acpi|nct|it8").containsMatchIn(t) -> "Motherboard"
        else -> "Other"
    }
}

fun wakeLabel(w: String) = when (w) { "ready" -> "Wakes from sleep and off"; "sleep-only" -> "Wakes from sleep only"; "not-ready" -> "Wake-on-LAN off"; else -> "Wake untested" }

/** What a device supports, so the interface only offers what works there. */
fun isNas(n: JSONObject?) = n?.s("os") == "synology"
// 0.8.9: a device reporting a VNC server counts too (a Pi on 0.8.8 never said "remote")
fun canRemote(n: JSONObject?) = n != null && !isNas(n) && ("remote" in n.a("caps").strs() || n.s("os") == "windows" ||
    n.optJSONObject("vnc")?.let { it.optBoolean("on") || it.optString("server").isNotEmpty() } == true)
fun hasPower(n: JSONObject?) = n != null && "power" in n.a("caps").strs()

fun fanName(node: String, orig: String) = AppState.prefs.o("fanNames").o(node).s(orig).ifEmpty { orig }
fun tempName(node: String, orig: String) = AppState.prefs.o("tempNames").o(node).s(orig).ifEmpty { orig }

// ---------- Home: tiles the user chooses ----------

data class TileDef(val kind: String, val label: String, val span: Int = 1)

val TILE_KINDS = listOf(
    TileDef("cpu", "CPU"), TileDef("temp", "CPU temp"), TileDef("cpuGraph", "CPU graph"), TileDef("mem", "Memory"),
    TileDef("memGraph", "Memory graph"), TileDef("fan", "Fan"), TileDef("disk", "Fullest disk"), TileDef("net", "Network"),
    TileDef("netGraph", "Network graph"), TileDef("tempGraph", "Temp graph"), TileDef("power", "Power buttons", 2), TileDef("wake", "Wake / Sleep"),
    TileDef("remote", "Remote desktop"), TileDef("web", "Web interface"),
    TileDef("cpuRing", "CPU ring"), TileDef("memRing", "Memory ring"), TileDef("fanSpin", "Fan (spinning)"), TileDef("rings", "Performance rings", 2),
    // 0.7.7: the busiest apps, as on the web
    TileDef("topCpu", "Top CPU apps", 2), TileDef("topGpu", "Top GPU apps", 2), TileDef("topNet", "Top network apps", 2), TileDef("topDisk", "Top disk apps", 2),
)

/** The busiest apps (0.7.7): asked for only for the kinds shown, so a device does no extra work otherwise. */
val TOPK = mapOf("topCpu" to "cpu", "topGpu" to "gpu", "topNet" to "net", "topDisk" to "disk")
val NO_METRICS = setOf("power", "wake", "remote", "web") + TOPK.keys
object TopApps {
    val cache = androidx.compose.runtime.mutableStateMapOf<String, JSONObject>()
    suspend fun fetch(want: Map<String, List<String>>) = coroutineScope {
        want.map { (id, ks) -> async {
            cache[id] = try { AppState.api("GET", "/api/top?n=5&k=" + ks.joinToString(","), null, id) }
            catch (e: Exception) { jobj("cpuError" to (e.message ?: ""), "gpuError" to (e.message ?: ""), "netError" to (e.message ?: ""), "diskError" to (e.message ?: "")) }
        } }.awaitAll()
    }
}

@Composable
fun TopList(kind: String, r: JSONObject?) {
    if (r == null) { Text("Measuring…", color = muted(), fontSize = 12.sp); return }
    val l = r.a(kind).objs()
    if (l.isEmpty()) {
        Text(r.s(kind + "Error").ifEmpty { when (kind) { "gpu" -> "No app is using the GPU."; "net" -> "No app is sending or receiving."; "disk" -> "No app is reading or writing."; else -> "Idle." } }, color = muted(), fontSize = 12.sp)
        return
    }
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        l.take(5).forEach { a ->
            val p = a.d("pct").coerceIn(0.0, 100.0)
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(a.s("name") + if (a.i("count") > 1) " ×${a.i("count")}" else "", fontSize = 12.sp, maxLines = 1, overflow = androidx.compose.ui.text.style.TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                when (kind) {
                    "net" -> Text("↓${rate(a.d("rx"))} ↑${rate(a.d("tx"))}", color = muted(), fontSize = 11.sp, maxLines = 1)
                    "disk" -> Text(rate(a.d("rate")), color = muted(), fontSize = 11.sp, maxLines = 1)
                }
                Spacer(Modifier.width(8.dp))
                Text(if (p < 10) "%.1f%%".format(p) else "${p.toInt()}%", fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
            }
            Bar(p / 100)
        }
    }
}

fun tileKinds(n: JSONObject): List<TileDef> = TILE_KINDS.filter {
    when (it.kind) {
        "power" -> hasPower(n)
        "remote" -> canRemote(n)
        "web" -> n.s("webUi").isNotEmpty()
        "topCpu", "topGpu", "topNet", "topDisk" -> AppState.can("procs.view", n.s("id"))
        "fan", "fanSpin" -> n.s("os") == "windows" || Metrics.sensors(Metrics.cache[n.s("id")], "fan").isNotEmpty()
        else -> true
    }
}

val DEFAULT_TILES = listOf("cpu", "temp", "cpuGraph", "mem", "power", "wake", "web")

/** The enabled tile keys ("<device>:<kind>" or "wake:<id>"), saved with the account so every device shows the same. */
fun homeTiles(): List<String> {
    val saved = AppState.prefs.optJSONArray("homeTiles")?.strs()
    // a device the saved list does not know yet (added, or set up again with a new ID) gets the default tiles (0.6.6)
    if (saved != null) return saved + AppState.nodes().filter { n -> saved.none { it.startsWith(n.s("id") + ":") } }
        .flatMap { n -> tileKinds(n).filter { it.kind in DEFAULT_TILES }.map { "${n.s("id")}:${it.kind}" } }
    return AppState.nodes().flatMap { n -> tileKinds(n).filter { it.kind in DEFAULT_TILES }.map { "${n.s("id")}:${it.kind}" } } +
        AppState.site.a("wakeDevices").objs().map { "wake:${it.s("id")}" }
}

fun tileValue(k: String, m: JSONObject?): String {
    if (m == null) return "–"
    return when (k) {
        "cpu", "cpuGraph" -> pct(m.d("cpu")); "mem", "memGraph" -> pct(Metrics.memPct(m))
        "temp", "tempGraph" -> Metrics.cpuTemp(m)?.let { temp(it) } ?: "–"
        "fan" -> Metrics.fan(m)?.toInt()?.let { "$it rpm" } ?: "–"
        "disk" -> Metrics.diskPct(m)?.let { pct(it) } ?: "–"
        "net", "netGraph" -> rate(m.d("rx") + m.d("tx")); else -> "–"
    }
}

@Composable
fun HomeScreen() {
    var power by remember { mutableStateOf<JSONObject?>(null) }
    var layout by remember { mutableStateOf(false) }
    var detail by remember { mutableStateOf<Pair<String, String>?>(null) }
    var info by remember { mutableStateOf<JSONObject?>(null) }
    // 0.7.7: only what the tiles on screen show is asked for
    Every(5000, AppState.site.s("siteId")) {
        val en = homeTiles(); val on = AppState.nodes().filter { it.b("online") }
        fun kinds(n: JSONObject) = en.filter { it.startsWith(n.s("id") + ":") }.map { it.substringAfter(":") }
        coroutineScope {
            launch { Metrics.fetch(on.filter { n -> AppState.can("metrics.view", n.s("id")) && kinds(n).any { it !in NO_METRICS } }.map { it.s("id") }) }
            launch { TopApps.fetch(on.associate { n -> n.s("id") to kinds(n).mapNotNull { TOPK[it] }.distinct() }.filterValues { it.isNotEmpty() }) }
        }
    }
    Every(if (Live.on) 60_000 else 3000, AppState.site.s("siteId") to Live.on) { PowerPrompts.fetch() }
    val nodes = AppState.nodes().ifEmpty {
        // offline: show what this phone remembers, so it can still wake devices
        Store.site()?.nodes?.map { jobj("id" to it.id, "name" to it.name, "kind" to it.kind, "online" to false, "wake" to "unknown") } ?: emptyList()
    }
    val enabled = homeTiles()
    val cols = if (LocalConfiguration.current.screenWidthDp >= 600) 4 else 2
    LazyVerticalGrid(GridCells.Fixed(cols), Modifier.fillMaxSize(), contentPadding = PaddingValues(12.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (nodes.isEmpty()) item(span = { GridItemSpan(maxLineSpan) }) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Spacer(Modifier.weight(1f))
                IconButton({ layout = true }, Modifier.size(32.dp)) { Icon(Icons.Outlined.Tune, "Edit layout", Modifier.size(20.dp), tint = muted()) }
            }
        }
        nodes.forEach { n ->
            val w = unseenWoke(n)
            if (w != null) item(key = "wk" + n.s("id"), span = { GridItemSpan(maxLineSpan) }) { WokeCard(n, w) }
        }
        nodes.forEachIndexed { idx, n ->
            val id = n.s("id")
            val mine = enabled.filter { it.startsWith("$id:") }.map { it.substringAfter(":") }
                .filter { k -> tileKinds(n).any { it.kind == k } || AppState.nodes().isEmpty() }
                .filter { k -> n.b("online") || k == "wake" }
            item(key = "h$id", span = { GridItemSpan(maxLineSpan) }) { DeviceHeader(n, onLayout = if (idx == 0) ({ layout = true }) else null) { info = n } }
            if (n.b("online")) Metrics.cache[id]?.a("warnings")?.objs()?.forEach { x ->
                item(key = "lim$id:${x.s("id")}", span = { GridItemSpan(maxLineSpan) }) { LimitBanner(n.s("name"), x) }
            }
            if (!n.b("online")) Metrics.lastDisks(id)?.let { ld ->
                item(key = "sd$id", span = { GridItemSpan(maxLineSpan) }) { OfflineDisks(ld) }
            }
            mine.forEach { k ->
                val def = TILE_KINDS.find { it.kind == k } ?: return@forEach
                item(key = "$id:$k", span = { GridItemSpan(if (def.span > 1) maxLineSpan else 1) }) {
                    HomeTile(n, def, onOpen = { detail = id to k }, onPower = { power = n })
                }
            }
        }
        // phones of the site (0.6.3): last heard from, app version, this phone marked
        val phones = AppState.site.a("devices").objs().filter { it.s("kind") == "android" && it.s("staleOf").isEmpty() } // 0.8.3: old copies hidden
        if (phones.isNotEmpty()) {
            item(span = { GridItemSpan(maxLineSpan) }) { SmallTitle("Phones") }
            phones.forEach { d ->
                item(key = "p" + d.s("id")) {
                    val me = d.s("id") == AppState.me.s("device")
                    TileBox {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Icon(Icons.Outlined.PhoneAndroid, null, Modifier.size(16.dp), tint = if (me || d.b("online")) MaterialTheme.colorScheme.primary else muted())
                            Spacer(Modifier.width(4.dp)); TileLabel(d.s("name").substringBefore(" ("))
                        }
                        Text(if (me) "This phone" else if (d.b("online")) "Active now" else if (d.l("lastSeen") > 0) "Seen ${ago(d.l("lastSeen"))}" else "Not seen lately",
                            fontWeight = FontWeight.SemiBold, fontSize = 13.sp)
                        // battery and storage in use, from the phone's last report (0.6.8)
                        val pm = (if (me) PhoneStats.last else null) ?: d.optJSONObject("metrics")
                        val pst = pm?.optJSONObject("storage"); val pb = pm?.optJSONObject("battery")
                        val parts = listOfNotNull(pb?.takeIf { it.i("percent", -1) >= 0 }?.let { "${it.i("percent")}%" + if (it.b("charging")) " ⚡" else "" },
                            pst?.takeIf { it.d("total") > 0 }?.let { "storage ${Math.round(100 * (it.d("total") - it.d("free")) / it.d("total"))}% used" })
                        if (parts.isNotEmpty()) Text(parts.joinToString(" · "), fontSize = 11.sp, maxLines = 1)
                        Text("${d.s("owner")}${if (d.s("appVersion").isNotEmpty()) " · app ${d.s("appVersion")}" else ""}", color = muted(), fontSize = 11.sp, maxLines = 1)
                    }
                }
            }
        }
        val wake = AppState.site.a("wakeDevices").objs().filter { "wake:${it.s("id")}" in enabled }
        if (wake.isNotEmpty()) {
            item(span = { GridItemSpan(maxLineSpan) }) { SmallTitle("Other devices") }
            wake.forEach { d ->
                item(key = "w" + d.s("id")) {
                    TileBox(onClick = { wakeNow(d.s("id"), d.s("name")) }) {
                        TileLabel(d.s("name"))
                        Row(verticalAlignment = Alignment.CenterVertically) { Icon(Icons.Outlined.Bolt, null, Modifier.size(18.dp), tint = MaterialTheme.colorScheme.primary); Spacer(Modifier.width(4.dp)); Text("Wake", fontWeight = FontWeight.SemiBold) }
                    }
                }
            }
        }
    }
    power?.let { n -> PowerDialog(n) { power = null } }
    // the dialog follows the live record: a new version, waking or sleeping shows while it is open (0.6.3)
    info?.let { first -> val n = AppState.nodeObj(first.s("id")) ?: first
        Every(5000, first.s("id")) { AppState.refresh() }
        AppDialog(onDismissRequest = { info = null }, confirmButton = { TextButton({ info = null }) { Text("Close") } }, title = { Text(n.s("name")) }, text = { DeviceInfo(n) }) }
    detail?.let { (id, k) -> TileDetail(id, k) { detail = null } }
    if (layout) HomeLayoutDialog(nodes) { layout = false }
}

/** Storage as last seen, for a device that is off or asleep (0.7.4). */
@Composable
fun OfflineDisks(ld: JSONObject) = TileBox {
    TileLabel("Storage · last seen ${ago(ld.l("t") / 1000)}")
    ld.a("disks").objs().take(6).forEach { d ->
        val used = d.d("total") - d.d("free")
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(d.s("label").ifEmpty { d.s("name") }, Modifier.weight(1f), fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text("${bytes(used)} of ${bytes(d.d("total"))}", fontSize = 12.sp, color = muted())
        }
        Bar(used / d.d("total"))
    }
}

@Composable
fun SmallTitle(t: String) = Text(t.uppercase(), fontSize = 10.sp, letterSpacing = 0.8.sp, color = muted(), fontWeight = FontWeight.SemiBold, modifier = Modifier.padding(top = 6.dp, start = 2.dp))

@Composable
fun TileLabel(t: String) = Text(t, fontSize = 11.sp, color = muted(), maxLines = 1, overflow = TextOverflow.Ellipsis)

@Composable
fun TileBox(modifier: Modifier = Modifier, onClick: (() -> Unit)? = null, content: @Composable () -> Unit) {
    Column(modifier.fillMaxWidth().heightIn(min = 75.dp).clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surface)
        .border(1.dp, MaterialTheme.colorScheme.outline, RoundedCornerShape(12.dp))
        .then(if (onClick != null) Modifier.clickable(onClick = onClick) else Modifier).padding(horizontal = 10.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(2.dp)) { content() }
}

@Composable
fun DeviceHeader(n: JSONObject, onLayout: (() -> Unit)? = null, onInfo: () -> Unit) {
    val online = n.b("online")
    var check by remember { mutableStateOf(false) }
    if (check) WhyNotDialog(n) { check = false }
    Column {
    Row(Modifier.fillMaxWidth().padding(top = 6.dp), verticalAlignment = Alignment.CenterVertically) {
        // the device's icon and name are one button: tap for "about this device" (0.6.2, replaces the (i))
        Row(Modifier.weight(1f, fill = false).clip(RoundedCornerShape(10.dp)).clickable(onClickLabel = "About this device", onClick = onInfo)
            .padding(horizontal = 4.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            Icon(devIcon(n.s("os"), n.s("kind")), null, Modifier.size(20.dp), tint = if (online) MaterialTheme.colorScheme.primary else muted())
            Spacer(Modifier.width(8.dp))
            Text(n.s("name"), Modifier.weight(1f, fill = false).basicMarquee(), maxLines = 1, fontWeight = FontWeight.SemiBold, fontSize = 16.sp)
            Icon(Icons.Outlined.ExpandMore, null, Modifier.size(16.dp), tint = muted())
        }
        Spacer(Modifier.width(4.dp))
        if (n.b("relay")) Icon(Icons.Outlined.Hub, "Cluster Master", Modifier.size(15.dp), tint = muted())
        Spacer(Modifier.width(6.dp))
        var why by remember { mutableStateOf(false) }
        if (notAnswering(n)) IconButton({ why = true }, Modifier.size(28.dp)) { WarnIcon() } else Dot(online)
        // a wake-up the relay holder is following (0.6.2), whoever sent it
        when (n.optJSONObject("waking")?.s("state")) {
            "waking" -> { Spacer(Modifier.width(6.dp)); WakingPill(n) }
            "failed" -> { Spacer(Modifier.width(6.dp)); Pill("Didn't wake", crit()) }
            else -> if (!online) { Spacer(Modifier.width(6.dp)); Pill(if (notAnswering(n)) "Not answering" else offLabel(n), if (notAnswering(n)) crit() else offColor(n)) }
        }
        PromptPill(n.s("id"))
        if (why) NotAnsweringDialog(n) { why = false }
        Spacer(Modifier.weight(1f))
        if (online && n.s("webUi").isNotEmpty()) IconButton({ openWebUI(n) }, Modifier.size(32.dp)) { Icon(ImageVector.vectorResource(R.drawable.ic_pop_out), "Open web interface", Modifier.size(18.dp), tint = muted()) }
        if (n.b("relay") && AppState.can("devices.config", n.s("id"))) IconButton({ openDeviceSettings(n.s("id")) }, Modifier.size(32.dp)) { Icon(Icons.Outlined.Settings, "Cluster Master settings", Modifier.size(18.dp), tint = muted()) }
        if (onLayout != null) IconButton(onLayout, Modifier.size(32.dp)) { Icon(Icons.Outlined.Tune, "Edit layout", Modifier.size(20.dp), tint = muted()) }
    }
    if (!online) TextButton({ check = true }, contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 4.dp)) { Text("Why can't I reach it?", fontSize = 13.sp) }
    }
}

fun openUrl(u: String) {
    try { AppState.ctx.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(u)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) } catch (_: Exception) { AppState.toast("No browser to open $u") }
}

/** A system limit holding Action Tunnel back on a device (limits.go), with how to lift it. */
@Composable
private fun LimitBanner(name: String, x: JSONObject) {
    var open by remember { mutableStateOf(false) }
    val clip = androidx.compose.ui.platform.LocalClipboardManager.current
    val cmd = x.s("command")
    Banner("$name: ${x.s("title")}", warnC()) { TextButton({ open = true }) { Text("How to fix") } }
    if (open) androidx.compose.material3.AlertDialog(
        onDismissRequest = { open = false },
        title = { Text(x.s("title")) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(x.s("text"), fontSize = 14.sp)
                Text(x.s("fix"), fontSize = 14.sp)
                if (cmd.isNotEmpty()) androidx.compose.foundation.text.selection.SelectionContainer { Text(cmd, fontSize = 13.sp, fontFamily = androidx.compose.ui.text.font.FontFamily.Monospace) }
            }
        },
        confirmButton = { if (cmd.isNotEmpty()) TextButton({ clip.setText(androidx.compose.ui.text.AnnotatedString(cmd)) }) { Text("Copy command") } },
        dismissButton = { TextButton({ open = false }) { Text("Close") } },
    )
}

@Composable
fun DeviceInfo(n: JSONObject) {
    val m = Metrics.cache[n.s("id")]
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        if (n.s("desc").isNotEmpty()) Text(n.s("desc"), fontSize = 14.sp)
        Rows {
            KV("Status", if (n.b("online")) "Online" else if (n.b("refused")) offLabel(n) else "Asleep · seen ${ago(n.l("lastSeen"))}")
            n.a("nets").objs().firstOrNull()?.let { KV("Address", it.s("ip")) }
            if (m != null) KV("Up for", dur(m.l("uptime")))
            KV("System", n.s("os"))
        }
        if (!n.b("online")) {
            var check by remember { mutableStateOf(false) }
            TextButton({ check = true }) { Text("Why can't I reach it?") }
            if (check) WhyNotDialog(n) { check = false }
        }
        var upd by remember { mutableStateOf(false) }
        KV("Action Tunnel", n.s("version")) {
            TextButton({ upd = true }, contentPadding = androidx.compose.foundation.layout.PaddingValues(start = 12.dp, end = 0.dp)) { Text("Update…") }
        }
        if (upd) UpdateDeviceDialog(n) { upd = false }
        var history by remember { mutableStateOf(false) }
        if (canSeePower(n.s("id"))) TextButton({ history = true }, contentPadding = PaddingValues(0.dp)) { Text("Power history") }
        if (history) PowerHistoryDialog(n) { history = false }
        Rows {
            KV("Wake-on-LAN", if (n.b("noWake")) "Turned off on this device" else wakeLabel(n.s("wake")))
            if (n.s("staleOf").isNotEmpty()) Text("This looks like an old entry of ${AppState.nodeName(n.s("staleOf"))}, left when it was set up again. Remove it in More › Admin › Devices.", color = warnC(), fontSize = 13.sp)
            if (n.b("relay")) KV("Role", "Cluster Master (reaches the others for you)") else if (n.s("kind") == "agent") KV("Role", "Always-on agent")
        }
        Row {
            if (n.s("webUi").isNotEmpty()) TextButton({ openWebUI(n) }) { Icon(ImageVector.vectorResource(R.drawable.ic_pop_out), null, Modifier.size(16.dp)); Spacer(Modifier.width(6.dp)); Text("Web interface") }
            if (AppState.can("devices.config", n.s("id"))) TextButton({ openDeviceSettings(n.s("id")) }) { Icon(Icons.Outlined.Settings, null, Modifier.size(16.dp)); Spacer(Modifier.width(6.dp)); Text("Settings") }
        }
    }
}

fun wakeNow(id: String, name: String) = AppState.scope.launchSafe {
    val by = AppState.wake(id)
    val avg = AppState.lastWake.i("avg")
    AppState.toast("Waking $name (sent by $by). ${AppState.lastWake.s("typical").ifEmpty { "This takes up to a minute…" }}")
    // background time does not count, and coming back the app looks again before saying it failed
    val lim = maxOf(90, avg * 2 + 30)
    val t0 = System.currentTimeMillis()
    val up = AppState.waitFor(lim * 1000L) { AppState.refresh(); AppState.nodeObj(id)?.b("online") == true }
    if (up) AppState.toast("$name is online after ${(System.currentTimeMillis() - t0) / 1000} s")
    else if (AppState.nodeObj(id) != null) AppState.toast("$name didn't wake up within $lim seconds. Check that Wake-on-LAN is on for it.")
}

@Composable
fun HomeTile(n: JSONObject, def: TileDef, onOpen: () -> Unit, onPower: () -> Unit) {
    val id = n.s("id"); val m = Metrics.cache[id]; val online = n.b("online")
    when (def.kind) {
        "wake" -> if (n.b("refused")) TileBox {
            TileLabel("Old copy")
            Text(offLabel(n), fontWeight = FontWeight.SemiBold, color = crit(), fontSize = 14.sp)
        } else if (!online && n.b("noWake")) TileBox {
            TileLabel("Asleep · ${ago(n.l("lastSeen"))}")
            Text("Wake-on-LAN off", fontWeight = FontWeight.SemiBold, color = muted(), fontSize = 14.sp)
        } else if (!online && AppState.me.length() > 0 && !AppState.can("power.wake", id)) TileBox {
            TileLabel("Asleep · ${ago(n.l("lastSeen"))}")
            Text("Your account can't wake devices", fontWeight = FontWeight.SemiBold, color = muted(), fontSize = 14.sp)
        } else {
            // awake: the same tile puts it to sleep, where the device can and the account may
            val sleepAct = if (online && hasPower(n)) powerActs(n, all = true).find { it.id == "sleep" } else null
            var ask by remember { mutableStateOf(false) }
            TileBox(onClick = if (!online) ({ wakeNow(id, n.s("name")) }) else if (sleepAct != null) ({ ask = true }) else null) {
                TileLabel(if (online) "Awake" else "Asleep · ${ago(n.l("lastSeen"))}")
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Icon(if (sleepAct != null) Icons.Outlined.Bedtime else Icons.Outlined.Bolt, null, Modifier.size(18.dp),
                        tint = if (online && sleepAct == null) good() else MaterialTheme.colorScheme.primary)
                    Spacer(Modifier.width(4.dp))
                    Text(if (!online) "Wake" else if (sleepAct != null) "Sleep" else "Online", fontWeight = FontWeight.SemiBold)
                }
            }
            if (ask && sleepAct != null) ConfirmDialog("Sleep ${n.s("name")}?", "${n.s("name")} goes to sleep." +
                (if (n.b("relay")) " It holds the relay right now, so phones away from home lose their connection until another device takes over." else ""),
                "Sleep", onDismiss = { ask = false }) { ask = false; AppState.scope.launchSafe { sendPower(n, sleepAct) } }
        }
        "power" -> TileBox {
            Row(verticalAlignment = Alignment.CenterVertically) {
                TileLabel("Power · hold 3 s"); Spacer(Modifier.weight(1f))
                IconButton(onPower, Modifier.size(28.dp)) { Icon(Icons.Outlined.MoreHoriz, "More power options", Modifier.size(18.dp), tint = muted()) }
            }
            PowerButtons(n)
        }
        "remote" -> TileBox(onClick = { remote(n, 3389) }) {
            TileLabel("Remote desktop")
            // each word stays whole: with large text the last one goes to the next line
            androidx.compose.foundation.layout.FlowRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                if (n.s("os") == "windows" || n.b("rtc")) Text("WebRTC", Modifier.clickable { openRtc(n.s("id")) }, fontWeight = FontWeight.SemiBold, color = MaterialTheme.colorScheme.primary)
                if (n.s("os") == "windows") Text("RDP", Modifier.combinedClickable(onLongClick = { RemoteDesktop.ask = n }, onClick = { remote(n, 3389) }), fontWeight = FontWeight.SemiBold, color = MaterialTheme.colorScheme.primary)
                Text("VNC", Modifier.clickable { remote(n, 5900) }, maxLines = 1, fontWeight = FontWeight.SemiBold, color = MaterialTheme.colorScheme.primary)
            }
        }
        "web" -> TileBox(onClick = { openWebUI(n) }) {
            TileLabel(if (isNas(n)) "DSM" else "Web interface")
            Row(verticalAlignment = Alignment.CenterVertically) { Icon(ImageVector.vectorResource(R.drawable.ic_pop_out), null, Modifier.size(16.dp), tint = MaterialTheme.colorScheme.primary); Spacer(Modifier.width(6.dp)); Text("Open", fontWeight = FontWeight.SemiBold) }
        }
        "cpuGraph", "memGraph", "netGraph", "tempGraph" -> TileBox(onClick = onOpen) {
            Row(verticalAlignment = Alignment.CenterVertically) { TileLabel(def.label.removeSuffix(" graph")); Spacer(Modifier.weight(1f)); NumUnit(tileValue(def.kind, m), 13.sp, FontWeight.SemiBold) }
            val h = Metrics.hist[id] ?: emptyList()
            val vals = when (def.kind) { "cpuGraph" -> m?.a("cpuHist")?.nums()?.takeIf { it.size > 1 } ?: h.map { it.cpu }; "memGraph" -> h.map { it.mem }; "tempGraph" -> h.map { it.temp }; else -> h.map { it.net } }
            Spark(vals, if (def.kind == "netGraph") (vals.maxOrNull() ?: 1.0).coerceAtLeast(1.0) else 100.0, 34)
        }
        "topCpu", "topGpu", "topNet", "topDisk" -> TileBox {
            TileLabel(def.label)
            TopList(TOPK[def.kind] ?: "cpu", TopApps.cache[id])
        }
        // 0.7.1: the modern tiles, as on the web
        "cpuRing" -> TileBox(onClick = onOpen) { Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) { Ring(m?.d("cpu") ?: 0.0, tileValue("cpu", m), "CPU", "cpu") } }
        "memRing" -> TileBox(onClick = onOpen) { Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) { Ring(Metrics.memPct(m), tileValue("mem", m), "RAM", "mem") } }
        "rings" -> TileBox(onClick = onOpen) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceEvenly) {
                Ring(m?.d("cpu") ?: 0.0, tileValue("cpu", m), "CPU", "cpu", 76.dp)
                Ring(Metrics.memPct(m), tileValue("mem", m), "RAM", "mem", 76.dp)
                Ring(Metrics.cpuTemp(m) ?: 0.0, tileValue("temp", m), "Temp", "temp", 76.dp)
            }
        }
        "fanSpin" -> TileBox(onClick = onOpen) {
            TileLabel("Fan")
            val rpm = Metrics.fan(m) ?: 0.0
            val turn = androidx.compose.animation.core.rememberInfiniteTransition(label = "fan")
            val ms = if (rpm > 0) (1800.0 / rpm * 1000).coerceIn(250.0, 3000.0).toInt() else 0
            val angle by turn.animateFloat(0f, if (ms > 0) 360f else 0f, androidx.compose.animation.core.infiniteRepeatable(androidx.compose.animation.core.tween(maxOf(ms, 250), easing = androidx.compose.animation.core.LinearEasing)), label = "a")
            Row(verticalAlignment = Alignment.CenterVertically) {
                FanGlyph(Modifier.size(26.dp).graphicsLayer { rotationZ = angle }, Color(0xFF22D3EE))
                Spacer(Modifier.width(8.dp)); NumUnit(if (rpm > 0) "${rpm.toInt()} rpm" else "–", 18.sp, FontWeight.SemiBold)
            }
        }
        else -> TileBox(onClick = onOpen) {
            TileLabel(def.label)
            val v = tileValue(def.kind, m)
            val warn = when (def.kind) { "temp" -> (Metrics.cpuTemp(m) ?: 0.0) > 85; "disk" -> (Metrics.diskPct(m) ?: 0.0) > 90; "cpu" -> (m?.d("cpu") ?: 0.0) > 90; else -> false }
            NumUnit(v, 20.sp, FontWeight.SemiBold, if (warn) crit() else Color.Unspecified)
        }
    }
}

/** 0.7.8: a PC's screen over WebRTC inside the app (More › the screen page). */
fun openRtc(id: String, monitor: Int = 0) = AppState.go("more", "rtc/$id/$monitor")

/** RDP asks once per PC for the Windows user name Windows App should start with (0.8.3); long-press RDP to change it. */
fun remote(n: JSONObject, port: Int) {
    if (port == 5900) RemoteDesktop.vncProblem(n)?.let { RemoteDesktop.vncWarn = n to it; return }
    if (port == 3389 && RemoteDesktop.user(n.s("id")) == null) RemoteDesktop.ask = n else connectRemote(n, port)
}

/** 0.8.8: explains why VNC to a device will fail before AVNC says only "authentication error". */
@Composable
fun VncWarnDialog() {
    val (n, why) = RemoteDesktop.vncWarn ?: return
    AppDialog(onDismissRequest = { RemoteDesktop.vncWarn = null }, title = { Text("VNC: ${n.s("name")}") }, text = {
        Text(why, fontSize = 14.sp)
    }, confirmButton = { TextButton({ RemoteDesktop.vncWarn = null }) { Text("Close") } },
        dismissButton = { TextButton({ RemoteDesktop.vncWarn = null; connectRemote(n, 5900) }) { Text("Try anyway") } })
}

private fun connectRemote(n: JSONObject, port: Int) = AppState.scope.launchSafe {
    val c = AppState.conn ?: throw ApiError(0, "Not connected")
    val lp = RemoteDesktop.start(c, n.s("id"), port)
    if (port == 3389) RemoteDesktop.pass(n.s("id"))?.let { RemoteDesktop.copyPass(it); AppState.toast("Password copied: long-press the password box in Windows App and tap Paste") }
    if (!RemoteDesktop.launch(lp, port, n.s("name"), if (port == 3389) RemoteDesktop.user(n.s("id")).orEmpty() else ""))
        AppState.toast(if (port == 3389) "Install Microsoft Remote Desktop (Windows App), then connect to 127.0.0.1:$lp" else "Install a VNC viewer, then connect to 127.0.0.1:$lp")
}

data class PowerAct(val id: String, val label: String, val perm: String, val icon: ImageVector, val confirm: Boolean)

val POWER_ACTS = listOf(
    PowerAct("sleep", "Sleep", "power.sleep", Icons.Outlined.Bedtime, false), PowerAct("hibernate", "Hibernate", "power.sleep", Icons.Outlined.AcUnit, false),
    PowerAct("restart", "Restart", "power.restart", Icons.Outlined.RestartAlt, true), PowerAct("shutdown", "Shut down", "power.restart", Icons.Outlined.PowerSettingsNew, true),
    PowerAct("lock", "Lock", "power.lock", Icons.Outlined.Lock, false), PowerAct("signout", "Sign out the desktop user", "power.lock", Icons.AutoMirrored.Outlined.Logout, true),
    PowerAct("displayoff", "Display off", "power.lock", Icons.Outlined.DesktopAccessDisabled, false),
)

/** Power commands this account may send to the device, minus the ones hidden from its tile. */
fun powerActs(n: JSONObject, all: Boolean = false) = POWER_ACTS.filter { AppState.can(it.perm, n.s("id")) && (n.s("os") == "windows" || it.id !in listOf("hibernate", "signout", "displayoff", "lock")) && ("dsmpower" !in n.a("caps").strs() || it.id in listOf("restart", "shutdown")) }
    .filter { all || !powerHidden(n.s("id"), it.id) }

/** Expanded view of a tile. */
@Composable
fun TileDetail(id: String, kind: String, onDismiss: () -> Unit) {
    val m = Metrics.cache[id]
    val title = (TILE_KINDS.find { it.kind == kind }?.label ?: kind).removeSuffix(" graph") + " · " + AppState.nodeName(id)
    AppDialog(onDismissRequest = onDismiss, confirmButton = { TextButton(onDismiss) { Text("Close") } }, title = { Text(title, fontSize = 18.sp) }, text = {
        Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            if (m == null) { Text("No data yet", color = muted()); return@Column }
            val h = Metrics.hist[id] ?: emptyList()
            when (kind) {
                "cpu", "cpuGraph" -> {
                    Text(pct(m.d("cpu")), fontSize = 26.sp, fontWeight = FontWeight.SemiBold)
                    Spark(m.a("cpuHist").nums().ifEmpty { h.map { it.cpu } }, 100.0, 80)
                    Text("${m.s("cpuName")} · ${m.i("threads")} threads", color = muted(), fontSize = 12.sp)
                    m.a("cores").nums().chunked(8).forEach { row -> Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) { row.forEach { c -> Column(Modifier.weight(1f)) { Bar(c / 100) } } } }
                }
                "mem", "memGraph" -> {
                    Text("${bytes(m.d("memUsed"))} of ${bytes(m.d("memTotal"))}", fontSize = 20.sp, fontWeight = FontWeight.SemiBold)
                    Bar(Metrics.memPct(m) / 100); Spark(h.map { it.mem }, 100.0, 70)
                    KV("Available", bytes(m.o("mem").d("available")))
                }
                "temp", "tempGraph" -> {
                    Spark(h.map { it.temp }, 100.0, 70)
                    Metrics.sensors(m, "temp").filter { it.d("value") in 1.0..149.0 }.groupBy { tempGroup(it) }.forEach { (g, l) ->
                        SmallTitle(g); Rows { l.forEach { s -> KV(s.s("name"), temp(s.d("value")), tempColor(s.d("value"))) } }
                    }
                }
                "fan" -> Rows { Metrics.sensors(m, "fan").forEach { KV(fanName(id, it.s("name")), "${it.d("value").toInt()} rpm") } }
                "disk" -> Rows { m.a("disks").objs().forEach { d -> Column {
                    KV("${d.s("name")} ${d.s("label")}", "${bytes(d.d("total") - d.d("free"))} of ${bytes(d.d("total"))}")
                    Bar(if (d.d("total") > 0) (d.d("total") - d.d("free")) / d.d("total") else 0.0)
                } } }
                "net", "netGraph" -> {
                    Text("↓ ${rate(m.d("rx"))}  ↑ ${rate(m.d("tx"))}", fontWeight = FontWeight.SemiBold)
                    Spark(h.map { it.net }, (h.maxOfOrNull { it.net } ?: 1.0).coerceAtLeast(1.0), 70)
                    Rows {
                        m.a("adapters").objs().filter { it.b("up") }.forEach { a -> KV(a.s("name"), "↓ ${rate(a.d("rx"))} ↑ ${rate(a.d("tx"))}") }
                    }
                }
            }
        }
    })
}

@Composable
fun tempColor(v: Double) = if (v > 85) crit() else if (v > 70) warnC() else Color.Unspecified

/** Every tile for every device, each with a checkbox. Saved with the account. */
@Composable
fun HomeLayoutDialog(nodes: List<JSONObject>, onDismiss: () -> Unit) {
    val on = remember { mutableStateListOf<String>().apply { addAll(homeTiles()) } }
    fun toggle(k: String) { if (k in on) on.remove(k) else on.add(k) }
    AppDialog(onDismissRequest = onDismiss, title = { Text("Home layout") }, text = {
        LazyColumn(Modifier.heightIn(max = 480.dp)) {
            nodes.forEach { n ->
                item { SmallTitle(n.s("name")) }
                tileKinds(n).forEach { t ->
                    val k = "${n.s("id")}:${t.kind}"
                    item { CheckRow(t.label, k in on) { toggle(k) } }
                }
            }
            val wake = AppState.site.a("wakeDevices").objs()
            if (wake.isNotEmpty()) item { SmallTitle("Other devices") }
            wake.forEach { d -> val k = "wake:${d.s("id")}"; item { CheckRow("Wake ${d.s("name")}", k in on) { toggle(k) } } }
        }
    }, confirmButton = {
        TextButton({ AppState.prefs = JSONObject(AppState.prefs.put("homeTiles", JSONArray(on.toList())).toString()); AppState.savePrefs(); onDismiss() }) { Text("Save") }
    }, dismissButton = { TextButton(onDismiss) { Text("Cancel") } })
}

@Composable
fun CheckRow(label: String, checked: Boolean, onToggle: () -> Unit) {
    Row(Modifier.fillMaxWidth().clickable(onClick = onToggle).padding(vertical = 0.dp), verticalAlignment = Alignment.CenterVertically) {
        Checkbox(checked, { onToggle() }); Text(label, fontSize = 14.sp)
    }
}

// ---------- Monitor ----------

val MON_SECTIONS = listOf("phone" to "This phone", "cpu" to "CPU", "mem" to "Memory", "temps" to "Temperatures", "fans" to "Fans", "gpu" to "GPU", "disks" to "Disks", "net" to "Network", "sys" to "System", "history" to "History")

fun collapsed(k: String) = AppState.prefs.o("collapsed").b(k)
fun setCollapsed(k: String, v: Boolean) {
    val c = AppState.prefs.optJSONObject("collapsed") ?: JSONObject()
    c.put(k, v); AppState.prefs = JSONObject(AppState.prefs.put("collapsed", c).toString()); AppState.savePrefs()
}

/** A section with a small header that folds it away; remembered with the account. */
@Composable
fun Fold(key: String, title: String, right: String = "", sub: Boolean = false, closed: Boolean = false, content: @Composable () -> Unit) {
    // [closed]: starts rolled up, and the stored flag then means it was opened
    val c = collapsed(key) != closed
    Column(Modifier.fillMaxWidth()) {
        Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable { setCollapsed(key, !collapsed(key)) }.padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            if (sub) Text(title, fontSize = 12.sp, color = muted(), fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
            else Text(title, style = MaterialTheme.typography.titleSmall, modifier = Modifier.weight(1f))
            if (right.isNotEmpty()) Text(right, fontSize = if (sub) 12.sp else 14.sp, fontWeight = FontWeight.SemiBold)
            Icon(if (c) Icons.Outlined.ExpandMore else Icons.Outlined.ExpandLess, if (c) "Expand" else "Collapse", Modifier.size(18.dp), tint = muted())
        }
        if (!c) Column(verticalArrangement = Arrangement.spacedBy(6.dp)) { content() }
    }
}

@Composable
fun MonitorScreen() {
    var m by remember { mutableStateOf<JSONObject?>(null) }
    var hist by remember { mutableStateOf<List<JSONObject>>(emptyList()) }
    var hours by remember { mutableStateOf(24) }
    var layout by remember { mutableStateOf(false) }
    var check by remember { mutableStateOf(false) }
    var err by remember { mutableStateOf("") }
    // 0.7.4: the phone is an entry of its own, like the other devices, and is picked first
    var self by remember { mutableStateOf(true) }
    val refresh = Store.long("refresh", 2).coerceAtLeast(1)
    Every(refresh * 1000, AppState.node to self) { if (self) return@Every; try { m = AppState.nodeApi("GET", "/api/metrics"); err = "" } catch (e: Exception) { err = e.message ?: "" } }
    Every(60_000, Triple(AppState.node, hours, self)) { if (!self && AppState.can("metrics.history")) hist = AppState.nodeApi("GET", "/api/history?hours=$hours").a("points").objs() }
    val sec = { k: String -> !AppState.hidden("mon.$k") }
    val node = AppState.node
    var pawn by remember { mutableStateOf<JSONObject?>(null) }
    pawn?.let { PawnDialog(it) { pawn = null } }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        item {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Row(Modifier.weight(1f).horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    FilterChip(selected = self, onClick = { self = true }, label = { Text("This phone") }, leadingIcon = { Icon(Icons.Outlined.PhoneAndroid, null, Modifier.size(16.dp)) })
                    AppState.nodes().filter { AppState.can("metrics.view", it.s("id")) }.sortedByDescending { it.b("online") }.forEach { n ->
                        FilterChip(selected = !self && n.s("id") == AppState.node, onClick = { self = false; AppState.node = n.s("id") },
                            label = { NodeLabel(n) }, leadingIcon = { if (notAnswering(n)) WarnIcon() else Dot(n.b("online")) })
                    }
                }
                if (!self) IconButton({ check = true }, Modifier.size(32.dp)) { Icon(Icons.Outlined.HealthAndSafety, "Check metrics", Modifier.size(20.dp), tint = if (err.isNotEmpty()) warnC() else muted()) }
                if (!self) IconButton({ layout = true }, Modifier.size(32.dp)) { Icon(Icons.Outlined.Tune, "Edit layout", Modifier.size(20.dp), tint = muted()) }
            }
        }
        if (self) { item { PhoneCard() }; return@LazyColumn }
        item { PawnBanner { pawn = it } }
        if (err.isNotEmpty()) item { Banner("No metrics from ${AppState.nodeName(node)}: $err", crit()) { androidx.compose.material3.TextButton({ check = true }) { Text("Check") } } }
        val x = m ?: return@LazyColumn
        if (sec("cpu")) item {
            Card(padding = 12) {
                Fold("cpu", "CPU", pct(x.d("cpu"))) {
                    Spark(x.a("cpuHist").nums(), 100.0, 44)
                    Text("${x.s("cpuName")} · ${x.i("threads")} threads${Metrics.cpuTemp(x)?.let { " · " + temp(it) } ?: ""}", color = muted(), fontSize = 12.sp)
                    val cores = x.a("cores").nums()
                    if (cores.isNotEmpty()) cores.chunked(8).forEach { row -> Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) { row.forEach { c -> Column(Modifier.weight(1f)) { Bar(c / 100) } } } }
                }
            }
        }
        if (sec("mem")) item {
            Card(padding = 12) {
                Fold("mem", "Memory", "${bytes(x.d("memUsed"))} / ${bytes(x.d("memTotal"))}") {
                    Bar(Metrics.memPct(x) / 100)
                    val e = x.o("mem")
                    Rows {
                        KV("Available", bytes(e.d("available")))
                        if (e.has("commitLimit")) KV("Committed", "${bytes(e.d("commitUsed"))} of ${bytes(e.d("commitLimit"))}")
                    }
                }
            }
        }
        val temps = Metrics.sensors(x, "temp").filter { it.d("value") in 1.0..149.0 && !AppState.hidden("temp.$node.${it.s("hw")}.${it.s("name")}") }
        val fans = Metrics.sensors(x, "fan").filter { !AppState.hidden("fan.$node.${it.s("name")}") }
        // 0.7.2: only a PC without PawnIO needs it; a restarting sensor helper keeps its last readings
        val needsDriver = AppState.nodeObj()?.s("os") == "windows" && (if (x.has("pawnio")) x.s("pawnio") == "missing" else !x.b("sensorDriver")) && x.a("sensors").length() == 0
        if (needsDriver && (sec("temps") || sec("fans"))) item {
            Card(padding = 12) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("Temperatures and fans need the PawnIO sensor driver on this PC.", Modifier.weight(1f), color = muted(), fontSize = 13.sp)
                    IconButton({ pawn = AppState.nodeObj() }, Modifier.size(32.dp)) { Icon(Icons.Outlined.Info, "About PawnIO", Modifier.size(18.dp), tint = muted()) }
                }
            }
        } else {
            if (sec("temps") && temps.isNotEmpty()) item {
                Card(padding = 12) {
                    Fold("temps", "Temperatures", temps.maxOf { it.d("value") }.let { "max " + temp(it) }) {
                        temps.groupBy { tempGroup(it) }.toSortedMap(compareBy { listOf("CPU", "GPU", "Disks", "Motherboard", "Other").indexOf(it) }).forEach { (g, l) ->
                            Fold("temps.$g", g, temp(l.maxOf { it.d("value") }), sub = true) {
                                Rows {
                                    l.forEach { s -> KV(tempName(node, s.s("name")).ifEmpty { s.s("hw") }, temp(s.d("value")), tempColor(s.d("value"))) }
                                }
                            }
                        }
                    }
                }
            }
            if (sec("fans") && fans.isNotEmpty()) item {
                Card(padding = 12) { Fold("fans", "Fans") { Rows { fans.forEach { KV(fanName(node, it.s("name")), "${it.d("value").toInt()} rpm") } } } }
            }
        }
        val gpu = x.a("sensors").objs().filter { Regex("gpu|nvidia|radeon", RegexOption.IGNORE_CASE).containsMatchIn(it.s("hw")) }
        if (sec("gpu") && gpu.isNotEmpty()) item {
            Card(padding = 12) {
                Fold("gpu", "GPU", gpu.firstOrNull { it.s("kind") == "load" }?.let { pct(it.d("value")) } ?: "") {
                    Text(gpu.first().s("hw"), color = muted(), fontSize = 12.sp)
                    Rows {
                        gpu.filter { it.s("kind") == "load" }.take(3).forEach { KV(it.s("name"), pct(it.d("value"))) }
                        gpu.filter { it.s("kind") == "temp" }.forEach { KV(it.s("name"), temp(it.d("value")), tempColor(it.d("value"))) }
                    }
                }
            }
        }
        if (sec("disks")) item {
            Card(padding = 12) {
                Fold("disks", "Disks") {
                    Rows { x.a("disks").objs().forEach { d ->
                        val u = if (d.d("total") > 0) (d.d("total") - d.d("free")) / d.d("total") else 0.0
                        Column {
                        KV("${d.s("name")} ${d.s("label")}", "${bytes(d.d("total") - d.d("free"))} of ${bytes(d.d("total"))}")
                        Bar(u)
                        }
                    } }
                    x.a("physDisks").objs().forEach { p ->
                        // SMART status sits beside the drive name
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(p.s("name"), Modifier.weight(1f), fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Spacer(Modifier.width(6.dp))
                            val ok = p.s("health") == "healthy"
                            Pill(if (ok) "SMART OK" else cap(p.s("health")), if (ok) good() else if (p.s("health") == "unknown") muted() else crit())
                            if (p.d("temp") > 0) Text(temp(p.d("temp")), Modifier.padding(start = 8.dp), fontSize = 13.sp, color = tempColor(p.d("temp")))
                        }
                    }
                }
            }
        }
        if (sec("net")) item {
            Card(padding = 12) {
                Fold("net", "Network", "↓ ${rate(x.d("rx"))}  ↑ ${rate(x.d("tx"))}") {
                    Rows {
                        x.a("adapters").objs().filter { it.b("up") }.forEach { a -> KV(a.s("name") + if (a.l("speed") > 0) " · ${a.l("speed") / 1_000_000} Mb" else "", "↓ ${rate(a.d("rx"))} ↑ ${rate(a.d("tx"))}") }
                    }
                }
            }
        }
        if (sec("sys")) item {
            Card(padding = 12) {
                Fold("sys", "System") {
                    Rows {
                        KV("System", "${x.s("os")} · ${x.s("arch")}"); KV("Up for", dur(x.l("uptime")))
                        if (x.o("sys").has("rebootPending")) KV("Restart pending", if (x.o("sys").b("rebootPending")) "Yes" else "No", if (x.o("sys").b("rebootPending")) warnC() else Color.Unspecified)
                        val users = x.o("sys").a("users")
                        if (users.length() > 0) KV("Signed in", (0 until users.length()).joinToString { i -> users.optJSONObject(i)?.s("user") ?: users.optString(i) })
                        val w = AppState.nodeObj()?.s("wake") ?: x.s("wake")
                        KV("Wake-on-LAN", wakeLabel(w))
                    }
                }
            }
        }
        if (sec("history") && hist.size > 1) item {
            Card(padding = 12) {
                Fold("history", "History") {
                    Row { listOf(24 to "24 h", 168 to "7 d", 720 to "30 d").forEach { (h, l) -> FilterChip(h == hours, { hours = h }, { Text(l, fontSize = 12.sp) }, Modifier.padding(end = 4.dp).height(28.dp)) } }
                    SmallTitle("CPU"); Spark(hist.map { it.d("cpu") }, 100.0, 60)
                    SmallTitle("Memory"); Spark(hist.map { it.d("mem") }, 100.0, 60)
                    if (hist.any { it.d("temp") > 0 }) { SmallTitle("Hottest sensor"); Spark(hist.map { it.d("temp") }, 100.0, 60) }
                    Text("${whenStr(hist.first().l("t"))} – ${whenStr(hist.last().l("t"))}", color = muted(), fontSize = 11.sp)
                }
            }
        }
    }
    if (layout) MonitorLayoutDialog(node, m) { layout = false }
    if (check) MetricsCheckDialog(node) { check = false }
}

/** Every Monitor item with a checkbox, plus names for fans. Saved with the account and shared by all its devices. */
@Composable
fun MonitorLayoutDialog(node: String, m: JSONObject?, onDismiss: () -> Unit) {
    val hidden = remember { mutableStateMapOf<String, Boolean>().apply { MON_SECTIONS.forEach { put("mon.${it.first}", AppState.hidden("mon.${it.first}")) } } }
    val temps = Metrics.sensors(m, "temp").filter { it.d("value") in 1.0..149.0 }
    val fans = Metrics.sensors(m, "fan")
    temps.forEach { val k = "temp.$node.${it.s("hw")}.${it.s("name")}"; if (k !in hidden) hidden[k] = AppState.hidden(k) }
    fans.forEach { val k = "fan.$node.${it.s("name")}"; if (k !in hidden) hidden[k] = AppState.hidden(k) }
    val names = remember { mutableStateMapOf<String, String>().apply { fans.forEach { put(it.s("name"), fanName(node, it.s("name"))) } } }
    val tnames = remember { mutableStateMapOf<String, String>().apply { temps.forEach { put(it.s("name"), tempName(node, it.s("name"))) } } }
    var refresh by remember { mutableStateOf(Store.long("refresh", 2).toString()) }
    var ut by remember { mutableStateOf(unit("units_temp", "C")) }
    var un by remember { mutableStateOf(unit("units", "bits")) }
    AppDialog(onDismissRequest = onDismiss, title = { Text("Monitor layout") }, text = {
        LazyColumn(Modifier.heightIn(max = 500.dp)) {
            item { SmallTitle("Sections") }
            MON_SECTIONS.forEach { (k, l) -> item { CheckRow(l, hidden["mon.$k"] != true) { hidden["mon.$k"] = hidden["mon.$k"] != true } } }
            if (temps.isNotEmpty()) item { SmallTitle("Temperatures · ${AppState.nodeName(node)}") }
            temps.forEach { s ->
                val k = "temp.$node.${s.s("hw")}.${s.s("name")}"
                item {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(hidden[k] != true, { hidden[k] = !it })
                        OutlinedTextField(tnames[s.s("name")] ?: "", { tnames[s.s("name")] = it }, Modifier.weight(1f), singleLine = true, textStyle = MaterialTheme.typography.bodyMedium,
                            label = { Text(tempGroup(s), fontSize = 11.sp) }, placeholder = { Text(s.s("name"), fontSize = 13.sp) })
                    }
                }
            }
            if (fans.isNotEmpty()) item { SmallTitle("Fans · ${AppState.nodeName(node)}") }
            fans.forEach { f ->
                val k = "fan.$node.${f.s("name")}"
                item {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(hidden[k] != true, { hidden[k] = !it })
                        OutlinedTextField(names[f.s("name")] ?: "", { names[f.s("name")] = it }, Modifier.weight(1f), singleLine = true, textStyle = MaterialTheme.typography.bodyMedium,
                            placeholder = { Text(f.s("name"), fontSize = 13.sp) })
                    }
                }
            }
            item { SmallTitle("Display") }
            item { OutlinedTextField(refresh, { refresh = it.filter { c -> c.isDigit() } }, label = { Text("Refresh (seconds)") }, singleLine = true, modifier = Modifier.fillMaxWidth()) }
            item { Row { listOf("C" to "°C", "F" to "°F").forEach { (k, l) -> FilterChip(ut == k, { ut = k }, { Text(l) }, Modifier.padding(end = 6.dp)) }; Spacer(Modifier.width(10.dp))
                listOf("bits" to "Mb/s", "bytes" to "MB/s").forEach { (k, l) -> FilterChip(un == k, { un = k }, { Text(l) }, Modifier.padding(end = 6.dp)) } } }
        }
    }, confirmButton = {
        TextButton({
            val h = AppState.prefs.optJSONObject("hidden") ?: JSONObject()
            hidden.forEach { (k, v) -> h.put(k, v) }
            val fn = AppState.prefs.optJSONObject("fanNames") ?: JSONObject()
            val mine = fn.optJSONObject(node) ?: JSONObject()
            names.forEach { (orig, nm) -> if (nm.isBlank() || nm == orig) mine.remove(orig) else mine.put(orig, nm.trim()) }
            fn.put(node, mine)
            val tn = AppState.prefs.optJSONObject("tempNames") ?: JSONObject()
            val tmine = tn.optJSONObject(node) ?: JSONObject()
            tnames.forEach { (orig, nm) -> if (nm.isBlank() || nm == orig) tmine.remove(orig) else tmine.put(orig, nm.trim()) }
            tn.put(node, tmine)
            Store.putLong("refresh", refresh.toLongOrNull()?.coerceIn(1, 600) ?: 2)
            AppState.prefs = JSONObject(AppState.prefs.put("hidden", h).put("fanNames", fn).put("tempNames", tn).put("units_temp", ut).put("units", un).toString()); AppState.savePrefs(); onDismiss()
        }) { Text("Save") }
    }, dismissButton = { TextButton(onDismiss) { Text("Cancel") } })
}


/**
 * Opens a device's own web interface (DSM) the right way (0.6.3): at home its address on the
 * home network; away, the site's internet name on the same port. When that does not answer
 * (the router does not forward the port), the device the app talks to relays it, and says so.
 */
fun openWebUI(n: JSONObject) = AppState.scope.launchSafe {
    if (n.s("webUi").isEmpty()) return@launchSafe
    // 0.7.6: HTTPS or HTTP, whichever answers (the cluster remembers it for every app)
    val lan = try { AppState.api("POST", "/api/webui/resolve", jobj("node" to n.s("id"))).s("url").ifEmpty { n.s("webUi") } } catch (_: Exception) { n.s("webUi") }
    val local = AppState.atHome() && AppState.path == "LAN"
    if (local) { openUrl(lan); return@launchSafe }
    val u = android.net.Uri.parse(lan)
    val ddns = n.s("ddns").ifEmpty { AppState.site.optJSONObject("settings")?.s("ddns") ?: "" }
    val port = if (u.port > 0) u.port else if (u.scheme == "https") 443 else 80
    if (ddns.isNotEmpty()) {
        val ok = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
            try { java.net.Socket().use { it.connect(java.net.InetSocketAddress(ddns, port), 3000) }; true } catch (_: Exception) { false }
        }
        if (ok) { openUrl("${u.scheme}://$ddns:$port${u.path ?: ""}"); return@launchSafe }
    }
    // not reachable from outside: through the relay
    val r = AppState.api("POST", "/api/webui/ticket", jobj("node" to n.s("id")))
    AppState.toast(if (ddns.isEmpty()) "No internet name for the cluster yet: opening ${n.s("name")} through ${AppState.nodeName(AppState.conn?.nodeId ?: "")}. " + r.s("warning")
        else "$ddns doesn't answer on port $port (the router doesn't forward it). " + r.s("warning"))
    if (!r.b("mapped") && r.s("error").isNotEmpty()) AppState.toast("The relay port isn't open on the router (${r.s("error")}); this only works where the router passes port ${r.i("port", 0)}.")
    openUrl(r.s("url"))
}


/** This phone's own numbers (0.6.5), at the top of Monitor. */
@Composable
fun PhoneCard() {
    Every(10_000, Unit) { PhoneStats.last = try { PhoneStats.sample(AppState.ctx) } catch (_: Exception) { PhoneStats.last } }
    val p = PhoneStats.last ?: return
    val b = p.o("battery"); val st = p.o("storage"); val mem = p.o("memory"); val net = p.o("network"); val site = p.o("site")
    Card(padding = 12) {
        Fold("phone", "This phone", if (b.i("percent", -1) >= 0) "${b.i("percent")}%${if (b.b("charging")) " ⚡" else ""}" else "") {
            Text("${p.s("model")} · Android ${p.s("android")} · app ${p.s("app")}", color = muted(), fontSize = 12.sp)
            if (b.i("percent", -1) >= 0) {
                Bar(b.i("percent") / 100.0, warnAt = 2.0) // a full battery is good: never red
                Rows {
                    KV("Battery", "${b.i("percent")}%" + (if (b.b("charging")) ", charging" + (if (b.s("plug").isNotEmpty()) " (${b.s("plug")})" else "") else "") + " · " + temp(b.d("temp")),
                        if (b.i("percent") < 15 && !b.b("charging")) crit() else Color.Unspecified)
                    KV("Battery health", cap(b.s("health")), if (b.s("health") != "good") warnC() else Color.Unspecified)
                }
                if (st.d("total") > 0) { KV("Storage", "${Math.round(100 * (st.d("total") - st.d("free")) / st.d("total"))}% used · ${bytes(st.d("total") - st.d("free"))} of ${bytes(st.d("total"))}"); Bar((st.d("total") - st.d("free")) / st.d("total")) }
                if (mem.d("total") > 0) KV("Memory", "${bytes(mem.d("total") - mem.d("available"))} of ${bytes(mem.d("total"))}" + if (mem.b("low")) " (low)" else "", if (mem.b("low")) warnC() else Color.Unspecified)
                KV("Network", net.s("type") + (if (net.has("rssi")) " · ${net.i("rssi")} dBm · ${net.i("linkMbps")} Mb/s" + (if (net.s("ghz").isNotEmpty()) " · ${net.s("ghz")} GHz" else "") else "") + if (net.b("metered")) " · metered" else "")
                if (net.has("rx")) KV("Traffic now", "↓ ${rate(net.d("rx"))}  ↑ ${rate(net.d("tx"))}")
                KV("Action Tunnel used", "↓ ${bytes(net.d("appRx"))}  ↑ ${bytes(net.d("appTx"))}")
                KV("Reaches the cluster", (when (site.s("path")) { "LAN" -> "home network"; "relay" -> "through the Cluster Master"; "" -> "—"; else -> site.s("path") }) + if (site.s("via").isNotEmpty()) " · ${site.s("via")}" else "")
                KV("VPN", cap(site.s("vpn")))
                KV("Power", listOfNotNull(if (p.b("powerSave")) "battery saver on" else null, "heat ${p.s("thermal")}").joinToString(" · "), if (p.s("thermal") in listOf("severe", "critical", "shutdown")) crit() else Color.Unspecified)
                KV("Up for", dur(p.l("uptime")))
                }
        }
    }
}


/** Why are there no metrics? Each source checked on the device itself (0.6.6). */
@Composable
fun MetricsCheckDialog(node: String, onDismiss: () -> Unit) {
    var r by remember { mutableStateOf<JSONObject?>(null) }
    var err by remember { mutableStateOf("") }
    LaunchedEffect(node) { try { r = AppState.api("GET", "/api/diag/metrics", null, node) } catch (e: Exception) { err = e.message ?: "" } }
    AppDialog(onDismissRequest = onDismiss, title = { Text("Metrics check · ${AppState.nodeName(node)}") }, text = {
        Column(Modifier.verticalScroll(androidx.compose.foundation.rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            when {
                err.isNotEmpty() -> Text("${AppState.nodeName(node)} did not answer the check: $err. Devices before 0.6.6 cannot run it; update them.", color = crit(), fontSize = 13.sp)
                r == null -> Text("Checking every source of metrics…", color = muted())
                else -> {
                    val st = r!!.s("state")
                    Text(if (st == "bad") "Something is wrong: see the red lines." else "Metrics work" + if (st == "warn") " (some values are not available)." else ".", color = if (st == "bad") crit() else if (st == "warn") warnC() else good(), fontWeight = FontWeight.SemiBold)
                    r!!.a("checks").objs().forEach { c ->
                        Column {
                            Text((when (c.s("state")) { "ok" -> "✓ "; "warn" -> "! "; else -> "✗ " }) + c.s("name"), fontWeight = FontWeight.SemiBold, color = when (c.s("state")) { "ok" -> good(); "warn" -> warnC(); else -> crit() })
                            Text(c.s("detail"), fontSize = 13.sp)
                            if (c.s("fix").isNotEmpty()) Text("Fix: ${c.s("fix")}", fontSize = 12.sp, color = muted())
                        }
                    }
                    Text("${r!!.s("device")} · Action Tunnel ${r!!.s("version")} · ${r!!.s("os")}", fontSize = 11.sp, color = muted())
                }
            }
        }
    }, confirmButton = { androidx.compose.material3.TextButton(onDismiss) { Text("Close") } })
}

/** 0.7.8: a fan drawn by hand (Material's "Toys" icon became a car): a hub, four curved blades, a ring. */
@Composable
fun FanGlyph(modifier: Modifier, tint: Color) {
    androidx.compose.foundation.Canvas(modifier) {
        val c = center; val r = size.minDimension / 2
        drawCircle(tint, r * 0.94f, c, style = androidx.compose.ui.graphics.drawscope.Stroke(r * 0.1f))
        repeat(4) { i ->
            rotate(i * 90f, c) {
                val p = androidx.compose.ui.graphics.Path().apply {
                    moveTo(c.x, c.y - r * 0.16f)
                    cubicTo(c.x + r * 0.05f, c.y - r * 0.55f, c.x + r * 0.45f, c.y - r * 0.8f, c.x + r * 0.58f, c.y - r * 0.5f)
                    cubicTo(c.x + r * 0.62f, c.y - r * 0.32f, c.x + r * 0.42f, c.y - r * 0.12f, c.x + r * 0.16f, c.y)
                    close()
                }
                drawPath(p, tint)
            }
        }
        drawCircle(tint, r * 0.2f, c)
    }
}

/**
 * 0.8.3: the Windows user name (and, if wanted, password) for Remote Desktop to this PC.
 * Microsoft's rdp:// link carries the user name but has no password field, so a saved
 * password is copied to the clipboard (marked sensitive, cleared after a minute) for the
 * person to paste into Windows App. It is kept sealed with the Android Keystore and never shown.
 */
@Composable
fun RdpUserDialog() {
    val n = RemoteDesktop.ask ?: return
    val id = n.s("id")
    var u by remember(id) { mutableStateOf(RemoteDesktop.user(id).orEmpty()) }
    var p by remember(id) { mutableStateOf("") }
    var saved by remember(id) { mutableStateOf(RemoteDesktop.hasPass(id)) }
    val done = { save: Boolean ->
        if (save) { RemoteDesktop.setUser(id, u); if (p.isNotEmpty()) RemoteDesktop.setPass(id, p) else if (!saved) RemoteDesktop.setPass(id, "") }
        else if (RemoteDesktop.user(id) == null) RemoteDesktop.setUser(id, "")
        RemoteDesktop.ask = null; connectRemote(n, 3389); Unit
    }
    AppDialog(onDismissRequest = { RemoteDesktop.ask = null }, title = { Text("Remote Desktop: ${n.s("name")}") }, text = {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("Windows App fills in the user name. It cannot receive a password, so a saved password is copied for you to paste: long-press the password box in Windows App and tap Paste.", fontSize = 13.sp, color = muted())
            OutlinedTextField(u, { u = it }, Modifier.fillMaxWidth(), singleLine = true, label = { Text("User name") },
                placeholder = { Text("name, DOMAIN\name or email") })
            OutlinedTextField(p, { p = it }, Modifier.fillMaxWidth(), singleLine = true, label = { Text("Password (optional)") },
                placeholder = { if (saved) Text("Saved; type to replace") },
                visualTransformation = androidx.compose.ui.text.input.PasswordVisualTransformation(),
                keyboardOptions = androidx.compose.foundation.text.KeyboardOptions(keyboardType = androidx.compose.ui.text.input.KeyboardType.Password, autoCorrectEnabled = false))
            if (saved) TextButton({ RemoteDesktop.setPass(id, ""); saved = false; p = "" }) { Text("Forget the saved password") }
            Text("Long-press RDP to change these later.", fontSize = 12.sp, color = muted())
        }
    }, confirmButton = { TextButton({ done(true) }) { Text("Connect") } }, dismissButton = { TextButton({ done(false) }) { Text("Skip") } })
}

/**
 * A reading such as "1250 rpm": on one line when it fits, otherwise the number over its unit,
 * both centred, so the unit never breaks off on its own at the left.
 */
@Composable
fun NumUnit(v: String, size: androidx.compose.ui.unit.TextUnit, weight: FontWeight? = null, color: Color = Color.Unspecified, modifier: Modifier = Modifier) {
    val p = Regex("""^(\S+)\s(\S+)$""").find(v)
    if (p == null) { Text(v, modifier, fontSize = size, fontWeight = weight, color = color, maxLines = 1); return }
    androidx.compose.ui.layout.Layout(content = {
        Text(p.groupValues[1], fontSize = size, fontWeight = weight, color = color, maxLines = 1, softWrap = false)
        Text(p.groupValues[2], fontSize = size, fontWeight = weight, color = color, maxLines = 1, softWrap = false)
    }, modifier) { ms, c ->
        val free = androidx.compose.ui.unit.Constraints()
        val a = ms[0].measure(free); val b = ms[1].measure(free)
        val gap = (size.value * 0.3f).dp.roundToPx()
        if (a.width + gap + b.width <= c.maxWidth) {
            val h = maxOf(a.height, b.height)
            layout(a.width + gap + b.width, h) { a.place(0, h - a.height); b.place(a.width + gap, h - b.height) }
        } else {
            val w = maxOf(a.width, b.width).coerceAtMost(c.maxWidth)
            layout(w, a.height + b.height) { a.place((w - a.width) / 2, 0); b.place((w - b.width) / 2, a.height) }
        }
    }
}
