package app.actiontunnel

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONObject

// 0.8.3: where the account is signed in (every device that answers), and password reset
// requests for user managers.

private fun sessWhat(s: JSONObject): String {
    val qr = if (s.s("how") == "qr") " (QR code)" else ""
    if (s.s("kind") == "app") {
        // 0.9.3: one entry per phone, whichever builds of the app signed in
        val apps = s.optJSONArray("apps")?.let { a -> (0 until a.length()).map { a.optString(it) } }?.filter { it.isNotEmpty() } ?: emptyList()
        val ver = if (apps.isNotEmpty()) " " + apps.joinToString(", ") else if (s.s("app").isNotEmpty()) " " + s.s("app") else ""
        return s.s("device").ifEmpty { "Phone" }.replace(Regex("\\s+\\(\\d+\\)$"), "") + " · Android app" + ver + qr
    }
    val ua = s.s("agent")
    val b = when { "Edg/" in ua -> "Edge"; "Chrome/" in ua -> "Chrome"; "Firefox/" in ua -> "Firefox"; "Safari/" in ua -> "Safari"; else -> "Browser" }
    val os = when { "Windows" in ua -> " on Windows"; "Android" in ua -> " on Android"; "iPhone" in ua || "iPad" in ua -> " on iOS"; "Mac OS" in ua -> " on macOS"; "Linux" in ua -> " on Linux"; else -> "" }
    return b + os + qr
}

@Composable
fun MySessionsCard() {
    var ver by remember { mutableIntStateOf(0) }
    var list by remember { mutableStateOf<List<JSONObject>?>(null) }
    var err by remember { mutableStateOf("") }
    var askOthers by remember { mutableStateOf(false) }
    Every(60_000, ver) {
        try { list = AppState.api("GET", "/api/me/sessions").a("sessions").objs(); err = "" } catch (e: Exception) { err = e.message ?: "" }
    }
    Card(padding = 12) {
        Text("Where you are signed in", fontWeight = FontWeight.SemiBold)
        Text("Each device keeps its own sign-ins. Devices that are asleep or off are not listed.", color = muted(), fontSize = 12.sp)
        if (err.isNotEmpty()) Text(err, color = crit(), fontSize = 13.sp)
        val l = list
        if (l == null && err.isEmpty()) Text("Loading…", color = muted(), fontSize = 13.sp)
        l?.forEach { s ->
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                Column(Modifier.weight(1f)) {
                    Text(sessWhat(s) + if (s.b("current")) " · this one" else "", fontSize = 14.sp, fontWeight = if (s.b("current")) FontWeight.SemiBold else FontWeight.Normal)
                    Text("On ${(listOf(s.s("nodeName")) + (s.optJSONArray("also")?.objs()?.map { it.s("nodeName") } ?: emptyList())).filter { it.isNotEmpty() }.distinct().joinToString(", ")} · ${s.s("ip")} · used ${ago(s.l("lastUsed"))}" + if (s.b("stay")) "" else " · until ${whenStr(s.l("expires"))}", color = muted(), fontSize = 12.sp)
                }
                if (!s.b("current")) TextButton({
                    AppState.scope.launchSafe {
                        AppState.api("POST", "/api/me/sessions/end", jobj("node" to s.s("node"), "id" to s.s("id"), "device" to if (s.s("kind") == "app") s.s("deviceId") else "",
                            "also" to org.json.JSONArray((s.optJSONArray("also")?.objs() ?: emptyList()).map { jobj("node" to it.s("node"), "id" to it.s("id"), "deviceId" to it.s("deviceId")) })))
                        AppState.toast("Signed out"); ver++
                    }
                }) { Text("Sign out", color = crit(), fontSize = 13.sp) }
            }
        }
        if ((l?.size ?: 0) > 1) TextButton({ askOthers = true }) { Text("Sign out everywhere else", color = crit(), fontSize = 13.sp) }
    }
    if (askOthers) ConfirmDialog("Sign out everywhere else", "Every other browser, app and phone signed in as ${AppState.me.s("user")} is signed out. Phones have to be signed in again with your password.",
        "Sign out", true, { askOthers = false }) {
        val r = AppState.api("POST", "/api/me/sessions/end", jobj("others" to true))
        AppState.toast("${r.optInt("ended")} signed out"); ver++
    }
}

/** Password reset requests at the top of Admin › Users. */
@Composable
fun ResetRequests(users: JSONObject, reload: suspend () -> Unit) {
    var approve by remember { mutableStateOf<JSONObject?>(null) }
    var decline by remember { mutableStateOf<JSONObject?>(null) }
    val manage = AppState.canAny("users.manage")
    Column(verticalArrangement = androidx.compose.foundation.layout.Arrangement.spacedBy(10.dp)) { users.a("resets").objs().forEach { x ->
        Banner("${x.s("user")} asked for a new password ${ago(x.l("created"))}" + (if (x.s("from").isNotEmpty()) " from ${x.s("from")}" else "") +
            (if (x.s("note").isNotEmpty()) ": “${x.s("note")}”" else "") + ". Approve only once you know it was them.", crit()) {
            if (manage) { TextButton({ approve = x }) { Text("Approve") }; TextButton({ decline = x }) { Text("Decline") } }
        }
    } }
    approve?.let { x ->
        val hasTotp = users.a("users").objs().any { it.s("name").equals(x.s("user"), true) && it.b("totp") }
        FormDialog("New password for ${x.s("user")}", if (hasTotp) listOf(Field("totp", "Two-factor sign-in", "select", "keep", listOf("keep" to "Keep it on", "off" to "Turn it off (they lost their authenticator too)"))) else emptyList(),
            "Approve", "${x.s("user")} chose a new password on a sign-in screen. Approve only if you know the request came from them. Their old password stops working, and they are signed out everywhere.",
            onDismiss = { approve = null }) { v ->
            AppState.api("POST", "/api/users/reset", jobj("name" to x.s("user"), "clearTotp" to (v["totp"] == "off")))
            AppState.toast("New password for ${x.s("user")} approved"); reload()
        }
    }
    decline?.let { x ->
        ConfirmDialog("Decline", "Decline the password reset request for ${x.s("user")}? Their password stays as it is.", "Decline", true, { decline = null }) {
            AppState.api("POST", "/api/users/reset/decline", jobj("name" to x.s("user"))); reload()
        }
    }
}
