package online.kourassa.app.ui.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.ColorScheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color

/** Light, dark, or follow the system (manual override in Settings, synced with the account). */
enum class ThemeMode { System, Light, Dark }

private val LocalColors = staticCompositionLocalOf { lightRoles(DefaultPreset.brand, DefaultPreset.accent) }
private val LocalBrand = staticCompositionLocalOf { DefaultPreset.brand }
private val LocalAccent = staticCompositionLocalOf { DefaultPreset.accent }
private val LocalIsDark = staticCompositionLocalOf { false }

/** The app's theme values for composables. */
object KTheme {
    /** Semantic roles (canvas, surface, fg, primary, accent, status, shadow tints…). */
    val colors: SemanticColors
        @Composable @ReadOnlyComposable
        get() = LocalColors.current

    /** The primary colour's scale (seeds.json primary, or the chosen preset). */
    val brand: Scale
        @Composable @ReadOnlyComposable
        get() = LocalBrand.current

    /** The secondary colour's scale. */
    val accent: Scale
        @Composable @ReadOnlyComposable
        get() = LocalAccent.current

    val isDark: Boolean
        @Composable @ReadOnlyComposable
        get() = LocalIsDark.current
}

// Material 3 roles from the tokens; dynamic colour stays off (D9 of smsgate).
private fun lightScheme(r: SemanticColors, b: Scale): ColorScheme = lightColorScheme(
    primary = r.primary,
    onPrimary = r.fgOnBrand,
    primaryContainer = r.primarySubtle,
    onPrimaryContainer = r.primaryFg,
    inversePrimary = b.s300,
    secondary = r.accent,
    onSecondary = r.fgOnAccent,
    secondaryContainer = r.accentSubtle,
    onSecondaryContainer = r.accentFg,
    tertiary = r.success,
    onTertiary = r.fgOnSuccess,
    tertiaryContainer = r.successSubtle,
    onTertiaryContainer = r.successFg,
    background = r.canvas,
    onBackground = r.fg,
    surface = r.surface,
    onSurface = r.fg,
    surfaceVariant = r.surfaceSunken,
    onSurfaceVariant = r.fgMuted,
    surfaceTint = Color.Transparent,
    inverseSurface = Palette.Ink900,
    inverseOnSurface = Palette.Ink50,
    error = r.danger,
    onError = r.fgOnDanger,
    errorContainer = r.dangerSubtle,
    onErrorContainer = r.dangerFg,
    outline = r.borderStrong,
    outlineVariant = r.border,
    scrim = r.overlay,
    surfaceBright = r.surface,
    surfaceDim = r.surfaceSunken,
    surfaceContainerLowest = r.surface,
    surfaceContainerLow = r.surface,
    surfaceContainer = r.surface,
    surfaceContainerHigh = r.surfaceRaised,
    surfaceContainerHighest = r.surfaceSunken,
)

private fun darkScheme(r: SemanticColors, b: Scale): ColorScheme = darkColorScheme(
    primary = r.primary,
    onPrimary = r.fgOnBrand,
    primaryContainer = r.primarySubtle,
    onPrimaryContainer = r.primaryFg,
    inversePrimary = b.s700,
    secondary = r.accent,
    onSecondary = r.fgOnAccent,
    secondaryContainer = r.accentSubtle,
    onSecondaryContainer = r.accentFg,
    tertiary = r.success,
    onTertiary = r.fgOnSuccess,
    tertiaryContainer = r.successSubtle,
    onTertiaryContainer = r.successFg,
    background = r.canvas,
    onBackground = r.fg,
    surface = r.surface,
    onSurface = r.fg,
    surfaceVariant = r.surfaceRaised,
    onSurfaceVariant = r.fgMuted,
    surfaceTint = Color.Transparent,
    inverseSurface = Palette.Ink100,
    inverseOnSurface = Palette.Ink900,
    error = r.danger,
    onError = r.fgOnDanger,
    errorContainer = r.dangerSubtle,
    onErrorContainer = r.dangerFg,
    outline = r.borderStrong,
    outlineVariant = r.border,
    scrim = r.overlay,
    surfaceBright = r.surfaceHover,
    surfaceDim = r.surfaceSunken,
    surfaceContainerLowest = r.surfaceSunken,
    surfaceContainerLow = r.surface,
    surfaceContainer = r.surface,
    surfaceContainerHigh = r.surfaceRaised,
    surfaceContainerHighest = r.surfaceHover,
)

/** Resolves [mode] against the system setting. */
@Composable
fun ThemeMode.isDark(): Boolean = when (this) {
    ThemeMode.System -> isSystemInDarkTheme()
    ThemeMode.Light -> false
    ThemeMode.Dark -> true
}

/**
 * The app theme: [preset] picks the primary and secondary scales, [arabic]
 * the Arabic typeface. Layout direction follows the locale (Activity config).
 */
@Composable
fun KourassaTheme(
    mode: ThemeMode = ThemeMode.System,
    preset: ThemePreset = DefaultPreset,
    arabic: Boolean = false,
    content: @Composable () -> Unit,
) {
    val dark = mode.isDark()
    val roles = remember(dark, preset) { if (dark) darkRoles(preset.brand, preset.accent) else lightRoles(preset.brand, preset.accent) }
    val scheme = remember(dark, preset) { if (dark) darkScheme(roles, preset.brand) else lightScheme(roles, preset.brand) }
    CompositionLocalProvider(
        LocalColors provides roles,
        LocalBrand provides preset.brand,
        LocalAccent provides preset.accent,
        LocalIsDark provides dark,
    ) {
        MaterialTheme(
            colorScheme = scheme,
            typography = if (arabic) ArabicTypography else LatinTypography,
            shapes = KourassaShapes,
            content = content,
        )
    }
}

/** The preset with [id], or [default] (Remote Config's colours, else seeds.json) when unknown or empty. */
fun presetOf(id: String?, default: ThemePreset = DefaultPreset): ThemePreset = ThemePresets.firstOrNull { it.id == id } ?: default
