package online.kourassa.app.api

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import online.kourassa.app.ui.prof.SurveyFormRules
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The professor's survey routes parse as the server sends them; the builder's rules hold. */
class ProfSurveyApiTest {
    @Test
    fun surveyParses() {
        val s = ApiJson.decodeFromString(
            ProfSurveyList.serializer(),
            """{"surveys":[{"id":"s","class_id":null,"title":"Recherche","description":"","thanks_message":"","status":"open","state":"open","opens_at":null,"closes_at":"2027-01-20T23:59:00Z","timezone":"Africa/Casablanca","anonymous":true,"max_responses":1,"allow_edit":false,"allow_draft":false,"group_ids":[],"reminder_hours":null,"access":"public","public_link":{"token":"t","path":"/s/t","paused":false,"cap":500,"proof_of_work":true,"answering":true},"public_allowed":true,"locked":true,"template":null,"counts":{"class":0,"public":12,"drafts":0,"questions":4},"opened_at":null,"closed_at":null,"created_at":"x","updated_at":"y"}],"public_allowed":true}""",
        ).surveys.single()
        assertTrue(s.global)
        assertEquals(12L, s.responses)
        assertEquals("/s/t", s.publicLink?.path)
        val input = ApiJson.encodeToString(SurveyInput.serializer(), SurveyInput.of(s, null, "2027-01-20T23:59"))
        assertTrue(input.contains("\"closes_at\":\"2027-01-20T23:59\""))
        assertFalse(input.contains("opens_at"))
    }

    @Test
    fun retypeKeepsWhatFits() {
        val q = FormQuestion(type = "single_choice", label = "Q", options = listOf(FormOption(value = "1", label = "A"), FormOption(value = "2", label = "B", exclusive = true)))
        val multi = ProfSurveyApi.retype(q, "multiple_choice")
        assertEquals(2, multi.options.size)
        val text = ProfSurveyApi.retype(multi, "short_text")
        assertTrue(text.options.isEmpty())
        assertEquals("Q", text.label)
        val grid = ProfSurveyApi.retype(q, "likert")
        assertEquals(1, grid.rows.size)
        assertFalse(grid.options.any { it.exclusive })
        val fresh = SurveyFormRules.newQuestion("ranking")
        assertEquals(listOf("1", "2"), fresh.options.map { it.value })
        assertEquals("3", SurveyFormRules.nextValue(fresh.options))
        assertEquals("4", SurveyFormRules.nextValue(listOf(FormOption(value = "3"), FormOption(value = "1"), FormOption(value = "x"))))
        assertEquals(listOf(2, 1, 3), SurveyFormRules.move(listOf(1, 2, 3), 1, -1))
        assertEquals(listOf(1, 2, 3), SurveyFormRules.move(listOf(1, 2, 3), 0, -1))
        val withMax = ProfSurveyApi.setting(SurveyFormRules.newQuestion("rating"), "max", kotlinx.serialization.json.JsonPrimitive(7))
        assertEquals(7, withMax.settings["max"]!!.jsonPrimitive.content.toInt())
        assertNull(ProfSurveyApi.setting(withMax, "max", null).settings["max"])
        val form = SurveyForm(listOf(FormPage(questions = listOf(fresh, fresh.copy(label = "ok")))))
        assertEquals(listOf(1 to 1), SurveyFormRules.untitled(form))
        assertEquals(2, SurveyFormRules.questions(form))
    }

    @Test
    fun exportBodySetsFormat() {
        val cfg = Json.parseToJsonElement("""{"layout":"wide","format":{"type":"csv","bom":true},"columns":[]}""") as JsonObject
        val body = Json.parseToJsonElement(ProfSurveyApi.exportBody(cfg, "xlsx")).jsonObject["config"]!!.jsonObject
        assertEquals("xlsx", body["format"]!!.jsonObject["type"]!!.jsonPrimitive.content)
        assertEquals("true", body["format"]!!.jsonObject["bom"]!!.jsonPrimitive.content)
        assertEquals("wide", body["layout"]!!.jsonPrimitive.content)
    }

    @Test
    fun resultsParse() {
        val r = ApiJson.decodeFromString(
            SurveyResults.serializer(),
            """{"survey_id":"s","anonymous":false,"access":"signin","state":"open","timezone":"x","filters":{},"min_anonymous":5,"counts":{"responses":3,"class":3,"public":0,"anonymous":0,"withheld":0,"targeted":30,"respondents":3,"rate":0.1},"questions":[{"key":"q","type":"single_choice","label":"Q","answered":3,"options":[{"value":"1","label":"A","count":2,"percent":66.7}]},{"key":"n","type":"number","label":"N","answered":2,"numbers":{"count":2,"mean":4.5,"median":4.5,"min":"4","max":"5"}}]}""",
        )
        assertEquals(0.1, r.counts.rate!!, 0.0)
        assertEquals(2, r.questions.first().options!!.single().count)
        assertEquals("5", r.questions[1].numbers!!.max)
    }
}
