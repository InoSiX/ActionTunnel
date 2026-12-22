package app.actiontunnel

import android.content.Context
import android.media.AudioAttributes
import android.os.Build
import android.os.VibrationAttributes
import android.os.VibrationEffect
import android.os.Vibrator

const val EXTRA_FROM_WIDGET = "fromWidget"

/**
 * A short click when a home screen widget is pressed. A widget can't ask its launcher for it, so
 * the app vibrates itself. It is usually in the background then, where Android drops ordinary
 * touch vibrations, so this one is sent as hardware feedback (as a notification before Android 13).
 */
@Suppress("DEPRECATION")
fun widgetHaptic(c: Context) {
    try {
        val v = c.getSystemService(Vibrator::class.java) ?: return
        val click = VibrationEffect.createPredefined(VibrationEffect.EFFECT_CLICK)
        if (Build.VERSION.SDK_INT >= 33) v.vibrate(click, VibrationAttributes.createForUsage(VibrationAttributes.USAGE_HARDWARE_FEEDBACK))
        else v.vibrate(click, AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_NOTIFICATION).build())
    } catch (_: Exception) {}
}
