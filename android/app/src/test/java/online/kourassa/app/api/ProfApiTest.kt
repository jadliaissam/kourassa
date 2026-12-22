package online.kourassa.app.api

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import online.kourassa.app.ui.prof.RosterLogic
import online.kourassa.app.ui.prof.hm
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The professor's class routes parse as the server sends them; roster rules hold. */
class ProfApiTest {
    private fun obj(s: String) = Json.parseToJsonElement(s) as JsonObject

    @Test
    fun summaryAndClass() {
        val s = ApiJson.decodeFromString(
            ClassesSummary.serializer(),
            """{"server_time":"2026-12-21T10:00:00Z","week":{"starts_at":"x","ends_at":"y"},"kpis":{"active_classes":3,"archived_classes":1,"students":90,"to_grade":4,"sessions_week":6,"sessions_remaining":2},"semesters":[],"classes":[{"id":"c","students":30,"pending_requests":2,"to_grade":1,"today_session":{"id":"s","status":"open","starts_at":"2026-12-21T08:00:00Z","ends_at":"2026-12-21T10:00:00Z","room":null},"next_session":null}],"truncated":false}""",
        )
        assertEquals(3, s.kpis.activeClasses)
        assertEquals("open", s.classes.single().todaySession?.status)
        val c = ApiJson.decodeFromString(
            ClassPage.serializer(),
            """{"classes":[{"id":"c","title":"IAGI 2","course_id":"k","semester_id":"m","course_title":"DP","semester_label":"S1","join_code":"ABC123","archived_at":"2026-01-01T00:00:00Z","purge_at":null,"created_at":"x","updated_at":"y","email":{},"absence_limit":null,"join_enabled":true,"join_auto_approve":false,"projector_show_names":true,"default_session_minutes":90,"default_late_after_minutes":10,"qr_step_seconds":20,"grade_release":"manual"}],"next":""}""",
        ).classes.single()
        assertTrue(c.archived)
        val body = ApiJson.encodeToString(ClassSettingsBody.serializer(), ClassSettingsBody.of(c))
        assertTrue(body.contains("\"default_session_minutes\":90"))
        assertFalse(body.contains("allocated_cours_minutes"))
    }

    @Test
    fun socketAnswers() {
        val ok = ProfApi.parse(
            obj("""{"type":"ack","id":"1","ok":true,"data":{"session_id":"s","class_id":"c","class_title":"T","group_name":"","status":"open","opened_at":null,"ends_at":"e","late_after_minutes":10,"members":[{"member_id":"m","name":"Ali","status":null,"checked_in_at":null,"source":null}],"now":"n"}}"""),
            RosterState.serializer(),
        )
        assertEquals("Ali", (ok as SocketAnswer.Ok).value.members.single().name)
        val no = ProfApi.parse(obj("""{"type":"ack","id":"1","ok":false,"error":{"code":"not_found","message":"x"}}"""), RosterState.serializer())
        assertEquals("not_found", (no as SocketAnswer.Refused).code)
        val p = ProfApi.parse(
            obj("""{"ok":true,"data":{"session_id":"s","status":"open","ends_at":"e","show_names":false,"present":2,"late":1,"ticker":[{"status":"late","at":"t"}],"code":{"token":"tk","code":"4821","valid_until":"v","step_seconds":20},"url":"https://k/c?t=tk","now":"n"}}"""),
            ProjectorState.serializer(),
        )
        assertEquals("4821", (p as SocketAnswer.Ok).value.code?.code)
    }

    @Test
    fun rosterRules() {
        val st = RosterState(members = listOf(RosterRow("a", "Éric"), RosterRow("b", "Sara", "present"), RosterRow("c", "Omar", "late")))
        assertEquals(1, RosterLogic.counts(st.members)["missing"])
        val patched = RosterLogic.patch(st, RosterRow("a", "", "present", "t", "manual"))
        assertEquals("Éric", patched.members.first().name)
        assertEquals(2, RosterLogic.counts(patched.members)["present"])
        assertTrue(RosterLogic.matches(RosterRow("a", "Éric"), "eric"))
        assertFalse(RosterLogic.matches(RosterRow("a", "Éric"), "sara"))
    }

    @Test
    fun inputsAndHours() {
        assertEquals("""{"title":"T","body_md":"B","publish_at":""}""", ApiJson.encodeToString(AnnouncementInput.serializer(), AnnouncementInput("T", "B", null, "")))
        assertEquals("""{"minutes":90}""", ApiJson.encodeToString(SessionInput.serializer(), SessionInput(minutes = 90)))
        assertEquals("2 h", hm(120))
        assertEquals("1 h 05", hm(65))
        val r = ApiJson.decodeFromString(ClassRisk.serializer(), """{"enabled":true,"rules":{},"server_time":"x","members":[{"member_id":"m","flags":[{"rule":"absences","reasons":["absences_count"],"numbers":{"absent":4,"count":3},"records":[]}],"snoozed":[]}]}""")
        assertEquals(4.0, r.members.single().flags.single().numbers["absent"]!!, 0.0)
    }

    @Test
    fun search() {
        val r = ApiJson.decodeFromString(
            SearchResult.serializer(),
            """{"q":"ben","students":[{"id":"s","name":"Ben","alt_name":null,"email":"b@x","institutional_id":null,"class_id":"c","class_title":"IAGI","class_archived":true}],"assignments":[],"quizzes":[],"labs":[{"id":"l","title":"TP1","kind":"live","state":"open","class_id":"c","class_title":"IAGI","class_archived":false}],"materials":[{"id":"m","title":"Cours","kind":"file","course_id":"k","course_title":"DP","section_id":"x","section_title":"Ch1"}],"classes":[{"id":"c","title":"IAGI","archived":false,"course_title":null}]}""",
        )
        assertTrue(r.students.single().classArchived)
        assertEquals("Ch1", r.materials.single().sectionTitle)
        assertEquals(4, online.kourassa.app.ui.prof.SearchRules.count(r))
        assertFalse(online.kourassa.app.ui.prof.SearchRules.ready(" ab "))
        assertTrue(online.kourassa.app.ui.prof.SearchRules.ready("abc"))
    }
}
