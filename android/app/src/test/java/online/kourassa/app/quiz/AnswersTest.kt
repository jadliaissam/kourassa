package online.kourassa.app.quiz

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import online.kourassa.app.api.ApiJson
import online.kourassa.app.api.Attempt
import online.kourassa.app.api.QuizApi
import online.kourassa.app.api.SaveOutcome
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** Answers go out in the shapes backend attempts/answers.go checks; acks and attempts parse. */
class AnswersTest {
    @Test
    fun shapes() {
        assertEquals(JsonNull, Answers.ofText(""))
        assertEquals(JsonPrimitive("a"), Answers.ofText("a"))
        assertEquals(JsonNull, Answers.ofBlanks(listOf("", "")))
        assertEquals(JsonArray(listOf(JsonPrimitive("w1"), JsonPrimitive(""))), Answers.ofBlanks(listOf("w1", "")))
        assertEquals(JsonNull, Answers.ofMap(emptyMap()))
        assertEquals(JsonObject(mapOf("p" to JsonPrimitive("r"))), Answers.ofMap(mapOf("p" to "r")))
    }

    @Test
    fun answeredByKind() {
        assertFalse(Answers.answered("single", null))
        assertFalse(Answers.answered("single", JsonNull))
        assertTrue(Answers.answered("single", JsonPrimitive("c1")))
        assertFalse(Answers.answered("word_bag", Answers.ofList(listOf("", ""))))
        assertTrue(Answers.answered("cloze", Answers.ofList(listOf("", "x"))))
        assertTrue(Answers.answered("ordering", Answers.ofList(listOf("a", "b"))))
        assertFalse(Answers.answered("matching", JsonObject(emptyMap())))
        assertTrue(Answers.answered("matching", Answers.ofMap(mapOf("p" to "r"))))
    }

    @Test
    fun blanksAndLabels() {
        assertEquals(3, Answers.blankCount("a [[1]] b [[3]] c [[2]]", 0))
        assertEquals(2, Answers.blankCount("none", 2))
        assertEquals("a  **[1]**  b", Answers.labelBlanks("a [[1]] b", "word_bag"))
        assertEquals("x  **[2]**  \\{{1}}", Answers.labelBlanks("x {{2}} \\{{1}}", "cloze"))
        assertEquals(3, Answers.words("  un deux\ntrois "))
    }

    @Test
    fun clock() {
        assertEquals("0:00", Answers.clock(-5))
        assertEquals("1:05", Answers.clock(65_000))
        assertEquals("1:02:05", Answers.clock(3_725_000))
    }

    @Test
    fun parsesAcks() {
        val ok = ApiJson.parseToJsonElement("""{"v":1,"type":"ack","id":"x","ok":true,"data":{"question_id":"q","rev":4},"ts":"2026-01-01T00:00:00Z"}""") as JsonObject
        assertEquals(SaveOutcome.Saved(4), QuizApi.parseAck(ok))
        val no = ApiJson.parseToJsonElement("""{"v":1,"type":"ack","id":"x","ok":false,"error":{"code":"sequential_locked","message":"m"},"ts":"2026-01-01T00:00:00Z"}""") as JsonObject
        assertEquals(SaveOutcome.Refused("sequential_locked"), QuizApi.parseAck(no))
    }

    @Test
    fun parsesAnAttempt() {
        val a = ApiJson.decodeFromString(
            Attempt.serializer(),
            """{"id":"a","quiz_id":"q","class_id":"c","title":"T","attempt_no":1,"max_attempts":2,"state":"in_progress","navigation":"sequential","started_at":"2026-01-01T00:00:00Z","deadline_at":"2026-01-01T01:00:00Z","submitted_at":null,"server_time":"2026-01-01T00:00:05Z","questions":[{"question_id":"q1","position":1,"kind":"cloze","prompt_md":"{{1}}","points":2,"cloze":[{"kind":"list","options":[{"id":"o","text":"A"}]}]}],"answers":[{"question_id":"q1","rev":3,"answer":["o"]}]}""",
        )
        assertEquals("sequential", a.navigation)
        assertEquals("list", a.questions[0].cloze[0].kind)
        assertEquals(listOf("o"), Answers.list(a.answers[0].answer))
    }
}
