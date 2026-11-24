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
