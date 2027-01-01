package app.actiontunnel

import android.graphics.BitmapFactory
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import kotlin.math.log10
import kotlin.math.roundToInt

/*
 * The filing scientist beside a file transfer's progress (1.0.23), the phone's side of
 * web/xscene.js: the same sheet (210x172 cells, 12 to a row) and the same story. He carries the
 * files toward a cabinet that stands at 100 %, walking or (fast transfers) running, and files
 * them. At 100 % he shuts the drawer, then wipes his brow and polishes his glasses for as long
 * as the transfer still has something to do.
 */
private const val CW = 210
private const val CH = 172
private const val COLS = 12

// first cell and number of cells, as in xscene.js
private class Cells(val first: Int, val n: Int) {
    fun at(u: Float) = first + (u * n).toInt().coerceIn(0, n - 1)
}
private val WALK = Cells(0, 14)
private val RUN = Cells(14, 18)
private val WALK_STOP = Cells(32, 7)
private val RUN_STOP = Cells(39, 6)
private val WALK_FILE = Cells(45, 17)
private val RUN_FILE = Cells(62, 21)
private val SHUT = Cells(83, 26)
private val PHEW = Cells(109, 30)
private const val CLOSED = 139

// how far along the transfer each part of the story starts
private const val ARRIVE = 0.72f
private const val FILE = 0.78f
// after 100 %: the drawer, then "phew" forward and back again so that it ends as it began
private const val SHUT_FPS = 14f
private const val PHEW_FPS = 12f
private const val PHEW_LOOP = 45

/** What is on screen for one transfer, kept while its card is scrolled away or the page is left. */
private class Scene {
    var p = -1f
    var target = 0f
    var since = 0L
    var clock = 0.0
    var fast = false
    var skid = false
    var endAt = 0L
    var until = 0
}
private val scenes = HashMap<String, Scene>()
private var sheet: ImageBitmap? = null

/** True once a transfer's picture has been shown, so its ending is shown too. */
fun xferWatched(key: String) = scenes.containsKey(key)

/** What he does once the cabinet is full; null once the transfer is over and he just stands. */
private fun ending(s: Scene, t: Long, done: Boolean): Int? {
    val e = (t - s.endAt) / 1e9f
    val i = (e * SHUT_FPS).toInt()
    if (i < SHUT.n) return SHUT.first + i
    val u = ((e - SHUT.n / SHUT_FPS) * PHEW_FPS).toInt().coerceAtLeast(0)
    // over: he finishes the round he is in and stands
    if (!done) s.until = 0 else if (s.until == 0) s.until = (u / PHEW_LOOP + 1) * PHEW_LOOP
    if (done && u >= s.until) return null
    val k = u % PHEW_LOOP
    return PHEW.first + if (k < 30) k else 28 - 2 * (k - 30)
}

private class Shot(val cell: Int, val x: Float, val cabinet: Boolean)

private class Now(val frac: Float, val bps: Double, val total: Long, val moving: Boolean, val done: Boolean)

@Composable
fun XferScene(key: String, done: Long, total: Long, bps: Double, moving: Boolean, finished: Boolean) {
    val ctx = LocalContext.current
    val img = remember {
        sheet ?: BitmapFactory.decodeResource(ctx.resources, R.drawable.scientist, BitmapFactory.Options().apply { inScaled = false })
            .asImageBitmap().also { sheet = it }
    }
    val raw = if (total > 0) (done.toDouble() / total).toFloat() else 0f
    val frac = if (finished) 1f else raw.coerceIn(0f, 1f)
    val latest by rememberUpdatedState(Now(frac, bps, total, moving, finished))
    val s = remember(key) { scenes.getOrPut(key) { Scene() } }
    // in units of the sheet: where he is, and which cell; x counts back from the cabinet's place
    var width by remember { mutableStateOf(0f) }
    var shot by remember(key) { mutableStateOf(Shot(CLOSED, 0f, false)) }

    LaunchedEffect(key, finished) {
        var last = 0L
        var movedAt = 0L
        while (true) {
            val t = withFrameNanos { it }
            val n = latest
            val dt = if (last == 0L) 0f else ((t - last) / 1e9f).coerceAtMost(0.25f)
            last = t
            // new, run again, or more files found
            if (s.p < 0f || n.frac < s.target - 0.05f || (s.endAt != 0L && n.frac < 0.999f)) { s.p = n.frac; s.target = n.frac; s.endAt = 0L; s.until = 0 }
            if (n.frac != s.target || s.since == 0L) { s.target = n.frac; s.since = t; movedAt = t }
            if (n.bps > 15e6) s.fast = true else if (n.bps < 11e6) s.fast = false
            // between two polls he goes on at the transfer's rate, a few seconds at most
            val pps = if (n.total > 0 && n.moving) (n.bps / n.total).toFloat() else 0f
            val goal = if (n.done) 1f else minOf(s.target + pps * minOf(3.5f, (t - s.since) / 1e9f), maxOf(s.target, 0.98f))
            // never faster than this, so that a quick transfer is still seen to end with the drawer
            val top = if (s.p >= ARRIVE) 0.14f else 0.45f
            if (goal > s.p) s.p = minOf(goal, s.p + minOf(top * dt, maxOf((goal - s.p) * dt * 2f, 0.004f * dt)))
            if (n.moving && !n.done && (n.bps > 0 || t - movedAt < 5_000_000_000L)) {
                val l = log10(maxOf(1.0, n.bps))
                val fps = if (s.fast) 16 + 10 * ((l - 7.2) / 1.3).coerceIn(0.0, 1.0) else 7 + 9 * ((l - 5) / 2.2).coerceIn(0.0, 1.0)
                s.clock += dt * fps
            }
            val p = s.p
            if (p >= 0.999f && s.endAt == 0L) s.endAt = t
            if (!n.moving && !n.done && p >= s.target && p < 0.999f) kotlinx.coroutines.delay(300)
            val home = width - CW - 6f
            shot = when {
                p < ARRIVE -> {
                    val set = if (s.fast) RUN else WALK
                    s.skid = s.fast
                    Shot(set.first + (s.clock % set.n).toInt(), -22f + (home + 22f) * (p / ARRIVE), true)
                }
                p < FILE -> Shot((if (s.skid) RUN_STOP else WALK_STOP).at((p - ARRIVE) / (FILE - ARRIVE)), home, true)
                p < 0.999f -> Shot((if (s.skid) RUN_FILE else WALK_FILE).at((p - FILE) / (1 - FILE)), home, false)
                else -> {
                    val cell = ending(s, t, n.done)
                    // shut, done and rested: nothing more to move
                    if (cell == null && width > 0f) { shot = Shot(PHEW.first, home, false); break }
                    Shot(cell ?: PHEW.first, home, false)
                }
            }
        }
    }

    Canvas(Modifier.fillMaxWidth().padding(vertical = 4.dp).height(76.dp)) {
        val k = size.height / CH
        width = size.width / k
        fun cell(n: Int, x: Float) = drawImage(img, IntOffset((n % COLS) * CW, (n / COLS) * CH), IntSize(CW, CH),
            IntOffset((x * k).roundToInt(), 0), IntSize((CW * k).roundToInt(), size.height.roundToInt()))
        val now = shot
        if (now.cabinet) cell(CLOSED, width - CW - 6f)
        cell(now.cell, now.x)
    }
}
