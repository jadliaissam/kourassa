package online.kourassa.app.api

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Justifications, points, leaderboard and labs parse as the server sends them. */
class StudentExtrasTest {
    @Test
    fun justifiable() {
        val r = ApiJson.decodeFromString(
            Justifiable.serializer(),
            """{"session_id":"s","opened_at":"2026-01-01T08:00:00Z","group_name":"","status":"absent","justification":{"id":"j","status":"rejected","decision_note":"non","created_at":"2026-01-02T00:00:00Z"}}""",
        )
        assertEquals("rejected", r.justification?.status)
        assertEquals("""{"session_id":"s","note":"x"}""", ApiJson.encodeToString(JustifyBody.serializer(), JustifyBody("s", "x")))
    }

    @Test
    fun engagementOffAndOn() {
        val off = ApiJson.decodeFromString(MyEngagement.serializer(), """{"enabled":false}""")
        assertFalse(off.enabled)
        assertNull(off.total)
        val on = ApiJson.decodeFromString(
            MyEngagement.serializer(),
            """{"enabled":true,"total":7,"breakdown":[{"kind":"attendance_present","count":3,"each":2,"points":6}],"badges":[{"badge":"first_checkin","earned_at":"2026-01-01T00:00:00Z"}]}""",
        )
        assertEquals(7, on.total)
        assertEquals("first_checkin", on.badges!!.single().badge)
        val b = ApiJson.decodeFromString(Leaderboard.serializer(), """{"enabled":true,"opted_in":true,"points":7,"rank":2,"top":[{"rank":1,"name":"A","points":9,"me":false}]}""")
        assertTrue(b.optedIn == true)
        assertEquals(2, b.rank)
    }

    @Test
    fun lab() {
        val l = ApiJson.decodeFromString(
            MyLab.serializer(),
            """{"id":"l","kind":"live","title":"TP1","present":false,"body_md":"x","state":"open","opens_at":null,"closes_at":null,"files":[],"exercises":[{"id":"e","position":1,"title":"","body_md":"b","file":null,"answer":{"id":"a","rev":2,"text_md":"t","files":[],"updated_at":"2026-01-01T00:00:00Z","feedback":{"status":"redo","comment":"c","rev":2,"cleared":false,"updated_at":"2026-01-01T00:00:00Z"}}}],"extension_until":null,"server_time":"2026-01-01T00:00:00Z","help":{"id":"h","exercise_id":null,"note":"","state":"open","taken_at":null,"created_at":"2026-01-01T00:00:00Z"},"room_message":null}""",
        )
        assertEquals(false, l.present)
        assertEquals("redo", l.exercises.single().answer?.feedback?.status)
        assertEquals("open", l.help?.state)
    }
}
