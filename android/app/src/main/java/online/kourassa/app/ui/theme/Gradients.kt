package online.kourassa.app.ui.theme

import androidx.compose.ui.graphics.Color

/**
 * Gradient stops in one colour space. The platform shader refuses stops from
 * different spaces ("All colors must be in the same ColorSpace!"), and the
 * palette mixes Display P3 tokens with sRGB ones (seeded colours, Remote Config).
 * Every stop is converted to the first stop's space.
 */
fun gradientStops(vararg colors: Color): List<Color> {
    val space = colors.firstOrNull()?.colorSpace ?: return emptyList()
    return colors.map { if (it.colorSpace == space) it else it.convert(space) }
}
