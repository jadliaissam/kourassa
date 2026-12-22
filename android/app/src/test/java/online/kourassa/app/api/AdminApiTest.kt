package online.kourassa.app.api

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The admin console's routes parse as the server sends them; its helpers match the web. */
class AdminApiTest {
    @Test
    fun slugAndSize() {
        assertEquals("ecole-nationale-d-arts-et-metiers", AdminApi.slugify("École Nationale d'Arts et Métiers"))
        assertEquals("a-b", AdminApi.slugify("--A  b--"))
        assertEquals("512 o", AdminApi.size(512))
        assertEquals("1.5 Ko", AdminApi.size(1536))
        assertEquals("2.0 Go", AdminApi.size(2L * 1024 * 1024 * 1024))
    }

    @Test
    fun homeParses() {
        val h = ApiJson.decodeFromString(
            AdminHome.serializer(),
            """{"generated_at":"x","system":{"revision":"abc123","ws_connections":4,"backup":null,"storage":{"measured_at":"y","db_bytes":1048576,"files":10,"file_bytes":2048,"top_orgs":[{"org_id":"o","org_name":"ENSAM","files":10,"bytes":2048}],"top_professors":[]}},"onboarding":{"pending":1,"expired":0,"invites":[{"id":"i","org_id":"o","org_name":"ENSAM","email":"p@x","status":"pending","expires_at":"2026-12-30T00:00:00Z","created_at":"z","org_timezone":"Africa/Casablanca"}]},"activity":{"orgs":1,"professors":3,"professors_seen_this_week":2,"invites_accepted_this_week":0,"classes":5,"students":120,"sessions_this_week":9,"professors_without_class":1,"quizzes_open":2,"attempts_this_week":40,"grade_publications_this_week":1},"audit":[{"id":"a","at":"2026-12-21T10:00:00Z","action":"org.create","org_id":null,"org_name":null,"org_timezone":null,"actor_id":null,"actor_email":"admin@x","actor_name":null,"impersonator_id":null,"target_type":"org","target_id":null,"meta":{}}]}""",
        )
        assertEquals(120, h.activity.students)
        assertEquals("ENSAM", h.system.storage.topOrgs.single().orgName)
        assertEquals("org.create", h.audit.single().action)
    }

    @Test
    fun mergeAndSettings() {
        val p = ApiJson.decodeFromString(
            MergePreview.serializer(),
            """{"keep":{"id":"k","display_name":"Sara","email":"s@x","status":"active","institutional_id":"A1","institutional_email":null,"created_at":"x","last_seen_at":null},"absorb":{"id":"a","display_name":"Sara B","email":"s2@x","status":"active","institutional_id":null,"institutional_email":null,"created_at":"x","last_seen_at":null},"classes":[],"counts":{"memberships":2,"attendance":10},"dropped_requests":[],"conflicts":[]}""",
        )
        assertEquals(10, p.counts["attendance"])
        assertTrue(p.conflicts.isEmpty())
        val body = ApiJson.encodeToString(McpSettings.serializer(), McpSettings(enabled = false, callsPerDay = 500))
        assertTrue(body.contains("\"enabled\":false"))
        assertTrue(body.contains("\"calls_per_day\":500"))
        assertFalse(body.contains("global_capacity_per_day"))
        val imp = ApiJson.encodeToString(ImpersonationInput.serializer(), ImpersonationInput("p", "o", "support"))
        assertEquals("""{"account_id":"p","org_id":"o","reason":"support"}""", imp)
    }
}
