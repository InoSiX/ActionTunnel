package app.actiontunnel

import androidx.compose.ui.res.vectorResource
import androidx.compose.ui.graphics.vector.ImageVector
import android.annotation.SuppressLint
import android.net.http.SslError
import android.webkit.SslErrorHandler
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowLeft
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties

/**
 * A web page inside the app (0.7.5): a router's or a printer's own interface opened through the
 * cluster, a saved website. The cluster's devices serve these with their own certificates,
 * which a browser on the phone would refuse or warn about; here only the cluster's pinned
 * certificates are accepted, and nothing else.
 */
object WebPage {
    var open by mutableStateOf<Pair<String, String>?>(null) // title, url
    var progress by mutableStateOf(0)
    /** The page that gets a dark backing: an ASUS router's own pages. */
    var darkUrl = ""

    /** An address the cluster gave: absolute, or a path on the device the app is connected to. */
    fun show(title: String, url: String) {
        val u = if (url.startsWith("/")) "https://${AppState.conn?.addr ?: ""}$url" else url
        open = title to u
    }

    /** The addon's own web page (router, Pi-hole, OctoPrint, DSM), through a one-time ticket. */
    fun addon(c: org.json.JSONObject) = AppState.scope.launchSafe {
        val r = AppState.api("POST", "/api/webui/ticket", jobj("connector" to c.s("id")))
        show(c.s("name"), r.s("url"))
        darkUrl = if (c.s("type") == "asus") open!!.second else ""
    }

    /**
     * 0.9.3: the open page's WebView is kept while the page is open, so locking the phone,
     * switching apps or Android recreating the screen does not reload it (the page, what was
     * typed and a running call stay as they were). It goes when the page is closed.
     */
    var kept: Pair<String, WebView>? = null
    fun drop() { kept?.second?.let { w -> (w.parent as? android.view.ViewGroup)?.removeView(w); try { w.destroy() } catch (_: Exception) {} }; kept = null }

    fun pins(): Set<String> = AppState.conn?.site?.nodes?.flatMap { listOf(it.fp, it.nextFp) }?.filter { it.isNotEmpty() }?.toSet() ?: emptySet()
}

/**
 * The ROG router theme's white menu text relies on a dark background that does not show on the
 * phone, which leaves it on white. A page with no background colour of its own gets a dark one;
 * a background picture, where it does load, still draws over it.
 */
private const val DARK_BACKING = "(function(){var h=document.documentElement,b=document.body;" +
    "function none(e){return !e||getComputedStyle(e).backgroundColor==='rgba(0, 0, 0, 0)'}" +
    "if(none(h)&&none(b))h.style.backgroundColor='#0b0b0d'})()"

/** Accepts a TLS certificate only when it is one of the cluster's (pinned at pairing). */
open class PinnedClient(private val pins: Set<String>) : WebViewClient() {
    override fun onReceivedSslError(view: WebView, handler: SslErrorHandler, error: SslError) {
        val cert = error.certificate?.x509Certificate
        if (cert != null && sha256Hex(cert.encoded) in pins) handler.proceed() else handler.cancel()
    }
}

@SuppressLint("SetJavaScriptEnabled")
@Composable
fun WebPageHost() {
    val (title, url) = WebPage.open ?: return
    var web by remember { mutableStateOf<WebView?>(null) }
    Dialog({ WebPage.open = null }, DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        BackHandler { if (web?.canGoBack() == true) web?.goBack() else WebPage.open = null }
        DisposableEffect(url) { onDispose {
            // closed, or another page opened: the old one goes. Only left the screen: it stays.
            web?.let { w -> (w.parent as? android.view.ViewGroup)?.removeView(w) }
            if (WebPage.open?.second != url) WebPage.drop()
            web = null
        } }
        Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background).statusBarsPadding()) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                IconButton({ WebPage.open = null }) { Icon(Icons.AutoMirrored.Outlined.KeyboardArrowLeft, "Back", Modifier.size(30.dp)) }
                Text(title, Modifier.weight(1f), fontWeight = FontWeight.SemiBold, fontSize = 16.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                IconButton({ web?.reload() }) { Icon(Icons.Outlined.Refresh, "Reload") }
                IconButton({ openUrl(web?.url ?: url) }) { Icon(ImageVector.vectorResource(R.drawable.ic_pop_out), "Open in the browser") }
            }
            if (WebPage.progress in 1..99) LinearProgressIndicator({ WebPage.progress / 100f }, Modifier.fillMaxWidth())
            Box(Modifier.weight(1f).fillMaxWidth()) {
                AndroidView(modifier = Modifier.fillMaxSize(), factory = { ctx ->
                    WebPage.kept?.takeIf { it.first == url }?.second?.let { w ->
                        (w.parent as? android.view.ViewGroup)?.removeView(w)
                        (w.context as? android.content.MutableContextWrapper)?.baseContext = ctx
                        web = w; return@AndroidView w
                    }
                    WebPage.drop()
                    WebView(android.content.MutableContextWrapper(ctx)).apply {
                        web = this
                        WebPage.kept = url to this
                        settings.javaScriptEnabled = true
                        settings.domStorageEnabled = true
                        settings.allowFileAccess = false
                        settings.allowContentAccess = false
                        settings.loadWithOverviewMode = true
                        settings.useWideViewPort = true
                        settings.builtInZoomControls = true
                        settings.displayZoomControls = false
                        android.webkit.CookieManager.getInstance().setAcceptThirdPartyCookies(this, true)
                        val dark = WebPage.darkUrl == url
                        webViewClient = object : PinnedClient(WebPage.pins()) {
                            override fun shouldOverrideUrlLoading(view: WebView, req: WebResourceRequest) = false
                            override fun onPageCommitVisible(view: WebView, at: String) { if (dark) view.evaluateJavascript(DARK_BACKING, null) }
                            override fun onPageFinished(view: WebView, at: String) { if (dark) view.evaluateJavascript(DARK_BACKING, null) }
                        }
                        webChromeClient = object : android.webkit.WebChromeClient() {
                            override fun onProgressChanged(view: WebView, p: Int) { WebPage.progress = p }
                        }
                        loadUrl(url)
                    }
                })
            }
        }
    }
}

/** A live, script-free miniature of a page (saved websites), like the web interface's tiles. */
@SuppressLint("SetJavaScriptEnabled")
@Composable
fun WebThumb(url: String, modifier: Modifier = Modifier) {
    AndroidView(modifier = modifier, factory = { ctx ->
        WebView(ctx).apply {
            settings.javaScriptEnabled = false
            settings.allowFileAccess = false
            settings.allowContentAccess = false
            settings.loadWithOverviewMode = true
            settings.useWideViewPort = true
            setInitialScale(1)
            isClickable = false; isFocusable = false; isVerticalScrollBarEnabled = false; isHorizontalScrollBarEnabled = false
            setOnTouchListener { _, _ -> true } // a picture: the tap goes to the card
            webViewClient = PinnedClient(WebPage.pins())
            loadUrl(if (url.startsWith("/")) "https://${AppState.conn?.addr ?: ""}$url" else url)
        }
    })
}
