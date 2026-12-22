package online.kourassa.app.api

import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import online.kourassa.app.realtime.Realtime

// The professor's class routes (`/app/classes/…`), as the web's workspace/*-api.ts.

@Serializable
data class SchoolClass(
    val id: String,
    val title: String = "",
    @SerialName("course_id") val courseId: String = "",
    @SerialName("semester_id") val semesterId: String = "",
    @SerialName("course_title") val courseTitle: String = "",
    @SerialName("semester_label") val semesterLabel: String = "",
    @SerialName("join_code") val joinCode: String = "",
    @SerialName("join_enabled") val joinEnabled: Boolean = true,
    @SerialName("join_auto_approve") val joinAutoApprove: Boolean = false,
    @SerialName("projector_show_names") val projectorShowNames: Boolean = true,
    @SerialName("default_session_minutes") val defaultSessionMinutes: Int = 120,
    @SerialName("default_late_after_minutes") val defaultLateAfterMinutes: Int = 10,
    @SerialName("qr_step_seconds") val qrStepSeconds: Int = 20,
    @SerialName("grade_release") val gradeRelease: String = "manual",
    @SerialName("allocated_cours_minutes") val allocatedCoursMinutes: Int? = null,
    @SerialName("allocated_td_minutes") val allocatedTdMinutes: Int? = null,
    @SerialName("allocated_tp_minutes") val allocatedTpMinutes: Int? = null,
    @SerialName("archived_at") val archivedAt: String? = null,
    @SerialName("purge_at") val purgeAt: String? = null,
    @SerialName("absence_limit") val absenceLimit: Int? = null,
    @SerialName("attendance_auto_open") val attendanceAutoOpen: Boolean = false,
) {
    val archived: Boolean get() = archivedAt != null
}

/** The body of PUT /app/classes/{id} (the web's settingsOf). */
@Serializable
data class ClassSettingsBody(
    val title: String,
    @SerialName("course_id") val courseId: String,
    @SerialName("semester_id") val semesterId: String,
    @SerialName("join_enabled") val joinEnabled: Boolean,
    @SerialName("join_auto_approve") val joinAutoApprove: Boolean,
    @SerialName("projector_show_names") val projectorShowNames: Boolean,
    @SerialName("default_session_minutes") val defaultSessionMinutes: Int,
    @SerialName("default_late_after_minutes") val defaultLateAfterMinutes: Int,
    @SerialName("qr_step_seconds") val qrStepSeconds: Int,
    @SerialName("grade_release") val gradeRelease: String,
    @SerialName("allocated_cours_minutes") val allocatedCoursMinutes: Int? = null,
    @SerialName("allocated_td_minutes") val allocatedTdMinutes: Int? = null,
    @SerialName("allocated_tp_minutes") val allocatedTpMinutes: Int? = null,
) {
    companion object {
        /** A new class with the server's defaults (web CLASS_DEFAULTS). */
        fun new(title: String, courseId: String, semesterId: String) = ClassSettingsBody(title, courseId, semesterId, true, false, true, 120, 10, 20, "manual")

        fun of(c: SchoolClass) = ClassSettingsBody(
            c.title, c.courseId, c.semesterId, c.joinEnabled, c.joinAutoApprove, c.projectorShowNames,
            c.defaultSessionMinutes, c.defaultLateAfterMinutes, c.qrStepSeconds, c.gradeRelease,
            c.allocatedCoursMinutes, c.allocatedTdMinutes, c.allocatedTpMinutes,
        )
    }
}

@Serializable
data class SummarySession(
    val id: String,
    val status: String = "planned",
    @SerialName("starts_at") val startsAt: String = "",
    @SerialName("ends_at") val endsAt: String = "",
    val room: String? = null,
)

@Serializable
data class ClassSummary(
    val id: String,
    val students: Int = 0,
    @SerialName("pending_requests") val pendingRequests: Int = 0,
    @SerialName("to_grade") val toGrade: Int = 0,
    @SerialName("today_session") val todaySession: SummarySession? = null,
    @SerialName("next_session") val nextSession: SummarySession? = null,
)

@Serializable
data class SummaryKpis(
    @SerialName("active_classes") val activeClasses: Int = 0,
    @SerialName("archived_classes") val archivedClasses: Int = 0,
    val students: Int = 0,
    @SerialName("to_grade") val toGrade: Int = 0,
    @SerialName("sessions_week") val sessionsWeek: Int = 0,
    @SerialName("sessions_remaining") val sessionsRemaining: Int = 0,
)

@Serializable
data class ClassesSummary(
    @SerialName("server_time") val serverTime: String = "",
    val kpis: SummaryKpis = SummaryKpis(),
    val classes: List<ClassSummary> = emptyList(),
    val truncated: Boolean = false,
)

@Serializable
data class ClassPage(val classes: List<SchoolClass> = emptyList(), val next: String = "")

@Serializable
private data class ClassAnswer(@SerialName("class") val klass: SchoolClass)

@Serializable
data class OverviewCounts(
    val unread: Int = 0,
    val students: Int = 0,
    @SerialName("pending_requests") val pendingRequests: Int = 0,
    @SerialName("to_grade") val toGrade: Int = 0,
    val materials: Int = 0,
    val quizzes: Int = 0,
    val assignments: Int = 0,
    val labs: Int = 0,
    val drafts: Int = 0,
)

@Serializable
data class NamedGroup(val id: String, val name: String = "", val kind: String = "")

@Serializable
data class OverviewNext(
    val id: String,
    val status: String = "planned",
    val number: Int = 0,
    @SerialName("starts_at") val startsAt: String = "",
    @SerialName("ends_at") val endsAt: String = "",
    val minutes: Int = 0,
    val room: String? = null,
    val group: NamedGroup? = null,
)

@Serializable
data class OverviewAttendanceSession(val id: String, val number: Int = 0, val at: String = "", val rate: Double? = null, val present: Int = 0, val late: Int = 0, val absent: Int = 0, val excused: Int = 0)

@Serializable
data class OverviewAttendance(val sessions: List<OverviewAttendanceSession> = emptyList(), @SerialName("late_last") val lateLast: Int = 0, @SerialName("under_rate") val underRate: Int = 0, val threshold: Int = 0)

@Serializable
data class RateKpi(val rate: Double? = null, val sessions: Int = 0)

@Serializable
data class LastQuiz(val id: String, val title: String = "", val mean: Double? = null, val submitted: Int = 0, val enrolled: Int = 0)

@Serializable
data class ToGradeKpi(val count: Int = 0)

@Serializable
data class OverviewKpis(val attendance: RateKpi = RateKpi(), @SerialName("to_grade") val toGrade: ToGradeKpi = ToGradeKpi(), @SerialName("last_quiz") val lastQuiz: LastQuiz? = null)

@Serializable
data class OverviewJoin(val code: String = "", val enabled: Boolean = false, @SerialName("auto_approve") val autoApprove: Boolean = false, val uses: Int = 0)

@Serializable
data class OverviewHours(
    val type: String,
    @SerialName("allocated_minutes") val allocatedMinutes: Int? = null,
    @SerialName("done_minutes") val doneMinutes: Int = 0,
    @SerialName("remaining_minutes") val remainingMinutes: Int? = null,
    @SerialName("over_minutes") val overMinutes: Int? = null,
    val sessions: Int = 0,
)

@Serializable
data class ClassOverview(
    @SerialName("server_time") val serverTime: String = "",
    @SerialName("read_only") val readOnly: String = "",
    val room: String? = null,
    val counts: OverviewCounts = OverviewCounts(),
    @SerialName("next_session") val nextSession: OverviewNext? = null,
    val kpis: OverviewKpis = OverviewKpis(),
    val attendance: OverviewAttendance = OverviewAttendance(),
    val join: OverviewJoin = OverviewJoin(),
    val hours: List<OverviewHours> = emptyList(),
)

@Serializable
data class GroupInfo(val id: String, val kind: String = "", val name: String = "", val members: Int = 0)

@Serializable
private data class Groups(val groups: List<GroupInfo> = emptyList())

@Serializable
data class Member(
    val id: String,
    @SerialName("account_id") val accountId: String = "",
    @SerialName("display_name") val displayName: String = "",
    val email: String = "",
    val status: String = "active",
    @SerialName("joined_at") val joinedAt: String = "",
    val groups: List<NamedGroup> = emptyList(),
    @SerialName("chat_muted_at") val chatMutedAt: String? = null,
)

@Serializable
data class MemberPage(val members: List<Member> = emptyList(), val next: String = "")

@Serializable
private data class MemberIds(@SerialName("member_ids") val memberIds: List<String>)

@Serializable
private data class Decided(val decided: Int = 0)

@Serializable
data class AttendanceSession(
    val id: String,
    @SerialName("group_id") val groupId: String? = null,
    @SerialName("group_name") val groupName: String = "",
    @SerialName("group_kind") val groupKind: String = "",
    val status: String = "planned",
    @SerialName("planned_for") val plannedFor: String? = null,
    @SerialName("opened_at") val openedAt: String? = null,
    @SerialName("ends_at") val endsAt: String = "",
    @SerialName("late_after_minutes") val lateAfterMinutes: Int = 0,
    @SerialName("closed_at") val closedAt: String? = null,
    val present: Int = 0,
    val late: Int = 0,
    val absent: Int = 0,
    val excused: Int = 0,
    val room: String? = null,
    @SerialName("auto_opened") val autoOpened: Boolean = false,
    @SerialName("to_verify") val toVerify: Boolean = false,
    @SerialName("cancel_reason") val cancelReason: String? = null,
)

@Serializable
private data class Sessions(val sessions: List<AttendanceSession> = emptyList())

@Serializable
data class SessionPage(val sessions: List<AttendanceSession> = emptyList(), val next: String = "")

@Serializable
private data class SessionAnswer(val session: AttendanceSession)

@Serializable
data class SessionInput(
    @SerialName("group_id") val groupId: String? = null,
    val minutes: Int? = null,
    @SerialName("late_after_minutes") val lateAfterMinutes: Int? = null,
    @SerialName("planned_for") val plannedFor: String? = null,
)

@Serializable
private data class Reason(val reason: String)

@Serializable
data class RosterRow(
    @SerialName("member_id") val memberId: String,
    val name: String = "",
    val status: String? = null,
    @SerialName("checked_in_at") val checkedInAt: String? = null,
    val source: String? = null,
)

@Serializable
data class RosterState(
    @SerialName("session_id") val sessionId: String = "",
    @SerialName("class_title") val classTitle: String = "",
    @SerialName("group_name") val groupName: String = "",
    val status: String = "open",
    @SerialName("opened_at") val openedAt: String? = null,
    @SerialName("ends_at") val endsAt: String = "",
    @SerialName("late_after_minutes") val lateAfterMinutes: Int = 0,
    @SerialName("read_only") val readOnly: String = "",
    val members: List<RosterRow> = emptyList(),
    val now: String = "",
)

@Serializable
data class ProjectorTick(val status: String = "present", val at: String = "", val name: String? = null, @SerialName("name_ar") val nameAr: String? = null)

@Serializable
data class ProjectorCode(val token: String = "", val code: String = "", @SerialName("valid_until") val validUntil: String = "", @SerialName("step_seconds") val stepSeconds: Int = 20)

@Serializable
data class ProjectorState(
    @SerialName("session_id") val sessionId: String = "",
    @SerialName("class_title") val classTitle: String = "",
    @SerialName("group_name") val groupName: String = "",
    val status: String = "open",
    @SerialName("ends_at") val endsAt: String = "",
    @SerialName("late_after_minutes") val lateAfterMinutes: Int = 0,
    @SerialName("opened_at") val openedAt: String? = null,
    @SerialName("show_names") val showNames: Boolean = true,
    val present: Int = 0,
    val late: Int = 0,
    val ticker: List<ProjectorTick> = emptyList(),
    val code: ProjectorCode? = null,
    val url: String? = null,
    val now: String = "",
)

@Serializable
private data class MarkBody(@SerialName("member_id") val memberId: String)

@Serializable
private data class CorrectBody(val status: String, val reason: String)

@Serializable
private data class RecordAnswer(val record: RosterRow)

@Serializable
data class ProfAnnouncement(
    val id: String,
    val group: ClassGroup? = null,
    val title: String = "",
    @SerialName("body_md") val bodyMd: String = "",
    val state: String = "published",
    @SerialName("publish_at") val publishAt: String = "",
    @SerialName("published_at") val publishedAt: String? = null,
    @SerialName("edited_at") val editedAt: String? = null,
)

@Serializable
data class ProfAnnouncementPage(val announcements: List<ProfAnnouncement> = emptyList(), val next: String = "")

@Serializable
data class AnnouncementInput(
    val title: String,
    @SerialName("body_md") val bodyMd: String,
    @SerialName("group_id") val groupId: String?,
    @SerialName("publish_at") val publishAt: String,
)

@Serializable
private data class AnnouncementAnswer(val announcement: ProfAnnouncement)

@Serializable
data class ParticipationTotal(@SerialName("member_id") val memberId: String, val plus: Int = 0, val minus: Int = 0)

@Serializable
private data class Totals(val totals: List<ParticipationTotal> = emptyList())

@Serializable
data class MarkInput(
    @SerialName("member_id") val memberId: String,
    val value: Int,
    val tag: String? = null,
    val note: String? = null,
    @SerialName("session_id") val sessionId: String? = null,
)

@Serializable
private data class Empty(val ok: Boolean = true)

@Serializable
data class RiskFlag(val rule: String, val reasons: List<String> = emptyList(), val numbers: Map<String, Double> = emptyMap())

@Serializable
data class RiskSnooze(val rule: String, val until: String = "", val note: String? = null)

@Serializable
data class MemberRisk(@SerialName("member_id") val memberId: String, val flags: List<RiskFlag> = emptyList(), val snoozed: List<RiskSnooze> = emptyList())

@Serializable
data class ClassRisk(val enabled: Boolean = false, val members: List<MemberRisk> = emptyList())

@Serializable
data class DmSummary(
    @SerialName("channel_id") val channelId: String,
    @SerialName("member_id") val memberId: String = "",
    val name: String = "",
    @SerialName("last_message_at") val lastMessageAt: String = "",
    val unread: Int = 0,
)

@Serializable
data class DmList(val dms: List<DmSummary> = emptyList(), val more: Boolean = false)

@Serializable
private data class OpenDmBody(@SerialName("member_id") val memberId: String)

@Serializable
private data class ProfChannelAnswer(val channel: ChatChannel)

@Serializable
data class SearchHit(
    val id: String,
    val name: String? = null,
    val title: String? = null,
    val email: String? = null,
    @SerialName("class_id") val classId: String? = null,
    @SerialName("class_title") val classTitle: String? = null,
    @SerialName("course_title") val courseTitle: String? = null,
    @SerialName("course_id") val courseId: String? = null,
    @SerialName("section_title") val sectionTitle: String? = null,
    @SerialName("class_archived") val classArchived: Boolean = false,
    val archived: Boolean = false,
    val kind: String? = null,
)

@Serializable
data class SearchResult(
    val students: List<SearchHit> = emptyList(),
    val assignments: List<SearchHit> = emptyList(),
    val quizzes: List<SearchHit> = emptyList(),
    val labs: List<SearchHit> = emptyList(),
    val materials: List<SearchHit> = emptyList(),
    val classes: List<SearchHit> = emptyList(),
)

@Serializable
private data class ProfYears(val years: List<AdminYear> = emptyList())

/** A socket request's answer: the data, or the refusal's code (`offline` when not connected). */
sealed interface SocketAnswer<out T> {
    data class Ok<T>(val value: T) : SocketAnswer<T>
    data class Refused(val code: String) : SocketAnswer<Nothing>
}

class ProfApi(private val http: Http, private val realtime: Realtime) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun base(id: String) = "app/classes/${enc(id)}"
    private fun sessions(id: String) = "${base(id)}/attendance/sessions"

    suspend fun search(orgId: String, q: String): ApiResult<SearchResult> {
        val url = http.url("app/orgs/${enc(orgId)}/search").newBuilder().addQueryParameter("q", q).build()
        return http.call("GET", url, null, SearchResult.serializer())
    }

    suspend fun summary(): ApiResult<ClassesSummary> = http.get("app/classes/summary", ClassesSummary.serializer())

    suspend fun classes(cursor: String = ""): ApiResult<ClassPage> {
        val url = http.url("app/classes").newBuilder().apply { if (cursor.isNotEmpty()) addQueryParameter("cursor", cursor) }.build()
        return http.call("GET", url, null, ClassPage.serializer())
    }

    /** Every class, page after page (a professor has a handful; capped at 10 pages). */
    suspend fun allClasses(): ApiResult<List<SchoolClass>> {
        val out = mutableListOf<SchoolClass>()
        var cursor = ""
        repeat(10) {
            when (val r = classes(cursor)) {
                is ApiResult.Ok -> {
                    out += r.value.classes
                    cursor = r.value.next
                    if (cursor.isEmpty()) return ApiResult.Ok(out)
                }
                is ApiResult.HttpError -> return r
                is ApiResult.NetworkError -> return r
            }
        }
        return ApiResult.Ok(out)
    }

    suspend fun klass(id: String): ApiResult<SchoolClass> = http.get(base(id), ClassAnswer.serializer()).map { it.klass }

    suspend fun overview(id: String): ApiResult<ClassOverview> = http.get("${base(id)}/overview", ClassOverview.serializer())

    suspend fun createClass(body: ClassSettingsBody): ApiResult<SchoolClass> =
        http.send("POST", "app/classes", body, ClassSettingsBody.serializer(), ClassAnswer.serializer()).map { it.klass }

    /** The active institution's years and their semesters, newest first. */
    suspend fun years(): ApiResult<List<AdminYear>> = http.get("app/years", ProfYears.serializer()).map { it.years }

    suspend fun updateClass(id: String, body: ClassSettingsBody): ApiResult<SchoolClass> =
        http.send("PUT", base(id), body, ClassSettingsBody.serializer(), ClassAnswer.serializer()).map { it.klass }

    suspend fun regenerateJoinCode(id: String): ApiResult<SchoolClass> =
        http.sendEmpty("POST", "${base(id)}/join-code", ClassAnswer.serializer()).map { it.klass }

    suspend fun setArchived(id: String, archive: Boolean): ApiResult<SchoolClass> =
        http.sendEmpty("POST", "${base(id)}/${if (archive) "archive" else "unarchive"}", ClassAnswer.serializer()).map { it.klass }

    suspend fun groups(id: String): ApiResult<List<GroupInfo>> = http.get("${base(id)}/groups", Groups.serializer()).map { it.groups }

    suspend fun members(id: String, pending: Boolean = false, cursor: String = ""): ApiResult<MemberPage> {
        val url = http.url("${base(id)}/members").newBuilder().apply {
            if (pending) addQueryParameter("status", "pending")
            if (cursor.isNotEmpty()) addQueryParameter("cursor", cursor)
        }.build()
        return http.call("GET", url, null, MemberPage.serializer())
    }

    /** All active members (capped at 20 pages). */
    suspend fun allMembers(id: String): ApiResult<List<Member>> {
        val out = mutableListOf<Member>()
        var cursor = ""
        repeat(20) {
            when (val r = members(id, cursor = cursor)) {
                is ApiResult.Ok -> {
                    out += r.value.members
                    cursor = r.value.next
                    if (cursor.isEmpty()) return ApiResult.Ok(out)
                }
                is ApiResult.HttpError -> return r
                is ApiResult.NetworkError -> return r
            }
        }
        return ApiResult.Ok(out)
    }

    suspend fun decideJoins(id: String, memberIds: List<String>, approve: Boolean): ApiResult<Int> =
        http.send("POST", "${base(id)}/members/${if (approve) "approve" else "reject"}", MemberIds(memberIds), MemberIds.serializer(), Decided.serializer()).map { it.decided }

    suspend fun removeMember(id: String, memberId: String): ApiResult<Unit> =
        http.sendEmpty("POST", "${base(id)}/members/${enc(memberId)}/remove", null)

    suspend fun currentSessions(id: String): ApiResult<List<AttendanceSession>> = http.get(sessions(id), Sessions.serializer()).map { it.sessions }

    suspend fun pastSessions(id: String, before: String = ""): ApiResult<SessionPage> {
        val url = http.url("${base(id)}/attendance/past").newBuilder().apply { if (before.isNotEmpty()) addQueryParameter("before", before) }.build()
        return http.call("GET", url, null, SessionPage.serializer())
    }

    suspend fun startSession(id: String, input: SessionInput): ApiResult<AttendanceSession> =
        http.send("POST", sessions(id), input, SessionInput.serializer(), SessionAnswer.serializer()).map { it.session }

    suspend fun openSession(id: String, sessionId: String): ApiResult<Unit> = http.sendEmpty("POST", "${sessions(id)}/${enc(sessionId)}/open", null)

    suspend fun closeSession(id: String, sessionId: String): ApiResult<Unit> = http.sendEmpty("POST", "${sessions(id)}/${enc(sessionId)}/close", null)

    suspend fun cancelSession(id: String, sessionId: String, reason: String): ApiResult<Unit> =
        http.send("POST", "${sessions(id)}/${enc(sessionId)}/cancel", Reason(reason), Reason.serializer(), null)

    suspend fun deleteSession(id: String, sessionId: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${sessions(id)}/${enc(sessionId)}", null)

    suspend fun markPresent(id: String, sessionId: String, memberId: String): ApiResult<RosterRow> =
        http.send("POST", "${sessions(id)}/${enc(sessionId)}/mark", MarkBody(memberId), MarkBody.serializer(), RecordAnswer.serializer()).map { it.record }

    suspend fun correctRecord(id: String, sessionId: String, memberId: String, status: String, reason: String): ApiResult<RosterRow> =
        http.send("PUT", "${sessions(id)}/${enc(sessionId)}/records/${enc(memberId)}", CorrectBody(status, reason), CorrectBody.serializer(), RecordAnswer.serializer()).map { it.record }

    suspend fun roster(sessionId: String): SocketAnswer<RosterState> = socket("attendance.roster", sessionId, RosterState.serializer())

    suspend fun projector(sessionId: String): SocketAnswer<ProjectorState> = socket("attendance.projector", sessionId, ProjectorState.serializer())

    suspend fun leave(type: String) {
        realtime.request(type, buildJsonObject { }, 5_000)
    }

    private suspend fun <T> socket(type: String, sessionId: String, ser: KSerializer<T>): SocketAnswer<T> {
        val ack = realtime.request(type, buildJsonObject { put("session_id", sessionId) }) ?: return SocketAnswer.Refused("offline")
        return parse(ack, ser)
    }

    suspend fun announcements(id: String, before: String = ""): ApiResult<ProfAnnouncementPage> {
        val url = http.url("${base(id)}/announcements").newBuilder().addQueryParameter("limit", "20")
            .apply { if (before.isNotEmpty()) addQueryParameter("before", before) }.build()
        return http.call("GET", url, null, ProfAnnouncementPage.serializer())
    }

    suspend fun saveAnnouncement(id: String, announcementId: String?, input: AnnouncementInput): ApiResult<ProfAnnouncement> =
        if (announcementId == null) {
            http.send("POST", "${base(id)}/announcements", input, AnnouncementInput.serializer(), AnnouncementAnswer.serializer()).map { it.announcement }
        } else {
            http.send("PUT", "${base(id)}/announcements/${enc(announcementId)}", input, AnnouncementInput.serializer(), AnnouncementAnswer.serializer()).map { it.announcement }
        }

    suspend fun deleteAnnouncement(id: String, announcementId: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${base(id)}/announcements/${enc(announcementId)}", null)

    suspend fun participationTotals(id: String): ApiResult<List<ParticipationTotal>> = http.get("${base(id)}/participation/totals", Totals.serializer()).map { it.totals }

    suspend fun addMark(id: String, input: MarkInput): ApiResult<Unit> = http.send("POST", "${base(id)}/participation", input, MarkInput.serializer(), null)

    suspend fun risk(id: String): ApiResult<ClassRisk> = http.get("${base(id)}/risk", ClassRisk.serializer())

    suspend fun dms(id: String): ApiResult<DmList> {
        val url = http.url("${base(id)}/chat/dms").newBuilder().addQueryParameter("limit", "50").build()
        return http.call("GET", url, null, DmList.serializer())
    }

    suspend fun openDm(id: String, memberId: String): ApiResult<ChatChannel> =
        http.send("POST", "${base(id)}/chat/dms", OpenDmBody(memberId), OpenDmBody.serializer(), ProfChannelAnswer.serializer()).map { it.channel }

    companion object {
        /** An ack's data parsed with [ser], or its refusal code. */
        fun <T> parse(ack: JsonObject, ser: KSerializer<T>): SocketAnswer<T> {
            val ok = (ack["ok"] as? JsonPrimitive)?.contentOrNull == "true"
            if (!ok) {
                val code = runCatching { (ack["error"]?.jsonObject?.get("code") as? JsonPrimitive)?.contentOrNull }.getOrNull()
                return SocketAnswer.Refused(code ?: "internal")
            }
            val data = ack["data"] as? JsonObject ?: return SocketAnswer.Refused("invalid_response")
            return runCatching { SocketAnswer.Ok(ApiJson.decodeFromJsonElement(ser, data)) }.getOrElse { SocketAnswer.Refused("invalid_response") }
        }

        val SESSION_ERRORS = mapOf(
            "invalid_group" to online.kourassa.app.R.string.attendance_error_group,
            "invalid_minutes" to online.kourassa.app.R.string.attendance_error_minutes,
            "ends_in_past" to online.kourassa.app.R.string.attendance_error_endsInPast,
            "invalid_late_after_minutes" to online.kourassa.app.R.string.class_error_lateAfter,
            "invalid_planned_for" to online.kourassa.app.R.string.attendance_error_plannedFor,
            "planned_in_past" to online.kourassa.app.R.string.attendance_error_plannedInPast,
            "session_open" to online.kourassa.app.R.string.attendance_error_alreadyOpen,
            "session_closed" to online.kourassa.app.R.string.attendance_error_closed,
            "session_cancelled" to online.kourassa.app.R.string.attendance_error_cancelled,
            "session_ended" to online.kourassa.app.R.string.attendance_error_ended,
            "invalid_reason" to online.kourassa.app.R.string.attendance_cancel_error_reason,
            "session_not_planned" to online.kourassa.app.R.string.attendance_error_notPlanned,
            "session_has_labs" to online.kourassa.app.R.string.attendance_error_hasLabs,
            "session_not_open" to online.kourassa.app.R.string.attendance_error_notOpen,
            "class_read_only" to online.kourassa.app.R.string.class_error_readOnly,
        )

        val ANNOUNCEMENT_ERRORS = mapOf(
            "invalid_title" to online.kourassa.app.R.string.announcements_error_title,
            "invalid_body" to online.kourassa.app.R.string.announcements_error_body,
            "invalid_group" to online.kourassa.app.R.string.announcements_error_group,
            "invalid_publish_at" to online.kourassa.app.R.string.announcements_error_date,
            "publish_at_past" to online.kourassa.app.R.string.announcements_error_past,
            "announcement_published" to online.kourassa.app.R.string.announcements_error_published,
            "not_found" to online.kourassa.app.R.string.announcements_error_notFound,
            "class_read_only" to online.kourassa.app.R.string.class_error_readOnly,
        )

        val CLASS_ERRORS = mapOf(
            "invalid_title" to online.kourassa.app.R.string.class_error_title,
            "invalid_course" to online.kourassa.app.R.string.class_error_course,
            "course_locked" to online.kourassa.app.R.string.class_error_courseLocked,
            "invalid_semester" to online.kourassa.app.R.string.class_error_semester,
            "invalid_session_minutes" to online.kourassa.app.R.string.class_error_sessionMinutes,
            "invalid_late_after_minutes" to online.kourassa.app.R.string.class_error_lateAfter,
            "invalid_qr_step_seconds" to online.kourassa.app.R.string.class_error_qrStep,
            "class_read_only" to online.kourassa.app.R.string.class_error_readOnly,
        )
    }
}
