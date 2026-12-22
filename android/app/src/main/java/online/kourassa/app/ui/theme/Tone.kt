package online.kourassa.app.ui.theme

import androidx.compose.runtime.Immutable
import androidx.compose.ui.graphics.Color

/** Badge tones (web Badge). Statuses map onto them as on the site. */
enum class Tone { Neutral, Brand, Accent, Success, Warning, Danger }

/** Chip container, content, ring and dot colours for a [Tone]. */
@Immutable
data class ToneColors(val container: Color, val content: Color, val ring: Color, val dot: Color)

private fun Scale.tinted(dark: Boolean, text: Color = s700, ringAlpha: Float = 0.15f) =
    if (dark) ToneColors(s500.copy(alpha = 0.12f), s300, s400.copy(alpha = 0.20f), s500)
    else ToneColors(s100, text, s600.copy(alpha = ringAlpha), s500)

private val Success = Scale(
    Palette.Success50, Palette.Success100, Palette.Success200, Palette.Success300, Palette.Success400, Palette.Success500,
    Palette.Success600, Palette.Success700, Palette.Success800, Palette.Success900, Palette.Success950,
)
private val Warning = Scale(
    Palette.Warning50, Palette.Warning100, Palette.Warning200, Palette.Warning300, Palette.Warning400, Palette.Warning500,
    Palette.Warning600, Palette.Warning700, Palette.Warning800, Palette.Warning900, Palette.Warning950,
)
private val Danger = Scale(
    Palette.Danger50, Palette.Danger100, Palette.Danger200, Palette.Danger300, Palette.Danger400, Palette.Danger500,
    Palette.Danger600, Palette.Danger700, Palette.Danger800, Palette.Danger900, Palette.Danger950,
)

// Light (the redesign's pills and bubbles): bg-x-100 text-x-700 ring-x-600/15; dark: bg-x-500/12 text-x-300 ring-x-400/20; dot x-500.
fun toneColors(tone: Tone, colors: SemanticColors, brand: Scale, accent: Scale, dark: Boolean): ToneColors = when (tone) {
    Tone.Neutral -> ToneColors(colors.surfaceSunken, colors.fgMuted, colors.border, colors.fgSubtle)
    Tone.Brand -> brand.tinted(dark)
    Tone.Accent -> accent.tinted(dark)
    Tone.Success -> Success.tinted(dark)
    Tone.Warning -> Warning.tinted(dark, text = Palette.Warning800, ringAlpha = 0.20f)
    Tone.Danger -> Danger.tinted(dark)
}
