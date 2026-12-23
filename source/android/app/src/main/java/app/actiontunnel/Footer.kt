package app.actiontunnel

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Chat
import androidx.compose.material.icons.automirrored.outlined.CompareArrows
import androidx.compose.material.icons.automirrored.outlined.ShowChart
import androidx.compose.material.icons.automirrored.outlined.ViewList
import androidx.compose.material.icons.outlined.AccountTree
import androidx.compose.material.icons.outlined.AdminPanelSettings
import androidx.compose.material.icons.outlined.ArrowDownward
import androidx.compose.material.icons.outlined.ArrowUpward
import androidx.compose.material.icons.outlined.Build
import androidx.compose.material.icons.outlined.Cable
import androidx.compose.material.icons.outlined.Cloud
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.material.icons.outlined.Download
import androidx.compose.material.icons.outlined.MoreHoriz
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.height
import androidx.compose.ui.draw.drawBehind
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Home
import androidx.compose.material.icons.outlined.Mic
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.PhotoLibrary
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Shield
import androidx.compose.material.icons.outlined.Sync
import androidx.compose.material.icons.outlined.Tune
import androidx.compose.material3.Checkbox
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONArray

/** Something the footer can hold: a screen of the app, or one addon. */
data class FooterApp(val key: String, val label: String, val icon: ImageVector, val open: () -> Unit)

/**
 * The apps footer (0.7.5): a bar above the navigation that opens with a tap, holding the screens
 * and addons the person chose, in their order. Edit (the pencil) picks and orders them. Kept on
 * the phone.
 */
object Footer {
    var open by mutableStateOf(Store.bool("footerOpen", false))
    var keys by mutableStateOf(load())
    private fun load(): List<String> = try { JSONArray(Store.str("footerApps", "")).let { a -> (0 until a.length()).map { a.getString(it) } } }
        catch (_: Exception) { listOf("clip", "vpn", "voice", "remote", "backup") }
    fun save(l: List<String>) { keys = l; Store.putStr("footerApps", JSONArray(l).toString()) }
    fun toggle() { open = !open; Store.putBool("footerOpen", open) }

    /** Every app the person may use, the screens first, then each addon. */
    fun catalog(): List<FooterApp> {
        fun more(k: String) = { AppState.go("more", k) }
        val l = mutableListOf(
            FooterApp("home", "Home", Icons.Outlined.Home) { AppState.go("home") },
            FooterApp("monitor", "Monitor", Icons.AutoMirrored.Outlined.ShowChart) { AppState.go("monitor") },
            FooterApp("files", "Files", Icons.Outlined.Folder) { AppState.go("files") },
            FooterApp("cloud", "Storage", Icons.Outlined.Cloud) { AppState.go("cloud") },
            FooterApp("clip", "Clipboard", Icons.Outlined.ContentPaste, more("clip")),
            FooterApp("transfers", "Transfers", Icons.AutoMirrored.Outlined.CompareArrows, more("transfers")),
            FooterApp("activities", "Chat", Icons.AutoMirrored.Outlined.Chat, more("activities")),
            FooterApp("voice", "Voice", Icons.Outlined.Mic, more("voice")),
            FooterApp("map", "Network map", Icons.Outlined.AccountTree, more("map")),
            FooterApp("vpn", "VPN", Icons.Outlined.Shield, more("vpn")),
            FooterApp("notes", "Alerts", Icons.Outlined.Notifications, more("notes")),
            FooterApp("deploy", "Deployment", Icons.Outlined.Download, more("deploy")),
            FooterApp("settings", "Settings", Icons.Outlined.Settings, more("settings")),
        )
        if (!AppState.allows("clip.use")) l.removeAll { it.key == "clip" }
        if (!AppState.allows("chat.use") && !AppState.allows("watch.use")) l.removeAll { it.key == "activities" }
        if (!AppState.allows("voice.use")) l.removeAll { it.key == "voice" }
        if (AppState.canAny("files.write") && AppState.allows("backups.own")) l += FooterApp("backup", "Backups", Icons.Outlined.PhotoLibrary, more("backups"))
        if (AppState.canAny("files.transfer")) l += FooterApp("fsync", "Folder sync", Icons.Outlined.Sync, more("fsync"))
        if (AppState.canAny("remote.desktop")) l += FooterApp("remote", "Remote", Icons.Outlined.DesktopWindows, more("remote"))
        if (AppState.canAny("devices.config")) l += FooterApp("devices", "Devices", Icons.Outlined.Tune, more("devices"))
        if (AppState.canAny("procs.view") || AppState.canAny("services.view")) l += FooterApp("tasks", "Tasks", Icons.AutoMirrored.Outlined.ViewList, more("tasks"))
        if (AppState.canAny("net.diag") || AppState.canAny("scripts.run")) l += FooterApp("tools", "Tools", Icons.Outlined.Build, more("tools"))
        if (AppState.canAny("users.manage") || AppState.canAny("devices.pair")) l += FooterApp("admin", "Admin", Icons.Outlined.AdminPanelSettings, more("admin"))
        if (AppState.canAny("connectors.view")) {
            l += FooterApp("connectors", "Addons", Icons.Outlined.Cable, more("connectors"))
            Shortcuts.addons().forEach { c -> l += FooterApp("addon:" + c.s("id"), c.s("name"), Icons.Outlined.Cable) { Shortcuts.focus = c.s("id"); AppState.go("more", "connectors") } }
        }
        return l
    }
}

/** Where the bar's top edge runs under the tab (0.7.7); 0.7.8: tall enough for "Apps" uncut. */
internal val TAB_LINE = 24.dp

@Composable
fun AppFooter() {
    var edit by remember { mutableStateOf(false) }
    androidx.compose.runtime.LaunchedEffect(AppState.site.s("siteId")) { if (AppState.canAny("connectors.view")) Shortcuts.fetch() }
    val all = Footer.catalog()
    val chosen = Footer.keys.mapNotNull { k -> all.find { it.key == k } }
    val edge = MaterialTheme.colorScheme.outline
    val face = MaterialTheme.colorScheme.surface
    // 0.7.7: the handle is a folder tab sticking up out of the bar's top edge, not a solid strip;
    // the edit button is three dots at the far right, a border along the top (around the tab) and bottom
    Column(Modifier.fillMaxWidth().drawBehind {
        val w = 1.dp.toPx()
        val line = TAB_LINE.toPx() - w / 2
        // 0.9.4: closed, only the tab shows; no strip of the drawer along the bottom
        if (!Footer.open) return@drawBehind
        drawRect(face, androidx.compose.ui.geometry.Offset(0f, line), androidx.compose.ui.geometry.Size(size.width, size.height - line))
        drawLine(edge, androidx.compose.ui.geometry.Offset(0f, size.height - w / 2), androidx.compose.ui.geometry.Offset(size.width, size.height - w / 2), w)
    }) {
        // the handle: always there. 0.7.8: only the tab itself opens or closes the footer (not the
        // line out to the screen's edges); it widens when open to hold the three dots that
        // choose the apps, which show only then
        val tabW by androidx.compose.animation.core.animateDpAsState(if (Footer.open) 132.dp else 92.dp, label = "tabW")
        Box(Modifier.fillMaxWidth().height(TAB_LINE).drawBehind {
            val w = 1.dp.toPx(); val line = TAB_LINE.toPx() - w / 2; val top = w / 2
            val half = tabW.toPx() / 2; val slant = 14.dp.toPx(); val cx = size.width / 2
            val x0 = cx - half - slant; val x1 = cx - half; val x2 = cx + half; val x3 = cx + half + slant
            val tab = androidx.compose.ui.graphics.Path().apply {
                moveTo(x0, line)
                cubicTo(x0 + slant * 0.55f, line, x1 - slant * 0.45f, top, x1, top)
                lineTo(x2, top)
                cubicTo(x2 + slant * 0.45f, top, x3 - slant * 0.55f, line, x3, line)
            }
            // Fill all the way to size.height (below line) so no sliver of the page pokes through under the tab
            val fill = androidx.compose.ui.graphics.Path().apply {
                moveTo(x0, size.height)
                lineTo(x0, line)
                addPath(tab)
                lineTo(x3, size.height)
                close()
            }
            drawPath(fill, face)
            // closed: just the tab's own outline, not the drawer's top edge out to the screen's sides
            val outline = if (Footer.open) androidx.compose.ui.graphics.Path().apply { moveTo(0f, line); lineTo(x0, line); addPath(tab); lineTo(size.width, line) } else tab
            drawPath(outline, edge, style = androidx.compose.ui.graphics.drawscope.Stroke(w))
        }) {
            Row(Modifier.align(Alignment.TopCenter).width(tabW).height(TAB_LINE).clip(RoundedCornerShape(topStart = 10.dp, topEnd = 10.dp)),
                horizontalArrangement = Arrangement.Center, verticalAlignment = Alignment.CenterVertically) {
                Row(Modifier.weight(1f).fillMaxHeight().clickable(onClickLabel = if (Footer.open) "Hide apps" else "Show apps") { Footer.toggle() },
                    horizontalArrangement = Arrangement.Center, verticalAlignment = Alignment.CenterVertically) {
                    Icon(if (Footer.open) Icons.Outlined.ExpandMore else Icons.Outlined.ExpandLess, null, Modifier.size(16.dp), tint = muted())
                    Text("Apps", fontSize = 12.sp, lineHeight = 14.sp, maxLines = 1, softWrap = false, color = muted(), modifier = Modifier.padding(start = 2.dp))
                }
                if (Footer.open) Box(Modifier.size(width = 34.dp, height = TAB_LINE).clickable(onClickLabel = "Choose the apps") { edit = true }, contentAlignment = Alignment.Center) {
                    Icon(Icons.Outlined.MoreHoriz, "Choose the apps", Modifier.size(18.dp), tint = muted())
                }
            }
        }
        AnimatedVisibility(Footer.open) {
            Row(Modifier.fillMaxWidth().padding(start = 8.dp, end = 8.dp, bottom = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                Row(Modifier.weight(1f).horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    if (chosen.isEmpty()) Text("No apps chosen. Tap the three dots on the tab to add some.", color = muted(), fontSize = 12.sp, modifier = Modifier.padding(8.dp))
                    chosen.forEach { a ->
                        Column(Modifier.width(68.dp).clip(RoundedCornerShape(12.dp)).border(1.dp, MaterialTheme.colorScheme.outline, RoundedCornerShape(12.dp))
                            .clickable { a.open() }.padding(vertical = 6.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                            Icon(a.icon, null, Modifier.size(20.dp), tint = MaterialTheme.colorScheme.primary)
                            Text(a.label, fontSize = 10.sp, maxLines = 1, modifier = Modifier.padding(horizontal = 2.dp))
                        }
                    }
                }
            }
        }
    }
    if (edit) FooterEditDialog(all) { edit = false }
}

@Composable
fun FooterEditDialog(all: List<FooterApp>, onDone: () -> Unit) {
    var l by remember { mutableStateOf(Footer.keys.filter { k -> all.any { it.key == k } }) }
    AppDialog(onDone, title = { Text("Apps in the footer") },
        text = {
            Column(Modifier.heightIn(max = 460.dp).verticalScroll(rememberScrollState())) {
                Text("Tick the apps to keep at hand; the arrows set their order.", color = muted(), fontSize = 12.sp)
                (l.mapNotNull { k -> all.find { it.key == k } } + all.filter { it.key !in l }).forEach { a ->
                    val on = a.key in l; val i = l.indexOf(a.key)
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(on, { l = if (on) l - a.key else l + a.key })
                        Icon(a.icon, null, Modifier.size(18.dp), tint = if (on) MaterialTheme.colorScheme.primary else muted())
                        Text(a.label, Modifier.weight(1f).padding(start = 8.dp), fontWeight = if (on) FontWeight.Medium else FontWeight.Normal)
                        if (on) {
                            IconButton({ if (i > 0) l = l.toMutableList().also { it.add(i - 1, it.removeAt(i)) } }, Modifier.size(32.dp), enabled = i > 0) { Icon(Icons.Outlined.ArrowUpward, "Move up", Modifier.size(16.dp)) }
                            IconButton({ if (i < l.size - 1) l = l.toMutableList().also { it.add(i + 1, it.removeAt(i)) } }, Modifier.size(32.dp), enabled = i < l.size - 1) { Icon(Icons.Outlined.ArrowDownward, "Move down", Modifier.size(16.dp)) }
                        }
                    }
                }
            }
        },
        confirmButton = { TextButton({ Footer.save(l); onDone() }) { Text("Save") } },
        dismissButton = { TextButton(onDone) { Text("Cancel") } })
}
