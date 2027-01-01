@file:OptIn(ExperimentalMaterial3Api::class)

package app.actiontunnel

import androidx.compose.foundation.clickable
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.ui.draw.clip
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.PowerSettingsNew
import androidx.compose.material.icons.outlined.Tune
import androidx.compose.material.icons.outlined.PhotoLibrary
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.AdminPanelSettings
import androidx.compose.material.icons.outlined.Build
import androidx.compose.material.icons.outlined.Cable
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.automirrored.outlined.CompareArrows
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.material.icons.outlined.Download
import androidx.compose.material.icons.outlined.Shield
import androidx.compose.material.icons.automirrored.outlined.ViewList
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.material.icons.automirrored.outlined.Chat
import androidx.compose.material.icons.outlined.Mic
import androidx.compose.material.icons.outlined.PlayCircle
import androidx.compose.material.icons.outlined.Language
import androidx.compose.material.icons.outlined.Sync
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.outlined.Cloud
import org.json.JSONObject

@Composable
fun MoreScreen() {
    // 0.7.8: a PC's screen over WebRTC, inside the app; 0.8.2: native (it was the web
    // interface's page, which the cluster refused away from home)
    if (AppState.sub.startsWith("rtc/")) {
        val p = AppState.sub.removePrefix("rtc/")
        val id = p.substringBefore('/')
        Sub("Screen · " + AppState.nodeName(id)) {}
        RtcScreen(id, p.substringAfter('/', "0").toIntOrNull() ?: 0) { if (!AppState.back()) AppState.sub = "" }
        return
    }
    // 0.7.9: watch together, a room; 0.8.2: native (it was the web interface's page in a WebView)
    if (AppState.sub.startsWith("watch/")) {
        Sub("Watch Together") { RoomsScreen() }
        RoomScreen(AppState.sub.removePrefix("watch/")) { if (!AppState.back()) AppState.sub = "watch" }
        return
    }
    when (AppState.sub) {
        "watch" -> Sub("Watch Together") { RoomsScreen() }
        "tasks" -> Sub("Task Manager") { TasksScreen() }
        "tools" -> Sub("Tools") { ToolsScreen() }
        "connectors" -> Sub("Addons") { ConnectorsScreen() }
        "admin" -> Sub("Admin") { AdminScreen() }
        "settings" -> Sub("Settings") { SettingsScreen() }
        "map" -> Sub("Network map") { NetMapScreen() }
        "notes" -> Sub("Notifications") { NotesScreen() }
        "transfers" -> Sub("Transfers") { TransfersScreen() }
        "remote" -> Sub("Remote connections") { RemoteScreen() }
        "vpn" -> Sub("VPN") { VpnScreen() }
        "wol" -> Sub("Wake on LAN") { WakeScreen() }
        "deploy" -> Sub("Deployment") { DeployScreen() }
        "devices" -> Sub("Device settings") { DeviceSettingsScreen() }
        "activities" -> Sub("Activities") { ActivitiesScreen() }
        "voice" -> Sub("Voice chat") { VoiceScreen() }
        "voice/settings" -> Sub("Voice settings") { VoiceSettingsScreen() }
        "backup", "backups" -> Sub("Backups") { BackupsScreen("phone") }
        "clip" -> Sub("Universal clipboard") { ClipboardScreen() }
        "fsync" -> Sub("Backups") { BackupsScreen("sync") }
        "websites" -> Sub("Backups") { BackupsScreen("web") }
        else -> {
            // grouped as the menu on the computer is
            val groups = listOf(
                "Devices" to listOf(
                    Triple("tasks", "Tasks", Icons.AutoMirrored.Outlined.ViewList) to (AppState.canAny("procs.view") || AppState.canAny("services.view")),
                    Triple("wol", "Wake on LAN", Icons.Outlined.PowerSettingsNew) to (AppState.canAny("power.wake") || AppState.canAny("devices.config")),
                    Triple("devices", "Devices", Icons.Outlined.Tune) to AppState.canAny("devices.config"),
                ),
                "Files & Backups" to listOf(
                    Triple("cloud", "Storage", Icons.Outlined.Cloud) to remoteInBar(),
                    Triple("transfers", "Transfers", Icons.AutoMirrored.Outlined.CompareArrows) to true,
                    Triple("backups", "Backups", Icons.Outlined.PhotoLibrary) to (AppState.allows("backups.own") || AppState.allows("backups.all")),
                ),
                "Network & Apps" to listOf(
                    Triple("vpn", "VPN", Icons.Outlined.Shield) to true,
                    Triple("connectors", "Addons", Icons.Outlined.Cable) to AppState.canAny("connectors.view"),
                    Triple("activities", "Activities", Icons.AutoMirrored.Outlined.Chat) to (AppState.allows("chat.use") || AppState.allows("watch.use")),
                    Triple("voice", "Voice", Icons.Outlined.Mic) to AppState.allows("voice.use"),
                ),
                "System" to listOf(
                    Triple("tools", "Tools", Icons.Outlined.Build) to (AppState.canAny("net.diag") || AppState.canAny("scripts.run") || AppState.canAny("logs.event")),
                    Triple("deploy", "Deployment", Icons.Outlined.Download) to true,
                    Triple("admin", "Admin", Icons.Outlined.AdminPanelSettings) to (AppState.canAny("users.manage") || AppState.canAny("users.approve") || AppState.canAny("devices.pair") || AppState.canAny("sched.view") || AppState.canAny("logs.audit")),
                    Triple("notes", "Alerts", Icons.Outlined.Notifications) to true,
                    Triple("settings", "Settings", Icons.Outlined.Settings) to true,
                ),
            ).map { (g, l) -> g to l.filter { it.second }.map { it.first } }.filter { it.second.isNotEmpty() }
            Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(12.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(AppState.me.s("user"), fontWeight = FontWeight.SemiBold)
                    Text("  ${if (AppState.me.b("master")) "Master" else AppState.roleName(AppState.me.s("role"))}", color = muted(), fontSize = 13.sp, modifier = Modifier.weight(1f))
                    if (Store.bool("push", true)) Icon(Icons.Outlined.Notifications, "Push alerts on", Modifier.size(16.dp), tint = good())
                }
                groups.forEach { (group, items) ->
                Text(group, color = muted(), fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                items.chunked(3).forEach { row ->
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        row.forEach { (k, t, ic) ->
                            Column(Modifier.weight(1f).clip(androidx.compose.foundation.shape.RoundedCornerShape(14.dp)).background(MaterialTheme.colorScheme.surface)
                                .border(1.dp, MaterialTheme.colorScheme.outline, androidx.compose.foundation.shape.RoundedCornerShape(14.dp))
                                .clickable { if (k == "cloud") AppState.go("cloud") else AppState.go("more", k) }.padding(vertical = 14.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                                Icon(ic, null, tint = MaterialTheme.colorScheme.primary)
                                Spacer(Modifier.size(6.dp))
                                Text(t, fontSize = 13.sp, fontWeight = FontWeight.Medium)
                            }
                        }
                        repeat(3 - row.size) { Spacer(Modifier.weight(1f)) }
                    }
                }
                }
            }
        }
    }
}

@Composable
fun Sub(title: String, content: @Composable () -> Unit) {
    Column(Modifier.fillMaxSize()) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton({ if (!AppState.back()) AppState.sub = "" }) { Icon(Icons.AutoMirrored.Outlined.ArrowBack, "Back") }
            Text(title, style = MaterialTheme.typography.titleLarge)
        }
        content()
    }
}

// ---------- Task Manager ----------

@Composable
fun TasksScreen() {
    var tab by remember { mutableStateOf("processes") }
    var q by remember { mutableStateOf("") }
    var data by remember { mutableStateOf<List<JSONObject>>(emptyList()) }
    var err by remember { mutableStateOf("") }
    var target by remember { mutableStateOf<Pair<String, JSONObject>?>(null) }
    // the operating system's own services are left out until asked for, on each tab
    var showOS by remember { mutableStateOf(emptySet<String>()) }
    var osName by remember { mutableStateOf("Windows") }
    var paused by remember { mutableStateOf(false) }
    var hasGPU by remember { mutableStateOf(false) }
    LaunchedEffect(AppState.node, tab) { paused = false }
    Every(if (tab == "processes") 3000 else 20000, AppState.node to tab) {
        if (paused && tab == "processes") return@Every
        try {
            val fresh = when (tab) {
                "processes" -> AppState.nodeApi("GET", "/api/processes?gpu=1").let { hasGPU = it.b("hasGPU"); it.a("procs").objs() }
                "services" -> AppState.nodeApi("GET", "/api/services").a("services").objs()
                else -> AppState.nodeApi("GET", "/api/startup?all=1").let { osName = it.s("os").ifEmpty { "Windows" }; it.a("items").objs() }
            }
            if (!(paused && tab == "processes")) data = fresh
            err = ""
        } catch (e: Exception) { err = e.message ?: "" }
    }
    val pins = AppState.prefs.o("pins").a(AppState.node).strs()
    val own = { it: JSONObject -> tab != "processes" && it.b("os") && tab !in showOS && !(tab == "services" && it.s("name") in pins) }
    val list = data.filterNot(own).filter { q.isEmpty() || it.toString().contains(q, true) }.let { l -> if (tab == "services") l.sortedByDescending { it.s("name") in pins } else l }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        item { NodeChips { (AppState.can("procs.view", it.s("id")) || AppState.can("services.view", it.s("id"))) && "processes" in it.a("caps").strs() } }
        val caps = AppState.nodeObj()?.a("caps")?.strs() ?: emptyList()
        item { Tabs(listOf("processes" to "Processes", "services" to "Services", "startup" to "Startup").filter { it.first in caps }, tab) { tab = it; data = emptyList() } }
        item { OutlinedTextField(q, { q = it }, label = { Text("Filter by name") }, singleLine = true, modifier = Modifier.fillMaxWidth(),
            trailingIcon = { if (q.isNotEmpty()) IconButton({ q = "" }) { Icon(Icons.Outlined.Close, "Clear") } }) }
        if (err.isNotEmpty()) item { Banner(err, crit()) }
        if (tab != "processes" && data.any { it.b("os") }) item {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Checkbox(tab in showOS, { on -> showOS = if (on) showOS + tab else showOS - tab })
                Text("Show $osName services", Modifier.weight(1f))
                data.count(own).let { if (it > 0) Text("$it hidden", color = muted(), fontSize = 12.sp) }
            }
        }
        if (tab == "processes") item {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("${data.size} processes · by CPU${if (paused) " · paused" else ""}", Modifier.weight(1f), color = muted(), fontSize = 13.sp)
                TextButton({ paused = !paused }) { Text(if (paused) "Resume" else "Pause") }
            }
        }
        itemsIndexed(list.take(300), key = { i, it -> "$tab/$i/" + it.s("pid") + it.s("name") + it.s("id") }) { i, p ->
            when (tab) {
                "processes" -> Card(Modifier.clickable { if (!p.b("protected") && AppState.can("procs.control")) target = "proc" to p }, padding = 12, row = i) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(p.s("name"), fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text("${p.s("user")} · PID ${p.i("pid")}${if (p.b("protected")) " · protected" else ""}", color = muted(), fontSize = 12.sp)
                        }
                        Column(horizontalAlignment = Alignment.End) { Text("%.1f%%".format(p.d("cpu")), fontWeight = FontWeight.SemiBold, color = if (p.d("cpu") > 50) warnC() else androidx.compose.ui.graphics.Color.Unspecified); Text(bytes(p.d("mem")), color = muted(), fontSize = 12.sp)
                            if (hasGPU) Text("GPU %.1f%%".format(p.d("gpu")), color = if (p.d("gpu") > 50) warnC() else muted(), fontSize = 12.sp) }
                    }
                }
                "services" -> Card(Modifier.clickable { if (AppState.can("services.control")) target = "svc" to p }, padding = 12, row = i) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) { Text((if (p.s("name") in pins) "★ " else "") + p.s("display"), fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis); Text("${p.s("name")} · ${p.s("start")}", color = muted(), fontSize = 12.sp) }
                        Pill(cap(p.s("state")), if (p.s("state") == "running") good() else androidx.compose.ui.graphics.Color.Unspecified)
                    }
                }
                else -> Card(padding = 12, row = i) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) { Text(p.s("name"), fontWeight = FontWeight.SemiBold); Text("${p.s("source")} · ${p.s("scope")}", color = muted(), fontSize = 12.sp) }
                        Switch(p.b("enabled"), { on -> AppState.scope.launchSafe {
                            if (!on && p.b("os") && !AppState.confirmBiometric("Turn off ${p.s("name")}, part of $osName")) return@launchSafe
                            AppState.nodeApi("POST", "/api/startup/action", jobj("id" to p.s("id"), "enable" to on)); AppState.toast(if (on) "Enabled" else "Disabled") } },
                            enabled = AppState.can("services.control") && !p.b("locked"))
                    }
                }
            }
        }
    }
    target?.let { (kind, p) ->
        if (kind == "proc") FormDialog("${p.s("name")} · PID ${p.i("pid")}", listOf(Field("a", "Action", "select", "kill", listOf("restart" to "Restart", "kill" to "End task", "tree" to "End process tree", "priority" to "Change priority")),
            Field("v", "Priority", "select", "normal", listOf("idle" to "Low", "below" to "Below normal", "normal" to "Normal", "above" to "Above normal", "high" to "High"))), "Apply", onDismiss = { target = null }) { v ->
            if (v["a"] != "priority" && !AppState.confirmBiometric("${v["a"]} ${p.s("name")}")) return@FormDialog
            AppState.nodeApi("POST", "/api/processes/action", jobj("pid" to p.i("pid"), "action" to v["a"], "value" to v["v"])); AppState.toast("Done")
        } else FormDialog(p.s("display"), listOf(Field("a", "Action", "select", if (p.s("state") == "running") "restart" else "start",
            listOf("start" to "Start", "stop" to "Stop", "restart" to "Restart", "startType" to "Change startup type", "pin" to (if (p.s("name") in pins) "Unpin" else "Pin to the top"))),
            Field("t", "Startup type", "select", p.s("start"), listOf("auto" to "Automatic", "delayed" to "Automatic (delayed)", "manual" to "Manual", "disabled" to "Disabled"))), "Apply", onDismiss = { target = null }) { v ->
            if (v["a"] == "pin") {
                val all = AppState.prefs.optJSONObject("pins") ?: JSONObject()
                val l = all.a(AppState.node).strs().toMutableList(); if (p.s("name") in l) l.remove(p.s("name")) else l.add(p.s("name"))
                all.put(AppState.node, AppState.jsonArr(l)); AppState.prefs = JSONObject(AppState.prefs.put("pins", all).toString()); AppState.savePrefs()
            } else {
                if (v["a"] == "stop" && !AppState.confirmBiometric("Stop ${p.s("display")}")) return@FormDialog
                AppState.nodeApi("POST", "/api/services/action", jobj("name" to p.s("name"), "action" to v["a"], "start" to v["t"])); AppState.toast("Done")
            }
        }
    }
}

// ---------- Tools ----------

@Composable
fun ToolsScreen() {
    var tab by remember { mutableStateOf("diag") }
    var host by remember { mutableStateOf("") }
    var port by remember { mutableStateOf("") }
    var out by remember { mutableStateOf("") }
    var scripts by remember { mutableStateOf<List<JSONObject>>(emptyList()) }
    var events by remember { mutableStateOf<List<JSONObject>>(emptyList()) }
    var upd by remember { mutableStateOf(JSONObject()) }
    var lan by remember { mutableStateOf<List<JSONObject>>(emptyList()) }
    var run by remember { mutableStateOf<JSONObject?>(null) }
    fun go(block: suspend () -> String) = AppState.scope.launchSafe { out = "Running…"; out = try { block() } catch (e: Exception) { e.message ?: "" } }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        item { NodeChips() }
        val caps = AppState.nodeObj()?.a("caps")?.strs() ?: emptyList()
        item { Tabs(listOf("diag" to "Diagnostics", "speed" to "Speed test", "lan" to "LAN scan", "scripts" to "Scripts", "logs" to "Logs").filter { it.first != "logs" || "eventlog" in caps || "updates" in caps }, tab) { tab = it; out = "" } }
        when (tab) {
            "speed" -> item { SpeedTestPanel() }
            "diag" -> {
                item {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        OutlinedTextField(host, { host = it }, label = { Text("Host or address") }, singleLine = true, modifier = Modifier.weight(1f),
                            keyboardOptions = androidx.compose.foundation.text.KeyboardOptions(keyboardType = androidx.compose.ui.text.input.KeyboardType.Uri))
                        FieldButton("Ping", host.isNotBlank()) { go { AppState.nodeApi("POST", "/api/tools/ping", jobj("host" to host, "count" to 4)).s("output") } }
                    }
                }
                item {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        OutlinedButton({ go { AppState.nodeApi("POST", "/api/tools/trace", jobj("host" to host)).s("output") } }, Modifier.weight(1f), enabled = host.isNotBlank()) { Text("Trace route") }
                        OutlinedButton({ go { val r = AppState.nodeApi("POST", "/api/tools/dns", jobj("name" to host)); if (r.b("ok")) r.a("results").strs().joinToString("\n") else r.s("detail") } }, Modifier.weight(1f), enabled = host.isNotBlank()) { Text("Look up name") }
                    }
                }
                item {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        OutlinedTextField(port, { port = it.filter { c -> c.isDigit() } }, label = { Text("Port") }, singleLine = true, modifier = Modifier.weight(1f),
                            keyboardOptions = androidx.compose.foundation.text.KeyboardOptions(keyboardType = androidx.compose.ui.text.input.KeyboardType.Number))
                        FieldButton("Check", host.isNotBlank() && port.isNotBlank()) { go { val r = AppState.nodeApi("POST", "/api/tools/port", jobj("host" to host, "port" to (port.toIntOrNull() ?: 0))); if (r.b("open")) "Open · ${r.l("ms")} ms ${r.s("service")}" else "Closed or unreachable · ${r.s("detail")}" } }
                        FieldButton("Scan all", host.isNotBlank(), outlined = true) { go { val r = AppState.nodeApi("POST", "/api/tools/scan", jobj("host" to host)); r.a("open").objs().joinToString("\n") { "${it.i("port")}  ${it.s("service")}" }.ifEmpty { "No common port answered" } } }
                    }
                }
            }
            "lan" -> {
                item { Button({ AppState.scope.launchSafe { out = "Scanning… about 10 seconds"; lan = AppState.nodeApi("POST", "/api/tools/lanscan").a("devices").objs(); out = "" } }) { Text("Scan the network") } }
                itemsIndexed(lan) { i, d -> Card(padding = 12, row = i) { KV(d.s("label").ifEmpty { d.s("name").ifEmpty { "Unknown device" } }, d.s("ip")); Text("${d.s("mac")} ${d.s("vendor")} ${d.s("kind")}", color = muted(), fontSize = 12.sp)
                    // 0.9.3: what NetBIOS, mDNS and the router's DHCP/DNS (dnsmasq) call it
                    val src = listOf("dhcp" to "DHCP", "mdns" to "mDNS", "netbios" to "NetBIOS", "dns" to "DNS").filter { d.s(it.first).isNotEmpty() }.joinToString(" · ") { "${it.second} ${d.s(it.first)}" }
                    if (src.isNotEmpty()) Text(src, color = muted(), fontSize = 11.sp) } }
            }
            "scripts" -> {
                item { Button({ AppState.scope.launchSafe { scripts = AppState.api("GET", "/api/scripts").a("scripts").objs() } }) { Text("Load saved scripts") } }
                itemsIndexed(scripts) { i, s ->
                    val sc = s.o("script")
                    Card(padding = 12, row = i) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Column(Modifier.weight(1f)) { Text(sc.s("name"), fontWeight = FontWeight.SemiBold); Text("Runs as ${if (sc.s("runAs") == "user") "the signed-in user" else "the system"}", color = muted(), fontSize = 12.sp) }
                            if (AppState.can("scripts.run")) TextButton({ run = s }) { Text("Run") }
                        }
                    }
                }
            }
            "logs" -> {
                item {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        if ("eventlog" in caps) Button({ AppState.scope.launchSafe { events = AppState.nodeApi("GET", "/api/eventlog?level=warning&hours=24").a("events").objs() } }) { Text("Event Log (24 h)") }
                        if ("updates" in caps) Button({ AppState.scope.launchSafe { upd = AppState.nodeApi("GET", "/api/updates") } }) { Text("Updates") }
                    }
                }
                if (upd.length() > 0) item {
                    Card(padding = 12) {
                        if (upd.b("checking")) Text("Still checking for updates. Give it a minute.") else {
                            KV("Pending updates", upd.i("pending").toString()); KV("Restart required", if (upd.b("rebootRequired")) "Yes" else "No")
                            if (upd.s("lastInstall").isNotEmpty()) KV("Last installed", upd.s("lastInstall"))
                            upd.a("titles").strs().take(8).forEach { Text("• $it", fontSize = 12.sp) }
                        }
                    }
                }
                itemsIndexed(events) { i, e -> Card(padding = 12, row = i) {
                    val ctx = androidx.compose.ui.platform.LocalContext.current
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text("${e.s("level")} · ${e.s("source")}", fontWeight = FontWeight.SemiBold, color = if (e.s("level").contains("rror") || e.s("level").contains("ritical")) crit() else warnC(), modifier = Modifier.weight(1f))
                        // copy one event, whole (0.6.8)
                        TextButton({
                            (ctx.getSystemService(android.content.Context.CLIPBOARD_SERVICE) as android.content.ClipboardManager).setPrimaryClip(android.content.ClipData.newPlainText("event",
                                "${whenStr(e.l("time"))} · ${e.s("level")} · ${e.s("source")}${if (e.s("id").isNotEmpty()) " · event " + e.s("id") else ""}\n${e.s("message")}"))
                            AppState.toast("Copied")
                        }) { Text("Copy") }
                    }
                    Text(whenStr(e.l("time")), color = muted(), fontSize = 12.sp); Text(e.s("message").take(300), fontSize = 13.sp) } }
            }
        }
        if (out.isNotEmpty()) item { Card(padding = 12) { Text(out, fontFamily = FontFamily.Monospace, fontSize = 12.sp) } }
    }
    run?.let { s ->
        val sc = s.o("script")
        FormDialog("Run ${sc.s("name")}", sc.a("params").objs().map { Field(it.s("name"), it.s("label").ifEmpty { it.s("name") }, "text", it.s("default")) }, "Run",
            "Runs on ${AppState.nodeName(AppState.node)}.", onDismiss = { run = null }) { v ->
            if (!AppState.confirmBiometric("Run ${sc.s("name")}")) return@FormDialog
            out = "Running ${sc.s("name")}…"
            val r = AppState.nodeApi("POST", "/api/scripts/run", jobj("id" to s.s("id"), "params" to JSONObject(v)))
            out = r.s("output") + if (r.s("error").isNotEmpty()) "\n" + r.s("error") else ""
        }
    }
}

// ---------- notifications ----------

object Notes {
    var list by mutableStateOf<List<JSONObject>>(emptyList())
    /** The alerts in a server answer that were not dismissed on this phone, newest first. */
    fun visible(r: JSONObject): List<JSONObject> {
        val hidden = Store.str("notes.hidden", "").split(',').filter { it.isNotEmpty() }.toSet()
        val before = Store.long("notes.before")
        return r.a("notes").objs().filter { it.s("id") !in hidden && it.l("t") > before && it.s("key") !in ackedNow }
    }
    suspend fun poll() {
        val r = AppState.api("GET", "/api/notifications")
        list = visible(r)
        PushService.show(AppState.ctx, list)
        acked = r.a("acked").objs()
        ackedNow = emptySet()
        val seen = Store.long("notes.seen")
        AppState.notesUnseen = list.count { it.l("t") > seen }
        // a power action this app asked for, cancelled at the PC with an answer (0.7.0): a popup
        val shown = Store.str("notes.popped", "").split(',').toSet()
        list.firstOrNull { it.s("type") == "power_cancelled" && it.s("client") == clientId() && it.s("id") !in shown && System.currentTimeMillis() / 1000 - it.l("t") < 3600 }?.let {
            Store.putStr("notes.popped", (shown + it.s("id")).filter { x -> x.isNotEmpty() }.takeLast(50).joinToString(","))
            popup = it
        }
    }
    /** Alerts this account acknowledged (0.8.6): the server hides them and their repeats on every device until they change. */
    var acked by mutableStateOf<List<JSONObject>>(emptyList())
    /** Keys acknowledged here, hidden at once while the server catches up. */
    private var ackedNow = emptySet<String>()
    suspend fun ack(n: JSONObject) {
        val k = n.s("key"); if (k.isEmpty()) return
        ackedNow = ackedNow + k
        list = list.filter { it.s("key") != k }
        PushService.show(AppState.ctx, list)
        AppState.notesUnseen = 0
        try {
            AppState.api("POST", "/api/notifications/ack", jobj("key" to k, "type" to n.s("type"), "node" to n.s("node"), "title" to n.s("title"), "body" to n.s("body"), "level" to n.s("level")))
            AppState.toast("Acknowledged. Its repeats stay hidden on all your devices until it changes.")
        } catch (e: Exception) { AppState.toast(e.message ?: "Not saved") }
    }
    suspend fun unack(key: String) {
        acked = acked.filter { it.s("key") != key }
        try { AppState.api("POST", "/api/notifications/ack", jobj("unack" to key)); AppState.toast("Shown again."); poll() } catch (e: Exception) { AppState.toast(e.message ?: "Not saved") }
    }
    /** The note shown as a popup, if any. */
    var popup by mutableStateOf<JSONObject?>(null)
    /** This app's own name for the power actions it sends, so their answers come back here. */
    fun clientId(): String = Store.str("client.id").ifEmpty { ("a" + java.util.UUID.randomUUID().toString().replace("-", "").take(12)).also { Store.putStr("client.id", it) } }
    /** Dismisses one notification (or all) for this account, on every device; also kept on the phone. */
    suspend fun dismiss(id: String?) {
        if (id == null) { Store.putLong("notes.before", System.currentTimeMillis() / 1000); Store.putStr("notes.hidden", ""); list = emptyList() }
        else {
            Store.putStr("notes.hidden", (Store.str("notes.hidden", "").split(',').filter { it.isNotEmpty() } + id).takeLast(300).joinToString(","))
            list = list.filter { it.s("id") != id }
        }
        PushService.show(AppState.ctx, list)
        AppState.notesUnseen = 0
        try { AppState.api("POST", "/api/notifications/read", if (id == null) jobj("all" to true) else jobj("ids" to org.json.JSONArray(listOf(id)))) } catch (_: Exception) {}
    }
}

@OptIn(androidx.compose.material3.ExperimentalMaterial3Api::class)
@Composable
fun NotesScreen() {
    var showAcked by remember { mutableStateOf(false) }
    Every(15000) { Notes.poll(); Store.putLong("notes.seen", System.currentTimeMillis() / 1000); AppState.notesUnseen = 0 }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = androidx.compose.foundation.layout.PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        if (Notes.list.isNotEmpty()) item {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("Swipe a notification away, or tap ✕", color = muted(), fontSize = 12.sp, modifier = Modifier.weight(1f))
                androidx.compose.material3.TextButton({ AppState.scope.launchSafe { Notes.dismiss(null) } }) { Text("Clear all") }
            }
        }
        items(Notes.list, key = { it.s("id") }) { n ->
            val st = androidx.compose.material3.rememberSwipeToDismissBoxState(confirmValueChange = { v ->
                if (v != androidx.compose.material3.SwipeToDismissBoxValue.Settled) { AppState.scope.launchSafe { Notes.dismiss(n.s("id")) }; true } else false })
            androidx.compose.material3.SwipeToDismissBox(st, backgroundContent = {}, modifier = Modifier.animateItem()) {
                Card(padding = 12) {
                    Row(verticalAlignment = Alignment.Top) {
                        Column(Modifier.weight(1f)) {
                            Text(n.s("title"), fontWeight = FontWeight.SemiBold, color = if (n.s("level") == "info") androidx.compose.ui.graphics.Color.Unspecified else warnC())
                            Text(n.s("body"), fontSize = 14.sp)
                            Text("${AppState.nodeName(n.s("node"))} · ${ago(n.l("t"))}", color = muted(), fontSize = 12.sp)
                            if (n.s("type") == "unexpected_wake") AppState.nodes().find { it.s("name") == n.s("node") || it.s("id") == n.s("node") }?.let { WakeTasksLink(it) }
                        }
                        if (n.s("key").isNotEmpty()) androidx.compose.material3.IconButton({ AppState.scope.launchSafe { Notes.ack(n) } }, Modifier.size(32.dp)) {
                            Icon(androidx.compose.material.icons.Icons.Outlined.Check, "Acknowledge: hide it and its repeats until it changes", Modifier.size(18.dp), tint = muted())
                        }
                        androidx.compose.material3.IconButton({ AppState.scope.launchSafe { Notes.dismiss(n.s("id")) } }, Modifier.size(32.dp)) {
                            Icon(androidx.compose.material.icons.Icons.Outlined.Close, "Dismiss", Modifier.size(18.dp), tint = muted())
                        }
                    }
                }
            }
        }
        if (Notes.list.isEmpty()) item { Empty("Nothing new.") }
        if (Notes.acked.isNotEmpty()) {
            item { Text("✓ hides an alert and its repeats on all your devices until it changes.", color = muted(), fontSize = 12.sp) }
            item {
                androidx.compose.material3.TextButton({ showAcked = !showAcked }) { Text((if (showAcked) "Hide acknowledged" else "Acknowledged") + " (${Notes.acked.size})") }
            }
            if (showAcked) items(Notes.acked, key = { "ack-" + it.s("key") }) { k ->
                Card(padding = 12) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(k.s("title"), fontWeight = FontWeight.SemiBold, color = muted())
                            Text(k.s("body"), fontSize = 14.sp, color = muted())
                            Text("${AppState.nodeName(k.s("node"))} · acknowledged ${ago(k.l("t"))}" + (if (k.i("repeats") > 0) " · repeated ${k.i("repeats")}× since, last ${ago(k.l("last"))}" else ""), color = muted(), fontSize = 12.sp)
                        }
                        androidx.compose.material3.TextButton({ AppState.scope.launchSafe { Notes.unack(k.s("key")) } }) { Text("Show again") }
                    }
                }
            }
        }
    }
}


/** Backups (0.7.6): phone backup, folder sync and website backup under Backups. */
@Composable
fun BackupsScreen(start: String) {
    val tabs = buildList {
        if (AppState.canAny("files.write")) add("phone" to "Phone backup")
        if (AppState.canAny("files.transfer")) add("sync" to "Folder sync")
        add("web" to "Website backup")
    }
    var tab by remember { mutableStateOf(start.takeIf { s -> tabs.any { it.first == s } } ?: tabs.firstOrNull()?.first ?: "web") }
    Column(Modifier.fillMaxSize()) {
        if (tabs.size > 1) Box(Modifier.padding(horizontal = 12.dp)) { Tabs(tabs, tab) { tab = it } }
        Box(Modifier.weight(1f)) {
            when (tab) {
                "sync" -> FolderSyncScreen()
                "web" -> WebsitesScreen()
                else -> PhoneBackupScreen()
            }
        }
    }
}
