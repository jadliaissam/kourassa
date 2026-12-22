package online.kourassa.app.ui.theme

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.colorspace.ColorSpaces
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class GradientsTest {
    @Test
    fun stopsShareTheFirstColourSpace() {
        val p3 = Color(0.3f, 0.8f, 0.6f, 1f, ColorSpaces.DisplayP3)
        val srgb = Color(0xFF4F39F6)
        val stops = gradientStops(listOf(p3, srgb, Color.Black))
        assertEquals(3, stops.size)
        assertTrue(stops.all { it.colorSpace == ColorSpaces.DisplayP3 })
        assertTrue(gradientStops(emptyList()).isEmpty())
    }
}
