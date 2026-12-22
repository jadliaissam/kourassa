package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// A class's data views for its professor (web workspace/attendance-api.ts grid
// and stats, member-details-api.ts, student-profile-api.ts, materials-api.ts
// supports, gradebook-api.ts columns and bulk actions, quiz-progress-api.ts).

// --- Attendance grid and stats (web AttendanceGrid.tsx, AttendanceStats.tsx) ---

@Serializable
data class GridSession(
    val id: String,
    @SerialName("group_id") val groupId: String? = null,
    @SerialName("group_name") val groupName: String = "",
    @SerialName("group_kind") val groupKind: String = "",
    val status: String = "closed",
    @SerialName("opened_at") val openedAt: String = "",
    @SerialName("auto_opened") val autoOpened: Boolean = false,
    @SerialName("to_verify") val toVerify: Boolean = false,
)

/** cells: one character per session: P present, L late, A absent, E excused, - expected (no record yet), . not in that session. */
@Serializable
data class GridRow(@SerialName("member_id") val memberId: String, val name: String = "", val cells: String = "")

@Serializable
data class GridTruncated(val sessions: Boolean = false, val students: Boolean = false)

@Serializable
data class AttendanceGrid(
    val sessions: List<GridSession> = emptyList(),
    val students: List<GridRow> = emptyList(),
    val truncated: GridTruncated = GridTruncated(),
)

@Serializable
data class StudentStats(
    @SerialName("member_id") val memberId: String,
    val name: String = "",
    val present: Int = 0,
    val late: Int = 0,
    val absent: Int = 0,
    val excused: Int = 0,
    /** (present + late) / (present + late + absent), 0 to 1; null without any. */
    val rate: Double? = null,
)

@Serializable
data class GroupRate(@SerialName("group_id") val groupId: String, val kind: String = "", val name: String = "", val rate: Double? = null)

@Serializable
data class RateOnly(val rate: Double? = null)

@Serializable
data class TrendPoint(
    @SerialName("session_id") val sessionId: String,
    @SerialName("opened_at") val openedAt: String = "",
    @SerialName("group_name") val groupName: String = "",
    val absent: Int = 0,
    val counted: Int = 0,
)

@Serializable
data class AttendanceStats(
    val students: List<StudentStats> = emptyList(),
    val groups: List<GroupRate> = emptyList(),
    @SerialName("class") val klass: RateOnly = RateOnly(),
    val trend: List<TrendPoint> = emptyList(),
)

// --- A student of the class (web StudentDetailsPage.tsx) ---

@Serializable
data class DetailsGroup(val id: String, val kind: String = "", val name: String = "")

@Serializable
data class DetailsMember(
    @SerialName("member_id") val memberId: String,
    val name: String = "",
    @SerialName("alt_name") val altName: String? = null,
    val email: String = "",
    val status: String = "active",
    @SerialName("joined_at") val joinedAt: String = "",
    @SerialName("institutional_id") val institutionalId: String? = null,
    @SerialName("institutional_id_confirmed") val institutionalIdConfirmed: Boolean = false,
    @SerialName("institutional_email") val institutionalEmail: String? = null,
    @SerialName("roster_matched") val rosterMatched: Boolean = false,
    val groups: List<DetailsGroup> = emptyList(),
    @SerialName("chat_muted_at") val chatMutedAt: String? = null,
    @SerialName("chat_muted_until") val chatMutedUntil: String? = null,
)

@Serializable
data class DetailsGroupRate(
    @SerialName("group_id") val groupId: String,
    @SerialName("group_name") val groupName: String = "",
    @SerialName("group_kind") val groupKind: String = "",
    val rate: Double? = null,
)

@Serializable
data class DetailsRecord(
    @SerialName("session_id") val sessionId: String,
    @SerialName("opened_at") val openedAt: String = "",
    @SerialName("session_status") val sessionStatus: String = "closed",
    @SerialName("group_name") val groupName: String = "",
    @SerialName("group_kind") val groupKind: String = "",
    val status: String = "present",
    val source: String = "",
    @SerialName("checked_in_at") val checkedInAt: String? = null,
    @SerialName("correction_reason") val correctionReason: String? = null,
)

@Serializable
data class DetailsAttendance(
    /** 0 to 1. */
    val rate: Double? = null,
    val groups: List<DetailsGroupRate> = emptyList(),
    val records: List<DetailsRecord> = emptyList(),
)

@Serializable
data class DetailsParticipation(val plus: Int = 0, val minus: Int = 0, val net: Int = 0)

@Serializable
data class PrivateNote(val body: String = "", @SerialName("updated_at") val updatedAt: String = "")

@Serializable
data class MemberDetails(
    val member: DetailsMember,
    val attendance: DetailsAttendance = DetailsAttendance(),
    val participation: DetailsParticipation = DetailsParticipation(),
    val note: PrivateNote? = null,
)

@Serializable
private data class NoteBody(val body: String)

@Serializable
private data class NoteAnswer(val note: PrivateNote? = null)

@Serializable
data class MemberGradeCell(
    val status: String = "pending",
    val value: Double? = null,
    val points: Double? = null,
    val overridden: Boolean = false,
    val raw: Double? = null,
    val reason: String? = null,
    val counts: Double? = null,
    val dropped: Boolean = false,
)

@Serializable
data class MemberGradeRules(val scale: Double = 20.0, @SerialName("pass_mark") val passMark: Double = 10.0)

@Serializable
data class CategoryAverage(val id: String, val name: String = "", val weight: Double = 0.0, val average: Double? = null)

@Serializable
data class MemberGradeColumn(
    val id: String,
    val kind: String = "manual",
    val title: String = "",
    @SerialName("category_id") val categoryId: String? = null,
    @SerialName("replaces_id") val replacesId: String? = null,
    @SerialName("max_points") val maxPoints: Double = 20.0,
    @SerialName("published_at") val publishedAt: String? = null,
    val cell: MemberGradeCell = MemberGradeCell(),
)

@Serializable
data class AttemptDevice(val at: String = "", val device: Int = 0)

@Serializable
data class MemberAttempt(
    val id: String,
    @SerialName("attempt_no") val attemptNo: Int = 1,
    val state: String = "submitted",
    @SerialName("started_at") val startedAt: String = "",
    @SerialName("submitted_at") val submittedAt: String? = null,
    val score: Double? = null,
    val total: Double = 0.0,
    val devices: List<AttemptDevice> = emptyList(),
    @SerialName("device_switch") val deviceSwitch: Boolean = false,
)

@Serializable
data class MemberQuizAttempts(@SerialName("quiz_id") val quizId: String, val title: String = "", val attempts: List<MemberAttempt> = emptyList())

@Serializable
data class MemberGrades(
    val listed: Boolean = true,
    val rules: MemberGradeRules = MemberGradeRules(),
    val categories: List<CategoryAverage> = emptyList(),
    val columns: List<MemberGradeColumn> = emptyList(),
    val final: Double? = null,
    @SerialName("final_rounded") val finalRounded: Double? = null,
    val passed: Boolean? = null,
    val quizzes: List<MemberQuizAttempts> = emptyList(),
)

@Serializable
data class MemberItem(
    val id: String,
    @SerialName("section_id") val sectionId: String = "",
    @SerialName("section_title") val sectionTitle: String = "",
    val kind: String = "page",
    val title: String = "",
    @SerialName("done_at") val doneAt: String? = null,
)

@Serializable
data class MemberProgress(val released: Int = 0, val done: Int = 0, val items: List<MemberItem> = emptyList())

@Serializable
data class ProfileMember(
    val id: String,
    @SerialName("display_name") val displayName: String = "",
    @SerialName("alt_name") val altName: String? = null,
    val email: String = "",
    @SerialName("joined_at") val joinedAt: String = "",
    val groups: List<DetailsGroup> = emptyList(),
    val matched: Boolean? = null,
    val muted: Boolean = false,
    @SerialName("account_active") val accountActive: Boolean = true,
)

@Serializable
data class ConsecutiveAbsences(val count: Int = 0, val since: String? = null)

@Serializable
data class ProfileAlert(
    @SerialName("risk_enabled") val riskEnabled: Boolean = false,
    val flags: List<RiskFlag> = emptyList(),
    val snoozed: List<RiskSnooze> = emptyList(),
    @SerialName("consecutive_absences") val consecutiveAbsences: ConsecutiveAbsences = ConsecutiveAbsences(),
    /** In %, 0: none. */
    @SerialName("rate_threshold") val rateThreshold: Double = 0.0,
    val rate: Double? = null,
    val average: Double? = null,
    @SerialName("pass_mark") val passMark: Double = 10.0,
)

@Serializable
data class ProfileGroupRate(@SerialName("group_id") val groupId: String, val kind: String = "", val name: String = "", val rate: Double? = null)

@Serializable
data class ProfileAttendance(
    /** In % to one decimal. */
    val rate: Double? = null,
    val attended: Int = 0,
    val counted: Int = 0,
    val sessions: Int = 0,
    val present: Int = 0,
    val late: Int = 0,
    val absent: Int = 0,
    val excused: Int = 0,
    val groups: List<ProfileGroupRate> = emptyList(),
)

@Serializable
data class ProfileGradeColumn(
    val id: String,
    val kind: String = "manual",
    val title: String = "",
    @SerialName("category_id") val categoryId: String? = null,
    val state: String = "",
    @SerialName("published_at") val publishedAt: String? = null,
    val cell: MemberGradeCell? = null,
)

@Serializable
data class ProfileGrades(
    val final: Double? = null,
    @SerialName("final_rounded") val finalRounded: Double? = null,
    val passed: Boolean? = null,
    val categories: List<CategoryAverage> = emptyList(),
    val columns: List<ProfileGradeColumn> = emptyList(),
)

@Serializable
data class ProfileCount(val done: Int = 0, val total: Int = 0)

@Serializable
data class ProfileProgress(
    val materials: ProfileCount = ProfileCount(),
    val assignments: ProfileCount = ProfileCount(),
    val labs: ProfileCount = ProfileCount(),
    val quizzes: ProfileCount = ProfileCount(),
    val percent: Double? = null,
)

@Serializable
data class ProfileActivity(val kind: String = "", val title: String = "", val at: String = "", val detail: String = "", @SerialName("ref_id") val refId: String = "")

@Serializable
data class ProfileDiscussion(
    val semester: String = "",
    val messages: Int = 0,
    val reports: Int = 0,
    @SerialName("last_message_at") val lastMessageAt: String? = null,
    val muted: Boolean = false,
)

@Serializable
data class ProfileReminder(
    @SerialName("last_sent_at") val lastSentAt: String? = null,
    @SerialName("next_at") val nextAt: String? = null,
    @SerialName("can_send") val canSend: Boolean = false,
)

@Serializable
data class StudentProfile(
    val member: ProfileMember,
    val alert: ProfileAlert = ProfileAlert(),
    val attendance: ProfileAttendance = ProfileAttendance(),
    val grades: ProfileGrades = ProfileGrades(),
    val progress: ProfileProgress = ProfileProgress(),
    val activity: List<ProfileActivity> = emptyList(),
    @SerialName("last_activity_at") val lastActivityAt: String? = null,
    val discussion: ProfileDiscussion = ProfileDiscussion(),
    val reminder: ProfileReminder = ProfileReminder(),
    @SerialName("server_time") val serverTime: String = "",
)

@Serializable
data class ReminderSent(@SerialName("sent_at") val sentAt: String = "", @SerialName("next_at") val nextAt: String = "")

@Serializable
data class ParticipationMark(
    val id: String,
    @SerialName("member_id") val memberId: String = "",
    @SerialName("session_id") val sessionId: String? = null,
    val value: Int = 1,
    val tag: String? = null,
    val note: String? = null,
    @SerialName("created_at") val createdAt: String = "",
)

@Serializable
private data class Marks(val marks: List<ParticipationMark> = emptyList(), val next: String = "")

@Serializable
data class EngagementSwitches(val enabled: Boolean = false, val leaderboard: Boolean = false)

@Serializable
private data class EngagementAnswer(val engagement: EngagementSwitches = EngagementSwitches())

@Serializable
data class MemberPoints(
    @SerialName("member_id") val memberId: String,
    val total: Int = 0,
    val breakdown: List<PointsLine> = emptyList(),
    val badges: List<EarnedBadge>? = null,
    @SerialName("leaderboard_optin") val leaderboardOptin: Boolean? = null,
)

@Serializable
private data class ClassPoints(val enabled: Boolean = false, val members: List<MemberPoints> = emptyList())

@Serializable
private data class BulkMute(@SerialName("member_ids") val memberIds: List<String>, val muted: Boolean)

@Serializable
private data class BulkIds(@SerialName("member_ids") val memberIds: List<String>)

@Serializable
private data class SnoozeBody(val note: String? = null)

// --- Supports: release of sections and chapters (web ClassMaterials.tsx, SupportsRelease.tsx) ---

@Serializable
data class SupportsRelease(
    val mode: String = "hidden",
    @SerialName("opens_at") val opensAt: String? = null,
    @SerialName("released_at") val releasedAt: String? = null,
    @SerialName("prerequisite_item_id") val prerequisiteItemId: String? = null,
    @SerialName("prerequisite_title") val prerequisiteTitle: String? = null,
)

@Serializable
data class SupportsItem(
    val id: String,
    val kind: String = "page",
    val title: String = "",
    val position: Int = 0,
    val done: Int = 0,
    @SerialName("done_pct") val donePct: Double? = null,
    @SerialName("last_done_at") val lastDoneAt: String? = null,
)

@Serializable
data class SupportsNode(
    val id: String,
    val title: String = "",
    val position: Int = 0,
    val release: SupportsRelease = SupportsRelease(),
    /** visible (a passed date included), scheduled, after_item or hidden. */
    val state: String = "hidden",
    val visible: Boolean = false,
    @SerialName("held_by_section") val heldBySection: Boolean = false,
    val items: List<SupportsItem> = emptyList(),
    @SerialName("done_pct") val donePct: Double? = null,
    @SerialName("completed_students") val completedStudents: Int? = null,
    @SerialName("subtree_completed_students") val subtreeCompletedStudents: Int? = null,
    val chapters: List<SupportsNode> = emptyList(),
)

@Serializable
data class SupportsProgress(
    val percent: Double? = null,
    val done: Int = 0,
    val possible: Int = 0,
    @SerialName("visible_items") val visibleItems: Int = 0,
    @SerialName("last_activity_at") val lastActivityAt: String? = null,
)

@Serializable
data class NotFinishedCount(val count: Int = 0)

@Serializable
data class SupportsOverview(
    @SerialName("course_id") val courseId: String = "",
    val students: Int = 0,
    @SerialName("notify_on_release") val notifyOnRelease: Boolean = true,
    val progress: SupportsProgress = SupportsProgress(),
    @SerialName("not_finished") val notFinished: NotFinishedCount = NotFinishedCount(),
    val sections: List<SupportsNode> = emptyList(),
)

@Serializable
data class NotFinishedStudent(
    val id: String,
    @SerialName("account_id") val accountId: String = "",
    @SerialName("display_name") val displayName: String = "",
    val email: String = "",
)

@Serializable
data class NotFinishedPage(val count: Int = 0, val students: List<NotFinishedStudent> = emptyList(), val next: String = "")

@Serializable
private data class SupportsReleaseBody(
    val mode: String,
    @SerialName("opens_at") val opensAt: String? = null,
    @SerialName("prerequisite_item_id") val prerequisiteItemId: String? = null,
)

@Serializable
private data class BulkReleaseBody(val mode: String, @SerialName("section_id") val sectionId: String? = null)

@Serializable
data class BulkReleased(val changed: Int = 0, val sections: List<String> = emptyList())

@Serializable
private data class NotifyBody(@SerialName("notify_on_release") val notifyOnRelease: Boolean)

// --- Gradebook columns and bulk actions (web Gradebook.tsx) ---

@Serializable
data class ColumnForm(
    val title: String,
    @SerialName("category_id") val categoryId: String?,
    @SerialName("max_points") val maxPoints: Double,
    @SerialName("closes_at") val closesAt: String?,
    /** At creation only: the column this one is the rattrapage of. */
    @SerialName("replaces_id") val replacesId: String? = null,
)

@Serializable
private data class ExcludedBody(val excluded: Boolean)

@Serializable
private data class ColumnIds(@SerialName("assessment_ids") val ids: List<String>, @SerialName("confirm_ungraded") val confirmUngraded: Boolean? = null)

/** The counts a bulk action answers beside the gradebook (read again by the caller). */
@Serializable
data class BookActed(val published: Int = 0, val notified: Int = 0, val changed: Int = 0)

// --- A quiz's live progress (web QuizProgress.tsx) ---

@Serializable
data class QuizProgressRow(
    @SerialName("member_id") val memberId: String,
    val name: String = "",
    @SerialName("extension_minutes") val extensionMinutes: Int = 0,
    @SerialName("attempts_used") val attemptsUsed: Int = 0,
    @SerialName("attempt_id") val attemptId: String? = null,
    @SerialName("attempt_no") val attemptNo: Int? = null,
    val state: String = "not_started",
    @SerialName("started_at") val startedAt: String? = null,
    @SerialName("deadline_at") val deadlineAt: String? = null,
    @SerialName("submitted_at") val submittedAt: String? = null,
    val answered: Int? = null,
    val questions: Int? = null,
)

@Serializable
data class QuizProgressList(val students: List<QuizProgressRow> = emptyList(), @SerialName("server_time") val serverTime: String = "")

class ClassDataApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun base(id: String) = "app/classes/${enc(id)}"
    private fun member(id: String, memberId: String) = "${base(id)}/members/${enc(memberId)}"

    private suspend fun <T> withGroup(path: String, groupId: String, ser: kotlinx.serialization.KSerializer<T>): ApiResult<T> {
        val url = http.url(path).newBuilder().apply { if (groupId.isNotEmpty()) addQueryParameter("group_id", groupId) }.build()
        return http.call("GET", url, null, ser)
    }

    suspend fun grid(classId: String, groupId: String): ApiResult<AttendanceGrid> = withGroup("${base(classId)}/attendance/grid", groupId, AttendanceGrid.serializer())

    suspend fun stats(classId: String, groupId: String): ApiResult<AttendanceStats> = withGroup("${base(classId)}/attendance/stats", groupId, AttendanceStats.serializer())

    /** The grid as a file (csv or xlsx), labels in [lang]; opened with the FileOpener. */
    fun attendanceExportPath(classId: String, format: String, groupId: String, lang: String): String =
        "/${base(classId)}/attendance/export?format=$format&lang=$lang" + if (groupId.isNotEmpty()) "&group_id=${enc(groupId)}" else ""

    suspend fun details(classId: String, memberId: String): ApiResult<MemberDetails> = http.get(member(classId, memberId), MemberDetails.serializer())

    suspend fun grades(classId: String, memberId: String): ApiResult<MemberGrades> = http.get("${member(classId, memberId)}/grades", MemberGrades.serializer())

    suspend fun progress(classId: String, memberId: String): ApiResult<MemberProgress> = http.get("${member(classId, memberId)}/progress", MemberProgress.serializer())

    suspend fun profile(classId: String, memberId: String): ApiResult<StudentProfile> =
        http.get("${base(classId)}/students/${enc(memberId)}/profile", StudentProfile.serializer())

    suspend fun remind(classId: String, memberId: String): ApiResult<ReminderSent> =
        http.sendEmpty("POST", "${base(classId)}/students/${enc(memberId)}/reminder", ReminderSent.serializer())

    /** Saves the private note (empty deletes it). */
    suspend fun saveNote(classId: String, memberId: String, body: String): ApiResult<PrivateNote?> =
        http.send("PUT", "${member(classId, memberId)}/note", NoteBody(body), NoteBody.serializer(), NoteAnswer.serializer()).map { it.note }

    suspend fun marks(classId: String, memberId: String): ApiResult<List<ParticipationMark>> {
        val url = http.url("${base(classId)}/participation").newBuilder().addQueryParameter("member_id", memberId).build()
        return http.call("GET", url, null, Marks.serializer()).map { it.marks }
    }

    suspend fun engagement(classId: String): ApiResult<EngagementSwitches> = http.get("${base(classId)}/engagement", EngagementAnswer.serializer()).map { it.engagement }

    suspend fun points(classId: String): ApiResult<List<MemberPoints>> = http.get("${base(classId)}/engagement/points", ClassPoints.serializer()).map { it.members }

    suspend fun removeBadge(classId: String, memberId: String, badge: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${member(classId, memberId)}/badges/${enc(badge)}", null)

    suspend fun mute(classId: String, memberIds: List<String>, muted: Boolean): ApiResult<Unit> =
        http.send("POST", "${base(classId)}/students/bulk/mute", BulkMute(memberIds, muted), BulkMute.serializer(), null)

    suspend fun remove(classId: String, memberIds: List<String>): ApiResult<Unit> =
        http.send("POST", "${base(classId)}/students/bulk/remove", BulkIds(memberIds), BulkIds.serializer(), null)

    /** Snoozes one flag for 14 days with an optional note. */
    suspend fun snooze(classId: String, memberId: String, rule: String, note: String): ApiResult<Unit> =
        http.send("PUT", "${member(classId, memberId)}/risk/${enc(rule)}/snooze", SnoozeBody(note.trim().ifEmpty { null }), SnoozeBody.serializer(), null)

    suspend fun liftSnooze(classId: String, memberId: String, rule: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${member(classId, memberId)}/risk/${enc(rule)}/snooze", null)

    suspend fun supports(classId: String): ApiResult<SupportsOverview> = http.get("${base(classId)}/materials/overview", SupportsOverview.serializer())

    suspend fun notFinished(classId: String, cursor: String = ""): ApiResult<NotFinishedPage> {
        val url = http.url("${base(classId)}/materials/not-finished").newBuilder().apply { if (cursor.isNotEmpty()) addQueryParameter("cursor", cursor) }.build()
        return http.call("GET", url, null, NotFinishedPage.serializer())
    }

    /** Sets a section's or chapter's release; [opensAt] is a wall-clock `YYYY-MM-DDTHH:MM` in the org's zone. */
    suspend fun setRelease(classId: String, nodeId: String, mode: String, opensAt: String? = null, prerequisite: String? = null): ApiResult<Unit> {
        val dated = mode == "scheduled" || mode == "after_item"
        val body = SupportsReleaseBody(mode, if (dated) opensAt?.ifEmpty { null } else null, if (mode == "after_item") prerequisite else null)
        return http.send("PUT", "${base(classId)}/materials/${enc(nodeId)}", body, SupportsReleaseBody.serializer(), null)
    }

    /** Shows or hides every section and chapter, or one section with its chapters. */
    suspend fun bulkRelease(classId: String, mode: String, sectionId: String? = null): ApiResult<BulkReleased> =
        http.send("POST", "${base(classId)}/materials/release", BulkReleaseBody(mode, sectionId), BulkReleaseBody.serializer(), BulkReleased.serializer())

    suspend fun setNotifyOnRelease(classId: String, on: Boolean): ApiResult<Unit> =
        http.send("PUT", "${base(classId)}/materials/settings", NotifyBody(on), NotifyBody.serializer(), null)

    private fun column(classId: String, id: String) = "${base(classId)}/gradebook/columns/${enc(id)}"

    suspend fun createColumn(classId: String, form: ColumnForm): ApiResult<Unit> =
        http.send("POST", "${base(classId)}/gradebook/columns", form, ColumnForm.serializer(), null)

    suspend fun updateColumn(classId: String, id: String, form: ColumnForm): ApiResult<Unit> =
        http.send("PUT", column(classId, id), form.copy(replacesId = null), ColumnForm.serializer(), null)

    suspend fun deleteColumn(classId: String, id: String): ApiResult<Unit> = http.sendEmpty("DELETE", column(classId, id), null)

    suspend fun setExcluded(classId: String, id: String, excluded: Boolean): ApiResult<Unit> =
        http.send("PUT", "${column(classId, id)}/excluded", ExcludedBody(excluded), ExcludedBody.serializer(), null)

    /** publish, unpublish, finalize or unfinalize the given columns. */
    suspend fun act(classId: String, action: String, ids: List<String>, confirmUngraded: Boolean = false): ApiResult<BookActed> =
        http.send("POST", "${base(classId)}/gradebook/$action", ColumnIds(ids, if (confirmUngraded) true else null), ColumnIds.serializer(), BookActed.serializer())

    suspend fun quizProgress(classId: String, quizId: String): ApiResult<QuizProgressList> =
        http.get("${base(classId)}/quizzes/${enc(quizId)}/progress", QuizProgressList.serializer())

    companion object {
        /** The correction's codes (web CorrectionModal.tsx). */
        val CORRECTION_ERRORS = mapOf(
            "invalid_reason" to online.kourassa.app.R.string.correction_error_reason,
            "invalid_member" to online.kourassa.app.R.string.correction_error_member,
            "session_not_open" to online.kourassa.app.R.string.attendance_error_notOpen,
            "session_cancelled" to online.kourassa.app.R.string.attendance_error_cancelled,
            "class_read_only" to online.kourassa.app.R.string.class_error_readOnly,
        )

        /** The reminder's codes (web StudentProfileParts.tsx RemindButton); reminder_too_soon names the next time itself. */
        val REMIND_ERRORS = mapOf(
            "rate_limited" to online.kourassa.app.R.string.profile_remind_limit,
            "account_disabled" to online.kourassa.app.R.string.profile_remind_disabled,
            "class_read_only" to online.kourassa.app.R.string.profile_remind_readOnly,
        )

        /** Mute and remove (web SensitiveZone REMOVE_ERRORS). */
        val MEMBER_ERRORS = mapOf("class_read_only" to online.kourassa.app.R.string.students_error_readOnly)

        val BADGE_ERRORS = mapOf("class_read_only" to online.kourassa.app.R.string.class_error_readOnly)

        val RISK_ERRORS = mapOf(
            "invalid_note" to online.kourassa.app.R.string.risk_error_note,
            "class_read_only" to online.kourassa.app.R.string.class_error_readOnly,
        )

        /** web supports-release.ts RELEASE_ERRORS. */
        val RELEASE_ERRORS = mapOf(
            "invalid_opens_at" to online.kourassa.app.R.string.materials_error_date,
            "class_read_only" to online.kourassa.app.R.string.class_error_readOnly,
            "invalid_prerequisite" to online.kourassa.app.R.string.materials_error_invalidPrerequisite,
            "prerequisite_not_earlier" to online.kourassa.app.R.string.materials_error_prerequisiteNotEarlier,
            "prerequisite_hidden" to online.kourassa.app.R.string.materials_error_prerequisiteHidden,
            "prerequisite_in_use" to online.kourassa.app.R.string.materials_error_prerequisiteInUse,
        )

        /** web gradebook-api.ts GRADEBOOK_ERRORS (the codes GradebookApi.ERRORS lacks included). */
        val GRADEBOOK_ERRORS = GradebookApi.ERRORS + mapOf(
            "invalid_replaces" to online.kourassa.app.R.string.gradebook_error_replaces,
            "invalid_rattrapage" to online.kourassa.app.R.string.gradebook_error_replaces,
            "rattrapage_exists" to online.kourassa.app.R.string.gradebook_error_rattrapageExists,
            "has_rattrapage" to online.kourassa.app.R.string.gradebook_error_hasRattrapage,
            "rattrapage_column" to online.kourassa.app.R.string.gradebook_error_rattrapageColumn,
            "invalid_excluded" to online.kourassa.app.R.string.gradebook_error_gone,
            "not_found" to online.kourassa.app.R.string.gradebook_error_gone,
        )
    }
}
