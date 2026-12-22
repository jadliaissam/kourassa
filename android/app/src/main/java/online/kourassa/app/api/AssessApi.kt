package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// The professor's assessment routes: assignments and their grading (web workspace/assignments-api.ts).

@Serializable
data class AssignmentStats(
    val students: Int = 0,
    val submitted: Int = 0,
    val late: Int = 0,
    val graded: Int = 0,
    @SerialName("to_grade") val toGrade: Int = 0,
    @SerialName("not_submitted") val notSubmitted: Int = 0,
    val extensions: Int = 0,
    val average: Double? = null,
)

@Serializable
data class AssignmentCounts(val all: Int = 0, @SerialName("to_grade") val toGrade: Int = 0, val open: Int = 0, @SerialName("past_due") val pastDue: Int = 0, val drafts: Int = 0)

@Serializable
data class RubricLevel(val id: String = "", val title: String = "", val description: String = "", val points: Double = 0.0)

@Serializable
data class RubricCriterion(val id: String = "", val title: String = "", val description: String = "", val levels: List<RubricLevel> = emptyList()) {
    val max: Double get() = levels.maxOfOrNull { it.points }?.coerceAtLeast(0.0) ?: 0.0
}

@Serializable
data class AttachedRubric(
    @SerialName("source_id") val sourceId: String = "",
    @SerialName("source_rev") val sourceRev: Int = 0,
    val title: String = "",
    val description: String = "",
    val criteria: List<RubricCriterion> = emptyList(),
    @SerialName("total_points") val totalPoints: Double = 0.0,
    @SerialName("attached_at") val attachedAt: String = "",
)

@Serializable
data class CriterionScore(
    @SerialName("criterion_id") val criterionId: String,
    @SerialName("level_id") val levelId: String,
    val points: Double? = null,
    val comment: String = "",
)

@Serializable
data class RubricScores(
    @SerialName("source_id") val sourceId: String,
    @SerialName("attached_at") val attachedAt: String,
    val criteria: List<CriterionScore> = emptyList(),
)

@Serializable
data class AssignmentSummary(
    val id: String,
    val title: String = "",
    val state: String = "draft",
    @SerialName("category_id") val categoryId: String? = null,
    @SerialName("max_points") val maxPoints: Double = 20.0,
    @SerialName("opens_at") val opensAt: String? = null,
    @SerialName("closes_at") val closesAt: String? = null,
    @SerialName("closed_at") val closedAt: String? = null,
    @SerialName("published_at") val publishedAt: String? = null,
    val submissions: Int = 0,
    val stats: AssignmentStats? = null,
    @SerialName("body_md") val bodyMd: String = "",
    val rubric: AttachedRubric? = null,
    val graded: Boolean = false,
    @SerialName("show_rubric") val showRubric: Boolean = false,
)

@Serializable
data class AssignmentList(val assignments: List<AssignmentSummary> = emptyList(), val counts: AssignmentCounts = AssignmentCounts())

@Serializable
private data class AssignmentAnswer(val assignment: AssignmentSummary)

@Serializable
data class AssignmentInput(
    val title: String,
    @SerialName("max_points") val maxPoints: Double,
    @SerialName("category_id") val categoryId: String?,
    @SerialName("opens_at") val opensAt: String,
    @SerialName("closes_at") val closesAt: String,
    @SerialName("body_md") val bodyMd: String,
)

@Serializable
data class GradingSubmission(val id: String, val rev: Int = 0, @SerialName("text_md") val textMd: String = "", val files: List<StudentFile> = emptyList(), @SerialName("updated_at") val updatedAt: String = "")

@Serializable
data class GradeOverride(val value: Double? = null, val excused: Boolean = false)

@Serializable
data class GradingRow(
    @SerialName("member_id") val memberId: String,
    val name: String = "",
    val submission: GradingSubmission? = null,
    @SerialName("extension_until") val extensionUntil: String? = null,
    val value: Double? = null,
    @SerialName("graded_at") val gradedAt: String? = null,
    val override: GradeOverride? = null,
    val comment: String = "",
    @SerialName("rubric_scores") val rubricScores: RubricScores? = null,
    val ungraded: Boolean = false,
    @SerialName("late_minutes") val lateMinutes: Int = 0,
    @SerialName("late_penalty") val latePenalty: Double? = null,
    @SerialName("points_before") val pointsBefore: Double? = null,
) {
    /** excused, overridden, graded, submitted or missing (the web's rowState). */
    val state: String get() = when {
        override != null -> if (override.excused) "excused" else "overridden"
        value != null -> "graded"
        submission != null -> "submitted"
        else -> "missing"
    }
}

@Serializable
data class QueueAssignment(val id: String, val title: String = "", val state: String = "open", @SerialName("max_points") val maxPoints: Double = 20.0, @SerialName("closes_at") val closesAt: String? = null)

@Serializable
data class GradingQueue(val assignment: QueueAssignment, val rubric: AttachedRubric? = null, val students: List<GradingRow> = emptyList(), val ungraded: Int = 0)

@Serializable
data class GradeInput(
    val points: Double? = null,
    val comment: String,
    @SerialName("rubric_scores") val rubricScores: RubricScores? = null,
)

@Serializable
data class SavedGrade(val student: GradingRow, val ungraded: Int = 0)

@Serializable
private data class Until(val until: String)

@Serializable
data class SubmissionRow(
    @SerialName("member_id") val memberId: String,
    val name: String = "",
    @SerialName("submission_id") val submissionId: String? = null,
    @SerialName("submitted_at") val submittedAt: String? = null,
    @SerialName("extension_until") val extensionUntil: String? = null,
    @SerialName("reminded_at") val remindedAt: String? = null,
)

@Serializable
private data class SubmissionRows(val students: List<SubmissionRow> = emptyList())

@Serializable
data class PublishBody(@SerialName("assessment_ids") val assessmentIds: List<String>, @SerialName("confirm_ungraded") val confirmUngraded: Boolean? = null)

@Serializable
data class Published(val published: Int = 0, val notified: Int = 0)

@Serializable
private data class ShowRubric(@SerialName("show_rubric") val showRubric: Boolean)

class AssessApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun root(classId: String) = "app/classes/${enc(classId)}/assignments"

    suspend fun assignments(classId: String): ApiResult<AssignmentList> = http.get(root(classId), AssignmentList.serializer())

    suspend fun assignment(classId: String, id: String): ApiResult<AssignmentSummary> = http.get("${root(classId)}/${enc(id)}", AssignmentAnswer.serializer()).map { it.assignment }

    suspend fun saveAssignment(classId: String, id: String?, input: AssignmentInput): ApiResult<AssignmentSummary> =
        if (id == null) http.send("POST", root(classId), input, AssignmentInput.serializer(), AssignmentAnswer.serializer()).map { it.assignment }
        else http.send("PUT", "${root(classId)}/${enc(id)}", input, AssignmentInput.serializer(), AssignmentAnswer.serializer()).map { it.assignment }

    suspend fun openAssignment(classId: String, id: String): ApiResult<AssignmentSummary> = http.sendEmpty("POST", "${root(classId)}/${enc(id)}/open", AssignmentAnswer.serializer()).map { it.assignment }

    suspend fun closeAssignment(classId: String, id: String): ApiResult<AssignmentSummary> = http.sendEmpty("POST", "${root(classId)}/${enc(id)}/close", AssignmentAnswer.serializer()).map { it.assignment }

    suspend fun setShowRubric(classId: String, id: String, show: Boolean): ApiResult<AssignmentSummary> =
        http.send("PUT", "${root(classId)}/${enc(id)}/show-rubric", ShowRubric(show), ShowRubric.serializer(), AssignmentAnswer.serializer()).map { it.assignment }

    suspend fun deleteAssignment(classId: String, id: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${root(classId)}/${enc(id)}", null)

    suspend fun submissions(classId: String, id: String): ApiResult<List<SubmissionRow>> = http.get("${root(classId)}/${enc(id)}/submissions", SubmissionRows.serializer()).map { it.students }

    suspend fun remind(classId: String, id: String, memberId: String): ApiResult<Unit> = http.sendEmpty("POST", "${root(classId)}/${enc(id)}/reminders/${enc(memberId)}", null)

    suspend fun setExtension(classId: String, id: String, memberId: String, until: String?): ApiResult<Unit> {
        val path = "${root(classId)}/${enc(id)}/extensions/${enc(memberId)}"
        return if (until == null) http.sendEmpty("DELETE", path, null) else http.send("PUT", path, Until(until), Until.serializer(), null)
    }

    suspend fun grading(classId: String, id: String): ApiResult<GradingQueue> = http.get("${root(classId)}/${enc(id)}/grading", GradingQueue.serializer())

    suspend fun saveGrade(classId: String, id: String, memberId: String, input: GradeInput): ApiResult<SavedGrade> =
        http.send("PUT", "${root(classId)}/${enc(id)}/grades/${enc(memberId)}", input, GradeInput.serializer(), SavedGrade.serializer())

    /** Publishes columns' grades; `ungraded_work` (409) asks for [confirmUngraded]. */
    suspend fun publish(classId: String, ids: List<String>, confirmUngraded: Boolean = false): ApiResult<Published> =
        http.send("POST", "app/classes/${enc(classId)}/gradebook/publish", PublishBody(ids, if (confirmUngraded) true else null), PublishBody.serializer(), Published.serializer())

    companion object {
        val ASSIGNMENT_ERRORS = mapOf(
            "invalid_title" to online.kourassa.app.R.string.assignments_error_title,
            "invalid_max_points" to online.kourassa.app.R.string.assignments_error_points,
            "invalid_category" to online.kourassa.app.R.string.assignments_error_category,
            "invalid_dates" to online.kourassa.app.R.string.assignments_error_dates,
            "invalid_body" to online.kourassa.app.R.string.assignments_error_body,
            "too_many" to online.kourassa.app.R.string.assignments_error_tooMany,
            "grades_above_max" to online.kourassa.app.R.string.assignments_error_gradesAboveMax,
            "has_submissions" to online.kourassa.app.R.string.assignments_error_hasSubmissions,
            "invalid_state" to online.kourassa.app.R.string.assignments_error_invalidState,
            "invalid_until" to online.kourassa.app.R.string.assignments_error_until,
            "not_found" to online.kourassa.app.R.string.assignments_error_gone,
            "class_read_only" to online.kourassa.app.R.string.class_error_readOnly,
            "assignment_draft" to online.kourassa.app.R.string.apage_remind_error_draft,
            "assignment_not_open" to online.kourassa.app.R.string.apage_remind_error_notOpen,
            "already_submitted" to online.kourassa.app.R.string.apage_remind_error_submitted,
            "account_disabled" to online.kourassa.app.R.string.apage_remind_error_disabled,
            "reminder_too_soon" to online.kourassa.app.R.string.apage_remind_error_tooSoon,
        )

        val GRADER_ERRORS = mapOf(
            "invalid_points" to online.kourassa.app.R.string.grader_error_points,
            "points_mismatch" to online.kourassa.app.R.string.grader_error_points,
            "invalid_comment" to online.kourassa.app.R.string.grader_error_comment,
            "invalid_rubric_comment" to online.kourassa.app.R.string.grader_error_criterionComment,
            "invalid_rubric_points" to online.kourassa.app.R.string.grader_error_override,
            "invalid_rubric_scores" to online.kourassa.app.R.string.grader_error_scores,
            "no_rubric" to online.kourassa.app.R.string.grader_error_rubricChanged,
            "rubric_changed" to online.kourassa.app.R.string.grader_error_rubricChanged,
            "grade_overridden" to online.kourassa.app.R.string.grader_error_overridden,
            "not_found" to online.kourassa.app.R.string.grader_error_studentGone,
            "class_read_only" to online.kourassa.app.R.string.class_error_readOnly,
        )
    }
}
