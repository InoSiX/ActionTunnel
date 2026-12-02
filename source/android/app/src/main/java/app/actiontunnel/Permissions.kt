package app.actiontunnel

import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CompletableDeferred

/**
 * 0.7.4: every Android permission request is preceded by a short explanation in the app:
 * what Android is about to ask, why Action Tunnel needs it, and what still works without it.
 * "Not now" skips Android's request entirely.
 */
object Explain {
    data class Ask(val title: String, val why: String, val ok: String, val done: CompletableDeferred<Boolean>)
    var pending by mutableStateOf<Ask?>(null)

    suspend fun ask(title: String, why: String, ok: String = "Continue"): Boolean {
        val d = CompletableDeferred<Boolean>()
        pending?.done?.complete(false)
        pending = Ask(title, why, ok, d)
        return d.await()
    }

    const val NOTIFY = "Android will ask whether Action Tunnel may show notifications.\n\nThey tell you when a device goes offline, a transfer or backup finishes, someone writes in chat, or a device's temperature or storage needs attention. Without them the app works, but you only see these when it is open."
    const val ALL_FILES = "Android will open the \"All files access\" page. Turn Action Tunnel on there, then come back.\n\nIt lets the devices of your cluster browse, copy to and back up this phone's storage (photos, downloads, documents) when you ask them to, and lets phone backup find every folder. Nothing leaves the phone unless you or your account start it, and only to your own devices. Without it you can still pick single folders."
    const val ALL_FILES_10 = "Android will ask whether Action Tunnel may use this phone's storage.\n\nIt lets the devices of your cluster browse, copy to and back up this phone's files when you ask them to. Without it you can still pick single folders."
    const val MEDIA = "Android will ask whether Action Tunnel may read this phone's photos and videos.\n\nPhone backup copies them to the folder you chose in your cluster. Nothing is changed or deleted on the phone, and nothing goes anywhere else."
    const val MIC = "Android will ask whether Action Tunnel may use the microphone.\n\nIt is used only while you are in voice chat, and only after you join a channel."
    const val VPN = "Android will ask whether Action Tunnel may set up a VPN connection.\n\nThe VPN connects this phone to your home network through your own Cluster Master, so the cluster's devices and services work away from home. No other company's server is involved. Android shows a key icon while it is on."
    const val INSTALL = "Android will open the \"Install unknown apps\" page. Turn Action Tunnel on there and come back: the update then continues by itself.\n\nIt lets Action Tunnel install its own updates, downloaded from your cluster. Android still asks you to confirm each one."
}

@Composable
fun ExplainDialog() {
    val a = Explain.pending ?: return
    val close = { ok: Boolean -> Explain.pending = null; a.done.complete(ok) }
    AppDialog(onDismissRequest = { close(false) }, title = { Text(a.title) }, text = { Text(a.why) },
        confirmButton = { TextButton({ close(true) }) { Text(a.ok) } },
        dismissButton = { TextButton({ close(false) }) { Text("Not now") } })
}

/** First run after sign-in: notifications, then all-files access, each explained first (once). */
suspend fun firstRunPermissions(ctx: android.content.Context) {
    if (Store.bool("permsAsked074")) return
    Store.putBool("permsAsked074", true)
    if (android.os.Build.VERSION.SDK_INT >= 33 && androidx.core.content.ContextCompat.checkSelfPermission(ctx, android.Manifest.permission.POST_NOTIFICATIONS) != android.content.pm.PackageManager.PERMISSION_GRANTED)
        if (Explain.ask("Notifications", Explain.NOTIFY)) Act.notify?.invoke()
    if (!PhoneFolders.allAccess(ctx) && Explain.ask("Access to this phone's files", if (android.os.Build.VERSION.SDK_INT >= 30) Explain.ALL_FILES else Explain.ALL_FILES_10, "Open the setting"))
        PhoneFolders.askAllAccessNow(ctx)
}
