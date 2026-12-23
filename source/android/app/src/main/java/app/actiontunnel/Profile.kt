package app.actiontunnel

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.graphics.drawable.Animatable
import android.graphics.drawable.Drawable
import android.widget.ImageView
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * The profile (0.7.6): the account's picture in the top bar (the app showed only the first
 * letter), and the QR codes that open the site, sign in as this account or pair a device.
 */
object Profile {
    private val cache = HashMap<String, ByteArray>()

    /** 0.8.5: sign-in QR code choices: how long it can be scanned ("m" = minutes, else days)… */
    val SQ_SCAN = listOf("m10" to "10 minutes", "m30" to "30 minutes", "m60" to "1 hour", "m240" to "4 hours", "m480" to "8 hours", "m1440" to "1 day", "m10080" to "1 week", "m43200" to "30 days")
    /** …and how long each sign-in made with it lasts, in minutes */
    val SQ_LOGIN = listOf("10" to "10 minutes", "30" to "30 minutes", "60" to "1 hour", "480" to "8 hours", "1440" to "1 day", "10080" to "1 week", "43200" to "30 days", "-1" to "Forever")

    fun lenText(sec: Long): String = if (sec < 0) "Forever" else SQ_LOGIN.firstOrNull { it.first.toLong() == sec / 60 }?.second ?: when {
        sec % 86400 == 0L -> "${sec / 86400} days"; sec % 3600 == 0L -> "${sec / 3600} hours"; else -> "${sec / 60} minutes" }

    fun whenText(unix: Long): String = java.text.DateFormat.getDateTimeInstance(java.text.DateFormat.MEDIUM, java.text.DateFormat.SHORT).format(java.util.Date(unix * 1000))

    /**
     * The account's picture file, or null (none, or it could not be loaded). Cached by its tag.
     * The bytes are kept rather than a bitmap: a bitmap holds only the first frame of a GIF.
     */
    suspend fun avatar(user: String, tag: String): ByteArray? {
        if (user.isEmpty() || tag.isEmpty()) return null
        val k = "$user|$tag"
        cache[k]?.let { return it }
        val c = AppState.conn ?: return null
        val bytes = withContext(Dispatchers.IO) {
            try {
                c.rawGet("/api/avatar?user=" + java.net.URLEncoder.encode(user, "UTF-8") + "&v=" + java.net.URLEncoder.encode(tag, "UTF-8")).use { r ->
                    if (!r.isSuccessful) null else r.body?.bytes()
                }
            } catch (_: Exception) { null }
        }
        if (bytes != null) cache[k] = bytes
        return bytes
    }

    /**
     * A picture ready to show, scaled down to cover px by px. A GIF or animated WebP comes back
     * as an AnimatedImageDrawable. Each view needs its own drawable.
     */
    suspend fun picture(bytes: ByteArray, px: Int): Drawable? = withContext(Dispatchers.IO) {
        try {
            ImageDecoder.decodeDrawable(ImageDecoder.createSource(java.nio.ByteBuffer.wrap(bytes))) { d, info, _ ->
                val w = info.size.width; val h = info.size.height
                val f = px.toFloat() / minOf(w, h)
                if (f < 1f) d.setTargetSize(maxOf(1, (w * f).toInt()), maxOf(1, (h * f).toInt()))
            }
        } catch (_: Exception) { null }
    }

    /** A QR code drawn on the phone (black on white so every camera reads it). */
    fun qr(text: String, px: Int = 600): ImageBitmap? = try {
        val m = com.google.zxing.qrcode.QRCodeWriter().encode(text, com.google.zxing.BarcodeFormat.QR_CODE, px, px,
            mapOf(com.google.zxing.EncodeHintType.MARGIN to 2))
        val w = m.width; val h = m.height
        val px2 = IntArray(w * h) { i -> if (m.get(i % w, i / w)) -0x1000000 else -0x1 }
        Bitmap.createBitmap(px2, w, h, Bitmap.Config.ARGB_8888).asImageBitmap()
    } catch (_: Exception) { null }

    fun dataUrl(s: String): ImageBitmap? = try {
        val b = android.util.Base64.decode(s.substringAfter(","), android.util.Base64.DEFAULT)
        BitmapFactory.decodeByteArray(b, 0, b.size)?.asImageBitmap()
    } catch (_: Exception) { null }

    /** The addresses the site opens at in a browser: the internet name first, then the home address in use. */
    fun siteAddresses(): List<String> {
        val out = mutableListOf<String>()
        AppState.nodes().sortedByDescending { it.b("relay") }.forEach { n ->
            val port = n.i("port", 47110)
            val outside = n.i("pubPort", port).takeIf { it > 0 } ?: port
            if (n.s("ddns").isNotEmpty()) out += "https://${n.s("ddns")}:$outside"
        }
        AppState.conn?.addr?.takeIf { it.isNotEmpty() }?.let { out += if (it.startsWith("http")) it else "https://$it" }
        return out.distinct()
    }
}

/** The account's picture in a circle, or its first letter. */
@Composable
fun AvatarCircle(user: String, tag: String, size: Int = 38, onClick: (() -> Unit)? = null) {
    var img by remember(user, tag) { mutableStateOf<Drawable?>(null) }
    val px = with(LocalDensity.current) { size.dp.roundToPx() }
    LaunchedEffect(user, tag) { img = Profile.avatar(user, tag)?.let { Profile.picture(it, px) } }
    Box(Modifier.size(size.dp).clip(CircleShape).background(MaterialTheme.colorScheme.surfaceVariant)
        .then(if (onClick != null) Modifier.clickable { onClick() } else Modifier), contentAlignment = Alignment.Center) {
        val i = img
        if (i != null) AndroidView({ ImageView(it).apply { scaleType = ImageView.ScaleType.CENTER_CROP } }, Modifier.size(size.dp)) { v ->
            if (v.drawable !== i) { v.setImageDrawable(i); (i as? Animatable)?.start() }
        }
        else Text(user.ifEmpty { "?" }.take(1).uppercase(), fontWeight = FontWeight.Bold, fontSize = (size * 0.42f).sp)
    }
}

@Composable
private fun QrBlock(title: String, img: ImageBitmap?, note: String, text: String = "") {
    val ctx = LocalContext.current
    Column(Modifier.fillMaxWidth().padding(vertical = 8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Text(title, fontWeight = FontWeight.SemiBold)
        if (img != null) Image(img, title, Modifier.padding(top = 6.dp).size(220.dp).clip(RoundedCornerShape(8.dp))
            .border(1.dp, MaterialTheme.colorScheme.outline, RoundedCornerShape(8.dp)), filterQuality = FilterQuality.None)
        Text(note, color = muted(), fontSize = 12.sp, modifier = Modifier.padding(top = 4.dp))
        if (text.isNotEmpty()) TextButton({
            ctx.getSystemService(android.content.ClipboardManager::class.java).setPrimaryClip(android.content.ClipData.newPlainText("Action Tunnel", text)); AppState.toast("Copied")
        }) { Text(if (text.length > 48) "Copy the link" else text, fontSize = 12.sp) }
    }
}

/** The profile's QR codes: the site address, signing in as this account, pairing a device. */
@Composable
fun ProfileQrDialog(start: String, onDone: () -> Unit) {
    var tab by remember { mutableStateOf(start) }
    val addrs = remember { Profile.siteAddresses() }
    var site by remember { mutableStateOf(addrs.firstOrNull() ?: "") }
    var signin by remember { mutableStateOf<org.json.JSONObject?>(null) }
    var pair by remember { mutableStateOf<org.json.JSONObject?>(null) }
    var err by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    // 0.8.5: how long the code can be scanned, and how long each sign-in made with it lasts
    var sqScan by remember { mutableStateOf("m30") }
    var sqLogin by remember { mutableStateOf("-1") }
    var sqUses by remember { mutableStateOf("1") }
    val canPair = AppState.canAny("devices.pair")
    // 0.8.9: the master and admins (anyone who may vouch) make sign-in codes for any account;
    // only the master for the master account
    val canVouch = AppState.me.b("master") || AppState.canAny("users.manage") || canPair
    var sqUser by remember { mutableStateOf(AppState.me.s("user")) }
    var users by remember { mutableStateOf(listOf<String>()) }
    LaunchedEffect(canVouch) {
        if (canVouch) try {
            users = AppState.api("GET", "/api/users").a("users").objs()
                .filter { it.s("status", "active") == "active" && (!it.b("master") || AppState.me.b("master")) }.map { it.s("name") }
        } catch (_: Exception) {}
    }
    val tabs = buildList { add("site" to "Site address"); add("login" to "Sign in"); if (canPair) add("pair" to "Pair a device") }
    LaunchedEffect(tab) {
        err = ""
        if (tab == "pair" && pair == null && canPair) try { pair = AppState.api("GET", "/api/site/joinqr") } catch (e: Exception) { err = e.message ?: "" }
    }
    AppDialog(onDone, title = { Text("QR codes") }, text = {
        Column(Modifier.heightIn(max = 560.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Tabs(tabs, tab) { tab = it }
            when (tab) {
                "site" -> if (site.isEmpty()) Text("No address for the site is known yet.", color = muted(), fontSize = 13.sp) else {
                    QrBlock("Open the site", remember(site) { Profile.qr(site) }, "Scan with any phone's camera to open the web interface. It still asks to sign in.", site)
                    if (addrs.size > 1) addrs.forEach { a -> TextButton({ site = a }) { Text((if (a == site) "● " else "○ ") + a, fontSize = 12.sp) } }
                }
                "login" -> {
                    val s = signin
                    if (s == null) {
                        Text("Makes a code that signs in as ${sqUser} on another device: on its sign-in screen press Sign in (QR code) and show it this. Treat it like a password.", fontSize = 13.sp)
                        if (users.size > 1) {
                            SelectField("Account", sqUser, users.map { it to it + if (it == AppState.me.s("user")) " (you)" else "" }) { sqUser = it }
                            if (sqUser != AppState.me.s("user")) Text("Changing settings or saving schedules still asks for that account's password once.", color = muted(), fontSize = 12.sp)
                        }
                        SelectField("Works for (QR code)", sqScan, Profile.SQ_SCAN) { sqScan = it }
                        Text("How long the code can be scanned. After that it no longer signs anyone in.", color = muted(), fontSize = 12.sp)
                        SelectField("Sign-ins last", sqLogin, Profile.SQ_LOGIN) { sqLogin = it }
                        Text("Counted from the scan. At the end of this time that device is signed out, even if it was set to stay signed in. Forever: until the code is revoked. Revoking the code under Admin › Users signs out every device that used it.", color = muted(), fontSize = 12.sp)
                        androidx.compose.material3.OutlinedTextField(sqUses, { v -> sqUses = v.filter { it.isDigit() }.take(4) }, label = { Text("Number of uses") }, placeholder = { Text("No limit") }, singleLine = true,
                            keyboardOptions = androidx.compose.foundation.text.KeyboardOptions(keyboardType = androidx.compose.ui.text.input.KeyboardType.Number), modifier = Modifier.fillMaxWidth())
                        Text("How many times the code can be scanned (1 unless changed). Once used up, further scans are refused. Empty or 0: no limit.", color = muted(), fontSize = 12.sp)
                        OutlinedButton({
                            busy = true
                            AppState.scope.launchSafe {
                                val body = jobj("user" to sqUser, "label" to "Made on ${android.os.Build.MODEL}", "loginMinutes" to sqLogin.toInt(),
                                    "minutes" to sqScan.drop(1).toInt(), "uses" to (sqUses.toIntOrNull() ?: 0))
                                try { signin = AppState.api("POST", "/api/signinqr", body) }
                                catch (e: Exception) { err = e.message ?: "" } finally { busy = false }
                            }
                        }, enabled = !busy) { Text(if (busy) "Making the code…" else "Make a sign-in code") }
                    } else QrBlock("Sign in as ${s.s("user")}", Profile.dataUrl(s.s("qr")),
                        "Scan before ${Profile.whenText(s.l("exp"))}." + (if (s.optInt("uses") > 0) " It can be scanned ${s.optInt("uses")} time${if (s.optInt("uses") > 1) "s" else ""}." else "") +
                            (if (s.l("login") > 0) " Each sign-in lasts ${Profile.lenText(s.l("login"))}, then that device is signed out." else if (s.l("login") < 0) " Sign-ins last until the code is revoked." else ""),
                        s.a("links").strs().firstOrNull() ?: "")
                }
                "pair" -> pair?.let { p -> QrBlock("Pair a device", Profile.dataUrl(p.s("png")),
                    "On a new phone or PC with Action Tunnel, choose Pair with a cluster and scan this. The new device still has to be approved.") }
                    ?: if (err.isEmpty()) Text("Loading…", color = muted()) else Unit
            }
            if (err.isNotEmpty()) Text(err, color = crit(), fontSize = 13.sp)
        }
    }, confirmButton = { TextButton(onDone) { Text("Done") } })
}
