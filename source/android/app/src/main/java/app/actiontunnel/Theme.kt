package app.actiontunnel

import android.os.Build
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.ColorScheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.dynamicDarkColorScheme
import androidx.compose.material3.dynamicLightColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.launch
import org.json.JSONObject

/** The same 25 palettes as the Windows app and web interface: name, hue, saturation, dark accent, on-accent, light accent. */
val PALETTES = listOf(
    listOf("Glacier", 212, 18, "#55D2F1", "#091F25", "#0B748E"), listOf("Graphite", 220, 6, "#63A3E3", "#091725", "#206BB6"),
    listOf("Midnight", 232, 28, "#5188F6", "#091225", "#0C52DF"), listOf("Ember", 20, 14, "#F47852", "#251009", "#C0360C"),
    listOf("Forest", 150, 16, "#6CDA9A", "#092515", "#1F7A45"), listOf("Moss", 95, 12, "#ACD671", "#19240A", "#4E6F20"),
    listOf("Ocean", 205, 30, "#55BDF1", "#091C25", "#0D6FA0"), listOf("Lagoon", 185, 22, "#63E3D9", "#092522", "#157971"),
    listOf("Amethyst", 265, 18, "#9D63EE", "#150925", "#6617D3"), listOf("Orchid", 290, 14, "#D963E3", "#220925", "#B222BF"),
    listOf("Rose", 340, 12, "#ED5A8B", "#250912", "#CA1652"), listOf("Coral", 10, 12, "#F16A55", "#250D09", "#C62810"),
    listOf("Sunset", 25, 16, "#F89E4F", "#251609", "#A65107"), listOf("Amber", 38, 14, "#FAC04C", "#251C09", "#8B5E04"),
    listOf("Honey", 48, 14, "#F6D551", "#251F09", "#7E6607"), listOf("Sand", 35, 18, "#D69B71", "#24150A", "#96582C"),
    listOf("Slate", 210, 10, "#889FBF", "#10161E", "#4F6B92"), listOf("Steel", 205, 12, "#71ACD6", "#0A1924", "#2E6F9E"),
    listOf("Mint", 160, 14, "#68DFB7", "#09251C", "#197657"), listOf("Sage", 120, 8, "#91BF88", "#121E10", "#497740"),
    listOf("Cobalt", 222, 24, "#5182F6", "#091125", "#0C4BDF"), listOf("Indigo", 245, 22, "#7F75F0", "#0B0925", "#2717D3"),
    listOf("Plum", 310, 16, "#D671BC", "#240A1D", "#AE328F"), listOf("Crimson", 350, 12, "#EE586C", "#25090D", "#CC142D"),
    listOf("Mono", 0, 0, "#E0E0E0", "#171717", "#262626"),
)

fun hsl(h: Int, s: Int, l: Double): Color {
    val sf = s / 100.0; val lf = l / 100.0
    val c = (1 - kotlin.math.abs(2 * lf - 1)) * sf
    val x = c * (1 - kotlin.math.abs((h / 60.0) % 2 - 1))
    val m = lf - c / 2
    val (r, g, b) = when (h) { in 0 until 60 -> Triple(c, x, 0.0); in 60 until 120 -> Triple(x, c, 0.0); in 120 until 180 -> Triple(0.0, c, x)
        in 180 until 240 -> Triple(0.0, x, c); in 240 until 300 -> Triple(x, 0.0, c); else -> Triple(c, 0.0, x) }
    return Color((r + m).toFloat().coerceIn(0f, 1f), (g + m).toFloat().coerceIn(0f, 1f), (b + m).toFloat().coerceIn(0f, 1f))
}

fun hex(s: String) = Color(android.graphics.Color.parseColor(s))

data class Pal(val bg: Color, val surface: Color, val raised: Color, val line: Color, val text: Color, val muted: Color, val accent: Color, val on: Color)

fun palette(name: String, dark: Boolean): Pal {
    val p = PALETTES.find { it[0] == name } ?: PALETTES[0]
    val h = p[1] as Int; val s = p[2] as Int
    return if (dark) Pal(hsl(h, s, 7.0), hsl(h, s, 10.5), hsl(h, s, 14.5), hsl(h, s, 21.0), hsl(h, minOf(s, 15), 92.0), hsl(h, minOf(s, 14), 68.0), hex(p[3] as String), hex(p[4] as String))
    else Pal(hsl(h, s, 96.5), Color.White, hsl(h, s, 93.0), hsl(h, s, 85.0), hsl(h, minOf(s, 25), 12.0), hsl(h, minOf(s, 12), 36.0), hex(p[5] as String), Color.White)
}

/** Status colours stay the same in every palette, so alerts always read the same. */
object Status {
    fun good(dark: Boolean) = if (dark) Color(0xFF57D38C) else Color(0xFF1A7F4B)
    fun warn(dark: Boolean) = if (dark) Color(0xFFF2B33D) else Color(0xFF8A5A00)
    fun crit(dark: Boolean) = if (dark) Color(0xFFFF7A7A) else Color(0xFFB3261E)
}

object Theme {
    var mode by mutableStateOf("system")
    var pal by mutableStateOf("Glacier")
    var dynamic by mutableStateOf(false)
    var sync by mutableStateOf(true)
    var dark by mutableStateOf(true)

    fun load() {
        mode = Store.str("theme.mode", "system"); pal = Store.str("theme.pal", "Glacier")
        dynamic = Store.bool("theme.dynamic", false); sync = Store.bool("theme.sync", true)
    }

    fun save(push: Boolean = true) {
        Store.putStr("theme.mode", mode); Store.putStr("theme.pal", pal); Store.putBool("theme.dynamic", dynamic); Store.putBool("theme.sync", sync)
        if (push && sync) AppState.scope.launchSafe { AppState.api("POST", "/api/me/prefs", jobj("theme" to jobj("mode" to mode, "pal" to pal, "sync" to true))) }
    }

    fun fromServer(o: JSONObject) {
        if (!sync || !o.b("sync", true)) return
        if (o.s("pal").isNotEmpty()) pal = o.s("pal")
        if (o.s("mode").isNotEmpty()) mode = o.s("mode")
        save(false)
    }

    fun current(): Pal = palette(pal, dark)
}

fun kotlinx.coroutines.CoroutineScope.launchSafe(block: suspend () -> Unit) = launch {
    try { block() } catch (e: Exception) { AppState.toast(e.message ?: "Error") }
}

@Composable
fun AppTheme(content: @Composable () -> Unit) {
    val sysDark = isSystemInDarkTheme()
    val dark = when (Theme.mode) { "dark" -> true; "light" -> false; else -> sysDark }
    Theme.dark = dark
    val p = palette(Theme.pal, dark)
    val ctx = LocalContext.current
    val scheme: ColorScheme = if (Theme.dynamic && Build.VERSION.SDK_INT >= 31) {
        if (dark) dynamicDarkColorScheme(ctx) else dynamicLightColorScheme(ctx)
    } else if (dark) darkColorScheme(
        primary = p.accent, onPrimary = p.on, background = p.bg, onBackground = p.text, surface = p.surface, onSurface = p.text,
        surfaceVariant = p.raised, onSurfaceVariant = p.muted, outline = p.line, outlineVariant = p.line, secondaryContainer = p.raised,
        onSecondaryContainer = p.text, surfaceContainer = p.surface, surfaceContainerHigh = p.raised, surfaceContainerHighest = p.raised,
        surfaceContainerLow = p.surface, primaryContainer = p.raised, onPrimaryContainer = p.text, error = Status.crit(true),
    ) else lightColorScheme(
        primary = p.accent, onPrimary = p.on, background = p.bg, onBackground = p.text, surface = p.surface, onSurface = p.text,
        surfaceVariant = p.raised, onSurfaceVariant = p.muted, outline = p.line, outlineVariant = p.line, secondaryContainer = p.raised,
        onSecondaryContainer = p.text, surfaceContainer = p.surface, surfaceContainerHigh = p.raised, surfaceContainerHighest = p.raised,
        surfaceContainerLow = p.surface, primaryContainer = p.raised, onPrimaryContainer = p.text, error = Status.crit(false),
    )
    val t = Typography()
    MaterialTheme(colorScheme = scheme, typography = t.copy(
        headlineSmall = t.headlineSmall.copy(fontWeight = FontWeight.SemiBold),
        titleLarge = t.titleLarge.copy(fontWeight = FontWeight.SemiBold, fontSize = 22.sp),
        titleMedium = t.titleMedium.copy(fontWeight = FontWeight.SemiBold),
        labelLarge = TextStyle(fontWeight = FontWeight.SemiBold, fontSize = 14.sp),
    ), content = content)
}
