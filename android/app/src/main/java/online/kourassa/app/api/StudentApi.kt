package online.kourassa.app.api

import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.TimeZone
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// The student's routes (`/app/me/…`), as the web's auth/student-*-api.ts.

@Serializable
data class ClassGroup(val id: String, val kind: String, val name: String)

@Serializable
data class DatedRef(val id: String, @SerialName("closes_at") val closesAt: String? = null)

@Serializable
data class MyClass(
    @SerialName("member_id") val memberId: String = "",
    @SerialName("class_id") val classId: String,
    val title: String,
    @SerialName("professor_name") val professorName: String = "",
    val status: String = "active",
    @SerialName("joined_at") val joinedAt: String = "",
    val groups: List<ClassGroup> = emptyList(),
    @SerialName("read_only") val readOnly: Boolean = false,
    @SerialName("open_quizzes") val openQuizzes: List<DatedRef> = emptyList(),
    @SerialName("open_labs") val openLabs: List<DatedRef> = emptyList(),
    val timezone: String = "Africa/Casablanca",
) {
    val pending: Boolean get() = status == "pending"
}

@Serializable
private data class MyClasses(val classes: List<MyClass> = emptyList())

@Serializable
private data class MyClassResponse(@SerialName("class") val klass: MyClass)

@Serializable
data class Syllabus(@SerialName("course_title") val courseTitle: String = "", @SerialName("syllabus_md") val syllabusMd: String = "", @SerialName("updated_at") val updatedAt: String = "")

@Serializable
private data class SyllabusResponse(val syllabus: Syllabus)

@Serializable
data class MyAnnouncement(
    val id: String,
    val group: ClassGroup? = null,
    val title: String = "",
    @SerialName("body_md") val bodyMd: String = "",
    @SerialName("published_at") val publishedAt: String = "",
    @SerialName("edited_at") val editedAt: String? = null,
)

@Serializable
data class AnnouncementPage(val announcements: List<MyAnnouncement> = emptyList(), val next: String = "")

@Serializable
data class StudentFile(val id: String, val name: String = "", val mime: String = "", val size: Long = 0, val url: String = "")

@Serializable
data class StudentItem(
    val id: String,
    val kind: String,
    val title: String = "",
    val url: String? = null,
    val file: StudentFile? = null,
    val done: Boolean = false,
    val unlocks: Boolean = false,
    @SerialName("body_md") val bodyMd: String? = null,
    val section: String? = null,
)

@Serializable
data class StudentSection(val id: String, val title: String = "", val items: List<StudentItem> = emptyList(), val chapters: List<StudentSection> = emptyList())

@Serializable
private data class Sections(val sections: List<StudentSection> = emptyList())

@Serializable
private data class ItemResponse(val item: StudentItem)

@Serializable
private data class DoneBody(val done: Boolean)

@Serializable
data class GradeStats(val count: Int = 0, val mean: Double = 0.0, val median: Double = 0.0)

@Serializable
data class MyGradeCell(val status: String = "pending", val value: Double? = null, val dropped: Boolean = false, val counts: Double? = null)

@Serializable
data class MyGradeColumn(
    val id: String,
    val kind: String = "manual",
    val title: String = "",
    @SerialName("category_id") val categoryId: String? = null,
    @SerialName("replaces_id") val replacesId: String? = null,
    @SerialName("max_points") val maxPoints: Double = 20.0,
    @SerialName("published_at") val publishedAt: String = "",
    val provisional: Boolean = false,
    val cell: MyGradeCell = MyGradeCell(),
    val stats: GradeStats? = null,
)

@Serializable
data class GradeRules(val scale: Double = 20.0, @SerialName("pass_mark") val passMark: Double = 10.0)

@Serializable
data class GradeCategory(val id: String, val name: String = "", val weight: Double = 0.0, val complete: Boolean = false, val average: Double? = null)

@Serializable
data class MyGrades(
    val rules: GradeRules = GradeRules(),
    val categories: List<GradeCategory> = emptyList(),
    val columns: List<MyGradeColumn> = emptyList(),
    @SerialName("final_ready") val finalReady: Boolean = false,
    val final: Double? = null,
    val passed: Boolean? = null,
)

@Serializable
data class CalendarItem(
    val kind: String,
    val id: String,
    @SerialName("class_id") val classId: String? = null,
    @SerialName("class_title") val classTitle: String = "",
    val title: String = "",
    val start: String,
    val end: String? = null,
    val group: ClassGroup? = null,
    val status: String = "",
    val extended: Boolean = false,
    val timezone: String = "Africa/Casablanca",
    @SerialName("office_hour") val officeHour: OfficeHourInfo? = null,
)

@Serializable
private data class CalendarAnswer(val items: List<CalendarItem> = emptyList())

@Serializable
data class CheckInRecord(val status: String, @SerialName("checked_in_at") val checkedInAt: String? = null, val source: String = "")

@Serializable
data class MySession(
    val id: String,
    @SerialName("group_name") val groupName: String = "",
    @SerialName("group_kind") val groupKind: String = "",
    @SerialName("opened_at") val openedAt: String? = null,
    @SerialName("ends_at") val endsAt: String = "",
    @SerialName("late_after_minutes") val lateAfterMinutes: Int = 0,
    @SerialName("check_in") val checkIn: CheckInRecord? = null,
)

@Serializable
data class MyAbsence(val count: Int = 0, val limit: Int = 0)

@Serializable
data class MyAttendance(val sessions: List<MySession> = emptyList(), val absence: MyAbsence? = null)

@Serializable
data class CheckIn(
    @SerialName("session_id") val sessionId: String,
    @SerialName("class_id") val classId: String = "",
    @SerialName("class_title") val classTitle: String = "",
    @SerialName("group_name") val groupName: String = "",
    val status: String,
    @SerialName("checked_in_at") val checkedInAt: String? = null,
    val source: String = "",
)

@Serializable
private data class CheckInResponse(@SerialName("check_in") val checkIn: CheckIn)

/** One credential: the QR's token or the typed code (docs/specs/attendance.md). */
@Serializable
data class CheckInBody(
    @SerialName("session_id") val sessionId: String,
    val token: String? = null,
    val code: String? = null,
    val device: String? = null,
)

@Serializable
data class MySubmission(val id: String, val rev: Int = 0, @SerialName("text_md") val textMd: String = "", val files: List<StudentFile> = emptyList(), @SerialName("updated_at") val updatedAt: String = "")

@Serializable
data class MyAssignment(
    val id: String,
    val title: String = "",
    @SerialName("max_points") val maxPoints: Double = 20.0,
    @SerialName("opens_at") val opensAt: String? = null,
    @SerialName("closes_at") val closesAt: String? = null,
    @SerialName("body_md") val bodyMd: String = "",
    val submission: MySubmission? = null,
    @SerialName("extension_until") val extensionUntil: String? = null,
) {
    /** When it ends for the student: the due date, or their extension when later. */
    val endsAt: String? get() {
        val c = closesAt ?: return null
        val e = extensionUntil ?: return c
        return if (e > c) e else c
    }
}

@Serializable
private data class Assignments(val assignments: List<MyAssignment> = emptyList())

@Serializable
data class SubmissionBody(val rev: Int, @SerialName("text_md") val textMd: String, @SerialName("file_ids") val fileIds: List<String>)

@Serializable
private data class SubmissionResponse(val submission: MySubmission)

@Serializable
data class JustificationState(
    val id: String,
    val status: String = "pending",
    @SerialName("decision_note") val decisionNote: String? = null,
    @SerialName("created_at") val createdAt: String? = null,
)

@Serializable
data class Justifiable(
    @SerialName("session_id") val sessionId: String,
    @SerialName("opened_at") val openedAt: String? = null,
    @SerialName("group_name") val groupName: String = "",
    val status: String = "absent",
    val justification: JustificationState? = null,
)

@Serializable
private data class JustifiableList(val records: List<Justifiable> = emptyList())

@Serializable
data class JustifyBody(@SerialName("session_id") val sessionId: String, val note: String, @SerialName("file_id") val fileId: String? = null)

@Serializable
private data class JustifyAnswer(val justification: JustificationState)

class StudentApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")

    suspend fun classes(): ApiResult<List<MyClass>> = http.get("app/me/classes", MyClasses.serializer()).map { it.classes }

    suspend fun klass(id: String): ApiResult<MyClass> = http.get("app/me/classes/${enc(id)}", MyClassResponse.serializer()).map { it.klass }

    suspend fun syllabus(id: String): ApiResult<Syllabus> = http.get("app/me/classes/${enc(id)}/syllabus", SyllabusResponse.serializer()).map { it.syllabus }

    suspend fun announcements(id: String, before: String? = null): ApiResult<AnnouncementPage> {
        val url = http.url("app/me/classes/${enc(id)}/announcements").newBuilder().addQueryParameter("limit", "20")
            .apply { if (!before.isNullOrEmpty()) addQueryParameter("before", before) }.build()
        return http.call("GET", url, null, AnnouncementPage.serializer())
    }

    suspend fun materials(id: String): ApiResult<List<StudentSection>> = http.get("app/me/classes/${enc(id)}/materials", Sections.serializer()).map { it.sections }

    suspend fun item(classId: String, itemId: String): ApiResult<StudentItem> =
        http.get("app/me/classes/${enc(classId)}/items/${enc(itemId)}", ItemResponse.serializer()).map { it.item }

    suspend fun setDone(classId: String, itemId: String, done: Boolean): ApiResult<Unit> =
        http.send("PUT", "app/me/classes/${enc(classId)}/items/${enc(itemId)}/done", DoneBody(done), DoneBody.serializer(), null)

    suspend fun attendance(id: String): ApiResult<MyAttendance> = http.get("app/me/classes/${enc(id)}/attendance", MyAttendance.serializer())

    suspend fun checkIn(body: CheckInBody): ApiResult<CheckIn> =
        http.send("POST", "app/attendance/check-in", body, CheckInBody.serializer(), CheckInResponse.serializer()).map { it.checkIn }

    suspend fun justifiable(id: String): ApiResult<List<Justifiable>> =
        http.get("app/me/classes/${enc(id)}/justifications", JustifiableList.serializer()).map { it.records }

    suspend fun justify(id: String, body: JustifyBody): ApiResult<JustificationState> =
        http.send("POST", "app/me/classes/${enc(id)}/justifications", body, JustifyBody.serializer(), JustifyAnswer.serializer()).map { it.justification }

    suspend fun assignments(id: String): ApiResult<List<MyAssignment>> = http.get("app/me/classes/${enc(id)}/assignments", Assignments.serializer()).map { it.assignments }

    suspend fun saveSubmission(classId: String, id: String, body: SubmissionBody): ApiResult<MySubmission> =
        http.send("PUT", "app/me/classes/${enc(classId)}/assignments/${enc(id)}/submission", body, SubmissionBody.serializer(), SubmissionResponse.serializer()).map { it.submission }

    suspend fun grades(id: String): ApiResult<MyGrades> = http.get("app/me/classes/${enc(id)}/grades", MyGrades.serializer())

    /** The student's dates between [from] and [to] (at most 62 days). */
    /** The student's calendar, or the professor's (`/app/calendar`, same items) when [professor]. */
    suspend fun calendar(from: Date, to: Date, professor: Boolean = false): ApiResult<List<CalendarItem>> {
        val url = http.url(if (professor) "app/calendar" else "app/me/calendar").newBuilder().addQueryParameter("from", rfc3339(from)).addQueryParameter("to", rfc3339(to)).build()
        return http.call("GET", url, null, CalendarAnswer.serializer()).map { a -> a.items.filter { it.kind in KINDS } }
    }

    companion object {
        /** The kinds the app draws (office hours and presentations come later, as on the web). */
        val KINDS = setOf("quiz", "assignment", "lab", "session", "office_hour")

        fun rfc3339(d: Date): String = SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss'Z'", Locale.US).apply { timeZone = TimeZone.getTimeZone("UTC") }.format(d)
    }
}
