package online.kourassa.app.survey

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import online.kourassa.app.api.ApiJson
import online.kourassa.app.api.SurveyForm
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The rules, defaults and body behave as the web's survey-form.ts and survey-answers.ts. */
class SurveyLogicTest {
    private val form = ApiJson.decodeFromString(
        SurveyForm.serializer(),
        """{"pages":[
          {"id":"p1","title":"","description":"","logic":null,"questions":[
            {"id":"a","key":"age","type":"number","label":"Age","required":true,"settings":{},"options":[],"rows":[],"logic":null,"default_value":null},
            {"id":"b","key":"likes","type":"multiple_choice","label":"L","required":false,"settings":{},"options":[{"id":"o1","value":"x","label":"X"}],"rows":[],"default_value":"x",
             "logic":{"action":"show","when":{"question":"age","op":"gte","value":18}}}
          ]},
          {"id":"p2","title":"","description":"","logic":{"action":"hide","when":{"question":"age","op":"is_empty"}},"questions":[
            {"id":"c","key":"grid","type":"likert","label":"G","required":false,"settings":{},"options":[{"id":null,"value":"1","label":"1"}],"rows":[{"id":null,"value":"r1","label":"R"}],"logic":null},
            {"id":"d","key":"ok","type":"yes_no","label":"Y","required":false,"settings":{},"options":[],"rows":[],"default_value":"yes","logic":null},
            {"id":"e","key":"note","type":"statement","label":"Hi","required":false,"settings":{},"options":[],"rows":[],"logic":null}
          ]}
        ]}""",
    )

    @Test
    fun rulesShowAndHide() {
        val none = emptyMap<String, JsonElement>()
        assertEquals(listOf("age"), SurveyLogic.visible(form, none).map { it.key })
        val minor = mapOf("age" to JsonPrimitive("15"))
        assertEquals(listOf("age", "grid", "ok", "note"), SurveyLogic.visible(form, minor).map { it.key })
        val adult = mapOf<String, JsonElement>("age" to JsonPrimitive("20"))
        assertTrue("likes" in SurveyLogic.visible(form, adult).map { it.key })
    }

    @Test
    fun defaultsAndMissing() {
        val d = SurveyLogic.defaults(form)
        assertEquals(JsonArray(listOf(JsonPrimitive("x"))), d["likes"])
        assertEquals(JsonPrimitive(true), d["ok"])
        assertEquals(listOf("age"), SurveyLogic.missing(form.pages[0].questions, d))
    }

    @Test
    fun payloadSendsShownAnswersWithNumbers() {
        val a = mapOf<String, JsonElement>(
            "age" to JsonPrimitive("20,5"),
            "likes" to JsonArray(listOf(JsonPrimitive("x"))),
            "grid" to JsonObject(mapOf("r1" to JsonPrimitive(""))),
            "ok" to JsonPrimitive(false),
        )
        val p = SurveyLogic.payload(form, a)
        assertEquals("20.5", p["age"].toString())
        assertFalse("grid" in p)
        assertEquals(JsonPrimitive(false), p["ok"])
        assertTrue("likes" in p)
    }

    @Test
    fun blank() {
        assertTrue(SurveyLogic.blank(JsonPrimitive(" ")))
        assertFalse(SurveyLogic.blank(JsonPrimitive(false)))
        assertFalse(SurveyLogic.blank(JsonObject(mapOf("values" to JsonArray(emptyList()), "other" to JsonPrimitive("")))))
        assertTrue(SurveyLogic.blank(JsonObject(mapOf("values" to JsonArray(emptyList())))))
    }
}
