package online.kourassa.app.ui.auth

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class DeepLinkTest {
    private val token = "abcdefghijklmnopqrstuvwxyz012345_-AB"

    @Test
    fun parsesTheWebLinks() {
        assertEquals(DeepLink.Join("ABCD2345"), DeepLink.parse("/join", "abcd-2345", null))
        assertEquals(DeepLink.Join("ABCD2345"), DeepLink.parse("/signup/", "ABCD2345", null))
        assertEquals(DeepLink.Reset(token), DeepLink.parse("/reset", null, token))
        assertEquals(DeepLink.VerifyEmail(token), DeepLink.parse("/verify-email", null, token))
    }

    @Test
    fun refusesOthers() {
        assertNull(DeepLink.parse("/join", "ABCD1234", null)) // 1 is not in the alphabet
        assertNull(DeepLink.parse("/join", null, null))
        assertNull(DeepLink.parse("/reset", null, "short"))
        assertNull(DeepLink.parse("/reset", null, "<script>alert(1)</script>xxxxxxxx"))
        assertNull(DeepLink.parse("/invite", null, token))
        assertNull(DeepLink.parse("/home", "ABCD2345", token))
    }
}
