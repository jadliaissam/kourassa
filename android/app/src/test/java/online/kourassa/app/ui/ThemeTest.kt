package online.kourassa.app.ui

import androidx.compose.ui.graphics.toArgb
import online.kourassa.app.ui.theme.DefaultPreset
import online.kourassa.app.ui.theme.ThemePresets
import online.kourassa.app.ui.theme.darkRoles
import online.kourassa.app.ui.theme.lightRoles
import online.kourassa.app.ui.theme.presetOf
import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Test

class ThemeTest {
    @Test
    fun defaultPrimaryIsTheRedesignIndigo() {
        // brand-600 of the 2026-12 mobile redesign's indigo (seed 277 / 0.23, close to #4F46E5).
        assertEquals(0xFF5954F3.toInt(), DefaultPreset.brand.s600.toArgb())
        assertEquals(DefaultPreset.brand.s600, lightRoles(DefaultPreset.brand, DefaultPreset.accent).primary)
        assertEquals(DefaultPreset.brand.s600, darkRoles(DefaultPreset.brand, DefaultPreset.accent).primary)
    }

    @Test
    fun presetsResolveById() {
        assertSame(DefaultPreset, presetOf(""))
        assertSame(DefaultPreset, presetOf("unknown"))
        for (p in ThemePresets) assertSame(p, presetOf(p.id))
        assertEquals(4, ThemePresets.size)
    }
}
