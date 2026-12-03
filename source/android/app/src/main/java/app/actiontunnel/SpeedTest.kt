package app.actiontunnel

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import androidx.compose.ui.unit.dp
import org.json.JSONObject

/**
 * Speed test between two devices (0.7.6, as in Tools on the web): latency, then the bytes from
 * the source to the destination and, if asked, back. The test runs on the destination.
 */
@Composable
fun SpeedTestPanel() {
    val online = AppState.nodes().filter { it.b("online") }
    var src by remember { mutableStateOf(online.firstOrNull { it.s("id") != AppState.node }?.s("id") ?: "") }
    var mb by remember { mutableStateOf(200) }
    var up by remember { mutableStateOf(true) }
    var t by remember { mutableStateOf<JSONObject?>(null) }
    var busy by remember { mutableStateOf(false) }
    var err by remember { mutableStateOf("") }
    val dst = AppState.node
    fun nm(id: String) = AppState.nodeObj(id)?.s("name") ?: id
    val bytesUnits = AppState.prefs.s("units") == "bytes"
    fun rate(v: Double) = if (bytesUnits) "%.1f MB/s".format(v / 8) else if (v < 10) "%.1f Mb/s".format(v) else "${v.toInt()} Mb/s"
    Card(padding = 12) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("Speed between devices", fontWeight = FontWeight.SemiBold)
            Text("Measures how fast ${nm(dst)} (chosen above) gets data from the device below, over the way the cluster really uses.", color = muted(), fontSize = 12.sp)
            Text("From", fontSize = 12.sp, color = muted())
            Tabs(online.filter { it.s("id") != dst }.map { it.s("id") to it.s("name") }, src) { src = it }
            Text("Amount", fontSize = 12.sp, color = muted())
            Tabs(listOf("50" to "50 MB", "200" to "200 MB", "1000" to "1 GB"), mb.toString()) { mb = it.toInt() }
            Row(verticalAlignment = Alignment.CenterVertically) { Checkbox(up, { up = it }); Text("Also measure the other way", fontSize = 13.sp) }
            Button({
                busy = true; err = ""; t = JSONObject().put("phase", "latency")
                AppState.scope.launchSafe {
                    try {
                        val r = AppState.api("POST", "/api/tools/speed", jobj("target" to src, "mb" to mb, "up" to up), dst)
                        while (true) {
                            kotlinx.coroutines.delay(500)
                            val x = AppState.api("GET", "/api/tools/speed?id=" + r.s("id"), null, dst); t = x
                            if (x.s("phase") == "done" || x.s("phase") == "error") break
                        }
                    } catch (e: Exception) { err = e.message ?: "" } finally { busy = false }
                }
            }, enabled = !busy && src.isNotEmpty() && src != dst) { Text(if (busy) "Testing…" else "Start the test") }
            t?.let { x ->
                val ph = x.s("phase")
                Text(when (ph) { "latency" -> "Checking latency and the route…"; "download" -> "${nm(src)} › ${nm(dst)}"; "upload" -> "${nm(dst)} › ${nm(src)} (the other way)"; "done" -> "Done"; else -> "Stopped" }, fontWeight = FontWeight.Medium)
                if (ph == "download" || ph == "upload") {
                    val tot = x.optLong("total"); val b = x.optLong("bytes")
                    LinearProgressIndicator(progress = { if (tot > 0) (b.toFloat() / tot).coerceIn(0f, 1f) else 0f }, modifier = Modifier.fillMaxWidth())
                    Text("${bytes(b)} of ${bytes(tot)} · ${rate(x.optDouble("mbps"))}", fontSize = 12.sp, color = muted())
                }
                if (x.optDouble("latencyMs") > 0) Text("Latency: %.1f ms".format(x.optDouble("latencyMs")), fontSize = 13.sp)
                if (x.optDouble("down") > 0) Text("${nm(src)} › ${nm(dst)}: ${rate(x.optDouble("down"))}", fontSize = 18.sp, fontWeight = FontWeight.SemiBold)
                if (x.optDouble("up") > 0) Text("${nm(dst)} › ${nm(src)}: ${rate(x.optDouble("up"))}", fontSize = 18.sp, fontWeight = FontWeight.SemiBold)
                x.a("route").objs().takeIf { it.isNotEmpty() }?.let { rt ->
                    Text("Route", fontSize = 12.sp, fontWeight = FontWeight.Medium)
                    rt.forEach { h -> Text("${h.s("from")} › ${h.s("to")} · ${h.s("kind")}${if (h.s("addr").isNotEmpty()) " · " + h.s("addr") else ""}", fontSize = 12.sp, color = muted()) }
                }
                if (x.s("error").isNotEmpty()) Text(x.s("error"), color = if (ph == "error") crit() else warnC(), fontSize = 13.sp)
            }
            if (err.isNotEmpty()) Text(err, color = crit(), fontSize = 13.sp)
        }
    }
}
