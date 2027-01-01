package app.actiontunnel

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.ChevronRight
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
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
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONObject

// ---------- Addons: one full screen each ----------
//
// The list of addons is an ordinary page (ConnectorsScreen). Opening one goes to
// AppState.sub = "connectors/<id>", which MainScaffold draws without anything else of the
// app around it: no app bar, navigation, footer or docks. Every addon screen is built on
// AddonPage, which gives it the title bar (back, the addon's name, a centred slot and
// buttons on the right). A new kind of addon screen gets a branch in AddonHost.

/** What an addon screen is given: the addon, its last answer from the host, and how to act on it. */
class AddonCtx(val c: JSONObject, val view: JSONObject, /** when [view] was fetched */ val at: Long, val reload: () -> Unit) {
    val id: String = c.s("id")
    val name: String = c.s("name")
    val host: String = c.s("host")
    val can: Boolean get() = AppState.can("connectors.control", host)
    val connected: Boolean get() = view.s("status") == "connected"
    val raw: JSONObject get() = view.o("raw")
    /** the device that runs the addon is offline: [view] is an old picture */
    val stale: Boolean get() = AppState.nodeObj(host)?.b("online") == false

    fun act(action: String, items: List<String> = emptyList(), args: JSONObject = JSONObject(), done: String = "") = AppState.scope.launchSafe {
        AppState.api("POST", "/api/connector/action", jobj("id" to id, "action" to action, "items" to AppState.jsonArr(items), "args" to args), host)
        if (done.isNotEmpty()) AppState.toast(done)
        reload()
    }
}

fun openAddon(id: String) = AppState.go("more", "connectors/$id")

/** The addon shown full screen now, or null. */
fun openAddonId(): String? = if (AppState.tab == "more" && AppState.sub.startsWith("connectors/")) AppState.sub.removePrefix("connectors/") else null

private fun closeAddon() { if (!AppState.back()) AppState.sub = "connectors" }

/** Text on one line that gets smaller, down to [min], rather than being cut off. */
@Composable
fun FitText(text: String, modifier: Modifier = Modifier, size: TextUnit = 20.sp, min: TextUnit = 12.sp, weight: FontWeight = FontWeight.SemiBold,
    color: androidx.compose.ui.graphics.Color = androidx.compose.ui.graphics.Color.Unspecified) {
    var s by remember(text, size) { mutableStateOf(size) }
    Text(text, modifier, color = color, fontSize = s, fontWeight = weight, maxLines = 1, softWrap = false,
        overflow = if (s.value > min.value) TextOverflow.Clip else TextOverflow.Ellipsis,
        onTextLayout = { if (it.hasVisualOverflow && s.value > min.value) s = (s.value * 0.92f).coerceAtLeast(min.value).sp })
}

/**
 * The frame of every addon screen. The title bar runs from the top of the screen: back, the
 * addon's name, [center] in the middle, [actions] on the right (IconButtons of 40–44 dp fit
 * best). Under it, [content] has the whole rest of the screen, edge to edge and unpadded.
 * When the host device is offline a banner says so and the content is dimmed.
 */
@Composable
fun AddonPage(a: AddonCtx, title: String = a.name, center: (@Composable () -> Unit)? = null, actions: @Composable RowScope.() -> Unit = {},
    content: @Composable ColumnScope.() -> Unit) {
    Column(Modifier.fillMaxSize()) {
        AddonTitleBar(title, center, actions)
        Column(Modifier.weight(1f).fillMaxWidth().navigationBarsPadding().imePadding()) {
            val h = AppState.nodeObj(a.host)
            if (h != null && !h.b("online")) Box(Modifier.padding(horizontal = 12.dp, vertical = 4.dp)) {
                // with numbers on screen they are the last ones fetched: say so plainly
                val text = if (a.view.has("raw")) "${offLabel(h).uppercase()} · ${h.s("name")} is ${offLabel(h).lowercase()}. These are the last numbers, from ${ago(a.at)}; nothing here changes until it is back."
                    else "${h.s("name")} runs ${a.name} and is ${offLabel(h).lowercase()}, so ${a.name} can't be reached."
                Banner(text, if (a.view.has("raw")) crit() else warnC()) {
                    if (AppState.can("power.wake", h.s("id"))) TextButton({ wakeNow(h.s("id"), h.s("name")) }) { Text("Wake ${h.s("name")}") }
                }
            }
            Column(Modifier.weight(1f).fillMaxWidth().then(if (a.stale && a.view.has("raw")) Modifier.alpha(0.45f) else Modifier), content = content)
        }
    }
}

@Composable
private fun AddonTitleBar(title: String, center: (@Composable () -> Unit)?, actions: @Composable RowScope.() -> Unit) {
    Row(Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.surface).statusBarsPadding().heightIn(min = 56.dp).padding(end = 4.dp),
        verticalAlignment = Alignment.CenterVertically) {
        IconButton(::closeAddon) { Icon(Icons.AutoMirrored.Outlined.ArrowBack, "Back") }
        if (center == null) FitText(title, Modifier.weight(1f))
        else {
            FitText(title, Modifier.widthIn(max = 140.dp))
            Box(Modifier.weight(1f).padding(horizontal = 6.dp), contentAlignment = Alignment.Center) { center() }
        }
        actions()
    }
}

/** Loads one addon and shows its screen. */
@Composable
fun AddonHost(cur: String) {
    var list by remember { mutableStateOf<List<JSONObject>?>(null) }
    var view by remember(cur) { mutableStateOf(JSONObject()) }
    var at by remember(cur) { mutableStateOf(0L) }
    BackHandler { closeAddon() }
    Every(30000) { list = AppState.api("GET", "/api/connectors").a("connectors").objs() }
    val c = list?.find { it.s("id") == cur }
    fun took(v: JSONObject) { view = v; at = System.currentTimeMillis() / 1000 }
    Every(10_000, cur to (c != null)) {
        if (c != null && AppState.nodeObj(c.s("host"))?.b("online") != false)
            try { took(AppState.api("GET", "/api/connector?id=${enc(cur)}", null, c.s("host"))) } catch (e: Exception) { view = jobj("status" to "error", "error" to e.message) }
    }
    if (c == null) {
        // still loading, or the addon was removed elsewhere
        Column(Modifier.fillMaxSize()) {
            AddonTitleBar("Addon", null) {}
            Empty(if (list == null) "Loading…" else "This addon isn't there any more.")
        }
        return
    }
    val a = AddonCtx(c, view, at) { AppState.scope.launchSafe { kotlinx.coroutines.delay(400); took(AppState.api("GET", "/api/connector?id=${enc(cur)}", null, c.s("host"))) } }
    androidx.compose.runtime.key(cur) {
        when (c.s("type")) {
            "qbittorrent" -> QbitAddon(a)
            "synology" -> DsmAddon(a)
            "asus" -> AsusAddon(a)
            "octoprint" -> OctoAddon(a)
            else -> AddonPage(a) { GenericAddonBody(a) }
        }
    }
}

/** The list of addons; each opens full screen. */
@Composable
fun ConnectorsScreen() {
    var list by remember { mutableStateOf<List<JSONObject>?>(null) }
    Every(30000) { list = AppState.api("GET", "/api/connectors").a("connectors").objs() }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        if (list?.isEmpty() == true) item { Empty("No addons yet. Add one (such as qBittorrent) from the Windows app or the web interface.") }
        items(list ?: emptyList(), key = { it.s("id") }) { c ->
            val off = AppState.nodeObj(c.s("host"))?.b("online") == false
            Card(Modifier.clickable { openAddon(c.s("id")) }, padding = 14) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    if (c.s("type") == "qbittorrent") { QbMark(28.dp, off); Gap(10) }
                    Column(Modifier.weight(1f)) {
                        Text(c.s("name"), style = MaterialTheme.typography.titleMedium)
                        Text("Hosted by ${c.s("hostName")}" + if (off) " · offline" else "", color = muted(), fontSize = 12.sp)
                    }
                    Icon(Icons.Outlined.ChevronRight, null, Modifier.size(20.dp), tint = muted())
                }
            }
        }
    }
}

/** An addon drawn from what it declares: status, figures, actions and a list. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun GenericAddonBody(a: AddonCtx) {
    val c = a.c; val view = a.view
    var action by remember { mutableStateOf<Pair<JSONObject, String?>?>(null) }
    var routerAct by remember { mutableStateOf<Pair<JSONObject, String>?>(null) }
    val router = c.s("type") == "netgear" || c.s("type") == "tplink"
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        item {
            Card {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("Hosted by ${c.s("hostName")}", Modifier.weight(1f), color = muted(), fontSize = 12.sp)
                    Pill(cap(view.s("status", "…")), if (a.connected) good() else crit())
                }
                if (view.s("error").isNotEmpty()) Text(view.s("error"), color = crit(), fontSize = 13.sp)
                if (view.s("status").isNotEmpty() && !a.connected) Text("Fix its address or password in the web interface (Addons).", color = muted(), fontSize = 12.sp)
                view.a("tiles").objs().chunked(2).forEach { row -> Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) { row.forEach { Tile(it.s("label"), it.s("value"), Modifier.weight(1f)) } } }
                if (a.can && a.connected) FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    view.a("actions").objs().forEach { x -> OutlinedButton({ if (x.s("id") == "webui") WebPage.addon(c) else action = x to null }) { Text(x.s("label")) } }
                }
            }
        }
        val cols = view.a("columns").objs()
        items(view.a("items").objs(), key = { it.s("id") }) { it2 ->
            val cells = it2.o("cells")
            Card(Modifier.clickable { if (a.can && (!router || (it2.a("actions")?.length() ?: 0) > 0)) action = jobj("id" to "_item", "label" to cells.s("name")) to it2.s("id") }, padding = 12) {
                Text(cells.s(cols.firstOrNull()?.s("key") ?: "name"), fontWeight = FontWeight.SemiBold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                cols.firstOrNull { it.s("bar").isNotEmpty() }?.let { Bar(cells.d(it.s("bar")), 2.0) }
                Text(cols.drop(1).joinToString(" · ") { cells.s(it.s("key")) }.replace(Regex("( · )+"), " · "), color = muted(), fontSize = 12.sp)
            }
        }
    }
    routerAct?.let { (x, item) ->
        val fields = x.a("fields").objs().map { Field(it.s("key"), it.s("label"), "text", "", emptyList()) }
        FormDialog(x.s("label"), fields, x.s("label"), text = x.s("confirm", x.s("label") + "?"), danger = x.b("danger"), onDismiss = { routerAct = null }) { v ->
            AppState.api("POST", "/api/connector/action", jobj("id" to a.id, "action" to x.s("id"), "items" to AppState.jsonArr(listOf(item)), "args" to JSONObject(v)), a.host)
            AppState.toast("Done"); a.reload()
        }
    }
    action?.let { (x, item) ->
        if (x.s("id") == "_item") {
            val acts = view.a("items").objs().find { it.s("id") == item }?.a("actions")?.strs() ?: emptyList()
            val defs = view.a("itemActions").objs()
            // routers: one button per action, then that action's own warning
            if (router) {
                acts.firstOrNull()?.let { k -> defs.find { it.s("id") == k }?.let { routerAct = it to (item ?: "") } }
                action = null
            } else FormDialog(x.s("label"), listOf(Field("act", "Action", "select", acts.firstOrNull() ?: "", acts.map { k -> k to (defs.find { it.s("id") == k }?.s("label") ?: k) }),
                Field("category", "Category (Set category)", "text", ""), Field("down", "Download limit KB/s (Speed limit)", "number", "0"), Field("up", "Upload limit KB/s (Speed limit)", "number", "0")),
                "Apply", onDismiss = { action = null }) { v ->
                val act = v["act"] ?: return@FormDialog
                if (act.startsWith("delete") && !AppState.confirmBiometric("Remove ${x.s("label")}")) return@FormDialog
                AppState.api("POST", "/api/connector/action", jobj("id" to a.id, "action" to act, "items" to AppState.jsonArr(listOf(item ?: "")),
                    "args" to jobj("category" to v["category"], "down" to v["down"], "up" to v["up"])), a.host); AppState.toast("Done"); a.reload()
            }
        } else {
            val fields = x.a("fields").objs().filter { it.s("type") != "file" }.map { f ->
                Field(f.s("key"), f.s("label"), if (f.s("type") == "select") "select" else if (f.s("type") == "number") "number" else "text", "",
                    if (f.s("type") == "select") listOf("" to "(none)") + f.a("options").strs().map { it to it } else emptyList())
            }
            FormDialog(x.s("label"), fields, x.s("label"), text = x.s("confirm"), danger = x.b("danger"), onDismiss = { action = null }) { v ->
                AppState.api("POST", "/api/connector/action", jobj("id" to a.id, "action" to x.s("id"), "args" to JSONObject(v)), a.host); AppState.toast("Done"); a.reload()
            }
        }
    }
}
