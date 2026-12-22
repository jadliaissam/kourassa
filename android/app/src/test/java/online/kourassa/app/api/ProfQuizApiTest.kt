package online.kourassa.app.api

import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The professor's quiz routes parse; answers read as text. */
class ProfQuizApiTest {
    @Test
    fun quizAndResults() {
        val q = ApiJson.decodeFromString(
            ProfQuiz.serializer(),
            """{"id":"q","title":"Quiz 1","state":"open","category_id":null,"opens_at":"a","closes_at":"b","time_limit_minutes":null,"max_attempts":2,"questions":3,"max_points":6,"updated_at":"u","scoring_policy":"best","navigation":"free","shuffle_questions":true,"shuffle_choices":false,"score_rounding":0,"published_at":null,"review_mode":"answers","show_rubric":false,"items":[{"question_id":"x","kind":"essay","excerpt":"Expliquez","tags":[],"points":2,"position":1,"has_rubric":false}],"pools":[],"extensions":[]}""",
        )
        assertEquals("essay", q.items.single().kind)
        val r = ApiJson.decodeFromString(
            QuizResults.serializer(),
            """{"quiz":{"id":"q","title":"Q","state":"closed","scoring_policy":"best"},"kpis":{"submitted":2,"absent":1,"excused":0,"total":3,"average":12.5,"median":12.5,"under_10":0,"median_duration_s":300},"histogram":[],"questions":[{"question_id":"x","position":1,"kind":"essay","answered":2,"correct_rate":null}],"students":[{"member_id":"m","name":"Ali","score":14,"submitted_at":"t","duration_s":200,"status":"submitted","excused":false,"override":null,"attempt_id":"a","attempts":1,"grading":true}]}""",
        )
        assertTrue(r.students.single().grading)
    }

    @Test
    fun answers() {
        val labels = mapOf("c1" to "Paris", "p1" to "France")
        assertEquals("Paris", answerText(Json.parseToJsonElement("\"c1\""), labels))
        assertEquals("Paris · Lyon", answerText(Json.parseToJsonElement("[\"c1\",\"Lyon\"]"), labels))
        assertEquals("France → Paris", answerText(Json.parseToJsonElement("{\"p1\":\"c1\"}"), labels))
        assertNull(answerText(Json.parseToJsonElement("null"), labels))
        assertNull(answerText(null, labels))
    }
}
