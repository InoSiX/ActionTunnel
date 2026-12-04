package app.actiontunnel

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.Socket
import java.security.MessageDigest
import java.security.cert.X509Certificate
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLSocket
import javax.net.ssl.TrustManagerFactory
import javax.net.ssl.X509TrustManager

// DNS troubleshooter on the phone (0.7.8): the same check as Tools › DNS troubleshooter on the
// web, run by a device of the site (the Cluster Master by default), plus what the phone itself
// sees on its current network: its DNS answer, whether each address answers, and the
// certificate it is given under the name.

/** What the phone sees for name:port, as lines and findings. */
private suspend fun phoneDnsView(name: String, port: Int): Pair<List<String>, List<String>> = withContext(Dispatchers.IO) {
    val lines: MutableList<String> = java.util.Collections.synchronizedList(mutableListOf()); val adv: MutableList<String> = java.util.Collections.synchronizedList(mutableListOf())
    val t0 = System.currentTimeMillis()
    val ips = try { InetAddress.getAllByName(name).map { it.hostAddress ?: "" } } catch (e: Exception) {
        lines += "DNS: no answer (${e.message})"
        adv += "This phone cannot find $name on its current network (${if (AppState.onWifi()) "Wi-Fi" else "mobile data"}). " +
            "If it works on the other network, the DNS of this one blocks or lacks it (Private DNS, a Pi-hole block list, or the router's rebind protection)."
        return@withContext lines.toList() to adv.toList()
    }
    lines += "DNS: ${ips.joinToString(", ")} in ${System.currentTimeMillis() - t0} ms (${if (AppState.onWifi()) "Wi-Fi" else "mobile data"})"
    val okAny = coroutineScope {
        ips.map { ip -> async {
            val s = System.currentTimeMillis()
            try { Socket().use { it.connect(InetSocketAddress(ip, port), 4000) }; lines += "  $ip:$port answers in ${System.currentTimeMillis() - s} ms"; true }
            catch (e: Exception) { lines += "  $ip:$port no answer (${e.message})"; if (ip.contains(':')) adv += "The IPv6 address $ip does not answer on port $port: the phone may stall on it. Remove the AAAA record or open the port for IPv6."; false }
        } }.map { it.await() }.any { it }
    }
    if (!okAny) adv += "No address of $name answers on port $port from this phone. At home this is often the router not looping back to its own internet address; away from home, the port forward."
    // the certificate, read without trusting it, then judged as a browser would
    try {
        val trustAll = object : X509TrustManager {
            override fun checkClientTrusted(c: Array<X509Certificate>?, a: String?) {}
            override fun checkServerTrusted(c: Array<X509Certificate>?, a: String?) {}
            override fun getAcceptedIssuers() = arrayOf<X509Certificate>()
        }
        val ctx = SSLContext.getInstance("TLS"); ctx.init(null, arrayOf(trustAll), null)
        (ctx.socketFactory.createSocket() as SSLSocket).use { s ->
            s.connect(InetSocketAddress(name, port), 5000); s.soTimeout = 5000
            val p = s.sslParameters; p.serverNames = listOf(javax.net.ssl.SNIHostName(name)); s.sslParameters = p
            s.startHandshake()
            val chain = s.session.peerCertificates.filterIsInstance<X509Certificate>().toTypedArray()
            val leaf = chain.firstOrNull() ?: throw Exception("no certificate")
            val days = (leaf.notAfter.time - System.currentTimeMillis()) / 86_400_000
            val fp = MessageDigest.getInstance("SHA-256").digest(leaf.encoded).joinToString("") { "%02x".format(it) }
            lines += "TLS: ${s.session.protocol}"
            lines += "Certificate: ${leaf.subjectX500Principal.name}"
            lines += "  issued by ${leaf.issuerX500Principal.name}"
            lines += "  valid ${java.text.DateFormat.getDateInstance().format(leaf.notBefore)} – ${java.text.DateFormat.getDateInstance().format(leaf.notAfter)} ($days days left)"
            lines += "  SHA-256 ${fp.take(32)}…"
            val self = leaf.subjectX500Principal == leaf.issuerX500Principal
            val tmf = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm()); tmf.init(null as java.security.KeyStore?)
            // 0.8.0: the hostname-aware check (the plain one throws "Domain specific configurations
            // require that hostname aware checkServerTrusted… is used" on this app's network config)
            val tm = tmf.trustManagers.first { it is X509TrustManager } as X509TrustManager
            val trusted = try { android.net.http.X509TrustManagerExtensions(tm).checkServerTrusted(chain, "ECDHE_RSA", name); true }
                catch (e: Exception) { if (!self) lines += "  not trusted by Android: ${e.message}"; false }
            val nameOk = HttpsURLConnection.getDefaultHostnameVerifier().verify(name, s.session)
            // the app itself does not go by Android's trust: it pins the cluster's own certificates
            val pinned = try { fp in WebPage.pins() } catch (_: Exception) { false }
            lines += "  name ${if (nameOk) "matches" else "does not match"} $name · ${if (trusted) "trusted" else if (self) "self-signed" else "not trusted"}"
            lines += if (pinned) "  pinned: this is the cluster's own certificate, so the Action Tunnel app trusts it (browsers do not)"
                else "  NOT one of the cluster's pinned certificates: the Action Tunnel app will refuse it (another device answers on this port, or the certificate changed)"
            if (!pinned) adv += "The certificate on $name:$port is not one this app knows for the cluster. Check that the router forwards port $port to the Cluster Master, not to another device."
            if (days < 0) adv += "The certificate under $name has expired."
            else if (days < 14) adv += "The certificate under $name expires in $days days."
            if (!nameOk && !self) adv += "The certificate is not made for $name: browsers warn about the name."
            if (!trusted && !self) adv += "Android does not trust the certificate (often a missing intermediate certificate on the server)."
        }
    } catch (e: Exception) { lines += "TLS: ${e.message}" }
    lines.toList() to adv.toList()
}

@Composable
fun DnsFixDialog(node: String? = null, onDone: () -> Unit) {
    var name by remember { mutableStateOf("") }
    var port by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var res by remember { mutableStateOf<JSONObject?>(null) }
    var phone by remember { mutableStateOf<Pair<List<String>, List<String>>?>(null) }
    var err by remember { mutableStateOf("") }
    fun run() {
        busy = true; err = ""; res = null; phone = null
        AppState.scope.launchSafe {
            try {
                val r = AppState.api("POST", "/api/tools/dnsfix", jobj("name" to name.trim(), "port" to (port.toIntOrNull() ?: 0)), node)
                res = r
                phone = phoneDnsView(r.s("name"), r.optInt("port", 443))
            } catch (e: Exception) { err = e.message ?: "Failed" }
            busy = false
        }
    }
    AppDialog(onDone, title = { Text("DNS troubleshooter") }, confirmButton = { TextButton({ run() }, enabled = !busy) { Text(if (busy) "Checking…" else "Check") } },
        dismissButton = {
            Row {
                // 0.7.9: the whole result as text, for a message or a support request
                val ctx = androidx.compose.ui.platform.LocalContext.current
                if (res != null && !busy) TextButton({
                    val cb = ctx.getSystemService(android.content.ClipboardManager::class.java)
                    cb.setPrimaryClip(android.content.ClipData.newPlainText("DNS troubleshooter", dnsFixText(res!!, phone))); AppState.toast("Copied")
                }) { Text("Copy") }
                TextButton(onDone) { Text("Close") }
            }
        }, text = {
            Column(Modifier.heightIn(max = 520.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text("Finds why a name does not lead where it should: an out-of-date DDNS record, a DNS that blocks it, an address that does not answer, or a certificate that does not fit.", fontSize = 12.sp, color = muted())
                Row {
                    OutlinedTextField(name, { name = it }, Modifier.weight(1f), label = { Text("Name (empty: the site's)") }, singleLine = true)
                    androidx.compose.foundation.layout.Spacer(Modifier.width(6.dp))
                    OutlinedTextField(port, { port = it.filter { c -> c.isDigit() }.take(5) }, Modifier.width(86.dp), label = { Text("Port") }, singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
                }
                if (err.isNotEmpty()) Text(err, color = crit(), fontSize = 13.sp)
                res?.let { r ->
                    Text("${r.s("name")} port ${r.optInt("port")}" + (if (r.s("publicIp").isNotEmpty()) " · site address ${r.s("publicIp")}" else ""), fontWeight = FontWeight.SemiBold)
                    SmallTitle("Findings")
                    (r.a("advice").strs() + (phone?.second ?: emptyList()).map { "This phone: $it" }).forEach { Text("• $it", fontSize = 13.sp) }
                    SmallTitle("DNS servers, asked by ${r.s("device")}")
                    r.a("resolvers").objs().forEach { x ->
                        Text("${x.s("label")}: " + if (x.s("error").isNotEmpty()) x.s("error") else x.a("answers").strs().joinToString(", ") + " · ${x.optLong("ms")} ms",
                            fontSize = 12.sp, color = if (x.s("error").isNotEmpty()) (if (x.b("nx")) warnC() else crit()) else Color.Unspecified)
                    }
                    if (r.a("connect").length() > 0) {
                        SmallTitle("Connecting, from ${r.s("device")}")
                        r.a("connect").objs().forEach { c -> Text("${c.s("addr")}: " + if (c.b("ok")) "answers in ${c.optLong("ms")} ms" else c.s("error"), fontSize = 12.sp, color = if (c.b("ok")) good() else crit()) }
                    }
                    r.optJSONObject("https")?.let { h ->
                        SmallTitle("Certificate, seen by ${r.s("device")}")
                        val leaf = h.a("chain").objs().firstOrNull()
                        if (leaf == null) Text(h.s("trustError").ifEmpty { "No certificate read" }, fontSize = 12.sp)
                        else {
                            Text(leaf.s("subject"), fontSize = 12.sp)
                            Text("issued by ${leaf.s("issuer")}", fontSize = 12.sp, color = muted())
                            Text("${leaf.optInt("daysLeft")} days left · name ${if (h.b("nameMatch")) "matches" else "differs"} · " +
                                if (h.b("trusted")) "trusted" else if (leaf.b("selfSigned")) "self-signed" else "not trusted", fontSize = 12.sp)
                        }
                    }
                    phone?.let { p -> SmallTitle("This phone"); p.first.forEach { Text(it, fontSize = 12.sp) } }
                    if (phone == null && busy) Text("Checking from this phone…", fontSize = 12.sp, color = muted())
                }
            }
        })
}

/** The troubleshooter's result as plain text (Copy). */
private fun dnsFixText(r: JSONObject, phone: Pair<List<String>, List<String>>?): String = buildString {
    appendLine("DNS troubleshooter: ${r.s("name")} port ${r.optInt("port")}" + (if (r.s("publicIp").isNotEmpty()) " (site address ${r.s("publicIp")})" else ""))
    appendLine(); appendLine("Findings")
    (r.a("advice").strs() + (phone?.second ?: emptyList()).map { "This phone: $it" }).forEach { appendLine("- $it") }
    appendLine(); appendLine("DNS servers, asked by ${r.s("device")}")
    r.a("resolvers").objs().forEach { x -> appendLine("  ${x.s("label")}: " + if (x.s("error").isNotEmpty()) x.s("error") else x.a("answers").strs().joinToString(", ") + " (${x.optLong("ms")} ms)") }
    if (r.a("connect").length() > 0) {
        appendLine(); appendLine("Connecting, from ${r.s("device")}")
        r.a("connect").objs().forEach { c -> appendLine("  ${c.s("addr")}: " + if (c.b("ok")) "answers in ${c.optLong("ms")} ms" else c.s("error")) }
    }
    r.optJSONObject("https")?.let { h ->
        appendLine(); appendLine("Certificate, seen by ${r.s("device")}")
        h.a("chain").objs().firstOrNull()?.let { l ->
            appendLine("  ${l.s("subject")}"); appendLine("  issued by ${l.s("issuer")}")
            appendLine("  ${l.optInt("daysLeft")} days left, name ${if (h.b("nameMatch")) "matches" else "differs"}, " + if (h.b("trusted")) "trusted" else if (l.b("selfSigned")) "self-signed" else "not trusted")
        } ?: appendLine("  " + h.s("trustError").ifEmpty { "No certificate read" })
    }
    phone?.let { p -> appendLine(); appendLine("This phone"); p.first.forEach { appendLine("  $it") } }
}
