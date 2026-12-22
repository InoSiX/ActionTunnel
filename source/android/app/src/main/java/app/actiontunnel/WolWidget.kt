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
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * Wake-on-LAN home screen widget (2x1). Unconfigured it shows a circle with a + that picks
 * a device set up for Wake-on-LAN (a Cluster Node or a saved wake device). Configured, the
 * device's name is the title and a PC button shows its state: a moon while off (with a
 * yellow halo while waking), a sun once awake. Pressing it sends the wake like the app does and follows the device until
 * it answers (3 minutes at most).
 */
class WolWidget : AppWidgetProvider() {
    companion object {
        const val ACTION_WAKE = "app.actiontunnel.WOL_WAKE"
        private const val WAKE_MS = 180_000L
        private var follow: Job? = null

        fun pick(id: Int) = Store.str("wolw.$id")
        fun pickName(id: Int) = Store.str("wolw.$id.name")
        fun setPick(id: Int, dev: String, name: String) { Store.putStr("wolw.$id", dev); Store.putStr("wolw.$id.name", name) }

        /** The devices a widget can wake: the Cluster Nodes this account may wake, then the saved wake devices. */
        fun targets(): List<Pair<String, String>> =
            AppState.nodes().filter { AppState.can("power.wake", it.s("id")) && !it.b("noWake") }.map { it.s("id") to it.s("name") } +
                AppState.site.a("wakeDevices").objs().map { it.s("id") to it.s("name") }

        /** "on", "waking" or "off". A saved wake device reports nothing, so it is waking for 3 minutes after a press, then off. */
        private fun state(dev: String): String {
            val n = AppState.nodeObj(dev)
            if (n?.b("online") == true) return "on"
            val pressed = Store.long("wolw.at.$dev")
            if (System.currentTimeMillis() - pressed < WAKE_MS) return "waking"
            if (n?.optJSONObject("waking")?.s("state") == "waking") return "waking"
            return "off"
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
            setTextViewText(R.id.w_state, when (st) { "on" -> "Awake"; "waking" -> "Waking…"; else -> "Off" })
            setTextViewText(R.id.w_sub, when (st) { "on" -> "$name is online"; "waking" -> "Waiting for it to answer"; else -> "Tap to wake" })
            setViewVisibility(R.id.w_add, View.GONE); setViewVisibility(R.id.w_btn, View.VISIBLE)
            setViewVisibility(R.id.w_halo, if (st == "waking") View.VISIBLE else View.GONE)
            setImageViewResource(R.id.w_btn, if (st == "on") R.drawable.wol_btn_awake else R.drawable.wol_btn_asleep)
            setContentDescription(R.id.w_root, "Wake $name")
            val wake = PendingIntent.getBroadcast(c, 4800 + id, Intent(c, WolWakeReceiver::class.java).setAction(ACTION_WAKE)
                .putExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, id), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
            setOnClickPendingIntent(R.id.w_root, wake)
        }

        /** Redraws every WoL widget (after the app refreshes the site, or a wake changes state). */
        fun refreshAll(c: Context) {
            try {
                val ctx = c.applicationContext
                val am = AppWidgetManager.getInstance(ctx)
                for (id in am.getAppWidgetIds(ComponentName(ctx, WolWidget::class.java))) am.updateAppWidget(id, views(ctx, id))
            } catch (_: Exception) {}
        }

        private fun signedIn() = !Store.site()?.token.isNullOrEmpty()

        /** Loads the site when the app is not open, so the widget knows who is awake. */
        fun load(c: Context) {
            if (!signedIn() || AppState.nodes().isNotEmpty()) return
            AppState.scope.launch { try { AppState.refresh() } catch (_: Exception) {}; refreshAll(c) }
        }

        fun wake(c: Context, id: Int) {
            val dev = pick(id)
            if (dev.isEmpty()) return
            if (!signedIn()) { Toast.makeText(c, "Sign in to Action Tunnel first", Toast.LENGTH_LONG).show(); return }
            if (state(dev) == "on") { Toast.makeText(c, "${pickName(id).ifEmpty { "It" }} is already awake", Toast.LENGTH_SHORT).show(); return }
            Store.putLong("wolw.at.$dev", System.currentTimeMillis()); refreshAll(c)
            AppState.scope.launch {
                val msg = try { "Wake sent by " + AppState.wake(dev) } catch (e: Exception) { Store.putLong("wolw.at.$dev", 0); e.message ?: "Could not send the wake" }
                Toast.makeText(c.applicationContext, msg, Toast.LENGTH_LONG).show(); refreshAll(c)
            }
            // follow it: every 5 s until it answers or 3 minutes pass, then the button shows awake or asleep
            follow?.cancel()
            follow = AppState.scope.launch {
                val t0 = System.currentTimeMillis()
                while (System.currentTimeMillis() - t0 < WAKE_MS + 5000) {
                    delay(5000)
                    try { AppState.refresh() } catch (_: Exception) {}
                    if (AppState.nodeObj(dev)?.b("online") == true) Store.putLong("wolw.at.$dev", 0)
                    refreshAll(c)
                    val busy = AppWidgetManager.getInstance(c).getAppWidgetIds(ComponentName(c, WolWidget::class.java)).any { state(pick(it)) == "waking" }
                    if (!busy) break
                }
                refreshAll(c)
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

/** The widget's power button (not exported: only this app's own button can send a wake). */
class WolWakeReceiver : android.content.BroadcastReceiver() {
    override fun onReceive(c: Context, i: Intent) {
        if (i.action != WolWidget.ACTION_WAKE) return
        widgetHaptic(c)
        WolWidget.wake(c, i.getIntExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, 0))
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
