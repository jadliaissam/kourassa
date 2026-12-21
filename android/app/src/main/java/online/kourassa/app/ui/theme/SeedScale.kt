package online.kourassa.app.ui.theme

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.colorspace.ColorSpaces
import kotlin.math.PI
import kotlin.math.atan2
import kotlin.math.cbrt
import kotlin.math.cos
import kotlin.math.hypot
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow
import kotlin.math.roundToInt
import kotlin.math.sin

/**
 * Builds a colour scale at run time, with the same math as
 * android/scripts/gen-theme.mjs (smsgate's brand curve, CSS Color 4 gamut
 * mapping to sRGB), so a primary or secondary colour from Remote Config gets
 * the same 50…950 steps as the built-in presets.
 */
object SeedScale {
    private val CURVE_L = doubleArrayOf(0.97, 0.942, 0.89, 0.81, 0.71, 0.62, 0.55, 0.48, 0.41, 0.35, 0.25)
    private val CURVE_C = doubleArrayOf(0.018, 0.037, 0.068, 0.11, 0.163, 0.2, 0.22, 0.205, 0.175, 0.14, 0.1).map { it / 0.22 }

    /** The 50…950 scale of [seed]. */
    fun scale(seed: Seed): Scale {
        val c = CURVE_L.indices.map { i -> oklch(CURVE_L[i], seed.chroma * CURVE_C[i], seed.hue) }
        return Scale(c[0], c[1], c[2], c[3], c[4], c[5], c[6], c[7], c[8], c[9], c[10])
    }

    /**
     * The seed of a `#RRGGBB` colour (its OKLCH hue and chroma; the scale's 600
     * step takes that chroma), or null when it is not a colour or too grey to
     * make a brand scale.
     */
    fun seedOf(hex: String): Seed? {
        val m = Regex("^#?([0-9a-fA-F]{6})$").find(hex.trim()) ?: return null
        val v = m.groupValues[1].toLong(16)
        val rgb = doubleArrayOf(((v shr 16) and 0xFF) / 255.0, ((v shr 8) and 0xFF) / 255.0, (v and 0xFF) / 255.0).map { linear(it) }
        val (_, a, b) = linearSrgbToOklab(rgb[0], rgb[1], rgb[2])
        val chroma = hypot(a, b)
        if (chroma < MIN_CHROMA) return null
        var hue = atan2(b, a) * 180 / PI
        if (hue < 0) hue += 360.0
        return Seed((hue * 10).roundToInt() / 10.0 % 360.0, (min(chroma, MAX_CHROMA) * 1000).roundToInt() / 1000.0)
    }

    /** A preset from two seeds, or null when its text colours would fail WCAG AA (light or dark). */
    fun preset(id: String, primary: Seed, secondary: Seed): ThemePreset? {
        val p = ThemePreset(id, primary, secondary, scale(primary), scale(secondary))
        return if (readable(lightRoles(p.brand, p.accent)) && readable(darkRoles(p.brand, p.accent))) p else null
    }

    /** The pairs gen-theme.mjs checks that depend on the brand or accent scale. */
    internal fun readable(r: SemanticColors): Boolean =
        contrast(r.fgOnBrand, r.primary) >= 4.5 &&
            contrast(r.fgOnAccent, r.accent) >= 3.0 &&
            contrast(r.primaryFg, r.primarySubtle) >= 4.5 &&
            contrast(r.primaryFg, r.surface) >= 4.5 &&
            contrast(r.accentFg, r.accentSubtle) >= 4.5 &&
            contrast(r.focusRing, r.surface) >= 3.0

    internal fun contrast(fgAny: Color, bgAny: Color): Double {
        // Tokens outside sRGB are Display P3 colours: compare in sRGB, as gen-theme.mjs.
        val fg = fgAny.convert(ColorSpaces.Srgb)
        val bg = bgAny.convert(ColorSpaces.Srgb)
        val a = fg.alpha.toDouble()
        fun mix(f: Float, b: Float) = f * a + b * (1 - a)
        val l1 = luminance(mix(fg.red, bg.red), mix(fg.green, bg.green), mix(fg.blue, bg.blue))
        val l2 = luminance(bg.red.toDouble(), bg.green.toDouble(), bg.blue.toDouble())
        return (max(l1, l2) + 0.05) / (min(l1, l2) + 0.05)
    }

    private fun luminance(r: Double, g: Double, b: Double) = 0.2126 * linear(r) + 0.7152 * linear(g) + 0.0722 * linear(b)

    private const val MIN_CHROMA = 0.03
    private const val MAX_CHROMA = 0.37

    // ------------------------------------------------------------ colour math

    private fun linear(x: Double) = if (x <= 0.04045) x / 12.92 else ((x + 0.055) / 1.055).pow(2.4)

    private fun gamma(x: Double) = if (x <= 0.0031308) 12.92 * x else 1.055 * x.pow(1 / 2.4) - 0.055

    private fun oklabToLinearSrgb(L: Double, a: Double, b: Double): DoubleArray {
        val l = (L + 0.3963377774 * a + 0.2158037573 * b).pow(3)
        val m = (L - 0.1055613458 * a - 0.0638541728 * b).pow(3)
        val s = (L - 0.0894841775 * a - 1.291485548 * b).pow(3)
        return doubleArrayOf(
            4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
            -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
            -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s,
        )
    }

    private fun linearSrgbToOklab(r: Double, g: Double, b: Double): DoubleArray {
        val l = cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b)
        val m = cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b)
        val s = cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b)
        return doubleArrayOf(
            0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
            1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s,
            0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s,
        )
    }

    private fun lab(l: Double, c: Double, h: Double): DoubleArray {
        val r = h * PI / 180
        return doubleArrayOf(l, c * cos(r), c * sin(r))
    }

    private fun lchToLinear(l: Double, c: Double, h: Double): DoubleArray = lab(l, c, h).let { oklabToLinearSrgb(it[0], it[1], it[2]) }

    private fun inGamut(v: DoubleArray) = v.all { it >= -1e-6 && it <= 1 + 1e-6 }

    private fun clip(v: DoubleArray) = DoubleArray(3) { min(1.0, max(0.0, v[it])) }

    private fun deltaE(rgb: DoubleArray, target: DoubleArray): Double {
        val x = linearSrgbToOklab(rgb[0], rgb[1], rgb[2])
        return hypot(hypot(x[0] - target[0], x[1] - target[1]), x[2] - target[2])
    }

    /** CSS Color 4 §13.2 gamut mapping, as gen-theme.mjs. */
    private fun mapped(l: Double, c: Double, h: Double): DoubleArray {
        if (l >= 1) return doubleArrayOf(1.0, 1.0, 1.0)
        if (l <= 0) return doubleArrayOf(0.0, 0.0, 0.0)
        val origin = lchToLinear(l, c, h)
        if (inGamut(origin)) return clip(origin)
        val jnd = 0.02
        val eps = 0.0001
        var clipped = clip(origin)
        if (deltaE(clipped, lab(l, c, h)) < jnd) return clipped
        var lo = 0.0
        var hi = c
        var loInGamut = true
        while (hi - lo > eps) {
            val chroma = (lo + hi) / 2
            val current = lchToLinear(l, chroma, h)
            if (loInGamut && inGamut(current)) {
                lo = chroma
                continue
            }
            clipped = clip(current)
            val e = deltaE(clipped, lab(l, chroma, h))
            if (e < jnd) {
                if (jnd - e < eps) return clipped
                loInGamut = false
                lo = chroma
            } else {
                hi = chroma
            }
        }
        return clipped
    }

    private fun oklch(l: Double, c: Double, h: Double): Color {
        val v = mapped(l, c, h).map { (gamma(it) * 255).roundToInt().coerceIn(0, 255) }
        return Color(red = v[0], green = v[1], blue = v[2])
    }
}
