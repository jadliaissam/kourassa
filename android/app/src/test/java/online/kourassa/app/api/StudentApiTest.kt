package online.kourassa.app.api

import java.util.Date
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** The student payloads parse as the server sends them (unknown fields ignored). */
class StudentApiTest {
    @Test
    fun parsesAClassAndGrades() {
        val c = ApiJson.decodeFromString(
            MyClass.serializer(),
            """{"member_id":"m","class_id":"c","title":"L3","professor_name":"N","status":"pending","joined_at":"2026-01-01T00:00:00Z","groups":[{"id":"g","kind":"td","name":"G1"}],"read_only":false,"open_quizzes":[{"id":"q","closes_at":"2026-01-02T00:00:00Z"}],"timezone":"Africa/Casablanca","media":{"x":1}}""",
        )
        assertTrue(c.pending)
        assertEquals("G1", c.groups.single().name)
        val g = ApiJson.decodeFromString(
            MyGrades.serializer(),
            """{"rules":{"scale":20,"pass_mark":10,"rattrapage_rule":"max","final_rounding":2},"categories":[],"columns":[{"id":"a","kind":"quiz","title":"Q","category_id":null,"replaces_id":null,"max_points":20,"published_at":"x","cell":{"status":"graded","value":14.5},"stats":null}],"final_ready":true,"final":14.5,"passed":true,"server_time":"x"}""",
        )
        assertEquals(14.5, g.columns.single().cell.value!!, 0.0)
        assertEquals(true, g.passed)
    }

    @Test
    fun calendarWindowIsUtc() {
        assertEquals("1970-01-01T00:00:00Z", StudentApi.rfc3339(Date(0)))
    }
}
