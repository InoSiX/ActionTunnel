package app.actiontunnel

import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.Checkbox
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/**
 * after 1.0.3: where the phone's screen is shared into voice, pick the capture engine first
 * (Fast capture Smooth 60 / Eco 30, or Classic 15). The last choice is preselected.
 */
@Composable
fun VoiceSharePicker() {
    if (!VoiceScreenShare.picking) return
    var pick by remember { mutableStateOf(VoiceCfg.shareEngine) }
    AlertDialog(
        onDismissRequest = { VoiceScreenShare.picking = false },
        title = { Text("Share your screen") },
        text = {
            // scrolls: in landscape the choices are taller than the dialog
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                VoiceScreenShare.ENGINES.forEach { (k, label, sub) ->
                    Row(Modifier.fillMaxWidth().clickable { pick = k }.padding(vertical = 4.dp), verticalAlignment = Alignment.Top) {
                        RadioButton(pick == k, { pick = k })
                        Column(Modifier.padding(top = 10.dp)) {
                            Text(label, fontSize = 14.sp, fontWeight = FontWeight.Medium)
                            Text(sub, fontSize = 12.sp, color = muted())
                        }
                    }
                }
                Row(Modifier.fillMaxWidth().clickable { VoiceCfg.set("voiceOneCodec", !VoiceCfg.oneCodec) }, verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(VoiceCfg.oneCodec, { VoiceCfg.set("voiceOneCodec", it) })
                    Text("Use one video codec for everyone", fontSize = 14.sp)
                }
                Text(oneCodecNote(VoiceCfg.oneCodec), fontSize = 12.sp, color = muted())
                Text("Android asks next whether to share the whole screen or one app.", fontSize = 12.sp, color = muted())
            }
        },
        confirmButton = { TextButton({ VoiceScreenShare.startWith(AppState.ctx, pick) }) { Text("Share") } },
        dismissButton = { TextButton({ VoiceScreenShare.picking = false }) { Text("Cancel") } },
    )
}
