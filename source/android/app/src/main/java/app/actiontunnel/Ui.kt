@file:OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class, androidx.compose.foundation.ExperimentalFoundationApi::class)

package app.actiontunnel

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Warning
import androidx.compose.material3.FilterChipDefaults
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.foundation.hoverable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsHoveredAsState
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.unit.Constraints
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.basicMarquee
import androidx.compose.foundation.layout.widthIn
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExposedDropdownMenuBox
import androidx.compose.material3.ExposedDropdownMenuDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.MenuAnchorType
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import androidx.compose.runtime.rememberUpdatedState
import org.json.JSONObject
import kotlin.math.max

// ---------- formatting ----------

/** Units come from the profile (shared with web and Windows); older phones kept them locally. */
fun unit(key: String, def: String): String = AppState.prefs.optString(key, "").ifEmpty {
    Store.str(mapOf("units_temp" to "units.temp").getOrDefault(key, key), def) }

fun bytes(n: Double): String {
    if (n <= 0) return "0 B"
    val si = unit("units_size", "bin") == "si"; val k = if (si) 1000.0 else 1024.0
    val u = if (si) listOf("B", "kB", "MB", "GB", "TB", "PB") else listOf("B", "KB", "MB", "GB", "TB", "PB"); var v = n; var i = 0
    while (v >= k && i < 5) { v /= k; i++ }
    return if (v < 10 && i > 0) "%.1f %s".format(v, u[i]) else "%.0f %s".format(v, u[i])
}
fun bytes(n: Long) = bytes(n.toDouble())
fun rate(n: Double): String {
    if (unit("units", "bits") == "bytes") return bytes(n) + "/s"
    var v = n * 8; val u = listOf("b/s", "Kb/s", "Mb/s", "Gb/s"); var i = 0
    while (v >= 1000 && i < 3) { v /= 1000; i++ }
    return if (v < 10 && i > 0) "%.1f %s".format(v, u[i]) else "%.0f %s".format(v, u[i])
}
fun temp(c: Double): String = if (unit("units_temp", "C") == "F") "${(c * 9 / 5 + 32).toInt()}°F" else "${c.toInt()}°C"
fun is12h(ctx: android.content.Context): Boolean = when (unit("units_clock", "")) { "12" -> true; "24" -> false; else -> !android.text.format.DateFormat.is24HourFormat(ctx) }
fun pct(v: Double) = "${v.toInt()}%"
fun dur(sec: Long): String {
    val d = sec / 86400; val h = sec % 86400 / 3600; val m = sec % 3600 / 60
    return when { d > 0 -> "$d d $h h"; h > 0 -> "$h h $m min"; m > 0 -> "$m min"; else -> "$sec s" }
}
fun ago(t: Long): String {
    if (t <= 0) return "never"
    val s = System.currentTimeMillis() / 1000 - t
    return when { s < 45 -> "just now"; s < 3600 -> "${s / 60} min ago"; s < 86400 -> "${s / 3600} h ago"; else -> "${s / 86400} d ago" }
}
fun whenStr(t: Long): String = if (t <= 0) "" else java.text.DateFormat.getDateTimeInstance(java.text.DateFormat.MEDIUM, java.text.DateFormat.SHORT).format(java.util.Date(t * 1000))
fun cap(s: String) = s.replaceFirstChar { it.uppercase() }

// ---------- building blocks ----------

@Composable
fun muted() = MaterialTheme.colorScheme.onSurfaceVariant

private val webAddress = Regex("(https?://|\\bwww\\.)[^\\s<>\"]+", RegexOption.IGNORE_CASE)

/** Chat text with its web addresses as links that open in the browser (as VK.links on the web):
 *  punctuation that only ends the sentence, or closes a bracket around the address, stays outside. */
fun AnnotatedString.Builder.appendLinked(t: String, link: Color) {
    var last = 0
    for (m in webAddress.findAll(t)) {
        var u = m.value
        while (u.isNotEmpty() && (u.last() in ".,;:!?'*" || (u.endsWith(")") && u.count { it == ')' } > u.count { it == '(' }) ||
                    (u.endsWith("]") && u.count { it == ']' } > u.count { it == '[' }))) u = u.dropLast(1)
        if (u.lowercase() in listOf("http://", "https://", "www.")) continue
        append(t.substring(last, m.range.first))
        val url = if (u.startsWith("www.", true)) "https://$u" else u.substringBefore("://").lowercase() + "://" + u.substringAfter("://")
        withLink(LinkAnnotation.Url(url, TextLinkStyles(SpanStyle(color = link, textDecoration = TextDecoration.Underline)))) { append(u) }
        last = m.range.first + u.length
    }
    append(t.substring(last))
}

@Composable
fun linked(t: String): AnnotatedString {
    val c = MaterialTheme.colorScheme.primary
    return buildAnnotatedString { appendLinked(t, c) }
}
@Composable
fun good() = Status.good(Theme.dark)
@Composable
fun warnC() = Status.warn(Theme.dark)
@Composable
fun crit() = Status.crit(Theme.dark)

@Composable
fun Card(modifier: Modifier = Modifier, padding: Int = 16, row: Int = -1, content: @Composable ColumnScope.() -> Unit) {
    // [row]: this card is that row of a list, so every other one is tinted and a mouse lights it up
    val src = remember { MutableInteractionSource() }
    val hover by src.collectIsHoveredAsState()
    val base = MaterialTheme.colorScheme.surface
    val color = when {
        row >= 0 && hover -> MaterialTheme.colorScheme.primary.copy(alpha = GLOW).compositeOver(base)
        row % 2 == 1 -> MaterialTheme.colorScheme.onSurface.copy(alpha = STRIPE).compositeOver(base)
        else -> base
    }
    Surface(modifier.fillMaxWidth().then(if (row >= 0) Modifier.hoverable(src) else Modifier), shape = RoundedCornerShape(16.dp), color = color,
        border = androidx.compose.foundation.BorderStroke(1.dp, if (row >= 0 && hover) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.outline)) {
        Column(Modifier.padding(padding.dp), verticalArrangement = Arrangement.spacedBy(12.dp), content = content)
    }
}

private const val STRIPE = 0.06f
private const val GLOW = 0.17f

/** Row [i] of a lazy list: every other row is tinted, and the row under a mouse glows. */
@Composable
fun Modifier.tableRow(i: Int): Modifier {
    val src = remember { MutableInteractionSource() }
    val hover by src.collectIsHoveredAsState()
    val accent = MaterialTheme.colorScheme.primary
    val fill = when {
        hover -> accent.copy(alpha = GLOW)
        i % 2 == 1 -> MaterialTheme.colorScheme.onSurface.copy(alpha = STRIPE)
        else -> Color.Transparent
    }
    return hoverable(src).background(fill).then(if (hover) Modifier.border(1.dp, accent.copy(alpha = 0.75f)) else Modifier)
}

/**
 * A table of rows: a frame, a line between rows, every other row tinted and the row under a
 * mouse glowing. Each thing [content] emits is one row, so a row of two parts goes in a Column.
 */
@Composable
fun Rows(modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    val stripe = MaterialTheme.colorScheme.onSurface.copy(alpha = STRIPE)
    val accent = MaterialTheme.colorScheme.primary
    val line = MaterialTheme.colorScheme.outline
    val shape = RoundedCornerShape(10.dp)
    // top and bottom of each row, filled in by the layout and read when drawing
    val bounds = remember { ArrayList<IntRange>() }
    var pointer by remember { mutableFloatStateOf(-1f) }
    Layout(content, modifier.fillMaxWidth().clip(shape).border(1.dp, line, shape)
        .pointerInput(Unit) {
            awaitPointerEventScope {
                while (true) {
                    val e = awaitPointerEvent()
                    val c = e.changes.first()
                    pointer = if (e.type == PointerEventType.Exit || c.type != PointerType.Mouse) -1f else c.position.y
                }
            }
        }
        .drawBehind {
            bounds.forEachIndexed { i, r ->
                val top = Offset(0f, r.first.toFloat())
                val area = Size(size.width, (r.last - r.first).toFloat())
                if (i % 2 == 1) drawRect(stripe, top, area)
                if (i > 0) drawLine(line.copy(alpha = 0.6f), top, Offset(size.width, top.y), 1.dp.toPx())
                if (pointer >= r.first && pointer < r.last) {
                    drawRect(accent.copy(alpha = GLOW), top, area)
                    drawRect(accent.copy(alpha = 0.75f), top, area, style = Stroke(1.5.dp.toPx()))
                }
            }
        }) { measurables, constraints ->
        val side = 10.dp.roundToPx()
        val pad = 6.dp.roundToPx()
        val width = constraints.maxWidth
        val inner = (width - 2 * side).coerceAtLeast(0)
        val placed = measurables.map { it.measure(Constraints(minWidth = inner, maxWidth = inner)) }.filter { it.height > 0 }
        bounds.clear()
        var y = 0
        placed.forEach { bounds.add(y..(y + it.height + 2 * pad)); y += it.height + 2 * pad }
        layout(width, y) { placed.forEachIndexed { i, p -> p.place(side, bounds[i].first + pad) } }
    }
}

/** One line that gets smaller instead of being cut off (0.7.5: a router's address in a tile). */
@Composable
fun FitText(text: String, maxSp: Float, color: Color = Color.Unspecified, weight: FontWeight = FontWeight.SemiBold, minSp: Float = 9f) {
    var size by androidx.compose.runtime.remember(text) { androidx.compose.runtime.mutableFloatStateOf(maxSp) }
    var ready by androidx.compose.runtime.remember(text) { androidx.compose.runtime.mutableStateOf(false) }
    Text(text, fontSize = size.sp, fontWeight = weight, color = color, maxLines = 1, softWrap = false,
        modifier = Modifier.drawWithContent { if (ready) drawContent() },
        onTextLayout = { r -> if (r.hasVisualOverflow && size > minSp) size = maxOf(minSp, size * 0.9f) else ready = true })
}

@Composable
fun Tile(label: String, value: String, modifier: Modifier = Modifier, color: Color = Color.Unspecified) {
    Column(modifier.clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surfaceVariant).padding(horizontal = 12.dp, vertical = 10.dp)) {
        Text(label, color = muted(), fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
        FitText(value, 22f, color)
    }
}

/**
 * Every selectable pill in the app. The selected one is filled and outlined in the accent colour
 * with a soft glow around it, so it can't be mistaken for the others.
 */
@Composable
fun FilterChip(selected: Boolean, onClick: () -> Unit, label: @Composable () -> Unit, modifier: Modifier = Modifier,
               enabled: Boolean = true, leadingIcon: (@Composable () -> Unit)? = null) {
    val accent = MaterialTheme.colorScheme.primary
    val lit = selected && enabled
    val glow = if (!lit) Modifier else Modifier.drawBehind {
        // the chip is 32 dp tall inside a 48 dp touch area
        val h = minOf(size.height, 32.dp.toPx())
        val top = (size.height - h) / 2
        for (i in 5 downTo 1) {
            val d = i * 1.2f.dp.toPx()
            drawRoundRect(accent.copy(alpha = 0.09f), Offset(-d, top - d), Size(size.width + 2 * d, h + 2 * d), CornerRadius(8.dp.toPx() + d))
        }
    }
    androidx.compose.material3.FilterChip(selected, onClick, label, modifier.then(glow), enabled = enabled, leadingIcon = leadingIcon,
        colors = FilterChipDefaults.filterChipColors(selectedContainerColor = accent.copy(alpha = 0.32f).compositeOver(MaterialTheme.colorScheme.surface),
            selectedLabelColor = MaterialTheme.colorScheme.onSurface),
        border = FilterChipDefaults.filterChipBorder(enabled, selected, selectedBorderColor = accent, selectedBorderWidth = 2.dp))
}

@Composable
fun Pill(text: String, color: Color = Color.Unspecified) {
    Text(text, Modifier.clip(RoundedCornerShape(50)).background(MaterialTheme.colorScheme.surfaceVariant).padding(horizontal = 10.dp, vertical = 4.dp),
        fontSize = 12.sp, color = color, fontWeight = FontWeight.Medium, maxLines = 1)
}

@Composable
fun Dot(on: Boolean) = Box(Modifier.size(8.dp).clip(CircleShape).background(if (on) good() else warnC()))

@Composable
fun SectionTitle(text: String, right: (@Composable RowScope.() -> Unit)? = null) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Text(text, style = MaterialTheme.typography.titleMedium, modifier = Modifier.weight(1f))
        right?.invoke(this)
    }
}

/**
 * A label and its value on one line. The label keeps its width; the value takes the rest,
 * with at least 16 dp between them, and scrolls sideways when it is too long to fit.
 */
@Composable
fun KV(k: String, v: String, vColor: Color = Color.Unspecified, trailing: (@Composable RowScope.() -> Unit)? = null) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Text(k, color = muted(), fontSize = 14.sp, maxLines = 1, modifier = Modifier.widthIn(max = 180.dp).basicMarquee())
        Spacer(Modifier.width(16.dp))
        Text(v, color = vColor, fontSize = 14.sp, fontWeight = FontWeight.Medium, maxLines = 1, textAlign = TextAlign.End,
            modifier = Modifier.weight(1f).basicMarquee())
        trailing?.invoke(this)
    }
}

@Composable
fun Bar(fraction: Double, warnAt: Double = 0.9) {
    val f = fraction.coerceIn(0.0, 1.0).toFloat()
    LinearProgressIndicator(progress = { f }, modifier = Modifier.fillMaxWidth().height(6.dp).clip(RoundedCornerShape(50)),
        color = if (f > warnAt) crit() else if (f > warnAt - 0.1) warnC() else MaterialTheme.colorScheme.primary,
        trackColor = MaterialTheme.colorScheme.outline, strokeCap = StrokeCap.Round, gapSize = 0.dp, drawStopIndicator = {})
}

@Composable
fun Spark(values: List<Double>, max: Double = 100.0, height: Int = 56) {
    val c = MaterialTheme.colorScheme.primary
    Canvas(Modifier.fillMaxWidth().height(height.dp)) {
        if (values.size < 2) return@Canvas
        val mx = max(max, values.max())
        val step = size.width / (values.size - 1)
        val path = Path()
        values.forEachIndexed { i, v ->
            val x = i * step; val y = size.height - 2 - (v / mx * (size.height - 4)).toFloat()
            if (i == 0) path.moveTo(x, y) else path.lineTo(x, y)
        }
        val fill = Path().apply { addPath(path); lineTo(size.width, size.height); lineTo(0f, size.height); close() }
        drawPath(fill, c.copy(alpha = 0.12f))
        drawPath(path, c, style = Stroke(width = 2.dp.toPx(), cap = StrokeCap.Round))
    }
}

@Composable
fun NodeChips(filter: (JSONObject) -> Boolean = { true }) {
    Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        AppState.nodes().filter(filter).forEach { n ->
            FilterChip(selected = n.s("id") == AppState.node, onClick = { AppState.node = n.s("id") },
                label = { NodeLabel(n) }, leadingIcon = { if (notAnswering(n)) WarnIcon() else Dot(n.b("online")) })
        }
    }
}

/** Why a device is not online, as it said before leaving (0.7.6): a sleeping PC is "Asleep", not "Offline". */
fun offLabel(n: JSONObject): String = if (n.b("refused")) "Refuses this device" else when (n.s("off")) {
    "sleep" -> "Asleep"
    "shutdown" -> "Shut down"
    "restart" -> "Restarting"
    "stopped" -> "Service stopped"
    else -> if (n.s("wake") == "ready" || n.s("wake") == "sleep-only") "Asleep" else "Offline"
}

/** Asleep is expected and wakes with a tap; the others are worth a warning colour. */
@Composable
fun offColor(n: JSONObject): Color = if (offLabel(n) == "Asleep" || offLabel(n) == "Restarting") warnC() else crit()

/** A device's name, with why it is not online beside it whenever it is not (0.7.5: always shown, never hidden). */
@Composable
fun NodeLabel(n: JSONObject) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(n.s("name"), maxLines = 1)
        if (!n.b("online")) Text(if (notAnswering(n)) "  Not answering" else "  " + offLabel(n), color = if (notAnswering(n)) crit() else offColor(n), fontSize = 11.sp, fontWeight = FontWeight.SemiBold, maxLines = 1)
    }
}

@Composable
fun Tabs(list: List<Pair<String, String>>, cur: String, onPick: (String) -> Unit) {
    Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        list.forEach { (k, l) -> FilterChip(selected = k == cur, onClick = { onPick(k) }, label = { Text(l) }) }
    }
}

@Composable
fun Banner(text: String, color: Color = MaterialTheme.colorScheme.primary, actions: (@Composable RowScope.() -> Unit)? = null) {
    Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(MaterialTheme.colorScheme.surfaceVariant)
        .border(width = 0.dp, color = Color.Transparent).padding(12.dp), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.width(3.dp).height(36.dp).background(color))
        Spacer(Modifier.width(10.dp))
        Text(text, Modifier.weight(1f), fontSize = 14.sp)
        actions?.invoke(this)
    }
}

@Composable
fun Empty(text: String) = Text(text, color = muted(), modifier = Modifier.fillMaxWidth().padding(24.dp), fontSize = 14.sp)

@Composable
fun IconLabelButton(icon: ImageVector, text: String, modifier: Modifier = Modifier, primary: Boolean = false, onClick: () -> Unit) {
    // grows with large text instead of cutting the second line off
    val pad = androidx.compose.foundation.layout.PaddingValues(horizontal = 14.dp, vertical = 6.dp)
    if (primary) Button(onClick, modifier.heightIn(min = 48.dp), shape = RoundedCornerShape(12.dp), contentPadding = pad) { Icon(icon, null, Modifier.size(18.dp)); Spacer(Modifier.width(8.dp)); Text(text) }
    else OutlinedButton(onClick, modifier.heightIn(min = 48.dp), shape = RoundedCornerShape(12.dp), contentPadding = pad,
        colors = ButtonDefaults.outlinedButtonColors(containerColor = MaterialTheme.colorScheme.surfaceVariant, contentColor = MaterialTheme.colorScheme.onSurface)) {
        Icon(icon, null, Modifier.size(18.dp)); Spacer(Modifier.width(8.dp)); Text(text)
    }
}

/** Refreshes while the composable is on screen and the lifecycle is at least STARTED. */
@Composable
fun Every(ms: Long, key: Any? = Unit, block: suspend () -> Unit) {
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val latest by rememberUpdatedState(block)
    LaunchedEffect(key, lifecycle) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            while (true) {
                try { latest() } catch (e: CancellationException) { throw e } catch (_: Exception) {}
                delay(ms)
            }
        }
    }
}

// ---------- form dialogs ----------

data class Field(val key: String, val label: String, val type: String = "text", val value: String = "", val options: List<Pair<String, String>> = emptyList())

/** Drop-down menus get a frame in the theme's outline colour, so they stand apart from what is behind (0.6.3). */
@Composable
fun Modifier.menuBorder(): Modifier = this.border(1.dp, MaterialTheme.colorScheme.outline, RoundedCornerShape(4.dp))

@Composable
fun SelectField(label: String, value: String, options: List<Pair<String, String>>, onChange: (String) -> Unit) {
    var open by remember { mutableStateOf(false) }
    ExposedDropdownMenuBox(open, { open = it }) {
        OutlinedTextField(options.find { it.first == value }?.second ?: value, {}, readOnly = true, label = { Text(label) },
            trailingIcon = { ExposedDropdownMenuDefaults.TrailingIcon(open) }, modifier = Modifier.menuAnchor(MenuAnchorType.PrimaryNotEditable).fillMaxWidth())
        androidx.compose.material3.DropdownMenu(open, { open = false }, Modifier.menuBorder()) {
            options.forEach { (k, l) -> DropdownMenuItem(text = { Text(l) }, onClick = { onChange(k); open = false }) }
        }
    }
}

@Composable
fun FormDialog(title: String, fields: List<Field>, ok: String, text: String = "", danger: Boolean = false, onDismiss: () -> Unit, big: Boolean = false, onOk: suspend (Map<String, String>) -> Unit) {
    val vals = remember { mutableStateMapOf<String, String>().apply { fields.forEach { put(it.key, it.value) } } }
    var err by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    // big: a question that must not be missed or misread (removing someone)
    AppDialog(onDismissRequest = onDismiss, title = { Text(title, fontSize = if (big) 28.sp else androidx.compose.ui.unit.TextUnit.Unspecified, fontWeight = if (big) FontWeight.Bold else null, lineHeight = if (big) 34.sp else androidx.compose.ui.unit.TextUnit.Unspecified) }, text = {
        Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            if (text.isNotEmpty()) Text(text, fontSize = if (big) 19.sp else 14.sp)
            fields.forEach { f ->
                when (f.type) {
                    "select" -> SelectField(f.label, vals[f.key] ?: "", f.options) { vals[f.key] = it }
                    "check" -> Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.clickable { vals[f.key] = if (vals[f.key] == "true") "false" else "true" }) {
                        Checkbox(vals[f.key] == "true", { vals[f.key] = it.toString() }); Text(f.label, fontSize = 14.sp)
                    }
                    else -> OutlinedTextField(vals[f.key] ?: "", { vals[f.key] = it }, label = { Text(f.label) }, modifier = Modifier.fillMaxWidth(),
                        singleLine = f.type != "multiline", minLines = if (f.type == "multiline") 3 else 1,
                        visualTransformation = if (f.type == "password") PasswordVisualTransformation() else androidx.compose.ui.text.input.VisualTransformation.None,
                        keyboardOptions = KeyboardOptions(keyboardType = when (f.type) { "number" -> KeyboardType.Number; "password" -> KeyboardType.Password; else -> KeyboardType.Text }))
                }
            }
            if (err.isNotEmpty()) Text(err, color = crit(), fontSize = 13.sp)
        }
    }, confirmButton = {
        Button({ if (!busy) { busy = true; AppState.scope.launchSafe { try { onOk(vals.toMap()); onDismiss() } catch (e: Exception) { err = e.message ?: "Failed" } finally { busy = false } } } },
            colors = if (danger) ButtonDefaults.buttonColors(containerColor = crit()) else ButtonDefaults.buttonColors(),
            modifier = if (big) Modifier.heightIn(min = 52.dp) else Modifier) { Text(ok, fontSize = if (big) 18.sp else androidx.compose.ui.unit.TextUnit.Unspecified) }
    }, dismissButton = { TextButton(onDismiss) { Text("Cancel", fontSize = if (big) 18.sp else androidx.compose.ui.unit.TextUnit.Unspecified) } })
}

@Composable
fun ConfirmDialog(title: String, text: String, ok: String, danger: Boolean = false, onDismiss: () -> Unit, big: Boolean = false, onOk: suspend () -> Unit) =
    FormDialog(title, emptyList(), ok, text, danger, onDismiss, big) { onOk() }

/** Removed from voice or a room: a large box that stays until OK (a short toast was easy to miss). */
object KickNotice {
    private var shown by mutableStateOf<Pair<String, String>?>(null)
    fun show(title: String, detail: String) { shown = title to detail }

    @Composable
    fun Box() {
        val (title, detail) = shown ?: return
        AppDialog(onDismissRequest = {}, icon = { Icon(Icons.Outlined.Warning, null, Modifier.size(64.dp), tint = crit()) },
            title = { Text(title, Modifier.fillMaxWidth(), fontSize = 28.sp, lineHeight = 34.sp, fontWeight = FontWeight.Bold, textAlign = TextAlign.Center) },
            text = if (detail.isEmpty()) null else ({ Text(detail, Modifier.fillMaxWidth().verticalScroll(rememberScrollState()), fontSize = 18.sp, textAlign = TextAlign.Center) }),
            confirmButton = { Button({ shown = null }, Modifier.fillMaxWidth().heightIn(min = 56.dp), colors = ButtonDefaults.buttonColors(containerColor = crit())) { Text("OK", fontSize = 20.sp) } })
    }
}

@Composable
fun FlowChips(content: @Composable () -> Unit) = FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) { content() }

// ---------- dialogs ----------

/**
 * Every dialog of the app: a frame in the theme colour sets it apart from the screen
 * behind it, toned down so it does not compete with the buttons.
 */
@Composable
fun AppDialog(
    onDismissRequest: () -> Unit,
    confirmButton: @Composable () -> Unit,
    modifier: Modifier = Modifier,
    dismissButton: (@Composable () -> Unit)? = null,
    icon: (@Composable () -> Unit)? = null,
    title: (@Composable () -> Unit)? = null,
    text: (@Composable () -> Unit)? = null,
) {
    val shape = RoundedCornerShape(24.dp)
    val frame = MaterialTheme.colorScheme.primary.copy(alpha = if (Theme.dark) 0.55f else 0.45f)
    AlertDialog(onDismissRequest = onDismissRequest, confirmButton = confirmButton,
        modifier = modifier.border(1.5.dp, frame, shape), dismissButton = dismissButton, icon = icon, title = title, text = text,
        shape = shape, containerColor = MaterialTheme.colorScheme.surface)
}

/** A button that sits on the same line as a text field, at the field's height. */
@Composable
fun FieldButton(text: String, enabled: Boolean = true, outlined: Boolean = false, onClick: () -> Unit) {
    val m = Modifier.padding(top = 8.dp).height(56.dp)
    if (outlined) OutlinedButton(onClick, m, enabled = enabled, shape = RoundedCornerShape(12.dp)) { Text(text) }
    else Button(onClick, m, enabled = enabled, shape = RoundedCornerShape(12.dp)) { Text(text) }
}
