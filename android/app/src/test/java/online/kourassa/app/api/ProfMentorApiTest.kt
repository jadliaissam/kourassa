package online.kourassa.app.api

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The professor's supervision and account routes send and parse as the server expects. */
class ProfMentorApiTest {
    @Test
    fun patchesSendOnlyWhatChanged() {
        assertEquals("""{"state":"completed"}""", ApiJson.encodeToString(ProjectPatch.serializer(), ProjectPatch(state = "completed")))
        assertEquals("""{"status":"done"}""", ApiJson.encodeToString(MilestonePatch.serializer(), MilestonePatch(status = "done")))
        assertEquals("""{"state":"held","minutes_md":"ok"}""", ApiJson.encodeToString(MeetingPatch.serializer(), MeetingPatch(state = "held", minutesMd = "ok")))
        assertEquals("""{"state":"defended"}""", ApiJson.encodeToString(PhdPatch.serializer(), PhdPatch(state = "defended")))
        val create = ApiJson.encodeToString(ProjectInput.serializer(), ProjectInput("PFE", "pfe", studentIds = listOf("a")))
        assertTrue(create.contains("\"student_ids\":[\"a\"]"))
        assertFalse(create.contains("starts_on"))
        assertTrue(ApiJson.encodeToString(MilestoneInput.serializer(), MilestoneInput("J1", dueAt = "2027-01-10T09:00")).contains("\"due_at\":\"2027-01-10T09:00\""))
    }

    @Test
    fun professorViewsParse() {
        val p = ApiJson.decodeFromString(
            Project.serializer(),
            """{"id":"p","org_id":"o","supervisor_id":"s","supervisor_name":"Pr","semester_id":null,"semester_label":null,"title":"PFE","kind":"pfe","state":"active","description_md":"","company_name":"ACME","external_supervisor":"","starts_on":"2027-02-01","ends_on":null,"read_only":false,"archived_at":null,"created_at":"x","updated_at":"y","students":[{"account_id":"a","display_name":"Sara","email":"s@x","status":"active","linked_at":"z"}]}""",
        )
        assertEquals("Sara", p.students.single().displayName)
        assertEquals("2027-02-01", p.startsOn)
        val g = ApiJson.decodeFromString(
            McpGrant.serializer(),
            """{"id":"g","provider":{"id":"x","name":"Anthropic","logo_url":null},"client":{"name":"Claude","kind":"cimd","verified":true},"org":{"id":"o","name":"ENSAM"},"scopes":["kourassa.read","kourassa.write"],"created_at":"2026-12-13T10:00:00Z","last_used_at":null}""",
        )
        assertEquals("Claude", g.client.name)
        assertTrue("kourassa.write" in g.scopes)
        assertEquals("https://kourassa.online/mcp", ProfMiscApi.mcpUrl("https://kourassa.online/"))
        assertTrue(Regex("^[0-9A-Za-z._-]{0,64}$").matches("0.18.0"))
    }
}
