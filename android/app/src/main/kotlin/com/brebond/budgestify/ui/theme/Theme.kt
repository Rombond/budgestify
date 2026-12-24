package com.brebond.budgestify.ui.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.ColorScheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.dynamicDarkColorScheme
import androidx.compose.material3.dynamicLightColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight

/** A category's colours: its tile, the icon on it, and bars or charts (design/ios/DESIGN.md, the web's `--hue-*`). */
@Immutable
data class HueColors(val background: Color, val ink: Color, val solid: Color)

enum class Hue(private val light: HueColors, private val dark: HueColors) {
    GREEN(hue(0xFFE0EFE3, 0xFF235C38, 0xFF4F9468), hue(0xFF1F4A33, 0xFF9BE8B8, 0xFF52B980)),
    ORANGE(hue(0xFFFAE8D8, 0xFF8A430F, 0xFFD9853F), hue(0xFF5A3514, 0xFFFFC08A, 0xFFF0954A)),
    BLUE(hue(0xFFE1E9F7, 0xFF294F8C, 0xFF5479B8), hue(0xFF21406F, 0xFFAACBFF, 0xFF6A9BF0)),
    YELLOW(hue(0xFFF8EDCB, 0xFF6B4E00, 0xFFD0A22F), hue(0xFF54430C, 0xFFFFDC6B, 0xFFE8BB3C)),
    VIOLET(hue(0xFFEBE5F6, 0xFF553A8C, 0xFF8268B8), hue(0xFF43317A, 0xFFD3C2FF, 0xFFA184EA)),
    TEAL(hue(0xFFDBEEEC, 0xFF17595A, 0xFF3B8F8E), hue(0xFF124A4A, 0xFF86E6DF, 0xFF40B3AE)),
    PINK(hue(0xFFF8E3EA, 0xFF8C2D52, 0xFFC4638A), hue(0xFF5C2745, 0xFFFFB3D2, 0xFFE673A4)),
    RED(hue(0xFFF9E2DD, 0xFF96321C, 0xFFC9573F), hue(0xFF602B20, 0xFFFFB29E, 0xFFE96F54)),
    SLATE(hue(0xFFE6EAE8, 0xFF4A5850, 0xFF7D8B83), hue(0xFF2C3731, 0xFFC2CFC7, 0xFF84948B));

    val colors: HueColors @Composable get() = if (LocalPalette.current.dark) dark else light
}

private fun hue(background: Long, ink: Long, solid: Long) = HueColors(Color(background), Color(ink), Color(solid))

/** The colours Material has no role for. */
@Immutable
data class Palette(val dark: Boolean, val card: Color, val separator: Color, val income: Color)

val LocalPalette = staticCompositionLocalOf { Palette(false, Color.White, Color(0xFFE3E9E5), Color(0xFF28704A)) }

private val Light = lightColorScheme(
    primary = Color(0xFF1C6B46), onPrimary = Color.White,
    primaryContainer = Color(0xFFDCEFE3), onPrimaryContainer = Color(0xFF1A5C3D),
    secondary = Color(0xFF56655C), onSecondary = Color.White,
    secondaryContainer = Color(0xFFDCEFE3), onSecondaryContainer = Color(0xFF1A5C3D),
    tertiary = Color(0xFF6B4E00), onTertiary = Color.White,
    tertiaryContainer = Color(0xFFF8EDCB), onTertiaryContainer = Color(0xFF6B4E00),
    error = Color(0xFFA8351D), onError = Color.White,
    errorContainer = Color(0xFFF9E2DD), onErrorContainer = Color(0xFF96321C),
    background = Color(0xFFF2F5F3), onBackground = Color(0xFF16241C),
    surface = Color(0xFFF2F5F3), onSurface = Color(0xFF16241C),
    surfaceVariant = Color(0xFFE3E9E5), onSurfaceVariant = Color(0xFF56655C),
    surfaceTint = Color(0xFF1C6B46),
    surfaceBright = Color.White, surfaceDim = Color(0xFFD9DFDB),
    surfaceContainerLowest = Color.White, surfaceContainerLow = Color(0xFFF2F5F3),
    surfaceContainer = Color(0xFFFAFCFB), surfaceContainerHigh = Color(0xFFE9EEEB), surfaceContainerHighest = Color(0xFFE1E8E4),
    outline = Color(0xFF7D8B83), outlineVariant = Color(0xFFD3DCD6),
    inverseSurface = Color(0xFF16241C), inverseOnSurface = Color(0xFFEFF5F1), inversePrimary = Color(0xFF6FD6A0),
)

private val Dark = darkColorScheme(
    primary = Color(0xFF6FD6A0), onPrimary = Color(0xFF06281A),
    primaryContainer = Color(0xFF173F2C), onPrimaryContainer = Color(0xFF8FE5B6),
    secondary = Color(0xFFA3B1A9), onSecondary = Color(0xFF0D1210),
    secondaryContainer = Color(0xFF173F2C), onSecondaryContainer = Color(0xFF8FE5B6),
    tertiary = Color(0xFFFFDC6B), onTertiary = Color(0xFF3A2D00),
    tertiaryContainer = Color(0xFF54430C), onTertiaryContainer = Color(0xFFFFDC6B),
    error = Color(0xFFFFA08A), onError = Color(0xFF4A1409),
    errorContainer = Color(0xFF602B20), onErrorContainer = Color(0xFFFFB29E),
    background = Color(0xFF0D1210), onBackground = Color(0xFFEFF5F1),
    surface = Color(0xFF0D1210), onSurface = Color(0xFFEFF5F1),
    surfaceVariant = Color(0xFF27322C), onSurfaceVariant = Color(0xFFA3B1A9),
    surfaceTint = Color(0xFF6FD6A0),
    surfaceBright = Color(0xFF2C3731), surfaceDim = Color(0xFF0D1210),
    surfaceContainerLowest = Color(0xFF090D0B), surfaceContainerLow = Color(0xFF111714),
    surfaceContainer = Color(0xFF161D19), surfaceContainerHigh = Color(0xFF1E2722), surfaceContainerHighest = Color(0xFF27322C),
    outline = Color(0xFF84948B), outlineVariant = Color(0xFF33403A),
    inverseSurface = Color(0xFFEFF5F1), inverseOnSurface = Color(0xFF16241C), inversePrimary = Color(0xFF1C6B46),
)

/** Material's scale with the weight of the mockups: bold titles, medium rows. */
private val Type = Typography().run {
    fun TextStyle.bold() = copy(fontWeight = FontWeight.Bold)
    copy(
        displaySmall = displaySmall.bold(),
        headlineLarge = headlineLarge.bold(),
        headlineMedium = headlineMedium.bold(),
        headlineSmall = headlineSmall.bold(),
        titleLarge = titleLarge.bold(),
        titleMedium = titleMedium.copy(fontWeight = FontWeight.SemiBold),
        bodyLarge = bodyLarge.copy(fontWeight = FontWeight.Medium),
    )
}

@Composable
fun BudgestifyTheme(dark: Boolean = isSystemInDarkTheme(), dynamic: Boolean = false, content: @Composable () -> Unit) {
    val context = LocalContext.current
    val scheme: ColorScheme = when {
        dynamic && dark -> dynamicDarkColorScheme(context)
        dynamic -> dynamicLightColorScheme(context)
        dark -> Dark
        else -> Light
    }
    val palette = Palette(
        dark = dark,
        card = if (dark) scheme.surfaceContainer else scheme.surfaceContainerLowest,
        separator = if (dynamic) scheme.outlineVariant else if (dark) Color(0xFF27322C) else Color(0xFFE3E9E5),
        income = if (dark) Color(0xFF93D3A8) else Color(0xFF28704A),
    )
    CompositionLocalProvider(LocalPalette provides palette) {
        MaterialTheme(colorScheme = scheme, typography = Type, content = content)
    }
}
