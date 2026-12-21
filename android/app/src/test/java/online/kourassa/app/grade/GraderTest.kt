package online.kourassa.app.grade

import online.kourassa.app.api.ApiJson
import online.kourassa.app.api.AttachedRubric
import online.kourassa.app.api.GradeInput
import online.kourassa.app.api.GradingQueue
import online.kourassa.app.api.RubricCriterion
import online.kourassa.app.api.RubricLevel
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The grader's rules match the web's grader.ts. */
class GraderTest {
    private val rubric = AttachedRubric(
        sourceId = "r", attachedAt = "t", totalPoints = 10.0,
        criteria = listOf(
            RubricCriterion("c1", "Fond", levels = listOf(RubricLevel("a", "Bon", points = 6.0), RubricLevel("b", "Moyen", points = 3.0))),
            RubricCriterion("c2", "Forme", levels = listOf(RubricLevel("x", "Bon", points = 4.0), RubricLevel("y", "Faible", points = 1.0))),
        ),
    )
    private val empty = Graded(null, "", null)

    @Test
    fun numbers() {
        assertEquals(12.5, Grader.numberOf("12,5")!!, 0.0)
        assertEquals(15.0, Grader.numberOf("١٥")!!, 0.0)
        assertNull(Grader.numberOf("abc"))
        assertNull(Grader.entryOf("", 20.0))
        assertTrue(Grader.entryOf("21", 20.0)!!.isNaN())
        assertTrue(Grader.entryOf("1.234", 20.0)!!.isNaN())
        assertEquals("12.5", Grader.num(12.5))
        assertEquals("12", Grader.num(12.0))
    }

    @Test
    fun points() {
        val d = Grader.initial(empty, null).copy(points = "14,5", touched = true)
        val e = Grader.evaluate(d, empty, null, 20.0)
        assertEquals(14.5, e.total!!, 0.0)
        assertEquals(GradeInput(points = 14.5, comment = ""), Grader.body(e, d))
        assertTrue(Grader.evaluate(d.copy(points = "25"), empty, null, 20.0).invalid)
    }

    @Test
    fun rubricNeedsEveryCriterion() {
        var d = Grader.initial(empty, rubric).copy(levels = mapOf("c1" to "a"), touched = true)
        var e = Grader.evaluate(d, empty, rubric, 10.0)
        assertTrue(e.incomplete)
        assertEquals(GradePart.None, e.grade)
        d = d.copy(levels = mapOf("c1" to "a", "c2" to "y"), overrides = mapOf("c2" to "2"))
        e = Grader.evaluate(d, empty, rubric, 10.0)
        assertFalse(e.incomplete)
        assertEquals(8.0, e.total!!, 0.0)
        val body = ApiJson.encodeToString(GradeInput.serializer(), Grader.body(e, d))
        assertTrue(body.contains("\"criterion_id\":\"c2\",\"level_id\":\"y\",\"points\":2.0"))
        assertTrue(Grader.evaluate(d.copy(overrides = mapOf("c2" to "9")), empty, rubric, 10.0).invalid)
    }

    @Test
    fun storedIsUnchanged() {
        val row = Graded(12.0, "Bien", null)
        val d = Grader.initial(row, null)
        val e = Grader.evaluate(d.copy(touched = true), row, null, 20.0)
        assertTrue(Grader.sameAsStored(e, d, row))
    }

    @Test
    fun queueParses() {
        val q = ApiJson.decodeFromString(
            GradingQueue.serializer(),
            """{"assignment":{"id":"a","title":"TP","state":"open","max_points":20,"closes_at":null},"rubric":null,"students":[{"member_id":"m","name":"Ali","submission":{"id":"s","rev":2,"text_md":"x","files":[],"updated_at":"t"},"extension_until":null,"value":null,"graded_at":null,"override":null,"comment":"","rubric_scores":null,"feedback_at":null,"ungraded":true,"late_minutes":90}],"ungraded":1}""",
        )
        assertEquals("submitted", q.students.single().state)
    }
}
