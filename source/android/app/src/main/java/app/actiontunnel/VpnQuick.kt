package app.actiontunnel

import android.app.Activity
import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService
import android.widget.RemoteViews
import android.widget.Toast
import kotlinx.coroutines.launch

/**
 * The VPN to the Cluster Master from outside the app (0.7.2): a quick settings tile and a
 * home screen widget. Both switch the same VPN as Settings › VPN; Android's one-time VPN
 * permission is asked through a see-through activity when it was never given.
 */
object VpnQuick {
    fun on(): Boolean = Vpn.state == "on" || Vpn.state == "connecting" || Vpn.isUp()

    fun label(): String = when {
        Vpn.state == "connecting" -> "Connecting…"
        Vpn.state == "on" && Vpn.handshake > 0 -> "Connected"
        Vpn.state == "on" || Vpn.isUp() -> "Waiting for the Cluster Master"
        Vpn.state == "error" -> Vpn.detail.ifEmpty { "Not connected" }
        else -> "Off"
    }

    /** Switches on or off; returns false when Android's VPN permission must be asked first. */
    fun toggle(c: Context): Boolean {
        if (Store.site()?.token.isNullOrEmpty()) {
            Toast.makeText(c, "Sign in to Action Tunnel first", Toast.LENGTH_LONG).show(); return true
        }
        if (on()) {
            AppState.scope.launch { Vpn.disconnect(); refresh(c) }
            return true
        }
        if (VpnService.prepare(c) != null) return false
        AppState.scope.launch { Vpn.connect(); refresh(c) }
        refresh(c)
        return true
    }

    /** Redraws the widgets and the tile after a change. */
    fun refresh(c: Context) {
        val ctx = c.applicationContext
        try {
            val am = AppWidgetManager.getInstance(ctx)
            val ids = am.getAppWidgetIds(ComponentName(ctx, VpnWidget::class.java))
            if (ids.isNotEmpty()) am.updateAppWidget(ids, VpnWidget.views(ctx))
        } catch (_: Exception) {}
        try { TileService.requestListeningState(ctx, ComponentName(ctx, VpnTileService::class.java)) } catch (_: Exception) {}
    }

    fun toggleIntent(c: Context): PendingIntent =
        PendingIntent.getActivity(c, 47, Intent(c, VpnToggleActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK).putExtra(EXTRA_FROM_WIDGET, true),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
}

class VpnTileService : TileService() {
    override fun onStartListening() = draw()

    private fun draw() {
        val t = qsTile ?: return
        t.state = if (VpnQuick.on()) Tile.STATE_ACTIVE else Tile.STATE_INACTIVE
        t.label = "Home VPN"
        if (Build.VERSION.SDK_INT >= 29) t.subtitle = VpnQuick.label().take(40)
        t.updateTile()
    }

    override fun onClick() {
        if (isLocked) { unlockAndRun { handleClick() }; return }
        handleClick()
    }

    private fun handleClick() {
        if (!VpnQuick.toggle(this)) {
            // Android's VPN permission was never given: ask it in a see-through window
            val i = Intent(this, VpnToggleActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            if (Build.VERSION.SDK_INT >= 34) startActivityAndCollapse(PendingIntent.getActivity(this, 48, i, PendingIntent.FLAG_IMMUTABLE))
            else @Suppress("DEPRECATION") startActivityAndCollapse(i)
            return
        }
        qsTile?.let { it.state = Tile.STATE_UNAVAILABLE; it.updateTile() }
        AppState.scope.launch { kotlinx.coroutines.delay(1500); draw(); kotlinx.coroutines.delay(4000); draw() }
    }
}

class VpnWidget : AppWidgetProvider() {
    companion object {
        /** A 2x1 power button: red off, yellow connecting, green connected, magenta fault. The words are short to fit. */
        fun views(c: Context): RemoteViews = RemoteViews(c.packageName, R.layout.widget_vpn).apply {
            val on = VpnQuick.on()
            val online = on && Vpn.handshake > 0
            val fault = !online && Vpn.state == "error"
            // "<cluster name> VPN"; just "VPN" before signing in
            val cluster = AppState.site.s("site", Store.site()?.name ?: "").trim()
            setTextViewText(R.id.w_title, "$cluster VPN".trim())
            setTextViewText(R.id.w_state, when { online -> "On"; fault -> "Fault"; on -> "Wait…"; else -> "Off" })
            setTextViewText(R.id.w_sub, when {
                online -> "Tap: off"
                fault -> if (on) "Tap: off" else "Tap: retry"
                on -> if (Vpn.state == "connecting") "Tap: cancel" else "No reply yet"
                else -> "Tap: connect"
            })
            setImageViewResource(R.id.w_btn, when { online -> R.drawable.vpn_btn_on; fault -> R.drawable.vpn_btn_fault; on -> R.drawable.vpn_btn_wait; else -> R.drawable.vpn_btn_off })
            setViewVisibility(R.id.w_halo, if (on && !online && !fault) android.view.View.VISIBLE else android.view.View.GONE)
            // the whole widget is the one button, so a press anywhere shows the pressed picture
            setContentDescription(R.id.w_root, if (on) "Switch the VPN off" else "Connect the VPN")
            setOnClickPendingIntent(R.id.w_root, VpnQuick.toggleIntent(c))
        }
    }

    override fun onUpdate(c: Context, am: AppWidgetManager, ids: IntArray) {
        am.updateAppWidget(ids, views(c))
    }
}

/** No window of its own: switches the VPN (asking Android's permission once if needed) and closes. */
class VpnToggleActivity : Activity() {
    override fun onCreate(b: Bundle?) {
        super.onCreate(b)
        if (b == null && intent.getBooleanExtra(EXTRA_FROM_WIDGET, false)) widgetHaptic(this)
        if (VpnQuick.toggle(this)) { finish(); return }
        val ask = VpnService.prepare(this)
        if (ask == null) { VpnQuick.toggle(this); finish() } else startActivityForResult(ask, 1)
    }

    @Deprecated("Activity result API is not needed for this one call")
    override fun onActivityResult(req: Int, res: Int, data: Intent?) {
        super.onActivityResult(req, res, data)
        if (res == RESULT_OK) VpnQuick.toggle(this)
        else Toast.makeText(this, "Android didn't allow the VPN", Toast.LENGTH_LONG).show()
        finish()
    }
}
