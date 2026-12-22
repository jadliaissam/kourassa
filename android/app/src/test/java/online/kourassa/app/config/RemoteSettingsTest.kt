package online.kourassa.app.config

import online.kourassa.app.ui.theme.DefaultPreset
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Test

class RemoteSettingsTest {
    @Test
    fun baseUrlMustBeHttpsOrigin() {
        assertEquals("https://kourassa.online", RemoteSettings.validUrl("https://kourassa.online/"))
        assertEquals("https://test.kourassa.online", RemoteSettings.validUrl(" https://test.kourassa.online "))
        assertEquals("https://example.org:8443", RemoteSettings.validUrl("https://example.org:8443"))
        assertNull(RemoteSettings.validUrl("http://kourassa.online"))
        assertNull(RemoteSettings.validUrl("https://kourassa.online/app"))
        assertNull(RemoteSettings.validUrl("https://kourassa.online?x=1"))
        assertNull(RemoteSettings.validUrl("https://user:pw@kourassa.online"))
        assertNull(RemoteSettings.validUrl("kourassa.online"))
        assertNull(RemoteSettings.validUrl(""))
        assertNull(RemoteSettings.validUrl(null))
    }

    @Test
    fun themeFromColours() {
        assertEquals(DefaultPreset, RemoteSettings.themeOf(null, null))
        assertEquals(DefaultPreset, RemoteSettings.themeOf("", "nope"))
        val t = RemoteSettings.themeOf("#0EA5E9", null)
        assertNotEquals(DefaultPreset.primary, t.primary)
        assertEquals(DefaultPreset.secondary, t.secondary)
    }
}
