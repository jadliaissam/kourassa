package online.kourassa.app.api

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** Labs, written exams and presentations parse as the server sends them. */
class ProfWorkApiTest {
    @Test
    fun labGridMarks() {
        val g = ApiJson.decodeFromString(
            LabGrid.serializer(),
            """{"students":[{"member_id":"m","name":"Ali","extension_until":null}],"submissions":[{"id":"s","exercise_id":"e","member_id":"m","name":"Ali","rev":3,"files":1,"updated_at":"t","feedback":{"status":"ok","rev":2}}],"drafting":[]}""",
        )
        assertNull(g.submissions.single().mark)
        assertEquals("redo", g.submissions.single().copy(feedback = LabMark("redo", 3)).mark)
    }

    @Test
    fun examAndPresentation() {
        val e = ApiJson.decodeFromString(
            WrittenExam.serializer(),
            """{"id":"x","class_id":"c","title":"Final","category_id":null,"max_points":20,"date":null,"published_at":null,"excluded":false,"copies_count":2,"students_with_copies":1,"marked":0,"created_at":"t","copies":[{"id":"p","member_id":"m","name":"a.jpg","mime":"image/jpeg","size":10,"created_at":"t","url":"/u"}]}""",
        )
        assertEquals("m", e.copies.single().memberId)
        val p = ApiJson.decodeFromString(
            ProfPresentation.serializer(),
            """{"id":"p","class_id":"c","title":"Expo","description":"","scheduled_at":null,"duration_minutes":null,"room":null,"timezone":"Africa/Casablanca","status":"done","motif":null,"status_changed_at":"t","uploads_open":true,"uploads_reopened":false,"marks_published_at":null,"assignees":[{"member_id":"m","name":"Ali"}],"categories":[{"id":"k","name":"Fond","max_points":10}],"max_total":10,"marks":[{"member_id":"m","category_id":"k","value":8}],"totals":[{"member_id":"m","total":8,"marked":1}],"resources":[],"created_at":"t","updated_at":"t"}""",
        )
        assertEquals(8.0, p.totals.single().total!!, 0.0)
    }
}
