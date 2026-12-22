package online.kourassa.app.ui.theme

import androidx.compose.material3.Typography
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.em
import androidx.compose.ui.unit.sp
import online.kourassa.app.R

/** Inter 4.1 (latin subset), smsgate's and the dashboard's typeface. */
val Inter = FontFamily(
    Font(R.font.inter_regular, FontWeight.Normal),
    Font(R.font.inter_medium, FontWeight.Medium),
    Font(R.font.inter_semibold, FontWeight.SemiBold),
)

/** Cairo (Arabic subset, static cuts of the web's variable font). Latin letters fall back to the system font. */
val Cairo = FontFamily(
    Font(R.font.cairo_regular, FontWeight.Normal),
    Font(R.font.cairo_medium, FontWeight.Medium),
    Font(R.font.cairo_semibold, FontWeight.SemiBold),
    Font(R.font.cairo_bold, FontWeight.Bold),
)

private const val FEATURES = "'cv11', 'ss01'"
private val Tight = (-0.025).em

private fun typography(family: FontFamily, latin: Boolean): Typography {
    // Arabic script has no letter-spacing and needs taller lines.
    fun style(size: Int, line: Int, weight: FontWeight, tracking: TextUnit = 0.em) = TextStyle(
        fontFamily = family,
        fontWeight = weight,
        fontSize = size.sp,
        lineHeight = (if (latin) line else line + line / 5).sp,
        letterSpacing = if (latin) tracking else 0.em,
        fontFeatureSettings = if (latin) FEATURES else null,
    )
    return Typography(
        displayLarge = style(36, 40, FontWeight.SemiBold, Tight),
        displayMedium = style(30, 36, FontWeight.SemiBold, Tight),
        displaySmall = style(24, 32, FontWeight.SemiBold, Tight),
        headlineLarge = style(24, 32, FontWeight.SemiBold, Tight),
        headlineMedium = style(20, 28, FontWeight.SemiBold, Tight),
        headlineSmall = style(18, 26, FontWeight.SemiBold, Tight),
        titleLarge = style(18, 28, FontWeight.SemiBold, Tight),
        titleMedium = style(16, 24, FontWeight.SemiBold),
        titleSmall = style(14, 20, FontWeight.Medium),
        bodyLarge = style(16, 24, FontWeight.Normal),
        bodyMedium = style(14, 20, FontWeight.Normal),
        bodySmall = style(12, 16, FontWeight.Normal),
        labelLarge = style(14, 20, FontWeight.Medium),
        labelMedium = style(12, 16, FontWeight.Medium),
        labelSmall = style(11, 16, FontWeight.Medium),
    )
}

/** French: Inter, the dashboard's scale (xs 12 … 3xl 30). */
val LatinTypography = typography(Inter, latin = true)

/** Arabic: Cairo, same sizes, taller lines. */
val ArabicTypography = typography(Cairo, latin = false)
