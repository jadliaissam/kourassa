package online.kourassa.app.i18n

import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Test

class StringsTest {
    @Test
    fun fillsNamedPlaceholders() {
        assertEquals("Dernière activité hier", Strings.fill("Dernière activité {when}", "when" to "hier"))
        assertEquals("3 appareils", Strings.fill("{count} appareils", "count" to 3))
        // An unknown placeholder stays visible rather than crashing.
        assertEquals("{x} et 2", Strings.fill("{x} et {n}", "n" to 2))
        assertEquals("sans", Strings.fill("sans"))
    }

    @Test
    fun effectiveLocale() {
        assertEquals("ar", AppLocale.effective("ar", Locale.FRANCE))
        assertEquals("fr", AppLocale.effective("fr", Locale.forLanguageTag("ar-MA")))
        assertEquals("ar", AppLocale.effective("", Locale.forLanguageTag("ar-MA")))
        assertEquals("fr", AppLocale.effective("", Locale.ENGLISH))
    }
}
