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
    Font(R.font.inter_bold, FontWeight.Bold),
)

/** Plus Jakarta Sans (latin subset): the 2026-12 redesign's headings (titles, KPI figures, section names). */
val Jakarta = FontFamily(
    Font(R.font.jakarta_bold, FontWeight.Bold),
    Font(R.font.jakarta_extrabold, FontWeight.ExtraBold),
)

/** Cairo (Arabic subset, static cuts of the web's variable font). Latin letters fall back to the system font. */
val Cairo = FontFamily(
    Font(R.font.cairo_regular, FontWeight.Normal),
    Font(R.font.cairo_medium, FontWeight.Medium),
    Font(R.font.cairo_semibold, FontWeight.SemiBold),
    Font(R.font.cairo_bold, FontWeight.Bold),
)

private const val FEATURES = "'cv11', 'ss01'"
private val Tight = (-0.01).em

private fun typography(family: FontFamily, latin: Boolean): Typography {
    // Arabic script has no letter-spacing and needs taller lines; it keeps Cairo for headings too.
    val heading = if (latin) Jakarta else family
    fun style(size: Int, line: Int, weight: FontWeight, tracking: TextUnit = 0.em, face: FontFamily = family) = TextStyle(
        fontFamily = face,
        fontWeight = weight,
        fontSize = size.sp,
        lineHeight = (if (latin) line else line + line / 5).sp,
        letterSpacing = if (latin) tracking else 0.em,
        fontFeatureSettings = if (latin) FEATURES else null,
    )
    // The redesign's scale: page titles 22-28 and screen titles 18 in Jakarta ExtraBold, card
    // titles 15 bold, rows 14 semibold, captions 12, buttons 14 bold, labels 11-12 semibold.
    val xb = FontWeight.ExtraBold
    return Typography(
        displayLarge = style(36, 42, xb, Tight, heading),
        displayMedium = style(30, 36, xb, Tight, heading),
        displaySmall = style(28, 34, xb, Tight, heading),
        headlineLarge = style(24, 30, xb, Tight, heading),
        headlineMedium = style(22, 28, xb, Tight, heading),
        headlineSmall = style(20, 26, xb, Tight, heading),
        titleLarge = style(18, 24, xb, Tight, heading),
        titleMedium = style(15, 20, FontWeight.Bold),
        titleSmall = style(14, 19, FontWeight.SemiBold),
        bodyLarge = style(15, 22, FontWeight.Normal),
        bodyMedium = style(14, 21, FontWeight.Normal),
        bodySmall = style(12, 17, FontWeight.Normal),
        labelLarge = style(14, 20, FontWeight.Bold),
        labelMedium = style(12, 16, FontWeight.SemiBold),
        labelSmall = style(11, 15, FontWeight.SemiBold),
    )
}

/** French: Inter, the dashboard's scale (xs 12 … 3xl 30). */
val LatinTypography = typography(Inter, latin = true)

/** Arabic: Cairo, same sizes, taller lines. */
val ArabicTypography = typography(Cairo, latin = false)
