package app.actiontunnel

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.media.AudioDeviceInfo
import android.media.AudioManager
import android.os.Build
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Slider
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONObject

/**
 * Voice settings (0.8.7), kept on the phone, like Mumla's: how the microphone sends (push to
 * talk, voice activity, continuous), sensitivity and hold time, the microphone and its
 * clean-up, audio quality, where and how loud voice plays, sounds and notifications.
 */
object VoiceCfg {
    const val PTT = "ptt"; const val VAD = "vad"; const val ALWAYS = "always"

    var mode by mutableStateOf(Store.str("voiceMode", PTT).let { if (it == "open") VAD else it }) // "open" before 0.8.7
        private set
    var toggle by mutableStateOf(Store.bool("voiceToggle", false))      // tap to talk / tap to stop
    var volKey by mutableStateOf(Store.bool("voiceVolKey", false))      // volume-down talks while the app is open
    var beep by mutableStateOf(Store.bool("voiceBeep", true))
    var vad by mutableFloatStateOf(Store.str("voiceVad", "-50").toFloatOrNull() ?: -50f) // dB
    var holdMs by mutableIntStateOf(Store.long("voiceHold", 400).toInt())
    var inGain by mutableFloatStateOf(Store.str("voiceInGain", "1").toFloatOrNull() ?: 1f)
    var bitrate by mutableIntStateOf(Store.long("voiceBitrate", 40_000).toInt())
    var echo by mutableStateOf(Store.bool("voiceEcho", true))
    var noise by mutableStateOf(Store.bool("voiceNoise", true))
    var agc by mutableStateOf(Store.bool("voiceAgc", false))
    var input by mutableStateOf(Store.str("voiceIn", "")) // "" automatic, else "type:name"
    var callStream by mutableStateOf(Store.bool("voiceCall", true)) // call audio, else media audio
    var outVol by mutableFloatStateOf(Store.str("voiceOutVol", "1").toFloatOrNull() ?: 1f)
    var duck by mutableStateOf(Store.bool("voiceDuck", false))
    var notifyText by mutableStateOf(Store.bool("voiceNotify", true))
    var readAloud by mutableStateOf(Store.bool("voiceTts", false))
    var joinSounds by mutableStateOf(Store.bool("voiceJoinSounds", true))
    var shareSound by mutableStateOf(Store.bool("voiceShareSound", true)) // 1.0: send the shared screen's sound
    var oneCodec by mutableStateOf(Store.bool("voiceOneCodec", true)) // one video codec for every viewer of my screen
    var shareEngine by mutableStateOf(Store.str("voiceShareEngine", "smooth")) // after 1.0.3: smooth, eco, classic
    fun changeShareEngine(v: String) { shareEngine = v; Store.putStr("voiceShareEngine", v) }

    fun changeMode(m: String) { mode = m; Store.putStr("voiceMode", m); NativeVoice.held = false; Mic.update(); NativeVoice.sendPtt() }
    fun set(key: String, v: Boolean) {
        Store.putBool(key, v)
        when (key) {
            "voiceToggle" -> { toggle = v; NativeVoice.held = false; Mic.update() }
            "voiceVolKey" -> volKey = v
            "voiceBeep" -> beep = v
            "voiceEcho" -> { echo = v; Mic.reconfigure() }
            "voiceNoise" -> { noise = v; Mic.reconfigure() }
            "voiceAgc" -> { agc = v; Mic.reconfigure() }
            "voiceCall" -> { callStream = v; VoiceAudio.apply(AppState.ctx, v); VoiceSfu.restart() } // the player reopens itself
            "voiceDuck" -> duck = v
            "voiceNotify" -> notifyText = v
            "voiceTts" -> readAloud = v
            "voiceJoinSounds" -> joinSounds = v
            "voiceShareSound" -> shareSound = v
            "voiceOneCodec" -> { oneCodec = v; VoiceScreenShare.applyCodec() }
        }
    }
    fun changeVad(v: Float) { vad = v; Store.putStr("voiceVad", v.toInt().toString()) }
    fun changeHold(v: Int) { holdMs = v; Store.putLong("voiceHold", v.toLong()) }
    fun changeInGain(v: Float) { inGain = v; Store.putStr("voiceInGain", v.toString()) }
    fun changeOutVol(v: Float) { outVol = v; Store.putStr("voiceOutVol", v.toString()) }
    fun changeBitrate(v: Int) { bitrate = v; Store.putLong("voiceBitrate", v.toLong()); Mic.reconfigure() }
    fun changeInput(v: String) { input = v; Store.putStr("voiceIn", v); Mic.reconfigure() }

    private val IN_TYPES = buildSet {
        add(AudioDeviceInfo.TYPE_BUILTIN_MIC); add(AudioDeviceInfo.TYPE_WIRED_HEADSET); add(AudioDeviceInfo.TYPE_USB_DEVICE)
        add(AudioDeviceInfo.TYPE_USB_HEADSET); add(AudioDeviceInfo.TYPE_BLUETOOTH_SCO)
        if (Build.VERSION.SDK_INT >= 31) add(AudioDeviceInfo.TYPE_BLE_HEADSET)
    }
    private fun key(d: AudioDeviceInfo) = "${d.type}:${d.productName}"
    private fun label(d: AudioDeviceInfo) = when (d.type) {
        AudioDeviceInfo.TYPE_BUILTIN_MIC -> "Phone microphone" + if (d.address.isNotEmpty() && d.address != "bottom") " (${d.address})" else ""
        AudioDeviceInfo.TYPE_WIRED_HEADSET -> "Wired headset"
        AudioDeviceInfo.TYPE_BLUETOOTH_SCO -> "Bluetooth: ${d.productName}"
        AudioDeviceInfo.TYPE_USB_DEVICE, AudioDeviceInfo.TYPE_USB_HEADSET -> "USB: ${d.productName}"
        else -> d.productName.toString().ifEmpty { "Microphone" }
    }
    /** The microphones the phone has now, (key, label). */
    fun inputs(ctx: Context): List<Pair<String, String>> = try {
        ctx.getSystemService(AudioManager::class.java).getDevices(AudioManager.GET_DEVICES_INPUTS)
            .filter { it.type in IN_TYPES }.distinctBy { key(it) }.map { key(it) to label(it) }
    } catch (_: Exception) { emptyList() }
    fun inputDevice(ctx: Context): AudioDeviceInfo? = if (input.isEmpty()) null else try {
        ctx.getSystemService(AudioManager::class.java).getDevices(AudioManager.GET_DEVICES_INPUTS).firstOrNull { key(it) == input }
    } catch (_: Exception) { null }
}

/** What the person set for each voice user, by name: volume, muted here, messages ignored. */
object VoicePeople {
    data class P(val vol: Float = 1f, val mute: Boolean = false, val ignore: Boolean = false, val screenVol: Float = 1f)
    var tick by mutableIntStateOf(0)
    private val all: JSONObject by lazy { try { JSONObject(Store.str("voicePeople", "{}")) } catch (_: Exception) { JSONObject() } }

    fun get(name: String): P = all.optJSONObject(name)?.let { P(it.optDouble("vol", 1.0).toFloat(), it.optBoolean("mute"), it.optBoolean("ignore"), it.optDouble("screenVol", 1.0).toFloat()) } ?: P()
    fun ignored(name: String) = get(name).ignore
    fun names(): List<String> = all.keys().asSequence().toList().sortedBy { it.lowercase() }
    fun put(name: String, p: P) {
        if (p == P()) all.remove(name) else all.put(name, jobj("vol" to p.vol.toDouble(), "mute" to p.mute, "ignore" to p.ignore, "screenVol" to p.screenVol.toDouble()))
        Store.putStr("voicePeople", all.toString()); tick++
        NativeVoice.people()
    }
}

/** The settings screen: More › Voice › Settings. */
@Composable
fun VoiceSettingsScreen() {
    val ctx = AppState.ctx
    val c = VoiceCfg
    // the sensitivity meter: the microphone runs (without sending) while this screen is open
    DisposableEffect(Unit) { Mic.monitor = true; Mic.update(); onDispose { Mic.monitor = false; Mic.update() } }
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 12.dp, vertical = 4.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Card {
            SectionTitle("Transmission")
            Tabs(listOf(VoiceCfg.PTT to "Push to talk", VoiceCfg.VAD to "Voice activity", VoiceCfg.ALWAYS to "Continuous"), c.mode) { c.changeMode(it) }
            Text(when (c.mode) {
                VoiceCfg.PTT -> "You are heard only while you hold the talk button."
                VoiceCfg.VAD -> "The microphone sends when you speak louder than the sensitivity below."
                else -> "The microphone always sends (unless you mute). Best with a headset."
            }, fontSize = 12.sp, color = muted())
            if (c.mode == VoiceCfg.PTT) {
                SwitchRow("Tap to talk, tap again to stop", "Instead of holding the button.", c.toggle) { c.set("voiceToggle", it) }
                SwitchRow("Volume-down key talks", "While Action Tunnel is open on screen.", c.volKey) { c.set("voiceVolKey", it) }
                SwitchRow("Beep when talking starts and stops", null, c.beep) { c.set("voiceBeep", it) }
            }
            if (c.mode == VoiceCfg.VAD) {
                Text("Sensitivity: ${c.vad.toInt()} dB", fontSize = 14.sp, fontWeight = FontWeight.Medium)
                LevelMeter(NativeVoice.level, c.vad)
                Slider(c.vad, { c.changeVad(it) }, valueRange = -70f..-20f)
                Text("Speak normally: the bar should cross the line. Move the line right if background noise sets it off.", fontSize = 12.sp, color = muted())
                Text("Keep sending for ${c.holdMs} ms after you stop", fontSize = 14.sp)
                Slider(c.holdMs.toFloat(), { c.changeHold((it / 50).toInt() * 50) }, valueRange = 100f..2000f)
            }
        }
        Card {
            SectionTitle("Microphone")
            val ins = remember(VoiceAudio.tick) { VoiceCfg.inputs(ctx) }
            SelectField("Microphone", c.input, listOf("" to "Automatic (follows the sound output)") + ins) { c.changeInput(it) }
            if (c.mode != VoiceCfg.VAD) LevelMeter(NativeVoice.level, null)
            Text("Microphone boost: ${(c.inGain * 100).toInt()}%", fontSize = 14.sp)
            Slider(c.inGain, { c.changeInGain((it * 20).toInt() / 20f) }, valueRange = 0.5f..4f)
            SwitchRow("Echo cancellation", "Stops others hearing themselves through your speaker.", c.echo) { c.set("voiceEcho", it) }
            SwitchRow("Noise suppression", "Filters steady background noise.", c.noise) { c.set("voiceNoise", it) }
            SwitchRow("Automatic gain", "Evens out loud and quiet speech.", c.agc) { c.set("voiceAgc", it) }
            Text("Audio quality", fontSize = 14.sp, fontWeight = FontWeight.Medium)
            Tabs(listOf("16000" to "Low", "24000" to "Medium", "40000" to "Normal", "64000" to "High", "96000" to "Best"), c.bitrate.toString()) { c.changeBitrate(it.toInt()) }
            Text("${c.bitrate / 1000} kbit/s while talking, about ${c.bitrate * 3600L / 8 / 1_000_000} MB an hour of talking. Lower uses less mobile data.", fontSize = 12.sp, color = muted())
        }
        Card {
            SectionTitle("Sound")
            VoiceOutputPicker()
            Text("Audio type", fontSize = 14.sp, fontWeight = FontWeight.Medium)
            Tabs(listOf("call" to "Call audio", "media" to "Media audio"), if (c.callStream) "call" else "media") { c.set("voiceCall", it == "call") }
            Text(if (c.callStream) "Like a phone call: uses the call volume and the output picked above, with echo cancellation."
                else "Like music: uses the media volume and plays wherever media plays. Echo cancellation works less well.", fontSize = 12.sp, color = muted())
            Text("Voice volume: ${(c.outVol * 100).toInt()}%", fontSize = 14.sp)
            Slider(c.outVol, { c.changeOutVol((it * 20).toInt() / 20f) }, valueRange = 0.25f..3f)
            SwitchRow("Others quieter while I talk", null, c.duck) { c.set("voiceDuck", it) }
            SwitchRow("Send the sound of my shared screen", "Other apps' sound only: the voice chat is always left out, so nobody hears an echo.", c.shareSound) { c.set("voiceShareSound", it) }
            SwitchRow("Use one video codec for everyone", oneCodecNote(c.oneCodec), c.oneCodec) { c.set("voiceOneCodec", it) }
            Text("Screen share capture", fontSize = 14.sp, fontWeight = FontWeight.Medium)
            Tabs(VoiceScreenShare.ENGINES.map { it.first to it.second.substringAfter("· ") }, c.shareEngine) { c.changeShareEngine(it) }
            Text(VoiceScreenShare.ENGINES.firstOrNull { it.first == c.shareEngine }?.third ?: "", fontSize = 12.sp, color = muted())
        }
        Card {
            SectionTitle("Notifications")
            SwitchRow("Notify me of chat messages", "When the Voice screen is not open.", c.notifyText) { c.set("voiceNotify", it) }
            SwitchRow("Read chat messages aloud", null, c.readAloud) { c.set("voiceTts", it) }
            SwitchRow("Sounds when people join or leave my channel", null, c.joinSounds) { c.set("voiceJoinSounds", it) }
        }
        Card {
            SectionTitle("People")
            @Suppress("UNUSED_VARIABLE") val t = VoicePeople.tick
            val names = VoicePeople.names()
            if (names.isEmpty()) Text("Tap someone in the channel list to set their volume, mute them on this phone or ignore their messages.", fontSize = 12.sp, color = muted())
            names.forEach { n ->
                val p = VoicePeople.get(n)
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text(n, fontSize = 14.sp)
                        Text(listOfNotNull("volume ${(p.vol * 100).toInt()}%".takeIf { p.vol != 1f }, "screen sound ${(p.screenVol * 100).toInt()}%".takeIf { p.screenVol != 1f }, "muted".takeIf { p.mute }, "messages ignored".takeIf { p.ignore }).joinToString(" · "), fontSize = 12.sp, color = muted())
                    }
                    TextButton({ VoicePeople.put(n, VoicePeople.P()) }) { Text("Reset") }
                }
            }
        }
        Card {
            SectionTitle("Diagnostics")
            Text("Copy or export a .txt report with app version, Android device, voice settings, audio devices, and connection state (no passwords or tokens).", fontSize = 12.sp, color = muted())
            var diagStatus by remember { mutableStateOf("") }
            val saveDiag = androidx.activity.compose.rememberLauncherForActivityResult(androidx.activity.result.contract.ActivityResultContracts.CreateDocument("text/plain")) { uri ->
                if (uri != null) diagStatus = try {
                    ctx.contentResolver.openOutputStream(uri)!!.use { it.write(voiceDiagText(ctx).toByteArray()) }
                    "Saved"
                } catch (e: Exception) { "Save failed: ${e.message}" }
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedButton({
                    val txt = voiceDiagText(ctx)
                    val cm = ctx.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                    cm.setPrimaryClip(ClipData.newPlainText("Action Tunnel Diagnostics", txt))
                    diagStatus = "Copied to clipboard"
                }) { Text("Copy diagnostics") }
                OutlinedButton({ saveDiag.launch("actiontunnel-voice-diagnostics.txt") }) { Text("Save as .txt") }
            }
            if (diagStatus.isNotEmpty()) Text(diagStatus, fontSize = 12.sp, color = muted())
        }
        Text("These settings are kept on this phone.", fontSize = 11.sp, color = muted(), modifier = Modifier.padding(bottom = 16.dp))
    }
}

@Composable
private fun SwitchRow(title: String, sub: String?, on: Boolean, set: (Boolean) -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
        Column(Modifier.weight(1f)) {
            Text(title, fontSize = 14.sp)
            if (sub != null) Text(sub, fontSize = 12.sp, color = muted())
        }
        Switch(on, set)
    }
}

/** The microphone's loudness as a bar (-70…-20 dB), with the sensitivity line when given. */
@Composable
fun LevelMeter(db: Float, line: Float?) {
    val f = ((db + 70f) / 50f).coerceIn(0f, 1f)
    val over = line != null && db >= line
    BoxWithConstraints(Modifier.fillMaxWidth().height(14.dp).clip(RoundedCornerShape(7.dp)).background(MaterialTheme.colorScheme.surfaceVariant)) {
        Box(Modifier.fillMaxHeight().fillMaxWidth(f).background(if (over || line == null) Color(0xFF3FB950) else muted().copy(alpha = 0.5f)))
        if (line != null) {
            val x = maxWidth * ((line + 70f) / 50f).coerceIn(0f, 1f)
            Box(Modifier.offset(x = x - 1.dp).width(2.dp).fillMaxHeight().background(MaterialTheme.colorScheme.onSurface))
        }
    }
}

private fun voiceDiagText(ctx: Context): String = buildString {
    appendLine("Action Tunnel Diagnostics Report")
    appendLine("Generated (ISO): ${java.text.SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss'Z'", java.util.Locale.US).apply { timeZone = java.util.TimeZone.getTimeZone("UTC") }.format(java.util.Date())}")
    appendLine("Interface: Action Tunnel Android App")
    val pkg = try { ctx.packageManager.getPackageInfo(ctx.packageName, 0).versionName ?: "unknown" } catch (_: Exception) { "unknown" }
    appendLine("App Version: $pkg")
    appendLine("Android: ${Build.VERSION.RELEASE} (SDK ${Build.VERSION.SDK_INT})")
    appendLine("Device: ${Build.MANUFACTURER} ${Build.MODEL}")
    appendLine()
    appendLine("=== Voice Settings & State ===")
    appendLine("Connected: ${NativeVoice.connected}")
    appendLine("Owner: ${NativeVoice.owner}")
    appendLine("Mode: ${VoiceCfg.mode}")
    appendLine("VAD dB: ${VoiceCfg.vad.toInt()}")
    appendLine("Hold ms: ${VoiceCfg.holdMs}")
    appendLine("Bitrate: ${VoiceCfg.bitrate} bps")
    appendLine("Echo cancellation: ${VoiceCfg.echo}")
    appendLine("Noise suppression: ${VoiceCfg.noise}")
    appendLine("Auto gain: ${VoiceCfg.agc}")
    appendLine("Call audio stream: ${VoiceCfg.callStream}")
    appendLine("Input device: ${VoiceCfg.input.ifEmpty { "auto" }}")
    appendLine("Output volume: ${(VoiceCfg.outVol * 100).toInt()}%")
    appendLine("Share sound enabled: ${VoiceCfg.shareSound}")
    appendLine("Share capture: ${VoiceCfg.shareEngine}")
    appendLine("Muted: ${NativeVoice.muted}")
    appendLine("Deafened: ${NativeVoice.deaf}")
    appendLine("Audio codecs: Opus 48kHz (mono voice, stereo screen share)")
    val ins = VoiceCfg.inputs(ctx)
    appendLine("Available inputs: ${ins.size} (${ins.joinToString { it.second }})")
    append(Diag.section())
}

/** What "one video codec" means for someone sharing their screen. */
fun oneCodecNote(one: Boolean) = if (one) "H.265 while everyone watching can play it. When someone who cannot joins or leaves, the picture pauses for a moment while it changes."
    else "Those who can play H.265 get it and the rest get H.264. While both are watching, this phone makes two videos at once: more load, battery and upload. Not with Classic · 15."
