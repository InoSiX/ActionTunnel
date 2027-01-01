@file:OptIn(ExperimentalMaterial3Api::class, androidx.compose.foundation.ExperimentalFoundationApi::class)

package app.actiontunnel

import androidx.lifecycle.repeatOnLifecycle
import androidx.lifecycle.Lifecycle
import androidx.compose.ui.platform.LocalLifecycleOwner
import android.Manifest
import android.app.Application
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.biometric.BiometricManager.Authenticators.BIOMETRIC_WEAK
import androidx.biometric.BiometricManager.Authenticators.DEVICE_CREDENTIAL
import androidx.biometric.BiometricPrompt
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AccountTree
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.SystemUpdate
import androidx.compose.material.icons.automirrored.outlined.CompareArrows
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Cloud
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.material.icons.outlined.Home
import androidx.compose.material.icons.outlined.MoreHoriz
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.Wifi
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Public
import androidx.compose.foundation.basicMarquee
import androidx.compose.material.icons.automirrored.outlined.ShowChart
import androidx.compose.material3.Badge
import androidx.compose.foundation.layout.offset
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationRail
import androidx.compose.material3.NavigationRailItem
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.core.content.ContextCompat
import androidx.fragment.app.FragmentActivity
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.launch

class App : Application() {
    override fun onCreate() {
        super.onCreate()
        CrashLog.install(this)
        val nm = getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel("alerts", "Alerts from your devices", NotificationManager.IMPORTANCE_HIGH))
        nm.createNotificationChannel(NotificationChannel("downloads", "Downloads", NotificationManager.IMPORTANCE_LOW))
        nm.createNotificationChannel(NotificationChannel("voice", "Voice channel", NotificationManager.IMPORTANCE_LOW))
        nm.createNotificationChannel(NotificationChannel("push", "Alert connection", NotificationManager.IMPORTANCE_MIN))
        AppState.init(this)
    }
}

class BootReceiver : BroadcastReceiver() {
    override fun onReceive(c: Context, i: Intent) {
        if (i.action == Intent.ACTION_BOOT_COMPLETED && Store.bool("push", true)) {
            try {
                PushService.start(c)
            } catch (e: IllegalStateException) {
                if (Build.VERSION.SDK_INT >= 31 && e is android.app.ForegroundServiceStartNotAllowedException)
                    android.util.Log.w("ActionTunnel", "push service blocked at boot", e)
                else android.util.Log.w("ActionTunnel", "push service could not start at boot", e)
            } catch (e: Exception) {
                android.util.Log.w("ActionTunnel", "boot receiver failed", e)
            }
        }
    }
}

class MainActivity : FragmentActivity() {
    private var scanResult: CompletableDeferred<String?>? = null
    private val scanner = registerForActivityResult(ScanContract()) { r -> val d = scanResult; scanResult = null; d?.complete(r.contents) }
    private var notifDone: CompletableDeferred<Boolean>? = null
    private val notifPerm = registerForActivityResult(ActivityResultContracts.RequestPermission()) { val d = notifDone; notifDone = null; d?.complete(it) }
    suspend fun notifyPermission(): Boolean {
        val d = CompletableDeferred<Boolean>()
        notifDone?.complete(false); notifDone = d
        notifPerm.launch(Manifest.permission.POST_NOTIFICATIONS)
        return d.await()
    }
    // 0.7.5: Android asks the person before an app removes photos it did not take
    private var delDone: CompletableDeferred<Boolean>? = null
    private val delReq = registerForActivityResult(ActivityResultContracts.StartIntentSenderForResult()) { val d = delDone; delDone = null; d?.complete(it.resultCode == RESULT_OK) }
    suspend fun deleteMedia(uris: List<android.net.Uri>): Boolean {
        if (uris.isEmpty()) return true
        if (android.os.Build.VERSION.SDK_INT < 30) // Android 10: no system request; works with all-files access
            return uris.count { u -> try { contentResolver.delete(u, null, null) > 0 } catch (_: Exception) { false } } > 0
        val d = CompletableDeferred<Boolean>()
        delDone?.complete(false); delDone = d
        val pi = android.provider.MediaStore.createDeleteRequest(contentResolver, uris)
        delReq.launch(androidx.activity.result.IntentSenderRequest.Builder(pi.intentSender).build())
        return d.await()
    }
    private var photoResult: CompletableDeferred<String?>? = null
    private val photoPicker = registerForActivityResult(ActivityResultContracts.GetContent()) { uri ->
        val d = photoResult; photoResult = null
        if (d == null) return@registerForActivityResult
        if (uri == null) { d.complete(null); return@registerForActivityResult }
        Thread { d.complete(decodeQr(uri)) }.start() // a large photo takes a moment: not on the screen's thread
    }

    /** Reads a QR code from a photo or screenshot (the phone's own camera app focuses better on some tablets). */
    suspend fun qrFromPhoto(): String? {
        val d = CompletableDeferred<String?>()
        photoResult?.complete(null); photoResult = d
        photoPicker.launch("image/*")
        return d.await()
    }

    /**
     * 0.7.1: several tries, as a camera scan does. Until 0.7.0 one try on the full picture
     * failed on many screenshots: very large pictures ran out of memory, light-on-dark codes
     * and codes shown much larger or smaller than the reader expects were not found.
     */
    private fun decodeQr(uri: android.net.Uri): String? = try {
        val o = android.graphics.BitmapFactory.Options().apply { inJustDecodeBounds = true }
        contentResolver.openInputStream(uri)!!.use { android.graphics.BitmapFactory.decodeStream(it, null, o) }
        var sample = 1
        while (maxOf(o.outWidth, o.outHeight) / sample > 3000) sample *= 2
        val full = contentResolver.openInputStream(uri)!!.use {
            android.graphics.BitmapFactory.decodeStream(it, null, android.graphics.BitmapFactory.Options().apply { inSampleSize = sample; inPreferredConfig = android.graphics.Bitmap.Config.ARGB_8888 })
        }!!
        val sizes = listOf(0, 1600, 1000, 640)
        var found: String? = null
        loop@ for (sz in sizes) {
            val bmp = if (sz == 0 || maxOf(full.width, full.height) <= sz) full else {
                val k = sz.toFloat() / maxOf(full.width, full.height)
                android.graphics.Bitmap.createScaledBitmap(full, maxOf(1, (full.width * k).toInt()), maxOf(1, (full.height * k).toInt()), true)
            }
            val px = IntArray(bmp.width * bmp.height)
            bmp.getPixels(px, 0, bmp.width, 0, 0, bmp.width, bmp.height)
            val src = com.google.zxing.RGBLuminanceSource(bmp.width, bmp.height, px)
            for (lum in listOf<com.google.zxing.LuminanceSource>(src, src.invert())) {
                for (bin in listOf(com.google.zxing.common.HybridBinarizer(lum), com.google.zxing.common.GlobalHistogramBinarizer(lum))) {
                    try {
                        val r = com.google.zxing.MultiFormatReader().decode(com.google.zxing.BinaryBitmap(bin), mapOf(
                            com.google.zxing.DecodeHintType.TRY_HARDER to true,
                            com.google.zxing.DecodeHintType.POSSIBLE_FORMATS to listOf(com.google.zxing.BarcodeFormat.QR_CODE)))
                        found = r.text; break@loop
                    } catch (_: Exception) { }
                }
            }
            if (bmp !== full) bmp.recycle()
        }
        full.recycle()
        found ?: ""
    } catch (_: Throwable) { "" }

    suspend fun scanQr(): String? {
        val d = CompletableDeferred<String?>()
        scanResult?.complete(null); scanResult = d
        scanner.launch(ScanOptions().setDesiredBarcodeFormats(ScanOptions.QR_CODE).setPrompt("Hold the code inside the frame. Too small? Tap \"Enlarge the code\" on the PC.")
            .setBeepEnabled(false).setOrientationLocked(false).setCameraId(0).addExtra("SCAN_TYPE", 0))
        return d.await()
    }

    private var storagePerm: CompletableDeferred<Boolean>? = null
    private val storageLauncher = registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { r -> val d = storagePerm; storagePerm = null; d?.complete(r.values.all { it }) }

    /** Android 10: the storage permission for all-files access (Android 11 and later use a settings page). */
    suspend fun storagePermission(): Boolean {
        if (!Explain.ask("Access to this phone's files", Explain.ALL_FILES_10)) return false
        val d = CompletableDeferred<Boolean>()
        storagePerm?.complete(false); storagePerm = d
        storageLauncher.launch(arrayOf(Manifest.permission.READ_EXTERNAL_STORAGE, Manifest.permission.WRITE_EXTERNAL_STORAGE))
        return d.await()
    }

    private var mediaPerm: CompletableDeferred<Boolean>? = null
    private val mediaLauncher = registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { r -> val d = mediaPerm; mediaPerm = null; d?.complete(r.values.all { it }) }
    /** Photos and videos, for phone backup (0.7.4). */
    suspend fun mediaPermission(): Boolean {
        if (!Explain.ask("Photos and videos", Explain.MEDIA)) return false
        val d = CompletableDeferred<Boolean>()
        mediaPerm?.complete(false); mediaPerm = d
        mediaLauncher.launch(if (Build.VERSION.SDK_INT >= 33) arrayOf(Manifest.permission.READ_MEDIA_IMAGES, Manifest.permission.READ_MEDIA_VIDEO) else arrayOf(Manifest.permission.READ_EXTERNAL_STORAGE))
        return d.await()
    }

    private var anyPerm: CompletableDeferred<Boolean>? = null
    private val anyLauncher = registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { r -> val d = anyPerm; anyPerm = null; d?.complete(r.values.all { it }) }
    /** 0.9.2: any runtime permissions (phone backup's contacts, messages, call log, music); the caller explains first. */
    suspend fun anyPermission(perms: Array<String>): Boolean {
        if (perms.all { ContextCompat.checkSelfPermission(this, it) == android.content.pm.PackageManager.PERMISSION_GRANTED }) return true
        val d = CompletableDeferred<Boolean>()
        anyPerm?.complete(false); anyPerm = d
        anyLauncher.launch(perms)
        return d.await()
    }

    private var micPerm: CompletableDeferred<Boolean>? = null
    private val micLauncher = registerForActivityResult(ActivityResultContracts.RequestPermission()) { val d = micPerm; micPerm = null; d?.complete(it) }
    /** The microphone, for voice chat in the full interface (0.7.2). */
    suspend fun micPermission(): Boolean {
        if (ContextCompat.checkSelfPermission(this, Manifest.permission.RECORD_AUDIO) == android.content.pm.PackageManager.PERMISSION_GRANTED) return true
        if (!Explain.ask("Microphone", Explain.MIC)) return false
        val d = CompletableDeferred<Boolean>()
        micPerm?.complete(false); micPerm = d
        micLauncher.launch(Manifest.permission.RECORD_AUDIO)
        return d.await()
    }

    private var vpnPerm: CompletableDeferred<Boolean>? = null
    private val vpnLauncher = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { r -> val d = vpnPerm; vpnPerm = null; d?.complete(r.resultCode == RESULT_OK) }

    /** Asks Android once for permission to set up a VPN (the system shows its own dialog). */
    suspend fun vpnPermission(): Boolean {
        val i = android.net.VpnService.prepare(this) ?: return true
        if (!Explain.ask("VPN connection", Explain.VPN)) return false
        val d = CompletableDeferred<Boolean>()
        vpnPerm?.complete(false); vpnPerm = d
        vpnLauncher.launch(i)
        return d.await()
    }

    private var credDone: CompletableDeferred<Boolean>? = null
    private val credLauncher = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
        val d = credDone; credDone = null; if (bioDone === d) bioDone = null; d?.complete(r.resultCode == RESULT_OK)
    }
    private var bioDone: CompletableDeferred<Boolean>? = null
    private var bioPrompt: BiometricPrompt? = null

    private val hookVpn: suspend () -> Boolean = { vpnPermission() }
    private val hookMic: suspend () -> Boolean = { micPermission() }
    private val hookStorage: suspend () -> Boolean = { storagePermission() }
    private val hookMedia: suspend () -> Boolean = { mediaPermission() }
    private val hookPerms: suspend (Array<String>) -> Boolean = { anyPermission(it) }
    private val hookNotify: suspend () -> Boolean = { notifyPermission() }
    private val hookBiometric: suspend (String) -> Boolean = { what -> biometric(what) }
    private val hookScan: suspend () -> String? = { scanQr() }
    private val hookDeleteMedia: suspend (List<android.net.Uri>) -> Boolean = { deleteMedia(it) }
    private val hookPhoto: suspend () -> String? = { qrFromPhoto() }

    private var actDone: CompletableDeferred<Boolean>? = null
    private val actLauncher = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { r -> val d = actDone; actDone = null; d?.complete(r.resultCode == RESULT_OK) }
    /** 0.9.4: any Android screen that answers OK or not (phone restore asks to be the messaging app for a moment). */
    suspend fun forResult(i: Intent): Boolean {
        val d = CompletableDeferred<Boolean>()
        actDone?.complete(false); actDone = d
        try { actLauncher.launch(i) } catch (_: Exception) { actDone = null; return false }
        return d.await()
    }
    private val hookActivity: suspend (Intent) -> Boolean = { forResult(it) }

    private var screenCapDone: CompletableDeferred<Pair<Int, Intent>?>? = null
    private val screenCapLauncher = registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { r ->
        val d = screenCapDone; screenCapDone = null
        val data = r.data
        d?.complete(if (r.resultCode == RESULT_OK && data != null) r.resultCode to data else null)
    }
    suspend fun requestScreenCapture(): Pair<Int, Intent>? {
        val mpm = getSystemService(android.media.projection.MediaProjectionManager::class.java) ?: return null
        val d = CompletableDeferred<Pair<Int, Intent>?>()
        screenCapDone?.complete(null); screenCapDone = d
        try { screenCapLauncher.launch(mpm.createScreenCaptureIntent()) } catch (_: Exception) { screenCapDone = null; return null }
        return d.await()
    }
    private val hookScreenCapture: suspend () -> Pair<Int, Intent>? = { requestScreenCapture() }

    /** 0.8.7: with the voice setting on, the volume-down key is the talk button while the app is open. */
    override fun dispatchKeyEvent(event: android.view.KeyEvent): Boolean {
        if (event.keyCode == android.view.KeyEvent.KEYCODE_VOLUME_DOWN && VoiceCfg.volKey && VoiceCfg.mode == VoiceCfg.PTT && NativeVoice.connected) {
            when (event.action) {
                android.view.KeyEvent.ACTION_DOWN -> if (event.repeatCount == 0) NativeVoice.talk(true)
                android.view.KeyEvent.ACTION_UP -> NativeVoice.talk(false)
            }
            return true
        }
        return super.dispatchKeyEvent(event)
    }

    override fun onStart() { super.onStart(); AppState.onForeground() }
    override fun onStop() { AppState.onBackground(); super.onStop() }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        Act.vpn = hookVpn
        Act.mic = hookMic
        Act.storage = hookStorage
        enableEdgeToEdge()
        Act.media = hookMedia
        Act.perms = hookPerms
        Act.notify = hookNotify // asked after sign-in, explained first (0.7.4)
        AppState.biometric = hookBiometric
        Act.scan = hookScan
        Act.deleteMedia = hookDeleteMedia
        Act.photo = hookPhoto
        Act.activity = hookActivity
        Act.screenCapture = hookScreenCapture
        setContent { AppTheme { Root() } }
        openFrom(intent)
    }

    override fun onDestroy() {
        if (Act.vpn === hookVpn) Act.vpn = null
        if (Act.mic === hookMic) Act.mic = null
        if (Act.storage === hookStorage) Act.storage = null
        if (Act.media === hookMedia) Act.media = null
        if (Act.perms === hookPerms) Act.perms = null
        if (Act.notify === hookNotify) Act.notify = null
        if (AppState.biometric === hookBiometric) AppState.biometric = null
        if (Act.scan === hookScan) Act.scan = null
        if (Act.deleteMedia === hookDeleteMedia) Act.deleteMedia = null
        if (Act.photo === hookPhoto) Act.photo = null
        if (Act.activity === hookActivity) Act.activity = null
        if (Act.screenCapture === hookScreenCapture) Act.screenCapture = null
        actDone?.complete(false); actDone = null
        screenCapDone?.complete(null); screenCapDone = null
        scanResult?.complete(null); scanResult = null
        notifDone?.complete(false); notifDone = null
        delDone?.complete(false); delDone = null
        photoResult?.complete(null); photoResult = null
        storagePerm?.complete(false); storagePerm = null
        anyPerm?.complete(false); anyPerm = null
        mediaPerm?.complete(false); mediaPerm = null
        micPerm?.complete(false); micPerm = null
        vpnPerm?.complete(false); vpnPerm = null
        credDone?.complete(false); credDone = null
        bioPrompt?.cancelAuthentication(); bioPrompt = null
        bioDone?.complete(false); bioDone = null
        super.onDestroy()
    }

    /** A notification that names a screen ("transfers") opens it (0.7.5). */
    override fun onNewIntent(intent: Intent) { super.onNewIntent(intent); openFrom(intent) }
    private fun openFrom(i: Intent?) {
        when (i?.getStringExtra("open")) {
            "transfers" -> AppState.go("transfers")
            "voice" -> AppState.go("more", "voice")
            "notes" -> AppState.go("more", "notes")
        }
    }

    private fun noScreenLock(): Boolean = getSystemService(android.app.KeyguardManager::class.java)?.isDeviceSecure == false

    private fun confirmDeviceCredential(what: String, d: CompletableDeferred<Boolean>) {
        if (noScreenLock()) { if (bioDone === d) { bioDone = null; bioPrompt = null }; d.complete(true); return }
        if (Build.VERSION.SDK_INT >= 30) {
            try {
                val p = BiometricPrompt(this, ContextCompat.getMainExecutor(this), object : BiometricPrompt.AuthenticationCallback() {
                    override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                        if (bioDone === d) { bioDone = null; bioPrompt = null }
                        d.complete(true)
                    }
                    override fun onAuthenticationError(code: Int, msg: CharSequence) {
                        if (bioDone === d) { bioDone = null; bioPrompt = null }
                        if (code == BiometricPrompt.ERROR_NO_DEVICE_CREDENTIAL) AppState.toast("Set up a screen lock, or turn off confirmation in Settings.")
                        d.complete(false)
                    }
                })
                bioPrompt = p
                p.authenticate(BiometricPrompt.PromptInfo.Builder().setTitle("Confirm").setSubtitle(what).setAllowedAuthenticators(DEVICE_CREDENTIAL).build())
                return
            } catch (_: Exception) {}
        }
        val km = getSystemService(android.app.KeyguardManager::class.java)
        @Suppress("DEPRECATION")
        val ci = km?.createConfirmDeviceCredentialIntent("Confirm", what)
        if (ci == null) {
            if (bioDone === d) { bioDone = null; bioPrompt = null }
            AppState.toast("Set up a screen lock, or turn off confirmation in Settings.")
            d.complete(false)
            return
        }
        credDone?.complete(false)
        credDone = d
        credLauncher.launch(ci)
    }

    private suspend fun biometric(what: String): Boolean {
        bioPrompt?.cancelAuthentication()
        bioDone?.complete(false)
        val d = CompletableDeferred<Boolean>()
        bioDone = d
        val prompt = BiometricPrompt(this, ContextCompat.getMainExecutor(this), object : BiometricPrompt.AuthenticationCallback() {
            override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                if (bioDone === d) { bioDone = null; bioPrompt = null }
                d.complete(true)
            }
            override fun onAuthenticationError(code: Int, msg: CharSequence) {
                if (bioDone === d) bioPrompt = null
                if (noScreenLock() && (code == BiometricPrompt.ERROR_NO_BIOMETRICS || code == BiometricPrompt.ERROR_HW_NOT_PRESENT || code == BiometricPrompt.ERROR_NO_DEVICE_CREDENTIAL)) {
                    // no lock screen set up at all: allow, as before (the app itself is signed in)
                    if (bioDone === d) bioDone = null
                    d.complete(true)
                } else if (code == BiometricPrompt.ERROR_HW_UNAVAILABLE || code == BiometricPrompt.ERROR_NO_BIOMETRICS || code == BiometricPrompt.ERROR_HW_NOT_PRESENT) {
                    confirmDeviceCredential(what, d)
                } else {
                    if (bioDone === d) bioDone = null
                    if (code == BiometricPrompt.ERROR_NO_DEVICE_CREDENTIAL) AppState.toast("Set up a screen lock, or turn off confirmation in Settings.")
                    d.complete(false)
                }
            }
        })
        bioPrompt = prompt
        try {
            prompt.authenticate(BiometricPrompt.PromptInfo.Builder().setTitle("Confirm").setSubtitle(what).setAllowedAuthenticators(BIOMETRIC_WEAK or DEVICE_CREDENTIAL).build())
        } catch (_: Exception) {
            confirmDeviceCredential(what, d)
        }
        return d.await()
    }
}

object Act {
    var deleteMedia: (suspend (List<android.net.Uri>) -> Boolean)? = null
    var vpn: (suspend () -> Boolean)? = null
    var mic: (suspend () -> Boolean)? = null
    var storage: (suspend () -> Boolean)? = null
    var notify: (suspend () -> Boolean)? = null
    var media: (suspend () -> Boolean)? = null
    var perms: (suspend (Array<String>) -> Boolean)? = null
    var scan: (suspend () -> String?)? = null
    var photo: (suspend () -> String?)? = null
    var activity: (suspend (Intent) -> Boolean)? = null
    var screenCapture: (suspend () -> Pair<Int, Intent>?)? = null
}

@Composable
fun Root() {
    Surface(Modifier.fillMaxSize(), color = MaterialTheme.colorScheme.background) {
        when (AppState.screen) {
            Screen.Sites -> SitesScreen()
            Screen.Pair -> PairScreen()
            Screen.Login -> LoginScreen()
            Screen.Reset -> ResetScreen()
            Screen.Main -> MainScaffold()
        }
        CrashLog.pending?.let { f -> CrashDialog(f) { CrashLog.seen(f) } }
        ExplainDialog()
        RdpUserDialog()
        VncWarnDialog()
    }
}

@Composable
fun Centered(content: @Composable () -> Unit) {
    Box(Modifier.fillMaxSize().imePadding().verticalScroll(rememberScrollState()).padding(24.dp), contentAlignment = Alignment.Center) {
        Column(Modifier.widthIn(max = 460.dp).fillMaxWidth().padding(top = 48.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) { content() }
    }
}

@Composable
fun Logo() = androidx.compose.foundation.Image(androidx.compose.ui.res.painterResource(R.drawable.at_logo), null, Modifier.size(56.dp).clip(RoundedCornerShape(12.dp)))

@Composable
fun SitesScreen() = Centered {
    var reloadTick by remember { mutableStateOf(0) }
    @Suppress("UNUSED_EXPRESSION") reloadTick
    Logo()
    Text("Action Tunnel", style = MaterialTheme.typography.headlineSmall)
    Text("To get started, open Action Tunnel on a PC and go to Admin › Devices › Pair a phone. It shows a code to scan.", color = muted(), fontSize = 14.sp)
    Store.loadError?.let { e ->
        Banner(e, warnC()) {
            TextButton({ if (Store.reload()) Store.site()?.let { AppState.selectSite(it) }; reloadTick++ }) { Text("Retry") }
            TextButton({ Store.discardLocked(); reloadTick++ }) { Text("Start over") }
        }
    }
    Store.sites.forEach { s ->
        Card {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) { Text(s.name, style = MaterialTheme.typography.titleMedium); Text("${s.nodes.size} devices${if (s.user.isNotEmpty()) " · " + s.user else ""}", color = muted(), fontSize = 12.sp) }
                Button({ AppState.selectSite(s) }) { Text("Open") }
            }
        }
    }
    Button({ AppState.screen = Screen.Pair }, Modifier.fillMaxWidth().height(52.dp)) { Icon(Icons.Outlined.QrCodeScanner, null); Spacer(Modifier.size(8.dp)); Text("Pair with a cluster") }
}

@Composable
fun PairScreen() {
    var addr by remember { mutableStateOf("") }
    var code by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var err by remember { mutableStateOf("") }
    var fp by remember { mutableStateOf("") }
    val scope = rememberCoroutineScope()
    fun doPair(p: Pairing.Payload) {
        busy = true; err = ""
        scope.launch {
            try { val s = Pairing.pair(p) { fp = it }; AppState.selectSite(s) } catch (e: Exception) { err = e.message ?: "Pairing didn't work" } finally { busy = false }
        }
    }
    Centered {
        Logo()
        Text("Pair with a cluster", style = MaterialTheme.typography.headlineSmall)
        Text("On a PC, open Admin › Devices › Pair a phone. Then scan the code it shows.", color = muted(), fontSize = 14.sp)
        Button({ scope.launch { val t = Act.scan?.invoke(); val p = t?.let { if (QrKinds.kind(it) == QrKinds.Kind.PAIR) Pairing.parse(it) else null }; if (p != null) doPair(p) else if (t != null) err = QrKinds.needPairing(t) } },
            Modifier.fillMaxWidth().height(52.dp), enabled = !busy) { Icon(Icons.Outlined.QrCodeScanner, null); Spacer(Modifier.size(8.dp)); Text("Scan the code") }
        OutlinedButton({ scope.launch { val t = Act.photo?.invoke(); val p = t?.let { if (QrKinds.kind(it) == QrKinds.Kind.PAIR) Pairing.parse(it) else null }; if (p != null) doPair(p) else if (t != null) err = if (t.isEmpty()) "Couldn't find an Action Tunnel code in that picture." else QrKinds.needPairing(t) } },
            Modifier.fillMaxWidth(), enabled = !busy) { Text("From a photo or screenshot") }
        Text("Or type it", style = MaterialTheme.typography.titleMedium)
        OutlinedTextField(addr, { addr = it }, label = { Text("PC address, e.g. 192.168.1.20") }, singleLine = true, modifier = Modifier.fillMaxWidth())
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedTextField(code, { code = it.filter { c -> c.isDigit() }.take(8) }, label = { Text("8-digit code") }, singleLine = true, modifier = Modifier.weight(1f),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
            FieldButton(if (busy) "Pairing…" else "Pair", !busy && addr.isNotBlank() && code.length == 8) {
                val a = addr.trim().let { if (it.contains(":")) it else "$it:47110" }
                doPair(Pairing.Payload("", "", "", "", listOf(a), emptyList(), "", code))
            }
        }
        if (fp.isNotEmpty()) Text("Certificate fingerprint: ${fp.take(32)}… Check it matches Settings › General on the PC.", fontSize = 12.sp, color = muted(), fontFamily = FontFamily.Monospace)
        if (err.isNotEmpty()) Text(err, color = crit())
        TextButton({ AppState.screen = Screen.Sites }) { Text("Back") }
    }
}

@Composable
fun LoginScreen() {
    val site = Store.site()
    var user by remember { mutableStateOf(site?.user ?: "") }
    var pass by remember { mutableStateOf("") }
    var totp by remember { mutableStateOf("") }
    var needTotp by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var err by remember { mutableStateOf("") }
    // 0.9.2: the cluster no longer knows this phone (removed, or revoked by a Master Recovery)
    var unpaired by remember { mutableStateOf(false) }
    fun failed(e: Exception) {
        err = e.message ?: ""
        unpaired = e is ApiError && e.code == 401 && (e.data.optBoolean("unpaired") || err.contains("not paired", true))
    }
    val scope = rememberCoroutineScope()
    // 1.0.9: the phone finds out by itself, before anyone types a password
    var check by remember { mutableStateOf<org.json.JSONObject?>(null) }
    var looks by remember { mutableStateOf(0) }
    LaunchedEffect(site?.id, looks) {
        val r = AppState.conn?.check()
        check = r
        if (r != null && !r.b("paired") && (r.s("why") == "revoked" || r.s("why") == "removed")) {
            AppState.conn?.forgetSignIn()
            Vpn.disconnect() // its key was replaced or removed: a dead tunnel would only block the phone
        }
    }
    val why = check?.takeIf { !it.b("paired") }?.s("why") ?: ""
    val gone = why == "revoked" || why == "removed"
    Centered {
        Logo()
        Text("Sign in", style = MaterialTheme.typography.headlineSmall)
        Text(site?.name ?: "", color = muted())
        OutlinedTextField(user, { user = it }, label = { Text("User name") }, singleLine = true, modifier = Modifier.fillMaxWidth())
        OutlinedTextField(pass, { pass = it }, label = { Text("Password") }, singleLine = true, modifier = Modifier.fillMaxWidth(),
            visualTransformation = PasswordVisualTransformation(), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password))
        if (needTotp) OutlinedTextField(totp, { totp = it }, label = { Text("Two-factor code") }, singleLine = true, modifier = Modifier.fillMaxWidth(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number))
        Button({
            busy = true; err = ""
            scope.launch {
                try { AppState.login(user.trim(), pass, totp) } catch (e: ApiError) { if (e.data.b("totp")) needTotp = true; failed(e) } catch (e: Exception) { failed(e) } finally { busy = false }
            }
        }, Modifier.fillMaxWidth().height(52.dp), enabled = !busy) { Text(if (busy) "Signing in…" else "Sign in") }
        // 0.8.3: the sign-in QR codes made in Profile › QR codes or Admin › Users, as on the PC
        fun withCode(t: String?, none: String) {
            if (t == null) return
            if (!AppState.isSigninCode(t)) { err = if (t.isEmpty()) none else QrKinds.needSignin(t); return }
            busy = true; err = ""
            scope.launch { try { AppState.loginQr(t) } catch (e: Exception) { failed(e) } finally { busy = false } }
        }
        // one row each: side by side the first one broke over two lines
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            OutlinedButton({ scope.launch { withCode(Act.scan?.invoke(), "That isn't an Action Tunnel sign-in code.") } }, Modifier.fillMaxWidth(), enabled = !busy) {
                Icon(Icons.Outlined.QrCodeScanner, null); Spacer(Modifier.size(6.dp)); Text("Sign in (QR code)") }
            OutlinedButton({ scope.launch { withCode(Act.photo?.invoke(), "Couldn't find a sign-in code in that picture.") } }, Modifier.fillMaxWidth(), enabled = !busy) { Text("Sign in from a photo of the code") }
        }
        if (check?.b("cutOff") == true) Card(Modifier.fillMaxWidth()) {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("${check?.s("device")} is cut off", style = MaterialTheme.typography.titleMedium, color = crit())
                Text("The only device in reach is refused by the rest of ${site?.name ?: "the cluster"}, so anything it shows is old. Try again on your home network, or open it and ask to rejoin.", fontSize = 14.sp)
                OutlinedButton({ looks++ }, Modifier.fillMaxWidth()) { Text("Look again") }
            }
        }
        if (unpaired || gone) Card(Modifier.fillMaxWidth()) {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(when (why) { "revoked" -> "This phone was revoked"; "removed" -> "This phone was removed"; else -> "This phone has to be paired again" }, style = MaterialTheme.typography.titleMedium)
                Text(when (why) {
                    "revoked" -> "A Master Recovery of ${site?.name ?: "the cluster"} revoked this phone. It can't sign in, and the VPN is off."
                    "removed" -> "This phone was removed from ${site?.name ?: "the cluster"}. It can't sign in, and the VPN is off."
                    else -> "${site?.name ?: "The cluster"} no longer knows this phone: it was removed, or revoked by a Master Recovery."
                } + " Your account and password are fine.", fontSize = 14.sp)
                Text("1. On a PC, sign in and open Admin › Devices › Pair a phone.\n2. Tap Pair again below and scan the code it shows.\n3. Sign in.", fontSize = 14.sp)
                Text("The phone's old entry is replaced, so it is not listed twice.", color = muted(), fontSize = 12.sp)
                Button({ AppState.screen = Screen.Pair }, Modifier.fillMaxWidth()) { Icon(Icons.Outlined.QrCodeScanner, null); Spacer(Modifier.size(8.dp)); Text("Pair again") }
            }
        } else if (err.isNotEmpty()) Text(err, color = crit())
        Row { Spacer(Modifier.weight(1f)); TextButton({ AppState.screen = Screen.Reset }) { Text("Forgot password?") } }
        TextButton({ AppState.screen = Screen.Sites }) { Text("Other clusters") }
    }
}

/** 0.8.3: forgot the password: choose a new one; the master or a user manager approves it. */
@Composable
fun ResetScreen() {
    var user by remember { mutableStateOf(Store.site()?.user ?: "") }
    var pass by remember { mutableStateOf("") }
    var again by remember { mutableStateOf("") }
    var note by remember { mutableStateOf("") }
    var msg by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    Centered {
        Text("Forgot your password?", style = MaterialTheme.typography.headlineSmall)
        Text("Choose a new password. It takes effect once the master of ${Store.site()?.name ?: "the cluster"} (or a user manager) approves it, so tell them you asked. Until then your old password still works.", color = muted())
        OutlinedTextField(user, { user = it }, label = { Text("User name") }, singleLine = true, modifier = Modifier.fillMaxWidth())
        OutlinedTextField(pass, { pass = it }, label = { Text("New password (10 or more characters)") }, singleLine = true, modifier = Modifier.fillMaxWidth(), visualTransformation = PasswordVisualTransformation())
        OutlinedTextField(again, { again = it }, label = { Text("New password again") }, singleLine = true, modifier = Modifier.fillMaxWidth(), visualTransformation = PasswordVisualTransformation())
        OutlinedTextField(note, { note = it }, label = { Text("Note for the master (how they can tell it's you)") }, singleLine = true, modifier = Modifier.fillMaxWidth())
        Button({
            if (pass != again) { msg = "The passwords don't match."; return@Button }
            busy = true
            scope.launch {
                msg = try {
                    val c = AppState.conn ?: throw ApiError(0, "No cluster")
                    c.call("POST", "/api/account/reset", jobj("user" to user.trim(), "password" to pass, "note" to note), null,
                        mapOf("X-AT-Device" to "${c.site.deviceId}:${c.site.deviceSecret}")).s("message")
                } catch (e: Exception) { e.message ?: "" } finally { busy = false }
            }
        }, Modifier.fillMaxWidth(), enabled = !busy && user.isNotBlank() && pass.length >= 10) { Text("Send request") }
        if (msg.isNotEmpty()) Text(msg)
        TextButton({ AppState.screen = Screen.Login }) { Text("Back to sign in") }
    }
}

data class NavItem(val key: String, val label: String, val icon: androidx.compose.ui.graphics.vector.ImageVector)

// Transfers moved to the title bar (shown while something runs or is scheduled); Cloud sits next to Files.
// The remote screens sit in the bar; an account that may not use them gets Storage there instead.
fun remoteInBar() = AppState.canAny("remote.desktop")
val NAV: List<NavItem> get() = listOf(NavItem("home", "Home", Icons.Outlined.Home), NavItem("monitor", "Monitor", Icons.AutoMirrored.Outlined.ShowChart),
    NavItem("files", "Files", Icons.Outlined.Folder),
    if (remoteInBar()) NavItem("remote", "Remote", Icons.Outlined.DesktopWindows) else NavItem("cloud", "Storage", Icons.Outlined.Cloud),
    NavItem("more", "More", Icons.Outlined.MoreHoriz))

@Composable
fun MainScaffold() {
    val snack = remember { SnackbarHostState() }
    LaunchedEffect(AppState.message) { if (AppState.message.isNotEmpty()) { snack.showSnackbar(AppState.message); AppState.message = "" } }
    // the device says what changed; the timers are then only a safety net
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(lifecycle) { lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { Live.listen(AppState.ctx) } }
    val live = Live.on
    Every(if (live) 120_000 else 30_000, live) { Notes.poll() }
    Every(if (live) 60_000 else 20_000, live) { if (AppState.foreground) AppState.refresh() }
    // a running transfer's progress is still followed
    val busy = Activity.running > 0
    Every(if (live && !busy) 60_000 else 8_000, live to busy) { if (AppState.foreground) Activity.poll() }
    Every(30_000) { if (AppState.foreground) Inbox.poll(AppState.ctx) }
    // this phone's own numbers for Monitor on other devices: only while someone looks (0.6.9)
    LaunchedEffect(Unit) { PhoneStats.watchLoop() }
    LaunchedEffect(Unit) { firstRunPermissions(AppState.ctx) }
    // push alerts are on unless turned off; start the connection to the Cluster Master's gateway (0.8.9)
    LaunchedEffect(Unit) { if (Store.bool("push", true)) PushService.start(AppState.ctx) }
    UpdateOffer()
    KickNotice.Box()
    Notes.popup?.let { n ->
        androidx.compose.material3.AlertDialog(onDismissRequest = { Notes.popup = null }, title = { Text(n.s("title")) },
            text = { Text(n.s("body")) }, confirmButton = { androidx.compose.material3.TextButton({ Notes.popup = null }) { Text("OK") } })
    }
    // the VPN follows the relay holder, and comes back on after the app was restarted
    // (0.7.5: Vpn.startLoop() in AppState.init does this with or without a screen)
    val wide = LocalConfiguration.current.screenWidthDp >= 720
    androidx.activity.compose.BackHandler(enabled = AppState.history.isNotEmpty()) { AppState.back() }
    var menu by remember { mutableStateOf(false) }
    var qrDlg by remember { mutableStateOf("") }
    if (qrDlg.isNotEmpty()) ProfileQrDialog(qrDlg) { qrDlg = "" }
    var showUpdates by remember { mutableStateOf(false) }
    CriticalPopup()
    WebPageHost()
    FileViewHost()
    SleepGuardHost()
    // an open addon has the whole screen to itself
    openAddonId()?.let { id ->
        Scaffold(snackbarHost = { SnackbarHost(snack) }, contentWindowInsets = androidx.compose.foundation.layout.WindowInsets(0)) { p ->
            Box(Modifier.padding(p).fillMaxSize()) { AddonHost(id) }
        }
        return
    }
    Scaffold(
        snackbarHost = { SnackbarHost(snack) },
        topBar = {
            TopAppBar(colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.background),
                title = {
                    Column {
                        Text(AppState.site.s("site", Store.site()?.name ?: ""), fontWeight = FontWeight.SemiBold, fontSize = 17.sp, maxLines = 1,
                            modifier = Modifier.basicMarquee())
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            if (AppState.path.isNotEmpty()) Icon(when (AppState.path) { "LAN" -> Icons.Outlined.Wifi; "relay" -> Icons.Outlined.Hub; else -> Icons.Outlined.Public },
                                AppState.path, Modifier.size(13.dp), tint = if (AppState.path == "LAN") good() else MaterialTheme.colorScheme.primary)
                            Spacer(Modifier.size(4.dp))
                            Text("${AppState.nodes().count { it.b("online") }} of ${AppState.nodes().size} online", color = muted(), fontSize = 12.sp, maxLines = 1)
                        }
                    }
                },
                actions = {
                    // Update: a count while this app or a device is behind the newest release (0.6.3),
                    // otherwise a refresh icon to look for one by hand, as on the web
                    val behind = Updates.pending().size
                    BarIcon(behind, { showUpdates = true }) {
                        if (behind > 0) Icon(Icons.Outlined.SystemUpdate, "Updates available", tint = warnC())
                        else Icon(Icons.Outlined.Refresh, "Check for a new release")
                    }
                    // universal clipboard (0.7.5)
                    IconButton({ AppState.go("more", "clip") }) { Icon(Icons.Outlined.ContentPaste, "Universal clipboard") }
                    // the site's network map (0.6.3)
                    IconButton({ AppState.go("more", "map") }) { Icon(Icons.Outlined.AccountTree, "Network map") }
                    // Transfers: only while a device is copying or a transfer is scheduled
                    if (Activity.count > 0) BarIcon(Activity.count, { AppState.go("transfers") }) {
                        Icon(Icons.AutoMirrored.Outlined.CompareArrows, "Transfers: ${Activity.running} running, ${Activity.scheduled} scheduled", tint = MaterialTheme.colorScheme.primary)
                    }
                    BarIcon(AppState.notesUnseen, { AppState.go("more", "notes") }) { Icon(Icons.Outlined.Notifications, "Notifications") }
                    Box {
                        Box(Modifier.padding(end = 12.dp)) { AvatarCircle(AppState.me.s("user", "?"), AppState.me.s("avatar")) { menu = true } }
                        DropdownMenu(menu, { menu = false }, Modifier.menuBorder()) {
                            DropdownMenuItem(text = { Text("Signed in as ${AppState.me.s("user")}") }, onClick = {}, enabled = false)
                            // 0.7.6: QR codes for the site address, signing in and pairing, under the profile
                            DropdownMenuItem(text = { Text("Site address (QR code)") }, onClick = { menu = false; qrDlg = "site" })
                            DropdownMenuItem(text = { Text("Sign-in (QR code)") }, onClick = { menu = false; qrDlg = "login" })
                            if (AppState.canAny("devices.pair")) DropdownMenuItem(text = { Text("Pair a device (QR code)") }, onClick = { menu = false; qrDlg = "pair" })
                            Store.sites.filter { it.id != Store.current }.forEach { s -> DropdownMenuItem(text = { Text("Switch to ${s.name}") }, onClick = { menu = false; AppState.selectSite(s) }) }
                            DropdownMenuItem(text = { Text("Pair with another cluster") }, onClick = { menu = false; AppState.screen = Screen.Pair })
                            DropdownMenuItem(text = { Text("Sign out") }, onClick = { menu = false; AppState.scope.launch { AppState.logout() } })
                        }
                    }
                })
        },
        bottomBar = {
            if (showUpdates) UpdatesDialog { showUpdates = false }
            // The bar's own height (64 dp) plus the system navigation area below it. A fixed
            // height of 72 dp used to include the gesture or button area, so on phones with
            // three-button navigation the icons were squeezed and hard to press.
            if (!wide) Column {
                AppFooter() // 0.7.5: the apps the person chose, above the navigation
                UsbDockBar()
                VoiceDockBar()
                UpdateDockBar()
                NavigationBar(containerColor = MaterialTheme.colorScheme.surface, windowInsets = androidx.compose.foundation.layout.WindowInsets(0),
                    modifier = Modifier.background(MaterialTheme.colorScheme.surface).navigationBarsPadding().height(64.dp)) {
                    NAV.forEach { n -> NavigationBarItem(AppState.tab == n.key, { AppState.go(n.key) }, { Icon(n.icon, n.label) }, label = { Text(n.label, fontSize = 11.sp) }) }
                }
            }
        }
    ) { pad0 ->
        // 0.8.0: the page runs on under the footer's tab strip, so only the tab itself is solid and
        // the strip to its left and right shows the page (the bar is drawn on top of the page)
        val dir = androidx.compose.ui.platform.LocalLayoutDirection.current
        val pad = if (wide) pad0 else androidx.compose.foundation.layout.PaddingValues(start = pad0.calculateStartPadding(dir), top = pad0.calculateTopPadding(),
            end = pad0.calculateEndPadding(dir), bottom = (pad0.calculateBottomPadding() - TAB_LINE).coerceAtLeast(0.dp))
        Row(Modifier.padding(pad).fillMaxSize()) {
            if (wide) NavigationRail(containerColor = MaterialTheme.colorScheme.surface) {
                NAV.forEach { n -> NavigationRailItem(AppState.tab == n.key, { AppState.go(n.key) }, { Icon(n.icon, null) }, label = { Text(n.label) }) }
            }
            Column(Modifier.weight(1f).fillMaxSize()) {
                Box(Modifier.padding(horizontal = 12.dp)) { Column { RejoinBanner(); RelayBanner(); PairUpdateBanner() } }
                if (AppState.tab != "transfers") Box(Modifier.padding(horizontal = 12.dp)) { TransferStrip() }
                Box(Modifier.weight(1f).fillMaxSize()) {
                when (AppState.tab) {
                    "home" -> HomeScreen()
                    "monitor" -> MonitorScreen()
                    "files" -> FilesScreen()
                    "transfers" -> TransfersScreen()
                    "cloud" -> CloudScreen()
                    "remote" -> Column(Modifier.fillMaxSize()) {
                        Text("Remote Desktop", Modifier.padding(horizontal = 12.dp, vertical = 6.dp), style = MaterialTheme.typography.titleLarge)
                        RemoteScreen()
                    }
                    else -> MoreScreen()
                }
                // shortcuts to addons, behind a tab on the right edge (0.6.5)
                ShortcutEdge(Modifier.align(Alignment.CenterEnd))
                }
                if (wide) UsbDockBar()
                if (wide) VoiceDockBar()
                if (wide) UpdateDockBar()
                if (wide) AppFooter()
            }
        }
    }
}

/**
 * A top bar button with a count bubble. The bubble is drawn beside the button, not inside it:
 * IconButton clips what it holds to its round touch area, which cut off the bubble's edge.
 */
@Composable
private fun BarIcon(count: Int, onClick: () -> Unit, icon: @Composable () -> Unit) {
    Box {
        IconButton(onClick) { icon() }
        if (count > 0) Badge(Modifier.align(Alignment.TopStart).offset(x = 24.dp, y = 8.dp)) { Text(if (count > 99) "99+" else "$count") }
    }
}
