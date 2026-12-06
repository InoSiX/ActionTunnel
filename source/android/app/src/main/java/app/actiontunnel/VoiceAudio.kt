package app.actiontunnel

import android.content.Context
import android.media.AudioDeviceInfo
import android.media.AudioManager
import android.os.Build
import androidx.compose.foundation.layout.Column
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.unit.sp

/**
 * Where voice chat sounds (0.7.6): the phone's earpiece, the speaker or a Bluetooth headset.
 * Unless a choice was made, a connected Bluetooth headset is used, else the speaker. The route
 * is the phone's call route, used by voice in the app.
 */
object VoiceAudio {
    const val PHONE = "phone"; const val SPEAKER = "speaker"; const val BT = "bluetooth"
    var picked by mutableStateOf(Store.str("voiceOut", "")) // "" = automatic
    var tick by mutableIntStateOf(0) // devices came or went
    private var cb: android.media.AudioDeviceCallback? = null

    private fun am(ctx: Context) = ctx.getSystemService(AudioManager::class.java)

    private val BT_TYPES = buildSet {
        add(AudioDeviceInfo.TYPE_BLUETOOTH_SCO)
        if (Build.VERSION.SDK_INT >= 31) { add(AudioDeviceInfo.TYPE_BLE_HEADSET); add(AudioDeviceInfo.TYPE_BLE_SPEAKER) }
    }

    fun btConnected(ctx: Context): Boolean = try {
        if (Build.VERSION.SDK_INT >= 31) am(ctx).availableCommunicationDevices.any { it.type in BT_TYPES }
        else am(ctx).getDevices(AudioManager.GET_DEVICES_OUTPUTS).any { it.type == AudioDeviceInfo.TYPE_BLUETOOTH_SCO || it.type == AudioDeviceInfo.TYPE_BLUETOOTH_A2DP }
    } catch (_: Exception) { false }

    fun btName(ctx: Context): String = try {
        am(ctx).getDevices(AudioManager.GET_DEVICES_OUTPUTS).firstOrNull { it.type in BT_TYPES || it.type == AudioDeviceInfo.TYPE_BLUETOOTH_A2DP }?.productName?.toString() ?: ""
    } catch (_: Exception) { "" }

    /** The route in use: the choice, or Bluetooth when connected, else the speaker. */
    fun current(ctx: Context): String = picked.takeIf { it.isNotEmpty() && (it != BT || btConnected(ctx)) } ?: if (btConnected(ctx)) BT else SPEAKER

    fun pick(ctx: Context, v: String) { picked = v; Store.putStr("voiceOut", v); apply(ctx) }

    var callMode = false

    /** Sets the chosen route; with call=true also puts the phone in call mode (voice in the app). */
    fun apply(ctx: Context, call: Boolean = callMode) {
        val a = am(ctx); val want = current(ctx)
        try {
            val was = callMode
            callMode = call
            if (call) a.mode = AudioManager.MODE_IN_COMMUNICATION
            else if (was) a.mode = AudioManager.MODE_NORMAL // 0.8.7: voice as media audio
            if (Build.VERSION.SDK_INT >= 31) {
                val l = a.availableCommunicationDevices
                val dev = when (want) {
                    BT -> l.firstOrNull { it.type in BT_TYPES }
                    SPEAKER -> l.firstOrNull { it.type == AudioDeviceInfo.TYPE_BUILTIN_SPEAKER }
                    else -> l.firstOrNull { it.type == AudioDeviceInfo.TYPE_BUILTIN_EARPIECE }
                }
                if (dev != null) a.setCommunicationDevice(dev) else a.clearCommunicationDevice()
            } else {
                @Suppress("DEPRECATION")
                when (want) {
                    BT -> { a.isSpeakerphoneOn = false; a.startBluetoothSco(); a.isBluetoothScoOn = true }
                    SPEAKER -> { a.stopBluetoothSco(); a.isBluetoothScoOn = false; a.isSpeakerphoneOn = true }
                    else -> { a.stopBluetoothSco(); a.isBluetoothScoOn = false; a.isSpeakerphoneOn = false }
                }
            }
        } catch (_: Exception) { }
    }

    /** Gives the route back when voice ends. */
    fun release(ctx: Context) {
        val a = am(ctx)
        try {
            if (Build.VERSION.SDK_INT >= 31) a.clearCommunicationDevice()
            else @Suppress("DEPRECATION") { a.stopBluetoothSco(); a.isBluetoothScoOn = false; a.isSpeakerphoneOn = false }
            if (callMode) a.mode = AudioManager.MODE_NORMAL
            callMode = false
        } catch (_: Exception) { }
    }

    /** Follows headsets connecting and disconnecting: automatic picks Bluetooth as soon as it is there. */
    fun watch(ctx: Context) {
        if (cb != null) return
        val c = object : android.media.AudioDeviceCallback() {
            override fun onAudioDevicesAdded(d: Array<out AudioDeviceInfo>?) { tick++; apply(ctx) }
            override fun onAudioDevicesRemoved(d: Array<out AudioDeviceInfo>?) { tick++; apply(ctx) }
        }
        cb = c; am(ctx).registerAudioDeviceCallback(c, null)
    }

    fun unwatch(ctx: Context) { cb?.let { am(ctx).unregisterAudioDeviceCallback(it) }; cb = null }
}

/** Phone, Speaker, Bluetooth: the voice output picker. */
@Composable
fun VoiceOutputPicker() {
    val ctx = AppState.ctx
    @Suppress("UNUSED_VARIABLE") val t = VoiceAudio.tick
    DisposableEffect(Unit) { VoiceAudio.watch(ctx); onDispose { VoiceAudio.unwatch(ctx) } }
    val bt = VoiceAudio.btConnected(ctx)
    val cur = VoiceAudio.current(ctx)
    Column {
        Text("Sound comes from", fontSize = 12.sp, color = muted())
        Tabs(buildList {
            add(VoiceAudio.PHONE to "Phone")
            add(VoiceAudio.SPEAKER to "Speaker")
            if (bt) add(VoiceAudio.BT to VoiceAudio.btName(ctx).ifEmpty { "Bluetooth" }.take(24))
        }, cur) { VoiceAudio.pick(ctx, it) }
        Text(if (VoiceAudio.picked.isEmpty()) "Automatic: a Bluetooth headset when one is connected, otherwise the speaker." else "Your choice is kept. ${if (!bt) "No Bluetooth headset is connected." else ""}", fontSize = 11.sp, color = muted())
    }
}
