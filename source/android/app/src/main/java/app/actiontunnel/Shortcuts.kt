package app.actiontunnel

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Cable
import androidx.compose.material.icons.outlined.ChevronRight
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONArray
import org.json.JSONObject

// Shortcuts (0.6.5): addons (qBittorrent, DSM…) pinned by the user. The same list as the
// shortcut bar of the Windows app and the web interface, saved with the account. On the phone
// they stay out of the way: a small tab on the right edge opens them, and a shortcut opens the
// addon's page.

object Shortcuts {
    /** the addon to show when the Addons page opens from a shortcut */
    var focus by mutableStateOf("")
    /** the cluster's addons, as last fetched (0.7.5: the apps footer offers each one) */
    var list by mutableStateOf<List<JSONObject>>(emptyList())
    fun addons() = list
    suspend fun fetch() { try { list = AppState.api("GET", "/api/connectors").a("connectors").objs() } catch (_: Exception) {} }
    fun pinned(): List<String> = AppState.prefs.optJSONArray("shortcuts")?.strs() ?: emptyList()
    fun save(l: List<String>) {
        AppState.prefs = JSONObject(AppState.prefs.put("shortcuts", JSONArray(l)).toString())
        AppState.savePrefs()
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
fun ShortcutEdge(modifier: Modifier = Modifier) {
    if (!AppState.canAny("connectors.view")) return
    var open by remember { mutableStateOf(false) }
    var addons by remember { mutableStateOf<List<JSONObject>>(emptyList()) }
    var picking by remember { mutableStateOf(false) }
    var removing by remember { mutableStateOf<JSONObject?>(null) }
    Every(60_000, open) { if (open || addons.isEmpty()) try { addons = AppState.api("GET", "/api/connectors").a("connectors").objs() } catch (_: Exception) {} }
    val line = MaterialTheme.colorScheme.outline
    val shape = RoundedCornerShape(topStart = 14.dp, bottomStart = 14.dp)
    Column(modifier.clip(shape).background(MaterialTheme.colorScheme.surface).border(1.dp, line.copy(alpha = 0.5f), shape).padding(vertical = 4.dp),
        horizontalAlignment = Alignment.CenterHorizontally) {
        // closed it is as narrow as the margin beside the cards, so it covers no values (taps near it still count)
        Box(Modifier.size(width = if (open) 72.dp else 16.dp, height = if (open) 44.dp else 60.dp).clickable { open = !open }, contentAlignment = Alignment.Center) {
            Icon(if (open) Icons.Outlined.ChevronRight else Icons.Outlined.Cable, if (open) "Hide shortcuts" else "Shortcuts", Modifier.size(if (open) 18.dp else 13.dp), tint = muted())
        }
        if (open) Column(Modifier.width(72.dp).verticalScroll(rememberScrollState()).padding(bottom = 8.dp), horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Shortcuts.pinned().mapNotNull { id -> addons.find { it.s("id") == id } }.forEach { c ->
                val asleep = AppState.nodeObj(c.s("host"))?.b("online") == false
                Column(horizontalAlignment = Alignment.CenterHorizontally) {
                    Box(Modifier.size(48.dp).clip(RoundedCornerShape(14.dp)).background(MaterialTheme.colorScheme.surfaceVariant)
                        .combinedClickable(onClick = { open = false; Shortcuts.focus = c.s("id"); AppState.go("more", "connectors") }, onLongClick = { removing = c }),
                        contentAlignment = Alignment.Center) {
                        if (c.s("type") == "qbittorrent") QbMark(34.dp, asleep)
                        else Text(c.s("name").split(" ").mapNotNull { it.firstOrNull()?.toString() }.joinToString("").take(2).uppercase(), fontWeight = FontWeight.Bold,
                            color = if (asleep) muted() else MaterialTheme.colorScheme.onSurface)
                    }
                    Text(c.s("name"), fontSize = 10.sp, color = muted(), maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.widthIn(max = 66.dp))
                }
            }
            // an empty shortcut: a rounded square with a +
            Box(Modifier.size(48.dp).clip(RoundedCornerShape(14.dp)).border(2.dp, line, RoundedCornerShape(14.dp)).clickable { picking = true }, contentAlignment = Alignment.Center) {
                Icon(Icons.Outlined.Add, "Add a shortcut", tint = muted())
            }
        }
    }
    if (picking) {
        val free = addons.filter { it.s("id") !in Shortcuts.pinned() }
        AppDialog(onDismissRequest = { picking = false }, title = { Text("Add a shortcut") }, text = {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                if (free.isEmpty()) Text(if (addons.isEmpty()) "No addons yet. Add one (such as qBittorrent) in the Windows app or the web interface, then pin it here." else "Every addon already has a shortcut.", color = muted())
                free.forEach { c ->
                    Text(c.s("name") + " · " + c.s("hostName"), Modifier.clickable { Shortcuts.save(Shortcuts.pinned() + c.s("id")); picking = false }.padding(vertical = 10.dp))
                }
            }
        }, confirmButton = { TextButton({ picking = false }) { Text("Close") } })
    }
    removing?.let { c ->
        AppDialog(onDismissRequest = { removing = null }, title = { Text("Remove ${c.s("name")}?") }, text = { Text("Only the shortcut goes; the addon stays.") },
            confirmButton = { TextButton({ Shortcuts.save(Shortcuts.pinned() - c.s("id")); removing = null }) { Text("Remove") } },
            dismissButton = { TextButton({ removing = null }) { Text("Cancel") } })
    }
}

/** qBittorrent's mark (0.6.8): a blue disc with "qb", on its shortcut and addon screen. */
@Composable
fun QbMark(size: androidx.compose.ui.unit.Dp, dim: Boolean = false) {
    Box(Modifier.size(size).clip(androidx.compose.foundation.shape.CircleShape)
        .background(androidx.compose.ui.graphics.Color(0xFF3B7DD8).copy(alpha = if (dim) 0.5f else 1f)), contentAlignment = Alignment.Center) {
        Text("qb", color = androidx.compose.ui.graphics.Color.White, fontWeight = FontWeight.Bold, fontSize = (size.value * 0.42f).sp)
    }
}
