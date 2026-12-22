package online.kourassa.app.api

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** Courses, the outline, materials and AI drafts parse as the server sends them. */
class ContentApiTest {
    @Test
    fun courseAndOutline() {
        val c = ApiJson.decodeFromString(
            CoursePage.serializer(),
            """{"courses":[{"id":"c","title":"DP","description":"","language":"fr","created_at":"t","updated_at":"t","access":"read","owner":{"id":"o","display_name":"Pr X"}}],"next":""}""",
        ).courses.single()
        assertFalse(c.canEdit)
        val s = ApiJson.decodeFromString(Section.serializer(), """{"id":"s","parent_id":null,"title":"Intro","position":0,"updated_at":"t","items":2,"chapters":[{"id":"k","parent_id":"s","title":"Ch","position":0,"updated_at":"t","items":1}]}""")
        assertEquals("k", s.chapters.single().id)
        assertEquals("""{"kind":"file","title":"Slides","file_id":"f"}""", ApiJson.encodeToString(ItemCreate.serializer(), ItemCreate("file", "Slides", fileId = "f")))
    }

    @Test
    fun materialsAndDrafts() {
        val m = ApiJson.decodeFromString(Materials.serializer(), """{"course_id":"c","sections":[{"id":"s","title":"Intro","items":2,"release":{"mode":"scheduled","opens_at":"2026-12-22T08:00:00Z","released_at":null},"visible":false}]}""")
        assertEquals("scheduled", m.sections.single().release.mode)
        val d = ApiJson.decodeFromString(AiDraft.serializer(), """{"id":"d","request_id":null,"kind":"single","prompt_md":"Q?","choices":[{"id":"a","text":"A","correct":true}],"value":null,"number":null,"tolerance":0,"accepted":[],"blanks":[],"partial_credit":false,"max_words":0,"language":"fr","guidance":"","points":1,"tags":["IA"],"source_quote":null,"created_at":"t","expires_at":"t","status":"ready","checks":[],"source_item_id":null,"regenerating":false}""")
        assertTrue(d.choices.single().correct)
    }
}
