@file:OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)

package app.actiontunnel

import android.content.Intent
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.material.icons.outlined.Palette
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material3.Icon
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.foundation.layout.Spacer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.PhoneAndroid
import org.json.JSONObject

// ---------- Connectors (drawn generically from what the connector declares) ----------

@Composable
fun ConnectorsScreen() {
    var list by remember { mutableStateOf<List<JSONObject>>(emptyList()) }
    var cur by remember { mutableStateOf("") }
    var view by remember { mutableStateOf(JSONObject()) }
    var action by remember { mutableStateOf<Pair<JSONObject, String?>?>(null) }
    var delConn by remember { mutableStateOf<JSONObject?>(null) }
    var reload by remember { mutableStateOf(0) }
    Every(30000, reload) { list = AppState.api("GET", "/api/connectors").a("connectors").objs()
        // opened from a shortcut: show that addon (0.6.5)
        if (Shortcuts.focus.isNotEmpty() && list.any { it.s("id") == Shortcuts.focus }) { cur = Shortcuts.focus; Shortcuts.focus = "" }
        if (cur.isEmpty() || list.none { it.s("id") == cur }) cur = list.firstOrNull()?.s("id") ?: "" }
    delConn?.let { d -> ConfirmDialog("Remove ${d.s("name")}?", "The addon and its rules are removed from the cluster. Nothing changes on the service itself.", "Remove", danger = true, onDismiss = { delConn = null }) {
        AppState.api("DELETE", "/api/connectors?id=" + enc(d.s("id"))); AppState.toast("${d.s("name")} removed"); delConn = null; cur = ""; reload++
    } }
    val c = list.find { it.s("id") == cur }
    var at by remember { mutableStateOf(0L) } // when the shown numbers were fetched
    Every(3000, cur) { if (c != null && AppState.nodeObj(c.s("host"))?.b("online") != false) view = try { AppState.api("GET", "/api/connector?id=$cur", null, c.s("host")).also { at = System.currentTimeMillis() / 1000 } } catch (e: Exception) { jobj("status" to "error", "error" to e.message) } }
    // qBittorrent gets a screen of its own, like its Web UI
    if (c != null && c.s("type") == "qbittorrent" && view.s("status") == "connected" && view.has("raw")) {
        val qhost = AppState.nodeObj(c.s("host"))
        val stale = qhost != null && !qhost.b("online")
        Column(Modifier.fillMaxSize()) {
            // the screen's title row: the addons on the left, qBittorrent's transfer rates at the far right
            Row(Modifier.padding(horizontal = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.weight(1f)) { Tabs(list.map { it.s("id") to it.s("name") }, cur) { cur = it } }
                QbitRates(view.o("raw"))
            }
            // 0.7.5: the host is offline, so this is the last picture, not live numbers: say so plainly
            if (stale) Box(Modifier.padding(horizontal = 12.dp, vertical = 4.dp)) {
                Banner("${offLabel(qhost!!).uppercase()} · ${qhost!!.s("name")} is ${offLabel(qhost!!).lowercase()}. These are the last numbers, from ${ago(at)}; nothing here changes until it is back.", crit()) {
                    if (AppState.can("power.wake", qhost.s("id"))) TextButton({ wakeNow(qhost.s("id"), qhost.s("name")) }) { Text("Wake") }
                }
            }
            Box(Modifier.weight(1f).then(if (stale) Modifier.alpha(0.45f) else Modifier)) { QbitScreen(c, view) { AppState.scope.launchSafe { kotlinx.coroutines.delay(400); view = AppState.api("GET", "/api/connector?id=$cur", null, c.s("host")) } } }
        }
        return
    }
    // OctoPrint too has a screen of its own (Octo.kt)
    if (c != null && c.s("type") == "octoprint") {
        val again: () -> Unit = { AppState.scope.launchSafe { kotlinx.coroutines.delay(400); view = AppState.api("GET", "/api/connector?id=$cur", null, c.s("host")) } }
        Column(Modifier.fillMaxSize()) {
            Row(Modifier.padding(horizontal = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.weight(1f)) { Tabs(list.map { it.s("id") to it.s("name") }, cur) { cur = it } }
                OctoPower(c, view, again)
            }
            Box(Modifier.weight(1f)) { OctoScreen(c, view, again) }
        }
        return
    }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        if (list.isNotEmpty()) item { Tabs(list.map { it.s("id") to it.s("name") }, cur) { cur = it } }
        if (c == null) { item { Empty("No addons yet. Add one (such as qBittorrent) from the Windows app or the web interface.") }; return@LazyColumn }
        // the device that runs it is asleep (0.6.3): say so, and offer to wake it
        val host = AppState.nodeObj(c.s("host"))
        if (host != null && !host.b("online")) item {
            Banner("${host.s("name")} runs ${c.s("name")} and is asleep, so ${c.s("name")} can't be reached.", warnC()) {
                if (AppState.can("power.wake", host.s("id"))) TextButton({ wakeNow(host.s("id"), host.s("name")) }) { Text("Wake ${host.s("name")}") }
            }
        }
        item {
            Card {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) { Text(c.s("name"), style = MaterialTheme.typography.titleMedium); Text("Hosted by ${c.s("hostName")}", color = muted(), fontSize = 12.sp) }
                    Pill(cap(view.s("status", "…")), if (view.s("status") == "connected") good() else crit())
                }
                if (view.s("error").isNotEmpty()) Text(view.s("error"), color = crit(), fontSize = 13.sp)
                view.a("tiles").objs().chunked(2).forEach { row -> Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) { row.forEach { Tile(it.s("label"), it.s("value"), Modifier.weight(1f)) } } }
                if (AppState.can("connectors.control", c.s("host")) && view.s("status") == "connected") FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    view.a("actions").objs().forEach { a -> OutlinedButton({ if (a.s("id") == "webui") WebPage.addon(c) else action = a to null }) { Text(a.s("label")) } }
                }
                // a connector that cannot connect (wrong address or password) can always be removed (0.6.2)
                if (AppState.can("connectors.config")) Row(verticalAlignment = Alignment.CenterVertically) {
                    if (view.s("status") != "connected") Text("Fix its address or password in the web interface (Addons), or remove it.", color = muted(), fontSize = 12.sp, modifier = Modifier.weight(1f))
                    else Spacer(Modifier.weight(1f))
                    TextButton({ delConn = c }) { Icon(Icons.Outlined.Delete, null, Modifier.size(16.dp), tint = crit()); Gap(); Text("Remove", color = crit()) }
                }
            }
        }
        val cols = view.a("columns").objs()
        items(view.a("items").objs(), key = { it.s("id") }) { it2 ->
            val cells = it2.o("cells")
            Card(Modifier.clickable { if (AppState.can("connectors.control", c.s("host"))) action = jobj("id" to "_item", "label" to cells.s("name")) to it2.s("id") }, padding = 12) {
                Text(cells.s(cols.firstOrNull()?.s("key") ?: "name"), fontWeight = FontWeight.SemiBold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                cols.firstOrNull { it.s("bar").isNotEmpty() }?.let { Bar(cells.d(it.s("bar")), 2.0) }
                Text(cols.drop(1).joinToString(" · ") { cells.s(it.s("key")) }.replace(Regex("( · )+"), " · "), color = muted(), fontSize = 12.sp)
            }
        }
    }
    action?.let { (a, item) ->
        if (a.s("id") == "_item") {
            val acts = view.a("items").objs().find { it.s("id") == item }?.a("actions")?.strs() ?: emptyList()
            val defs = view.a("itemActions").objs()
            FormDialog(a.s("label"), listOf(Field("act", "Action", "select", acts.firstOrNull() ?: "", acts.map { k -> k to (defs.find { it.s("id") == k }?.s("label") ?: k) }),
                Field("category", "Category (Set category)", "text", ""), Field("down", "Download limit KB/s (Speed limit)", "number", "0"), Field("up", "Upload limit KB/s (Speed limit)", "number", "0")),
                "Apply", onDismiss = { action = null }) { v ->
                val act = v["act"] ?: return@FormDialog
                if (act.startsWith("delete") && !AppState.confirmBiometric("Remove ${a.s("label")}")) return@FormDialog
                AppState.api("POST", "/api/connector/action", jobj("id" to cur, "action" to act, "items" to AppState.jsonArr(listOf(item ?: "")),
                    "args" to jobj("category" to v["category"], "down" to v["down"], "up" to v["up"])), c?.s("host")); AppState.toast("Done")
            }
        } else {
            val fields = a.a("fields").objs().filter { it.s("type") != "file" }.map { f ->
                Field(f.s("key"), f.s("label"), if (f.s("type") == "select") "select" else if (f.s("type") == "number") "number" else "text", "",
                    if (f.s("type") == "select") listOf("" to "(none)") + f.a("options").strs().map { it to it } else emptyList())
            }
            FormDialog(a.s("label"), fields, a.s("label"), onDismiss = { action = null }) { v ->
                AppState.api("POST", "/api/connector/action", jobj("id" to cur, "action" to a.s("id"), "args" to JSONObject(v)), c?.s("host")); AppState.toast("Done")
            }
        }
    }
}

// ---------- Admin ----------

@Composable
fun AdminScreen() {
    var tab by remember { mutableStateOf("users") }
    var users by remember { mutableStateOf(JSONObject()) }
    var sched by remember { mutableStateOf<List<JSONObject>>(emptyList()) }
    var alerts by remember { mutableStateOf<List<JSONObject>>(emptyList()) }
    var audit by remember { mutableStateOf<List<JSONObject>>(emptyList()) }
    var approve by remember { mutableStateOf<JSONObject?>(null) }
    Every(20000, tab) {
        when (tab) {
            "users" -> users = AppState.api("GET", "/api/users")
            "schedules" -> sched = AppState.api("GET", "/api/schedules").a("schedules").objs()
            "alerts" -> alerts = AppState.api("GET", "/api/alerts").a("alerts").objs()
            "audit" -> audit = AppState.api("GET", "/api/audit").a("entries").objs()
        }
    }
    val tabs = listOf("users" to "Users", "devices" to "Devices", "schedules" to "Schedules", "alerts" to "Alerts", "audit" to "Audit log")
    LazyColumn(Modifier.fillMaxSize(), contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        item { Tabs(tabs, tab) { tab = it } }
        when (tab) {
            "users" -> {
                val l = users.a("users").objs()
                if (users.a("resets").length() > 0) item { ResetRequests(users) { users = AppState.api("GET", "/api/users") } }
                l.filter { it.s("status") == "pending" }.forEach { u ->
                    item { Banner("${u.s("name")} asked for an account ${ago(u.l("created"))}${if (u.s("note").isNotEmpty()) ": “${u.s("note")}”" else ""}", MaterialTheme.colorScheme.primary) {
                        if (AppState.canAny("users.approve")) TextButton({ approve = u }) { Text("Review") } } }
                }
                itemsIndexed(l.filter { it.s("status") != "pending" }) { i, u ->
                    Card(padding = 12, row = i) {
                        KV(u.s("name"), if (u.b("master")) "Master" else AppState.roleName(u.s("role")))
                        Text("${if (u.b("totp")) "Two-factor on" else "Two-factor off"} · ${if (u.s("status") == "active") "Active" else "Disabled"}", color = muted(), fontSize = 12.sp)
                    }
                }
                item { Text("Edit permissions one by one in the Windows app or web interface.", color = muted(), fontSize = 12.sp) }
            }
            "devices" -> {
                itemsIndexed(AppState.nodes()) { i, n -> Card(padding = 10, row = i) { Row(verticalAlignment = Alignment.CenterVertically) {
                    androidx.compose.material3.Icon(devIcon(n.s("os"), n.s("kind")), null, Modifier.size(20.dp), tint = MaterialTheme.colorScheme.primary)
                    Column(Modifier.weight(1f).padding(start = 10.dp)) { Text(n.s("name"), fontWeight = FontWeight.SemiBold); Text("${n.s("os")} · ${n.s("version")}${if (n.b("relay")) " · Cluster Master" else ""}", color = muted(), fontSize = 12.sp) }
                    Dot(n.b("online")) } } }
                // 0.8.3: entries left behind when the app was installed again, removed in one go
                val oldCopies = AppState.site.a("devices").objs().count { it.s("staleOf").isNotEmpty() }
                if (oldCopies > 0 && AppState.canAny("devices.pair")) item {
                    Card(padding = 12) {
                        Text("$oldCopies old ${if (oldCopies == 1) "copy" else "copies"} of phones, left behind when the app was installed again.", fontSize = 13.sp)
                        TextButton({ AppState.scope.launchSafe { if (AppState.confirmBiometric("Remove old copies of phones")) {
                            val r = AppState.api("POST", "/api/devices/prune", JSONObject()); AppState.toast("Removed ${r.i("removed")}"); AppState.refresh() } } }) { Text("Remove old copies") }
                    }
                }
                itemsIndexed(AppState.site.a("devices").objs()) { i, d ->
                    Card(padding = 12, row = i) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            // an icon and the app version for phones too (0.6.6)
                            androidx.compose.material3.Icon(androidx.compose.material.icons.Icons.Outlined.PhoneAndroid, null, Modifier.size(20.dp), tint = MaterialTheme.colorScheme.primary)
                            val m = d.optJSONObject("metrics"); val bat = m?.optJSONObject("battery")
                            Column(Modifier.weight(1f).padding(start = 10.dp)) {
                                Text(d.s("name"), fontWeight = FontWeight.SemiBold)
                                if (d.s("staleOf").isNotEmpty()) Text("Old copy (the app was installed again)", color = warnC(), fontSize = 12.sp)
                                Text(listOfNotNull("Android phone", d.s("appVersion").takeIf { it.isNotEmpty() }?.let { "app $it" }, m?.s("model")?.takeIf { it.isNotEmpty() },
                                    bat?.takeIf { it.i("percent", -1) >= 0 }?.let { "battery ${it.i("percent")}%" + if (it.b("charging")) " ⚡" else "" },
                                    m?.optJSONObject("storage")?.takeIf { it.d("total") > 0 }?.let { "storage ${Math.round(100 * (it.d("total") - it.d("free")) / it.d("total"))}% used" }).joinToString(" · "), color = muted(), fontSize = 12.sp)
                                Text("Paired by ${d.s("owner")} ${ago(d.l("created"))}" + (if (d.l("lastSeen") > 0) " · seen ${ago(d.l("lastSeen"))}" else "") + if (d.s("id") == AppState.me.s("device")) " · this phone" else "", color = muted(), fontSize = 11.sp)
                            }
                            Dot(d.b("online"))
                            if (AppState.canAny("devices.pair") && d.s("id") != AppState.me.s("device")) TextButton({ AppState.scope.launchSafe { if (AppState.confirmBiometric("Revoke ${d.s("name")}")) { AppState.api("POST", "/api/devices/revoke", jobj("id" to d.s("id"))); AppState.refresh() } } }) { Text("Revoke", color = crit()) }
                        }
                    }
                }
            }
            "schedules" -> itemsIndexed(sched) { i, s ->
                val x = s.o("sched")
                Card(padding = 12, row = i) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) { Text(x.s("name"), fontWeight = FontWeight.SemiBold); Text("Next ${if (s.l("next") > 0) whenStr(s.l("next")) else "–"} · on ${AppState.nodeName(x.s("exec"))}", color = muted(), fontSize = 12.sp) }
                        if (AppState.canAny("sched.edit")) TextButton({ AppState.scope.launchSafe { AppState.api("POST", "/api/schedules/run", jobj("id" to s.s("id"))); AppState.toast("Started") } }) { Text("Run now") }
                    }
                }
            }
            "alerts" -> itemsIndexed(alerts) { i, a -> val r = a.o("rule"); Card(padding = 12, row = i) { KV(r.s("name"), if (r.b("enabled")) "On" else "Off"); Text("${r.s("type")} ${if (r.d("threshold") != 0.0) r.d("threshold").toString() else ""} · notify ${r.a("users").strs().joinToString()}", color = muted(), fontSize = 12.sp) } }
            "audit" -> itemsIndexed(audit.take(200)) { i, e -> Card(padding = 10, row = i) { Text("${e.s("user")} · ${e.s("action")}", fontWeight = FontWeight.SemiBold, color = if (e.b("ok")) androidx.compose.ui.graphics.Color.Unspecified else crit()); Text("${e.s("detail")} · ${e.s("node")} · ${whenStr(e.l("t"))}", color = muted(), fontSize = 12.sp) } }
        }
    }
    approve?.let { u ->
        // a device on an older version knows only the older roles
        val roles = if (AppState.me.b("roles2")) listOf("member" to "Member", "viewer" to "Viewer (look only)", "power" to "Power User")
            else listOf("viewer" to "Viewer (metrics and file browsing)", "operator" to "Operator (adds power, transfers, processes)")
        FormDialog("Approve ${u.s("name")}", listOf(Field("role", "Role", "select", roles[0].first, roles +
            if (AppState.me.b("master")) listOf("admin" to "Admin (everything except the master)") else emptyList())), "Approve",
            "Folders and extra permissions are set from the Windows app or the web interface.", onDismiss = { approve = null }) { v ->
            AppState.api("POST", "/api/users/approve", jobj("name" to u.s("name"), "role" to v["role"])); AppState.toast("${u.s("name")} approved")
            users = AppState.api("GET", "/api/users")
        }
    }
}

// ---------- Settings ----------

@Composable
fun SettingsScreen() {
    val ctx = LocalContext.current
    var pw by remember { mutableStateOf(false) }
    // collapsed each time Settings opens: only the chosen theme and an arrow
    var themeOpen by remember { mutableStateOf(false) }
    var tileNode by remember { mutableStateOf(Store.str("tile.node")) }
    var browse by remember { mutableStateOf(PhoneFs.allowed) }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = androidx.compose.foundation.layout.PaddingValues(12.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        // 0.7.4: the account's other devices may browse and download this phone's files (read only)
        item {
            Card(padding = 12) {
                Text("This phone", fontWeight = FontWeight.SemiBold)
                Toggle("Let my devices browse this phone's files", browse) { browse = it; PhoneFs.allowed = it }
                Text("Read only, and only while the app is open or listening for alerts. They see the folders picked in Files › This phone" +
                    (if (PhoneFolders.allAccess(ctx)) ", and the whole phone storage (all-files access is on)." else "."), color = muted(), fontSize = 12.sp)
            }
        }
        item {
            Card(padding = 12) {
                val cur = palette(Theme.pal, Theme.dark)
                if (!themeOpen) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Icon(androidx.compose.material.icons.Icons.Outlined.Palette, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(20.dp))
                        Text("Theme", fontWeight = FontWeight.SemiBold, modifier = Modifier.padding(start = 10.dp).weight(1f))
                        Swatch(Theme.pal, cur, true) { themeOpen = true }
                    }
                } else {
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        listOf("system" to "System", "light" to "Light", "dark" to "Dark").forEach { (k, l) -> FilterChip(Theme.mode == k, { Theme.mode = k; Theme.save() }, { Text(l, fontSize = 12.sp) }) }
                    }
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        PALETTES.forEach { p -> val name = p[0] as String; Swatch(name, palette(name, Theme.dark), Theme.pal == name) { Theme.pal = name; Theme.dynamic = false; Theme.save() } }
                    }
                    Toggle("Wallpaper colours (Material You)", Theme.dynamic) { Theme.dynamic = it; Theme.save(false) }
                    Toggle("Same theme on all my devices", Theme.sync) { Theme.sync = it; Theme.save() }
                }
                Box(Modifier.fillMaxWidth().clickable { themeOpen = !themeOpen }, contentAlignment = Alignment.Center) {
                    Icon(if (themeOpen) androidx.compose.material.icons.Icons.Outlined.ExpandLess else androidx.compose.material.icons.Icons.Outlined.ExpandMore,
                        if (themeOpen) "Collapse" else "Expand", tint = muted())
                }
            }
        }
        item { UnitsCard() }
        item { PowerButtonsCard() }
        item { UpdateCard() }
        item { ProfileCard() }
        item { MySessionsCard() }
        item {
            Card(padding = 12) {
                Toggle("Push alerts while the app is closed", Store.bool("push", true)) {
                    Store.putBool("push", it); if (it) PushService.start(ctx) else ctx.stopService(Intent(ctx, PushService::class.java))
                }
                Toggle("Confirm risky actions with fingerprint or screen lock", Store.bool("biometric", true)) { Store.putBool("biometric", it) }
                SelectField("Quick Settings wake tile", tileNode, (AppState.nodes().map { it.s("id") to it.s("name") } + AppState.site.a("wakeDevices").objs().map { it.s("id") to it.s("name") })) {
                    tileNode = it; Store.putStr("tile.node", it); Store.putStr("tile.name", AppState.nodeName(it))
                }
            }
        }
        item {
            Card(padding = 12) {
                Rows {
                    KV("Cluster", Store.site()?.name ?: ""); KV("Connection", AppState.path.ifEmpty { "not connected" }); KV("Entry point", AppState.nodeName(AppState.conn?.nodeId ?: ""))
                    KV("This phone", phoneName()); KV("App version", BuildConfigVersion)
                }
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    OutlinedButton({ pw = true }) { Text("Change password", fontSize = 13.sp) }
                    TextButton({ AppState.scope.launchSafe { AppState.logout() } }) { Text("Sign out", fontSize = 13.sp) }
                    TextButton({ AppState.closeProxies(); Store.site()?.let { Store.remove(it.id) }; AppState.screen = Screen.Sites }) { Text("Forget cluster", color = crit(), fontSize = 13.sp) }
                }
            }
        }
        item {
            var ver by remember { mutableStateOf(0) }
            val crashes = remember(ver) { CrashLog.list() }
            var show by remember { mutableStateOf<java.io.File?>(null) }
            Card(padding = 12) {
                Text("Crash reports", fontWeight = FontWeight.SemiBold)
                if (crashes.isEmpty()) Text("No crashes recorded. If the app ever closes by itself, the report is kept here.", color = muted(), fontSize = 13.sp)
                crashes.take(5).forEach { f ->
                    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().clickable { show = f }) {
                        Text(whenStr(f.lastModified() / 1000), Modifier.weight(1f), fontSize = 13.sp)
                        Text(f.useLines { l -> l.drop(6).firstOrNull { it.isNotBlank() } ?: "" }.substringBefore(":").substringAfterLast("."), color = muted(), fontSize = 12.sp, maxLines = 1)
                    }
                }
                if (crashes.isNotEmpty()) TextButton({ CrashLog.clear(); ver++ }) { Text("Clear reports", fontSize = 13.sp) }
            }
            show?.let { f -> CrashDialog(f) { show = null; CrashLog.seen(f); ver++ } }
        }
    }
    if (pw) FormDialog("Change password", listOf(Field("old", "Current password", "password"), Field("new", "New password (10 or more characters)", "password")), "Change", onDismiss = { pw = false }) { v ->
        AppState.api("POST", "/api/me/password", jobj("old" to v["old"], "new" to v["new"])); AppState.toast("Password changed")
    }
}

@Composable
fun Swatch(name: String, pal: Pal, selected: Boolean, onClick: () -> Unit) {
    Row(Modifier.clip(RoundedCornerShape(10.dp)).background(pal.bg)
        .border(if (selected) 2.dp else 1.dp, if (selected) pal.accent else pal.line, RoundedCornerShape(10.dp))
        .clickable(onClick = onClick).padding(horizontal = 8.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(12.dp).clip(CircleShape).background(pal.accent))
        Text(name, color = pal.text, fontSize = 12.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.padding(start = 6.dp))
    }
}

// From versionName in build.gradle.kts, so the in-app version and update check never drift from the APK.
const val BuildConfigVersion: String = BuildConfig.VERSION_NAME

@Composable
fun Toggle(text: String, value: Boolean, onChange: (Boolean) -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().clickable { onChange(!value) }) {
        Text(text, Modifier.weight(1f), fontSize = 14.sp)
        Switch(value, onChange)
    }
}
