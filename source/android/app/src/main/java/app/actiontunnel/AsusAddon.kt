package app.actiontunnel

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONObject

// The ASUS router addon's screen: Router Page in the title bar, then the router's figures and
// actions, then the devices it sees, rolled up, each with what it used.

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun AsusAddon(a: AddonCtx) {
    var confirm by remember { mutableStateOf<JSONObject?>(null) }
    var usageOf by remember { mutableStateOf<JSONObject?>(null) }
    AddonPage(a, actions = {
        if (a.connected && a.can) TextButton({ WebPage.addon(a.c) }) { Text("Router Page", maxLines = 1) }
    }) {
        val view = a.view
        val devices = view.a("items").objs()
        val hasUsage = devices.any { it.o("raw").has("down") }
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            item {
                Card {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text("Hosted by ${a.c.s("hostName")}", Modifier.weight(1f), color = muted(), fontSize = 12.sp)
                        Pill(cap(view.s("status", "…")), if (a.connected) good() else crit())
                    }
                    if (view.s("error").isNotEmpty()) Text(view.s("error"), color = crit(), fontSize = 13.sp)
                    if (view.s("status").isNotEmpty() && !a.connected) Text("Fix its address or password in the web interface (Addons).", color = muted(), fontSize = 12.sp)
                    view.a("tiles").objs().chunked(2).forEach { row -> Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) { row.forEach { Tile(it.s("label"), it.s("value"), Modifier.weight(1f)) } } }
                    // Router Page is in the title bar, and router backups have no window on the phone
                    if (a.connected && a.can) FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        view.a("actions").objs().filter { it.s("id") != "webui" && it.s("id") != "backups" }.forEach { x ->
                            OutlinedButton({ confirm = x }) { Text(x.s("label")) }
                        }
                    }
                }
            }
            if (devices.isNotEmpty()) item {
                Card(padding = 12) {
                    val online = devices.count { it.o("raw").b("online") }
                    Fold("asus.devices", "Connected devices", "$online online", closed = true) {
                        if (!hasUsage) Text("No usage figures. The router only records them while its Traffic Analyzer is on (Router Page); it shares usage data with Trend Micro.", color = muted(), fontSize = 12.sp)
                        devices.sortedWith(compareByDescending<JSONObject> { it.o("raw").b("online") }.thenByDescending { it.o("raw").d("down") + it.o("raw").d("up") }).forEach { d ->
                            val cells = d.o("cells")
                            Column(Modifier.fillMaxWidth().heightIn(min = 48.dp).clickable(enabled = hasUsage) { usageOf = d }.padding(vertical = 4.dp)) {
                                Text(cells.s("name"), fontWeight = FontWeight.SemiBold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                                Text(listOf(cells.s("ip"), cells.s("conn"), cells.s("state")).filter { it.isNotEmpty() }.joinToString(" · "), color = muted(), fontSize = 12.sp)
                                if (cells.s("usage").isNotEmpty()) Text(cells.s("usage") + "  in 24 h", fontSize = 12.sp)
                            }
                        }
                    }
                }
            }
        }
    }
    confirm?.let { x ->
        ConfirmDialog("${x.s("label")}?", x.s("confirm"), x.s("label"), danger = x.b("danger"), onDismiss = { confirm = null }) {
            a.act(x.s("id"), done = "Done"); confirm = null
        }
    }
    usageOf?.let { AsusUsageDialog(a.c, it) { usageOf = null } }
}

/** One device's programs over the last 24 hours, busiest first. */
@Composable
private fun AsusUsageDialog(c: JSONObject, device: JSONObject, onClose: () -> Unit) {
    var programs by remember { mutableStateOf<List<JSONObject>?>(null) }
    var err by remember { mutableStateOf("") }
    LaunchedEffect(device.s("id")) {
        try { programs = AppState.api("GET", "/api/connector/detail?id=${enc(c.s("id"))}&item=usage&tab=${enc(device.s("id"))}", null, c.s("host")).o("data").a("programs").objs() }
        catch (e: Exception) { err = e.message ?: "Could not ask the router" }
    }
    AppDialog(onDismissRequest = onClose, confirmButton = { TextButton(onClose) { Text("Close") } },
        title = { Text(device.o("cells").s("name")) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                val list = programs
                when {
                    err.isNotEmpty() -> Text(err, color = crit())
                    list == null -> Text("Asking the router…", color = muted())
                    list.isEmpty() -> Text("The router has no program figures for this device.", color = muted())
                    else -> list.forEach { p ->
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Text(p.s("name"), Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium)
                            Text("↓ ${bytes(p.d("down"))}  ↑ ${bytes(p.d("up"))}", color = muted(), fontSize = 12.sp)
                        }
                    }
                }
            }
        })
}
