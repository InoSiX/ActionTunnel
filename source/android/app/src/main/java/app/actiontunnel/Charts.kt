package app.actiontunnel

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

// Charts shared by the screens (0.6.6): a donut for free space and for what fills a disk.

val PIE_COLORS = listOf(Color(0xFF3FA9C9), Color(0xFFE0A33A), Color(0xFF59B36B), Color(0xFFC0607D), Color(0xFF6F86D6),
    Color(0xFF3FB3B0), Color(0xFFB07CD8), Color(0xFFD4805A), Color(0xFF8AA04D), Color(0xFF7C8A99))

/** parts: value to colour; the rest of the ring is drawn in the outline colour. */
@Composable
fun Donut(parts: List<Pair<Double, Color>>, size: Dp = 72.dp, center: String = "") {
    val track = MaterialTheme.colorScheme.outlineVariant
    Box(Modifier.size(size), contentAlignment = Alignment.Center) {
        Canvas(Modifier.size(size)) {
            val w = 9.dp.toPx(); val inset = w / 2
            val arc = Size(this.size.width - w, this.size.height - w)
            drawArc(track, 0f, 360f, false, Offset(inset, inset), arc, style = Stroke(w))
            val tot = parts.sumOf { it.first.coerceAtLeast(0.0) }.takeIf { it > 0 } ?: return@Canvas
            var start = -90f
            parts.forEach { (v, c) -> val sweep = (360 * v.coerceAtLeast(0.0) / tot).toFloat(); drawArc(c, start, sweep, false, Offset(inset, inset), arc, style = Stroke(w)); start += sweep }
        }
        if (center.isNotEmpty()) Text(center, fontSize = (size.value / 6).sp, fontWeight = FontWeight.Bold)
    }
}

// 0.7.1: a ring gauge like the web's: the value as a gradient arc, the number in the middle.
val RING_COLORS = mapOf("cpu" to listOf(Color(0xFF34D399), Color(0xFF22D3EE)), "mem" to listOf(Color(0xFFA78BFA), Color(0xFF60A5FA)),
    "temp" to listOf(Color(0xFFFBBF24), Color(0xFFF87171)), "fan" to listOf(Color(0xFF22D3EE), Color(0xFF38BDF8)))

@Composable
fun Ring(pct: Double, big: String, label: String, kind: String, size: Dp = 84.dp) {
    val cs = RING_COLORS[kind] ?: listOf(MaterialTheme.colorScheme.primary, MaterialTheme.colorScheme.primary)
    val track = MaterialTheme.colorScheme.outline
    val p = pct.coerceIn(0.0, 100.0).toFloat()
    Box(Modifier.size(size), contentAlignment = Alignment.Center) {
        Canvas(Modifier.size(size)) {
            val w = this.size.minDimension * 0.08f
            val inset = w / 2 + 2f
            val arcSize = Size(this.size.width - inset * 2, this.size.height - inset * 2)
            drawArc(track, 0f, 360f, false, Offset(inset, inset), arcSize, style = Stroke(w))
            drawArc(androidx.compose.ui.graphics.Brush.sweepGradient(cs + cs.first()), -90f, 360f * p / 100f, false, Offset(inset, inset), arcSize,
                style = Stroke(w, cap = androidx.compose.ui.graphics.StrokeCap.Round))
        }
        androidx.compose.foundation.layout.Column(horizontalAlignment = Alignment.CenterHorizontally) {
            Text(label.uppercase(), fontSize = 9.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(big, fontSize = 16.sp, fontWeight = FontWeight.Bold)
        }
    }
}
