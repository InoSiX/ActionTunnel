package app.actiontunnel

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.unit.dp
import org.json.JSONObject

/**
 * One picture or video of a phone backup. A picture opens in the viewer (pinch or double tap
 * to zoom) and a long press offers View, Download and Share; a video offers, on a tap, to
 * play it here, play it in another app or download it.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun PbMediaCell(dst: String, e: JSONObject, all: List<JSONObject> = emptyList()) {
    val name = e.s("name"); val loc = dst + "/" + e.s("path")
    val kind = FileView.kind(name)
    var menu by remember(loc) { mutableStateOf(false) }
    fun folder() = all.map { (dst + "/" + it.s("path")) to it.s("name") }
    Box(Modifier.fillMaxWidth().aspectRatio(1f).clip(RoundedCornerShape(8.dp)).background(MaterialTheme.colorScheme.surfaceVariant)
        .combinedClickable(onClick = { if (kind == "image") FileView.open(loc, name, folder()) else menu = true }, onLongClick = { menu = true }),
        contentAlignment = Alignment.Center) {
        RemoteThumb(loc, Modifier.fillMaxSize())
        DropdownMenu(menu, { menu = false }, Modifier.menuBorder()) {
            @Composable
            fun item(label: String, run: () -> Unit) = DropdownMenuItem({ Text(label) }, { menu = false; run() })
            val download = {
                Downloads.add(ctx = AppState.ctx, loc = loc, name = name, size = e.l("size"))
                AppState.toast("Downloading $name")
            }
            if (kind == "video") {
                item("Play") { MediaPlay.play(loc, name, folder()) }
                item("Play in another app") { AppState.scope.launchSafe { FileView.openExternal(AppState.ctx, loc, name) } }
                item("Download", download)
            } else {
                if (kind == "image") item("View") { FileView.open(loc, name, folder()) }
                item("Download", download)
                item("Share") { AppState.scope.launchSafe { FileView.share(AppState.ctx, loc, name) } }
            }
        }
    }
}
