package online.kourassa.app.ui.theme

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.colorspace.ColorSpaces
import kotlin.math.abs
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The run-time scale (Remote Config colours) matches the build-time one (gen-theme.mjs). */
class SeedScaleTest {
    private fun steps(s: Scale) = listOf(s.s50, s.s100, s.s200, s.s300, s.s400, s.s500, s.s600, s.s700, s.s800, s.s900, s.s950)

    /** Steps stored as Display P3 (outside sRGB) are skipped: the run-time scale is sRGB only. */
    private fun close(a: Color, b: Color): Boolean {
        if (b.colorSpace != ColorSpaces.Srgb) return true
        val x = a.convert(ColorSpaces.Srgb)
        val y = b.convert(ColorSpaces.Srgb)
        return abs(x.red - y.red) <= 2.5f / 255 && abs(x.green - y.green) <= 2.5f / 255 && abs(x.blue - y.blue) <= 2.5f / 255
    }

    @Test
    fun runtimeScaleMatchesGeneratedTokens() {
        for (p in ThemePresets) {
            for ((built, generated) in steps(SeedScale.scale(p.primary)).zip(steps(p.brand))) {
                assertTrue("${p.id}: $built vs $generated", close(built, generated))
            }
            for ((built, generated) in steps(SeedScale.scale(p.secondary)).zip(steps(p.accent))) {
                assertTrue("${p.id} accent: $built vs $generated", close(built, generated))
            }
        }
    }

    @Test
    fun seedOfHex() {
        val s = SeedScale.seedOf("#5B56ED")
        assertNotNull(s)
        assertEquals(278.0, s!!.hue, 3.0)
        assertEquals(0.21, s.chroma, 0.03)
        assertNull(SeedScale.seedOf("#808080"))
        assertNull(SeedScale.seedOf("blue"))
        assertNull(SeedScale.seedOf("#12345"))
        assertNotNull(SeedScale.seedOf("0EA5E9"))
    }

    @Test
    fun presetsAreReadable() {
        for (p in ThemePresets) assertNotNull(p.id, SeedScale.preset(p.id, p.primary, p.secondary))
        assertNotNull(SeedScale.preset("x", SeedScale.seedOf("#0EA5E9")!!, SeedScale.seedOf("#F59E0B")!!))
    }
}
