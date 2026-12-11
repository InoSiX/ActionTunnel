package app.actiontunnel

import android.app.Activity
import android.content.Intent
import android.os.Bundle
import android.widget.Toast
import kotlinx.coroutines.launch

/** The device that keeps the universal clipboard: its role holder, else the Cluster Master (0.7.4). */
fun clipHolder(): String = AppState.site.a("svcRoles").objs().firstOrNull { it.s("role") == "clipboard" }?.s("holder")?.ifEmpty { null }
    ?: AppState.nodes().firstOrNull { it.b("relay") }?.s("id") ?: ""

/**
 * "Send to Action Tunnel" in Android's share sheet (0.7.4): shared text or a link goes to the
 * account's universal clipboard, where every signed-in device sees it. Android does not let an
 * app read the clipboard in the background, so sending is always this one tap.
 */
class ClipShareActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val text = intent?.takeIf { it.action == Intent.ACTION_SEND }?.let { i ->
            listOfNotNull(i.getStringExtra(Intent.EXTRA_SUBJECT)?.takeIf { s -> i.getStringExtra(Intent.EXTRA_TEXT)?.contains(s) != true }, i.getStringExtra(Intent.EXTRA_TEXT))
                .joinToString("\n").trim()
        }.orEmpty()
        if (text.isEmpty()) { Toast.makeText(this, "Only text and links can go to the clipboard", Toast.LENGTH_LONG).show(); finish(); return }
        if (text.length > 256 * 1024 || text.toByteArray(Charsets.UTF_8).size > 256 * 1024) {
            Toast.makeText(this, "Too long for the clipboard (256 KB at most); send it as a file instead", Toast.LENGTH_LONG).show()
            finish()
            return
        }
        if (AppState.conn == null || Store.site()?.token.isNullOrEmpty()) { Toast.makeText(this, "Sign in to Action Tunnel first", Toast.LENGTH_LONG).show(); finish(); return }
        val app = applicationContext
        AppState.scope.launch {
            val msg = try {
                if (AppState.site.length() == 0) AppState.refresh()
                AppState.api("POST", "/api/clip", jobj("text" to text, "from" to android.os.Build.MODEL, "fromId" to AppState.me.s("device")), clipHolder().ifEmpty { null })
                "Sent to your devices' clipboard"
            } catch (e: Exception) { "Not sent: " + (e.message ?: "the cluster did not answer") }
            Toast.makeText(app, msg, Toast.LENGTH_LONG).show()
        }
        finish()
    }
}
