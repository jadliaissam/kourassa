package online.kourassa.app.notifications

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import online.kourassa.app.api.Notification
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

/** The bell's sentences match the web's (notification-kinds.ts). */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34])
class NotificationTextTest {
    private val res = RuntimeEnvironment.getApplication().resources
    private fun n(kind: String, payload: String) = Notification("1", kind, payload = Json.parseToJsonElement(payload) as JsonObject)
    private fun plain(s: String) = s.replace("\u2068", "").replace("\u2069", "")

    @Test
    fun quizOpened() {
        assertEquals("Le quiz « Q1 » est ouvert en L3", plain(NotificationText.describe(n("quiz.opened", """{"class_title":"L3","quiz_title":"Q1"}"""), res).text))
    }

    @Test
    fun absenceWarningIsAPlural() {
        val t = plain(NotificationText.describe(n("absence.warning", """{"class_title":"L3","count":2,"limit":3}"""), res).text)
        assertEquals("Attention, 2 absences non justifiées en L3 : la limite est de 3", t)
    }

    @Test
    fun bulkReleaseAndUnknownKinds() {
        assertEquals("Nouveaux contenus (3) en L3", plain(NotificationText.describe(n("content.released", """{"class_title":"L3","sections":3}"""), res).text))
        assertEquals("Du nouveau en L3", plain(NotificationText.describe(n("later.kind", """{"class_title":"L3"}"""), res).text))
        assertEquals("Nouvelle notification", plain(NotificationText.describe(n("later.kind", "{}"), res).text))
    }

    @Test
    fun cancelledSessionHasADate() {
        val t = NotificationText.describe(n("attendance.session_cancelled", """{"class_title":"L3","starts_at":"2026-12-22T08:30:00Z"}"""), res, "Africa/Casablanca").text
        assertTrue(t, t.contains("2026") || t.contains("22"))
    }
}
