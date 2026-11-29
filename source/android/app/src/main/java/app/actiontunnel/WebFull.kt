package app.actiontunnel

import android.Manifest
import android.annotation.SuppressLint
import android.content.pm.PackageManager
import android.net.http.SslError
import android.webkit.CookieManager
import android.webkit.PermissionRequest
import android.webkit.SslErrorHandler
import android.webkit.WebChromeClient
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat

/**
 * The cluster's full interface inside the app (0.7.2): the same pages as the web interface and
 * the Windows app, laid out for the phone, so every function and setting can be reached from
 * Android, including those the app has no screen of its own for (remote shell, voice chat,
 * saved jobs, labels, diagnostics…). It runs on the device the app is connected to, signed in
 * with the app's own session, and accepts only the cluster's pinned certificates.
 */
@SuppressLint("SetJavaScriptEnabled")
@Composable
fun WebFullScreen(route: String = "") {
    val c = AppState.conn
    if (c == null || c.addr.isEmpty() || c.site.token.isEmpty()) { Empty("Not connected to the cluster yet."); return }
    val base = "https://${c.addr}"
    val pins = remember { c.site.nodes.flatMap { listOf(it.fp, it.nextFp) }.filter { it.isNotEmpty() }.toSet() }
    var web by remember { mutableStateOf<WebView?>(null) }
    BackHandler(enabled = web?.canGoBack() == true) { web?.goBack() }
    DisposableEffect(Unit) { onDispose { web?.destroy() } }
    AndroidView(modifier = Modifier.fillMaxSize(), factory = { ctx ->
        CookieManager.getInstance().apply {
            setAcceptCookie(true)
            setCookie(base, "at_session=${c.site.token}; Path=/; Secure; HttpOnly; SameSite=Strict")
            flush()
        }
        WebView(ctx).apply {
            web = this
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.mediaPlaybackRequiresUserGesture = false
            settings.userAgentString = settings.userAgentString + " ActionTunnelApp/" + BuildConfigVersion
            webViewClient = object : WebViewClient() {
                // the device's own certificate: accepted only when it is one of the cluster's
                override fun onReceivedSslError(view: WebView, handler: SslErrorHandler, error: SslError) {
                    val cert = error.certificate?.x509Certificate
                    if (cert != null && sha256Hex(cert.encoded) in pins) handler.proceed() else handler.cancel()
                }
                // links to other sites open in the browser
                override fun shouldOverrideUrlLoading(view: WebView, req: WebResourceRequest): Boolean {
                    val u = req.url
                    if (u.scheme == "https" && "${u.host}:${u.port}" == c.addr) return false
                    openUrl(u.toString()); return true
                }
            }
            webChromeClient = object : WebChromeClient() {
                // the microphone for voice chat, once Android allowed it for the app
                override fun onPermissionRequest(request: PermissionRequest) {
                    val audio = PermissionRequest.RESOURCE_AUDIO_CAPTURE in request.resources
                    if (audio && ContextCompat.checkSelfPermission(ctx, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED)
                        request.grant(arrayOf(PermissionRequest.RESOURCE_AUDIO_CAPTURE))
                    else if (audio) { Act.mic?.let { ask -> AppState.scope.launchSafe { if (ask()) request.grant(arrayOf(PermissionRequest.RESOURCE_AUDIO_CAPTURE)) else request.deny() } } ?: request.deny() }
                    else request.deny()
                }
            }
            loadUrl("$base/#/$route")
        }
    })
}
