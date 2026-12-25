package app.actiontunnel

import android.app.Activity
import android.app.AlertDialog
import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.os.Bundle
import android.view.View
import android.widget.RemoteViews
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

/**
 * Wake-on-LAN home screen widget (2x1). Unconfigured it shows a circle with a + that picks
 * a device set up for Wake-on-LAN (a Cluster Node or a saved wake device). Configured, the
 * device's name is the title and a PC button shows its state: a moon while off (with a
 * yellow halo while waking), a sun once awake. Pressing it asks first ([WolPromptActivity]): wake it when it is off, put it
 * to sleep when it is awake. The widget then follows the device until it answers or goes quiet.
 */
class WolWidget : AppWidgetProvider() {
    companion object {
        private const val WAKE_MS = 180_000L
        private const val SLEEP_MS = 120_000L
        private var follow: Job? = null

        fun pick(id: Int) = Store.str("wolw.$id")
        fun pickName(id: Int) = Store.str("wolw.$id.name")
        fun setPick(id: Int, dev: String, name: String) { Store.putStr("wolw.$id", dev); Store.putStr("wolw.$id.name", name) }

        /** The devices a widget can wake: the Cluster Nodes this account may wake, then the saved wake devices. */
        fun targets(): List<Pair<String, String>> =
            AppState.nodes().filter { AppState.can("power.wake", it.s("id")) && !it.b("noWake") }.map { it.s("id") to it.s("name") } +
                AppState.site.a("wakeDevices").objs().map { it.s("id") to it.s("name") }

        /** "on", "sleeping" (asked to, still answering), "waking" or "off". A saved wake device reports nothing, so it is waking for 3 minutes after a press, then off. */
        fun state(dev: String): String {
            val n = AppState.nodeObj(dev)
            if (n?.b("online") == true) return if (System.currentTimeMillis() - Store.long("wolw.sleep.$dev") < SLEEP_MS) "sleeping" else "on"
            val pressed = Store.long("wolw.at.$dev")
            if (System.currentTimeMillis() - pressed < WAKE_MS) return "waking"
            if (n?.optJSONObject("waking")?.s("state") == "waking") return "waking"
            return "off"
        }

        /** Why this awake device can't be put to sleep from here; null when it can. */
        fun noSleep(dev: String): String? {
            val n = AppState.nodeObj(dev) ?: return "It can't be put to sleep from here."
            if (!AppState.can("power.sleep", dev)) return "Your account may not put it to sleep."
            if (powerActs(n, all = true).none { it.id == "sleep" }) return "It can't be put to sleep from here."
            return null
        }

        fun views(c: Context, id: Int): RemoteViews = RemoteViews(c.packageName, R.layout.widget_power).apply {
            val dev = pick(id)
            if (dev.isEmpty()) {
                setTextViewText(R.id.w_title, "Action Tunnel - WoL")
                setTextViewText(R.id.w_state, "Choose a device")
                setTextViewText(R.id.w_sub, "Tap + to pick what this button wakes")
                setViewVisibility(R.id.w_btn, View.GONE); setViewVisibility(R.id.w_halo, View.GONE); setViewVisibility(R.id.w_add, View.VISIBLE)
                val cfg = PendingIntent.getActivity(c, 4700 + id, Intent(c, WolConfigActivity::class.java)
                    .putExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, id).putExtra(EXTRA_FROM_WIDGET, true).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
                setOnClickPendingIntent(R.id.w_root, cfg)
                return@apply
            }
            val name = AppState.nodeName(dev) ?: AppState.site.a("wakeDevices").objs().find { it.s("id") == dev }?.s("name") ?: pickName(id).ifEmpty { "Device" }
            val st = state(dev)
            setTextViewText(R.id.w_title, name)
            setTextViewText(R.id.w_state, when (st) { "on" -> "Awake"; "sleeping" -> "Going to sleep…"; "waking" -> "Waking…"; else -> "Off" })
            setTextViewText(R.id.w_sub, when (st) { "on" -> if (noSleep(dev) == null) "Tap to sleep" else "$name is online"; "sleeping" -> "Waiting for it to go quiet"; "waking" -> "Waiting for it to answer"; else -> "Tap to wake" })
            setViewVisibility(R.id.w_add, View.GONE); setViewVisibility(R.id.w_btn, View.VISIBLE)
            setViewVisibility(R.id.w_halo, if (st == "waking" || st == "sleeping") View.VISIBLE else View.GONE)
            setImageViewResource(R.id.w_btn, if (st == "on" || st == "sleeping") R.drawable.wol_btn_awake else R.drawable.wol_btn_asleep)
            setContentDescription(R.id.w_root, "Wake or sleep $name")
            val prompt = PendingIntent.getActivity(c, 4800 + id, Intent(c, WolPromptActivity::class.java)
                .putExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, id).putExtra(EXTRA_FROM_WIDGET, true)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
            setOnClickPendingIntent(R.id.w_root, prompt)
        }

        /** Redraws every WoL widget (after the app refreshes the site, or a wake changes state). */
        fun refreshAll(c: Context) {
            try {
                val ctx = c.applicationContext
                val am = AppWidgetManager.getInstance(ctx)
                for (id in am.getAppWidgetIds(ComponentName(ctx, WolWidget::class.java))) am.updateAppWidget(id, views(ctx, id))
            } catch (_: Exception) {}
        }

        fun signedIn() = !Store.site()?.token.isNullOrEmpty()

        /** Loads the site when the app is not open, so the widget knows who is awake. */
        fun load(c: Context) {
            if (!signedIn() || AppState.nodes().isNotEmpty()) return
            AppState.scope.launch { try { AppState.refresh() } catch (_: Exception) {}; refreshAll(c) }
        }

        fun wake(c: Context, id: Int) {
            val dev = pick(id)
            if (dev.isEmpty()) return
            if (!signedIn()) { Toast.makeText(c, "Sign in to Action Tunnel first", Toast.LENGTH_LONG).show(); return }
            Store.putLong("wolw.sleep.$dev", 0); Store.putLong("wolw.at.$dev", System.currentTimeMillis()); refreshAll(c)
            AppState.scope.launch {
                val msg = try { "Wake sent by " + AppState.wake(dev) } catch (e: Exception) { Store.putLong("wolw.at.$dev", 0); e.message ?: "Could not send the wake" }
                Toast.makeText(c.applicationContext, msg, Toast.LENGTH_LONG).show(); refreshAll(c)
            }
            follow(c)
        }

        /** The device took the sleep command: show it going until it stops answering. */
        fun slept(c: Context, dev: String) {
            Store.putLong("wolw.at.$dev", 0); Store.putLong("wolw.sleep.$dev", System.currentTimeMillis()); refreshAll(c)
            follow(c)
        }

        /** Every 5 s while any widget's device is waking or going to sleep (3 minutes at most). */
        private fun follow(c: Context) {
            val ctx = c.applicationContext
            follow?.cancel()
            follow = AppState.scope.launch {
                val t0 = System.currentTimeMillis()
                while (System.currentTimeMillis() - t0 < WAKE_MS + 5000) {
                    delay(5000)
                    try { AppState.refresh() } catch (_: Exception) {}
                    val ids = AppWidgetManager.getInstance(ctx).getAppWidgetIds(ComponentName(ctx, WolWidget::class.java))
                    for (dev in ids.map { pick(it) }) {
                        val on = AppState.nodeObj(dev)?.b("online") == true
                        if (on) Store.putLong("wolw.at.$dev", 0) else Store.putLong("wolw.sleep.$dev", 0)
                    }
                    refreshAll(ctx)
                    if (ids.none { state(pick(it)).let { s -> s == "waking" || s == "sleeping" } }) break
                }
                refreshAll(ctx)
            }
        }
    }

    override fun onUpdate(c: Context, am: AppWidgetManager, ids: IntArray) {
        for (id in ids) am.updateAppWidget(id, views(c, id))
        load(c)
    }

    override fun onDeleted(c: Context, ids: IntArray) {
        for (id in ids) { Store.putStr("wolw.$id", ""); Store.putStr("wolw.$id.name", "") }
    }
}

/**
 * What a press on the widget opens: it looks at the device now (the widget's picture can be old), then asks
 * to wake it or to put it to sleep. Not exported: only this app's own widget can open it.
 */
class WolPromptActivity : ComponentActivity() {
    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        if (b == null && intent.getBooleanExtra(EXTRA_FROM_WIDGET, false)) widgetHaptic(this)
        val id = intent.getIntExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, AppWidgetManager.INVALID_APPWIDGET_ID)
        val dev = WolWidget.pick(id)
        if (dev.isEmpty()) { finish(); return }
        if (!WolWidget.signedIn()) { Toast.makeText(this, "Sign in to Action Tunnel first", Toast.LENGTH_LONG).show(); finish(); return }
        setContent { AppTheme { Prompt(id, dev) } }
    }

    override fun onDestroy() {
        // closed with the "kept awake" question still up: that sleep is off
        if (isFinishing) SleepGuard.req?.let { if (it.n.s("id") == intent.getStringExtra("asking")) { SleepGuard.req = null; it.done.complete(null) } }
        super.onDestroy()
    }

    @Composable
    private fun Prompt(id: Int, dev: String) {
        // null while looking; false when the cluster did not answer, so the state is not known
        var known by remember { mutableStateOf<Boolean?>(null) }
        var sending by remember { mutableStateOf(false) }
        LaunchedEffect(Unit) {
            val start = System.currentTimeMillis() / 1000
            val look = AppState.scope.async { runCatching { AppState.refresh() } }
            withTimeoutOrNull(8000) { look.await() }
            known = AppState.freshAt >= start
            WolWidget.refreshAll(applicationContext)
        }
        SleepGuardHost()
        if (sending) return
        val name = AppState.nodeName(dev).takeIf { it != dev } ?: WolWidget.pickName(id).ifEmpty { "Device" }
        val st = if (known == true) WolWidget.state(dev) else ""
        val awake = st == "on" || st == "sleeping"
        val why = if (awake) WolWidget.noSleep(dev) else null
        val title = when { known == null -> name; !awake -> if (st == "waking") "$name is waking" else "Wake $name?"; why == null -> "Put $name to sleep?"; else -> "$name is awake" }
        val text = when {
            known == null -> "Checking whether it is awake…"
            known == false -> "The cluster didn't answer, so it isn't known whether $name is awake."
            st == "waking" -> "Send the wake again?"
            st == "sleeping" -> "It was asked to sleep and still answers. Ask again?"
            !awake -> "It isn't answering, so it is off or asleep."
            else -> why ?: "It is awake now."
        }
        AppDialog(onDismissRequest = { finish() }, title = { Text(title) }, text = { Text(text, fontSize = 14.sp) },
            confirmButton = {
                if (known != null) TextButton({
                    when {
                        !awake -> { WolWidget.wake(applicationContext, id); finish() }
                        why == null -> { sending = true; sleep(dev, name) }
                        else -> finish()
                    }
                }) { Text(when { !awake -> "Wake"; why == null -> "Sleep"; else -> "OK" }) }
            },
            dismissButton = if (awake && why != null) null else ({ TextButton({ finish() }) { Text("Cancel") } }))
    }

    /** The same checks as the app's own Sleep button (what holds it awake), then the command. */
    private fun sleep(dev: String, name: String) {
        val app = applicationContext
        val n = AppState.nodeObj(dev) ?: return finish()
        intent.putExtra("asking", dev)
        AppState.scope.launch {
            try {
                if (sendPower(n, POWER_ACTS.first { it.id == "sleep" })) {
                    Toast.makeText(app, "Sleep sent to $name", Toast.LENGTH_LONG).show()
                    WolWidget.slept(app, dev)
                }
            } catch (e: Exception) {
                Toast.makeText(app, e.message ?: "Could not send the sleep command", Toast.LENGTH_LONG).show()
            }
            finish()
        }
    }
}

/** Picks the device a WoL widget wakes (when placed, or from the widget's settings / its + button). */
class WolConfigActivity : Activity() {
    private var id = AppWidgetManager.INVALID_APPWIDGET_ID

    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        if (b == null && intent.getBooleanExtra(EXTRA_FROM_WIDGET, false)) widgetHaptic(this)
        id = intent.getIntExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, AppWidgetManager.INVALID_APPWIDGET_ID)
        // Leaving without a choice keeps the widget, unconfigured (the circle with a +)
        setResult(RESULT_OK, Intent().putExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, id))
        if (id == AppWidgetManager.INVALID_APPWIDGET_ID) { finish(); return }
        if (Store.site()?.token.isNullOrEmpty()) {
            Toast.makeText(this, "Sign in to Action Tunnel first", Toast.LENGTH_LONG).show(); finish(); return
        }
        if (WolWidget.targets().isNotEmpty()) { ask(); return }
        val wait = AlertDialog.Builder(this, android.R.style.Theme_DeviceDefault_Dialog_Alert).setTitle("Action Tunnel - WoL").setMessage("Loading your devices…").setOnCancelListener { finish() }.show()
        AppState.scope.launch {
            try { AppState.refresh() } catch (_: Exception) {}
            if (isFinishing) return@launch
            wait.dismiss(); ask()
        }
    }

    private fun ask() {
        val l = WolWidget.targets()
        if (l.isEmpty()) {
            AlertDialog.Builder(this, android.R.style.Theme_DeviceDefault_Dialog_Alert).setTitle("No device to wake")
                .setMessage("Cluster Nodes and the devices saved for Wake-on-LAN (Admin › Devices) can be woken from here.")
                .setPositiveButton("OK", null).setOnDismissListener { finish() }.show()
            return
        }
        val cur = l.indexOfFirst { it.first == WolWidget.pick(id) }
        var done = false
        AlertDialog.Builder(this, android.R.style.Theme_DeviceDefault_Dialog_Alert).setTitle("Wake which device?")
            .setSingleChoiceItems(l.map { it.second }.toTypedArray(), cur) { d, w ->
                done = true
                WolWidget.setPick(id, l[w].first, l[w].second)
                AppWidgetManager.getInstance(this).updateAppWidget(id, WolWidget.views(this, id))
                d.dismiss()
            }
            .apply { if (cur >= 0) setNeutralButton("Clear") { _, _ -> WolWidget.setPick(id, "", ""); AppWidgetManager.getInstance(this@WolConfigActivity).updateAppWidget(id, WolWidget.views(this@WolConfigActivity, id)) } }
            .setNegativeButton("Cancel", null)
            .setOnDismissListener { if (!done) AppWidgetManager.getInstance(this).updateAppWidget(id, WolWidget.views(this, id)); finish() }
            .show()
    }
}
