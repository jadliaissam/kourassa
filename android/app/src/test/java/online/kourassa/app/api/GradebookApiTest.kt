package online.kourassa.app.api

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The gradebook parses and one cell's answer merges in, as the web's patch. */
class GradebookApiTest {
    private val json = """{"rules":{"scale":20,"pass_mark":10,"rattrapage_rule":"best_of_two","final_rounding":0.5,"grade_release":"manual"},"categories":[],"columns":[{"id":"c1","kind":"manual","title":"Examen","category_id":null,"replaces_id":null,"max_points":40,"state":"open","closes_at":null,"published_at":null,"final_at":"f","graded":1,"mean":12,"excluded":false,"missing":0,"pending":1,"readiness":"pending"},{"id":"q1","kind":"quiz","title":"Quiz","category_id":null,"replaces_id":null,"max_points":10,"state":"closed","closes_at":null,"published_at":"p","final_at":null,"graded":0,"mean":null,"excluded":false,"missing":0,"pending":0,"readiness":"ready"}],"students":[{"member_id":"m","name":"Ali","group_ids":[],"cells":[{"status":"graded","value":12,"points":24},{"status":"pending","value":null}],"averages":[],"final":12,"final_rounded":12,"passed":true}],"summary":{"students":1,"class_average":12,"with_final":1,"validated":1,"with_to_grade":0,"with_missing":0,"to_grade":0,"drafts":1,"ready":1,"provisional":1,"provisional_ready":0,"counted_categories":[]},"server_time":"t"}"""

    @Test
    fun parsesAndMerges() {
        val g = ApiJson.decodeFromString(Gradebook.serializer(), json)
        assertTrue(g.columns[0].typed)
        assertFalse(g.columns[1].typed)
        val answer = CellAnswer(
            student = g.students[0].copy(cells = listOf(BookCell("graded", 15.0, 30.0), g.students[0].cells[1]), finalRounded = 15.0),
            column = g.columns[0].copy(mean = 15.0),
            columnIds = listOf("c1", "q1"),
            summary = g.summary.copy(classAverage = 15.0),
        )
        val merged = GradebookApi.merge(g, answer)!!
        assertEquals(15.0, merged.students[0].finalRounded!!, 0.0)
        assertEquals(15.0, merged.columns[0].mean!!, 0.0)
        assertNull(GradebookApi.merge(g, answer.copy(columnIds = listOf("c1"))))
        assertEquals("""{"value":null,"excused":true,"reason":"malade"}""", ApiJson.encodeToString(OverrideInput.serializer(), OverrideInput(null, true, "malade")))
    }
}
