package app.actiontunnel

import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.ui.res.vectorResource
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.ImageDecoder
import android.graphics.pdf.PdfRenderer
import android.os.ParcelFileDescriptor
import android.webkit.MimeTypeMap
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.rememberTransformableState
import androidx.compose.foundation.gestures.transformable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.layout.systemBars
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Article
import androidx.compose.material.icons.outlined.Android
import androidx.compose.material.icons.outlined.AudioFile
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Code
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.FolderZip
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.Movie
import androidx.compose.material.icons.outlined.PictureAsPdf
import androidx.compose.material.icons.outlined.Slideshow
import androidx.compose.material.icons.outlined.TableChart
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.core.content.FileProvider
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.net.URLEncoder

/**
 * 0.8.2: looking at a file from Files without downloading it first: pictures, text and PDF here
 * (videos and music in the player), and opening any file in another app on the phone.
 */
object FileView {
    private val IMAGE = setOf("jpg", "jpeg", "png", "gif", "webp", "bmp", "heic", "heif", "avif")
    private val TEXT = Regex("""^(txt|log|md|markdown|json|csv|tsv|ini|cfg|conf|config|xml|ya?ml|toml|nfo|srt|ass|vtt|bat|cmd|ps1|sh|bash|js|ts|py|go|c|h|cpp|cs|java|kt|kts|rs|html?|css|sql|reg|properties|gitignore|env)$""")
    private val CODE = Regex("""^(js|ts|py|go|c|h|cpp|cs|java|kt|kts|rs|html?|css|sql|sh|bash|ps1|bat|cmd|json|xml|ya?ml|toml)$""")
    const val TEXT_MAX = 1 shl 20
    const val FILE_MAX = 300L shl 20

    fun ext(name: String) = name.substringAfterLast('.', "").lowercase()
    fun kind(name: String): String = ext(name).let { x ->
        when {
            x in IMAGE -> "image"
            x in MediaPlay.VIDEO -> "video"
            x in MediaPlay.AUDIO -> "audio"
            x == "pdf" -> "pdf"
            TEXT.matches(x) -> "text"
            else -> ""
        }
    }
    fun viewable(name: String) = kind(name).isNotEmpty()

    /** The icon for a file in a list: what kind of file it is. */
    fun icon(name: String): ImageVector = ext(name).let { x ->
        when {
            x in IMAGE -> Icons.Outlined.Image
            x in MediaPlay.VIDEO -> Icons.Outlined.Movie
            x in MediaPlay.AUDIO -> Icons.Outlined.AudioFile
            x == "pdf" -> Icons.Outlined.PictureAsPdf
            isArchive(name) -> Icons.Outlined.FolderZip
            x == "apk" -> Icons.Outlined.Android
            x in setOf("xls", "xlsx", "ods") -> Icons.Outlined.TableChart
            x in setOf("ppt", "pptx", "odp") -> Icons.Outlined.Slideshow
            CODE.matches(x) -> Icons.Outlined.Code
            TEXT.matches(x) || x in setOf("doc", "docx", "odt", "rtf") -> Icons.AutoMirrored.Outlined.Article
            else -> Icons.Outlined.Description
        }
    }

    var cur by mutableStateOf<Pair<String, String>?>(null) // loc to name
    var pictures: List<Pair<String, String>> = emptyList() // the folder's pictures, to swipe through

    /** Opens loc in the app: videos and music in the player, the rest in the viewer. */
    fun open(loc: String, name: String, folder: List<Pair<String, String>> = emptyList()) {
        when (kind(name)) {
            "video", "audio" -> MediaPlay.play(loc, name, folder)
            "" -> {}
            else -> {
                pictures = folder.filter { kind(it.second) == "image" }
                cur = loc to name
            }
        }
    }

    fun mime(name: String) = MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext(name)) ?: "application/octet-stream"

    /** The file's bytes into the app's cache (for PDF, and for other apps). */
    suspend fun fetch(ctx: Context, loc: String, name: String): File = withContext(Dispatchers.IO) {
        val dir = File(ctx.cacheDir, "view").apply { mkdirs() }
        dir.listFiles()?.filter { System.currentTimeMillis() - it.lastModified() > 3_600_000 }?.forEach { it.delete() }
        val f = File(dir, name.replace(Regex("""[\\/:*?"<>|]"""), "_"))
        val c = AppState.conn ?: throw Exception("Not connected")
        c.rawGet("/api/fs/read?preview=1&loc=" + URLEncoder.encode(loc, "UTF-8")).use { r ->
            if (!r.isSuccessful) throw Exception("The file could not be read (${r.code})")
            val len = r.body?.contentLength() ?: -1
            if (len > FILE_MAX) throw Exception("The file is too large to open this way (${bytes(len.toDouble())})")
            r.body!!.byteStream().use { i -> f.outputStream().use { o -> i.copyTo(o, 256 shl 10) } }
        }
        f
    }

    /** Another app on the phone: videos and music stream to it; anything else is fetched first. */
    suspend fun openExternal(ctx: Context, loc: String, name: String) {
        val type = mime(name)
        val i = if (kind(name) == "video" || kind(name) == "audio")
            Intent(Intent.ACTION_VIEW).setDataAndType(android.net.Uri.parse(MediaPlay.url(loc)), type)
        else {
            AppState.toast("Getting $name…")
            val f = fetch(ctx, loc, name)
            val u = FileProvider.getUriForFile(ctx, ctx.packageName + ".files", f)
            Intent(Intent.ACTION_VIEW).setDataAndType(u, type).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        }
        withContext(Dispatchers.Main) {
            try { ctx.startActivity(Intent.createChooser(i, "Open $name with").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
            catch (_: ActivityNotFoundException) { AppState.toast("No app on this phone opens this kind of file") }
        }
    }

    /** Hands a copy of the file to another app (messages, mail, …). */
    suspend fun share(ctx: Context, loc: String, name: String) {
        AppState.toast("Getting $name…")
        val u = FileProvider.getUriForFile(ctx, ctx.packageName + ".files", fetch(ctx, loc, name))
        val i = Intent(Intent.ACTION_SEND).setType(mime(name)).putExtra(Intent.EXTRA_STREAM, u).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        i.clipData = android.content.ClipData.newRawUri(name, u)
        withContext(Dispatchers.Main) {
            try { ctx.startActivity(Intent.createChooser(i, "Share $name").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
            catch (_: ActivityNotFoundException) { AppState.toast("No app on this phone can receive this file") }
        }
    }
}

/** Lazy PDF page renderer with a small LRU bitmap cache (at most 4 pages in memory). */
private class PdfDoc(private val pfd: ParcelFileDescriptor, private val renderer: PdfRenderer) {
    val pageCount: Int = renderer.pageCount
    private val lock = Any()
    @Volatile private var closed = false
    private val cache = LinkedHashMap<Int, Bitmap>(8, 0.75f, true)
    private val inUse = HashSet<Int>()

    private fun trimLocked() {
        val it = cache.entries.iterator()
        while (cache.size > 4 && it.hasNext()) {
            val e = it.next()
            if (e.key !in inUse) {
                it.remove()
                try { if (!e.value.isRecycled) e.value.recycle() } catch (_: Exception) {}
            }
        }
    }

    fun acquire(index: Int): Bitmap? = synchronized(lock) {
        if (closed) return null
        inUse.add(index)
        cache[index]?.takeIf { !it.isRecycled }
    }

    fun release(index: Int) = synchronized(lock) {
        inUse.remove(index)
        trimLocked()
    }

    suspend fun render(index: Int, wide: Int): Bitmap? = withContext(Dispatchers.IO) {
        synchronized(lock) {
            if (closed || index !in 0 until pageCount) return@withContext null
            cache[index]?.takeIf { !it.isRecycled }?.let { return@withContext it }
            renderer.openPage(index).use { pg ->
                val w = wide.coerceIn(720, 1600)
                val h = maxOf(1, (w.toFloat() * pg.height / maxOf(1, pg.width)).toInt())
                val b = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)
                b.eraseColor(android.graphics.Color.WHITE)
                pg.render(b, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
                if (closed) { b.recycle(); return@withContext null }
                cache[index] = b
                trimLocked()
                b
            }
        }
    }

    fun close() {
        closed = true
        AppState.scope.launch(Dispatchers.IO) {
            synchronized(lock) {
                cache.values.forEach { try { if (!it.isRecycled) it.recycle() } catch (_: Exception) {} }
                cache.clear()
                inUse.clear()
                try { renderer.close() } catch (_: Exception) {}
                try { pfd.close() } catch (_: Exception) {}
            }
        }
    }
}

@Composable
private fun PdfPageItem(doc: PdfDoc, index: Int, wide: Int) {
    var bmp by remember(doc, index) { mutableStateOf(doc.acquire(index)) }
    DisposableEffect(doc, index) {
        doc.acquire(index)?.let { bmp = it }
        onDispose { bmp = null; doc.release(index) }
    }
    LaunchedEffect(doc, index) {
        if (bmp == null) bmp = doc.render(index, wide)
    }
    val b = bmp
    if (b != null && !b.isRecycled) {
        Image(b.asImageBitmap(), "Page ${index + 1}", Modifier.fillMaxWidth(), contentScale = ContentScale.FillWidth)
    } else {
        Box(Modifier.fillMaxWidth().aspectRatio(0.75f).background(Color(0xFF1A1A1A)), contentAlignment = Alignment.Center) {
            CircularProgressIndicator(color = Color.White)
        }
    }
}

/** The viewer, over everything, while a file is open. */
@Composable
fun FileViewHost() {
    val (firstLoc, firstName) = FileView.cur ?: return
    val ctx = LocalContext.current
    Dialog({ FileView.cur = null }, DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        // a picture opened from a folder: a swipe steps to the one before or after it
        val set = remember(firstLoc) { FileView.pictures.takeIf { l -> l.size > 1 && l.any { it.first == firstLoc } } ?: listOf(firstLoc to firstName) }
        val pager = rememberPagerState(initialPage = set.indexOfFirst { it.first == firstLoc }.coerceAtLeast(0)) { set.size }
        val (loc, name) = set[pager.currentPage.coerceIn(0, set.lastIndex)]
        var zoomed by remember(loc) { mutableStateOf(false) }
        var error by remember(loc) { mutableStateOf("") }
        var text by remember(loc) { mutableStateOf<String?>(null) }
        var pdf by remember(loc) { mutableStateOf<PdfDoc?>(null) }
        val kind = FileView.kind(name)
        val wide = ctx.resources.displayMetrics.widthPixels
        DisposableEffect(pdf) { onDispose { pdf?.close() } }
        LaunchedEffect(loc) {
            try {
                when (kind) {
                    "text" -> text = withContext(Dispatchers.IO) {
                        val c = AppState.conn ?: throw Exception("Not connected")
                        c.rawGet("/api/fs/read?preview=1&loc=" + URLEncoder.encode(loc, "UTF-8")).use { r ->
                            if (!r.isSuccessful) throw Exception("The file could not be read (${r.code})")
                            val buf = ByteArray(FileView.TEXT_MAX); val n = r.body!!.byteStream().readNBytesCompat(buf)
                            String(buf, 0, maxOf(0, n), Charsets.UTF_8) + if (n >= FileView.TEXT_MAX) "\n\n… (only the first megabyte is shown)" else ""
                        }
                    }
                    "pdf" -> pdf = withContext(Dispatchers.IO) {
                        val f = FileView.fetch(ctx, loc, name)
                        val pfd = ParcelFileDescriptor.open(f, ParcelFileDescriptor.MODE_READ_ONLY)
                        try { PdfDoc(pfd, PdfRenderer(pfd)) } catch (e: Exception) { try { pfd.close() } catch (_: Exception) {}; throw e }
                    }
                }
            } catch (e: Exception) { error = e.message ?: "The file could not be opened" }
        }
        Column(Modifier.fillMaxSize().background(Color.Black).windowInsetsPadding(androidx.compose.foundation.layout.WindowInsets.systemBars)) {
            Row(Modifier.fillMaxWidth().padding(8.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(name, color = Color.White, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f).padding(start = 8.dp))
                IconButton({ AppState.scope.launchSafe { FileView.openExternal(ctx, loc, name) } }) { Icon(ImageVector.vectorResource(R.drawable.ic_pop_out), "Open in another app", tint = Color.White) }
                IconButton({ FileView.cur = null }) { Icon(Icons.Outlined.Close, "Close", tint = Color.White) }
            }
            Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                when {
                    kind == "image" -> HorizontalPager(pager, Modifier.fillMaxSize(), userScrollEnabled = !zoomed, key = { set[it].first }) { i ->
                        PicturePage(set[i].first, set[i].second, wide) { z -> if (i == pager.currentPage) zoomed = z }
                    }
                    error.isNotEmpty() -> Text(error, color = Color.White, modifier = Modifier.padding(24.dp))
                    text != null -> SelectionContainer {
                        Text(text!!, color = Color(0xFFE6E6E6), fontFamily = FontFamily.Monospace, fontSize = 12.sp, lineHeight = 17.sp,
                            modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()).horizontalScroll(rememberScrollState()).padding(12.dp))
                    }
                    pdf != null -> LazyColumn(Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        items(pdf!!.pageCount) { i -> PdfPageItem(pdf!!, i, wide) }
                    }
                    else -> CircularProgressIndicator(color = Color.White)
                }
            }
        }
    }
}

/** One picture of the viewer, read from the cluster. */
@Composable
private fun PicturePage(loc: String, name: String, wide: Int, onZoomed: (Boolean) -> Unit) {
    val ctx = LocalContext.current
    var image by remember(loc) { mutableStateOf<Bitmap?>(null) }
    var error by remember(loc) { mutableStateOf("") }
    LaunchedEffect(loc) {
        try {
            image = withContext(Dispatchers.IO) {
                val f = FileView.fetch(ctx, loc, name)
                // ImageDecoder turns the picture the way the camera held it, and shrinks big ones
                ImageDecoder.decodeBitmap(ImageDecoder.createSource(f)) { d, info, _ ->
                    val big = maxOf(info.size.width, info.size.height); var s = 1
                    while (big / (s * 2) >= 2 * wide.coerceAtLeast(1080)) s *= 2
                    d.setTargetSampleSize(s); d.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                }
            }
        } catch (e: kotlin.coroutines.cancellation.CancellationException) { throw e }
        catch (e: Exception) { error = e.message ?: "The file could not be opened" }
    }
    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        when {
            error.isNotEmpty() -> Text(error, color = Color.White, modifier = Modifier.padding(24.dp))
            image != null -> ZoomImage(image!!, onZoomed)
            else -> CircularProgressIndicator(color = Color.White)
        }
    }
}

/** A picture that pinches to zoom and drags when zoomed; a double tap zooms in and back. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun ZoomImage(b: Bitmap, onZoomed: (Boolean) -> Unit) {
    var scale by remember(b) { mutableFloatStateOf(1f) }
    var off by remember(b) { mutableStateOf(Offset.Zero) }
    val st = rememberTransformableState { z, pan, _ -> scale = (scale * z).coerceIn(1f, 8f); off = if (scale == 1f) Offset.Zero else off + pan }
    LaunchedEffect(b, scale > 1f) { onZoomed(scale > 1f) }
    Image(b.asImageBitmap(), null, Modifier.fillMaxSize()
        .pointerInput(b) { detectTapGestures(onDoubleTap = { if (scale > 1f) { scale = 1f; off = Offset.Zero } else scale = 2.5f }) }
        .transformable(st, canPan = { scale > 1f })
        .graphicsLayer { scaleX = scale; scaleY = scale; translationX = off.x; translationY = off.y },
        contentScale = ContentScale.Fit)
}
