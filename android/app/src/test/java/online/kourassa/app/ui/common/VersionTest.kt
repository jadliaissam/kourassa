package online.kourassa.app.ui.common

import online.kourassa.app.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class VersionTest {
    @Test
    fun comparesSemver() {
        assertTrue(versionBelow("0.1.0", "0.2.0"))
        assertTrue(versionBelow("0.9.9", "1.0.0"))
        assertTrue(versionBelow("1.2.3", "1.10.0"))
        assertFalse(versionBelow("1.0.0", "1.0.0"))
        assertFalse(versionBelow("1.0.1", "1.0.0"))
        assertFalse(versionBelow("0.2.0", "0.0.0"))
        assertFalse(versionBelow("0.2.0-debug", "0.2.0"))
    }

    @Test
    fun errorCodesUseTheWebsWords() {
        assertEquals(R.string.errors_network, ErrorText.of("network"))
        assertEquals(R.string.login_invalidCredentials, ErrorText.of("invalid_credentials"))
        assertEquals(R.string.google_error_needClassLink, ErrorText.of("google_need_class_link"))
        assertEquals(R.string.errors_generic, ErrorText.of("something_new"))
        assertEquals(R.string.student_error_resendWait, ErrorText.of("rate_limited", mapOf("rate_limited" to R.string.student_error_resendWait)))
    }
}
