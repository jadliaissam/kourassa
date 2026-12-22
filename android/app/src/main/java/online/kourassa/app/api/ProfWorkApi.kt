package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// The professor's labs, written exams and presentations (web workspace/labs-api.ts,
// written-exams-api.ts, presentations-api.ts, lab-live-api.ts).

@Serializable
data class LabProgress(val students: Int = 0, val exercises: Int = 0, val started: Int = 0, val finished: Int = 0)

@Serializable
data class ProfLabExercise(val id: String, val position: Int = 0, val title: String = "", @SerialName("body_md") val bodyMd: String = "", @SerialName("released_at") val releasedAt: String? = null)

@Serializable
data class ProfLab(
    val id: String,
    val kind: String = "practice",
    val title: String = "",
    val state: String = "draft",
    @SerialName("session_id") val sessionId: String? = null,
    @SerialName("session_status") val sessionStatus: String? = null,
    @SerialName("session_at") val sessionAt: String? = null,
    @SerialName("opens_at") val opensAt: String? = null,
    @SerialName("closes_at") val closesAt: String? = null,
    val exercises: Int = 0,
    val progress: LabProgress? = null,
    @SerialName("body_md") val bodyMd: String = "",
    @SerialName("exercises_list") val exercisesList: List<ProfLabExercise> = emptyList(),
)

@Serializable
private data class Labs(val labs: List<ProfLab> = emptyList())

@Serializable
private data class ProfLabAnswer(val lab: ProfLab)

@Serializable
data class LabMark(val status: String, val rev: Int = 0)

@Serializable
data class LabCell(
    val id: String,
    @SerialName("exercise_id") val exerciseId: String,
    @SerialName("member_id") val memberId: String,
    val name: String = "",
    val rev: Int = 0,
    val files: Int = 0,
    @SerialName("updated_at") val updatedAt: String = "",
    val feedback: LabMark? = null,
) {
    /** The professor's mark when it is on the latest revision (the web's activeMark). */
    val mark: String? get() = feedback?.takeIf { it.rev == rev }?.status
}

@Serializable
data class LabGridStudent(@SerialName("member_id") val memberId: String, val name: String = "", @SerialName("extension_until") val extensionUntil: String? = null)

@Serializable
data class LabGrid(val students: List<LabGridStudent> = emptyList(), val submissions: List<LabCell> = emptyList())

@Serializable
data class LabRevision(val rev: Int = 0, @SerialName("text_md") val textMd: String = "", val files: List<StudentFile> = emptyList(), @SerialName("created_at") val createdAt: String = "")

@Serializable
data class ProfLabFeedback(val status: String = "ok", val comment: String = "", val rev: Int = 0, val cleared: Boolean = false)

@Serializable
data class LabSubmission(val id: String, @SerialName("exercise_id") val exerciseId: String = "", val name: String = "", val rev: Int = 0, val revisions: List<LabRevision> = emptyList(), val feedback: ProfLabFeedback? = null)

@Serializable
private data class SubmissionAnswer(val submission: LabSubmission)

@Serializable
data class FeedbackInput(val status: String, val comment: String, val rev: Int)

@Serializable
data class HelpRequest(
    val id: String,
    @SerialName("member_id") val memberId: String = "",
    val name: String = "",
    @SerialName("exercise_id") val exerciseId: String? = null,
    val note: String = "",
    val state: String = "open",
    @SerialName("created_at") val createdAt: String = "",
)

@Serializable
data class LabRoom(val room: Int = 0, val help: List<HelpRequest> = emptyList())

@Serializable
private data class TextBody(val text: String)

@Serializable
private data class EmptyBody(val ok: Boolean? = null)

@Serializable
data class LabCreate(val title: String, val kind: String, @SerialName("session_id") val sessionId: String?)

@Serializable
data class ExamCopy(val id: String, @SerialName("member_id") val memberId: String, val name: String = "", val mime: String = "", val size: Long = 0, @SerialName("created_at") val createdAt: String = "", val url: String = "")

@Serializable
data class WrittenExam(
    val id: String,
    val title: String = "",
    @SerialName("category_id") val categoryId: String? = null,
    @SerialName("max_points") val maxPoints: Double = 20.0,
    val date: String? = null,
    @SerialName("published_at") val publishedAt: String? = null,
    @SerialName("copies_count") val copiesCount: Int = 0,
    @SerialName("students_with_copies") val studentsWithCopies: Int = 0,
    val marked: Int = 0,
    val copies: List<ExamCopy> = emptyList(),
)

@Serializable
private data class Exams(val exams: List<WrittenExam> = emptyList())

@Serializable
private data class ExamAnswer(val exam: WrittenExam)

@Serializable
data class ExamInput(val title: String, @SerialName("category_id") val categoryId: String?, @SerialName("max_points") val maxPoints: Double, val date: String?)

@Serializable
private data class CopyBody(@SerialName("member_id") val memberId: String, @SerialName("file_id") val fileId: String)

@Serializable
data class PresAssignee(@SerialName("member_id") val memberId: String, val name: String = "")

@Serializable
data class PresCategory(val id: String, val name: String = "", @SerialName("max_points") val maxPoints: Double = 0.0)

@Serializable
data class PresMark(@SerialName("member_id") val memberId: String, @SerialName("category_id") val categoryId: String, val value: Double)

@Serializable
data class PresTotal(@SerialName("member_id") val memberId: String, val total: Double? = null, val marked: Int = 0)

@Serializable
data class ProfPresentation(
    val id: String,
    val title: String = "",
    val description: String = "",
    @SerialName("scheduled_at") val scheduledAt: String? = null,
    @SerialName("duration_minutes") val durationMinutes: Int? = null,
    val room: String? = null,
    val status: String = "in_progress",
    val motif: String? = null,
    @SerialName("marks_published_at") val marksPublishedAt: String? = null,
    val assignees: List<PresAssignee> = emptyList(),
    val categories: List<PresCategory> = emptyList(),
    @SerialName("max_total") val maxTotal: Double = 0.0,
    val marks: List<PresMark> = emptyList(),
    val totals: List<PresTotal> = emptyList(),
    val resources: List<StudentFile> = emptyList(),
)

@Serializable
private data class Presentations(val presentations: List<ProfPresentation> = emptyList())

@Serializable
private data class PresentationAnswer(val presentation: ProfPresentation)

@Serializable
data class PresMarkInput(@SerialName("member_id") val memberId: String, @SerialName("category_id") val categoryId: String, val value: Double?)

@Serializable
private data class MarksBody(val marks: List<PresMarkInput>)

@Serializable
private data class PresStatusBody(val status: String, val motif: String?)

class ProfWorkApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun labsPath(c: String) = "app/classes/${enc(c)}/labs"
    private fun examsPath(c: String) = "app/classes/${enc(c)}/written-exams"
    private fun presPath(c: String) = "app/classes/${enc(c)}/presentations"

    suspend fun labs(classId: String): ApiResult<List<ProfLab>> = http.get(labsPath(classId), Labs.serializer()).map { it.labs }
    suspend fun lab(classId: String, id: String): ApiResult<ProfLab> = http.get("${labsPath(classId)}/${enc(id)}", ProfLabAnswer.serializer()).map { it.lab }
    suspend fun createLab(classId: String, input: LabCreate): ApiResult<ProfLab> = http.send("POST", labsPath(classId), input, LabCreate.serializer(), ProfLabAnswer.serializer()).map { it.lab }
    suspend fun setLabState(classId: String, id: String, to: String): ApiResult<ProfLab> =
        http.send("POST", "${labsPath(classId)}/${enc(id)}/$to", EmptyBody(), EmptyBody.serializer(), ProfLabAnswer.serializer()).map { it.lab }
    suspend fun releaseExercise(classId: String, id: String, exerciseId: String): ApiResult<ProfLab> =
        http.send("POST", "${labsPath(classId)}/${enc(id)}/exercises/${enc(exerciseId)}/release", EmptyBody(), EmptyBody.serializer(), ProfLabAnswer.serializer()).map { it.lab }
    suspend fun grid(classId: String, id: String): ApiResult<LabGrid> = http.get("${labsPath(classId)}/${enc(id)}/submissions", LabGrid.serializer())
    suspend fun submission(classId: String, id: String, sid: String): ApiResult<LabSubmission> =
        http.get("${labsPath(classId)}/${enc(id)}/submissions/${enc(sid)}", SubmissionAnswer.serializer()).map { it.submission }
    suspend fun setFeedback(classId: String, id: String, sid: String, input: FeedbackInput?): ApiResult<Unit> {
        val path = "${labsPath(classId)}/${enc(id)}/submissions/${enc(sid)}/feedback"
        return if (input == null) http.sendEmpty("DELETE", path, null) else http.send("PUT", path, input, FeedbackInput.serializer(), null)
    }
    suspend fun room(classId: String, id: String): ApiResult<LabRoom> = http.get("app/classes/${enc(classId)}/labs/${enc(id)}/room", LabRoom.serializer())
    suspend fun takeHelp(classId: String, id: String, helpId: String): ApiResult<Unit> =
        http.send("POST", "${labsPath(classId)}/${enc(id)}/help/${enc(helpId)}/take", EmptyBody(), EmptyBody.serializer(), null)
    suspend fun closeHelp(classId: String, id: String, helpId: String): ApiResult<Unit> =
        http.send("POST", "${labsPath(classId)}/${enc(id)}/help/${enc(helpId)}/close", EmptyBody(), EmptyBody.serializer(), null)
    suspend fun roomMessage(classId: String, id: String, text: String): ApiResult<Unit> =
        http.send("POST", "${labsPath(classId)}/${enc(id)}/message", TextBody(text), TextBody.serializer(), null)

    suspend fun exams(classId: String): ApiResult<List<WrittenExam>> = http.get(examsPath(classId), Exams.serializer()).map { it.exams }
    suspend fun exam(classId: String, id: String): ApiResult<WrittenExam> = http.get("${examsPath(classId)}/${enc(id)}", ExamAnswer.serializer()).map { it.exam }
    suspend fun createExam(classId: String, input: ExamInput): ApiResult<WrittenExam> = http.send("POST", examsPath(classId), input, ExamInput.serializer(), ExamAnswer.serializer()).map { it.exam }
    suspend fun addCopy(classId: String, id: String, memberId: String, fileId: String): ApiResult<WrittenExam> =
        http.send("POST", "${examsPath(classId)}/${enc(id)}/copies", CopyBody(memberId, fileId), CopyBody.serializer(), ExamAnswer.serializer()).map { it.exam }
    suspend fun removeCopy(classId: String, id: String, copyId: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${examsPath(classId)}/${enc(id)}/copies/${enc(copyId)}", null)

    suspend fun presentations(classId: String): ApiResult<List<ProfPresentation>> = http.get(presPath(classId), Presentations.serializer()).map { it.presentations }
    suspend fun setMarks(classId: String, id: String, marks: List<PresMarkInput>): ApiResult<ProfPresentation> =
        http.send("PUT", "${presPath(classId)}/${enc(id)}/marks", MarksBody(marks), MarksBody.serializer(), PresentationAnswer.serializer()).map { it.presentation }
    suspend fun publishMarks(classId: String, id: String, publish: Boolean): ApiResult<ProfPresentation> =
        http.sendEmpty(if (publish) "POST" else "DELETE", "${presPath(classId)}/${enc(id)}/marks/publish", PresentationAnswer.serializer()).map { it.presentation }
    suspend fun setStatus(classId: String, id: String, status: String, motif: String?): ApiResult<ProfPresentation> =
        http.send("PUT", "${presPath(classId)}/${enc(id)}/status", PresStatusBody(status, motif), PresStatusBody.serializer(), PresentationAnswer.serializer()).map { it.presentation }

    companion object {
        val EXAM_ERRORS = mapOf(
            "invalid_title" to online.kourassa.app.R.string.writtenExams_error_title,
            "invalid_max_points" to online.kourassa.app.R.string.writtenExams_error_points,
            "invalid_closes_at" to online.kourassa.app.R.string.writtenExams_error_date,
            "invalid_category" to online.kourassa.app.R.string.writtenExams_error_category,
            "too_many" to online.kourassa.app.R.string.writtenExams_error_tooMany,
            "invalid_member" to online.kourassa.app.R.string.writtenExams_error_member,
            "invalid_file_id" to online.kourassa.app.R.string.writtenExams_error_file,
            "upload_missing" to online.kourassa.app.R.string.writtenExams_error_file,
            "upload_mismatch" to online.kourassa.app.R.string.writtenExams_error_file,
            "too_many_copies" to online.kourassa.app.R.string.writtenExams_error_tooManyCopies,
            "class_read_only" to online.kourassa.app.R.string.writtenExams_error_readOnly,
            "file_too_large" to online.kourassa.app.R.string.items_error_fileTooLarge,
            "type_not_allowed" to online.kourassa.app.R.string.items_error_fileType,
            "not_found" to online.kourassa.app.R.string.writtenExams_error_gone,
        )
    }
}
