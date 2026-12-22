package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// A professor's supervision: projects (PFE, internships, projects) and PhD records
// (web workspace/projects-api.ts and phd-api.ts, professor side). The models are
// the student side's; the professor gets the write routes.

@Serializable
data class StudentOption(
    val id: String,
    @SerialName("display_name") val displayName: String = "",
    val email: String = "",
    @SerialName("institutional_id") val institutionalId: String? = null,
)

@Serializable
private data class StudentOptions(val students: List<StudentOption> = emptyList())

@Serializable
data class ProfessorOption(val id: String, @SerialName("display_name") val displayName: String = "", val email: String = "")

@Serializable
private data class ProfessorOptions(val professors: List<ProfessorOption> = emptyList())

@Serializable
private data class MentorProjectPage(val projects: List<Project> = emptyList(), val next: String = "")

@Serializable
private data class MentorProjectOne(val project: Project)

@Serializable
private data class MentorMilestones(val milestones: List<Milestone> = emptyList())

@Serializable
private data class MentorMeetings(val meetings: List<Meeting> = emptyList())

@Serializable
private data class MentorReports(val reports: List<ProjectReport> = emptyList())

@Serializable
data class ProjectInput(
    val title: String,
    val kind: String,
    @SerialName("description_md") val descriptionMd: String = "",
    @SerialName("company_name") val companyName: String = "",
    @SerialName("external_supervisor") val externalSupervisor: String = "",
    @SerialName("starts_on") val startsOn: String? = null,
    @SerialName("ends_on") val endsOn: String? = null,
    @SerialName("student_ids") val studentIds: List<String> = emptyList(),
)

/** A project's patch; dates are sent as given ("" clears). */
@Serializable
data class ProjectPatch(
    val title: String? = null,
    val kind: String? = null,
    val state: String? = null,
    @SerialName("description_md") val descriptionMd: String? = null,
    @SerialName("company_name") val companyName: String? = null,
    @SerialName("external_supervisor") val externalSupervisor: String? = null,
    @SerialName("starts_on") val startsOn: String? = null,
    @SerialName("ends_on") val endsOn: String? = null,
)

@Serializable
private data class AccountBody(@SerialName("account_id") val accountId: String)

@Serializable
data class MilestoneInput(val title: String, @SerialName("description_md") val descriptionMd: String = "", @SerialName("due_at") val dueAt: String? = null)

@Serializable
data class MilestonePatch(val title: String? = null, @SerialName("description_md") val descriptionMd: String? = null, @SerialName("due_at") val dueAt: String? = null, val status: String? = null)

@Serializable
data class MeetingInput(val title: String, @SerialName("scheduled_at") val scheduledAt: String, val location: String = "", @SerialName("agenda_md") val agendaMd: String = "")

@Serializable
data class MeetingPatch(val state: String? = null, @SerialName("minutes_md") val minutesMd: String? = null)

@Serializable
private data class FeedbackBody(val status: String, @SerialName("comment_md") val commentMd: String)

@Serializable
private data class MentorPhdPage(val phds: List<PhdRecord> = emptyList(), val next: String = "")

@Serializable
private data class MentorPhdOne(val phd: PhdRecord)

@Serializable
private data class MentorStages(val stages: List<PhdStage> = emptyList())

@Serializable
private data class MentorPhdReports(val reports: List<PhdReport> = emptyList())

@Serializable
private data class MentorDeliverables(val deliverables: List<PhdDeliverable> = emptyList())

@Serializable
private data class MentorComments(val comments: List<PhdComment> = emptyList(), val next: String = "")

@Serializable
private data class MentorComment(@SerialName("body_md") val bodyMd: String, @SerialName("target_kind") val targetKind: String = "record")

@Serializable
private data class MentorEvents(val events: List<PhdEvent> = emptyList(), val next: String = "")

@Serializable
data class PhdInput(
    @SerialName("student_id") val studentId: String,
    val title: String,
    @SerialName("abstract_md") val abstractMd: String = "",
    val laboratory: String = "",
    val specialty: String = "",
    @SerialName("enrollment_year") val enrollmentYear: Int,
    @SerialName("started_on") val startedOn: String? = null,
)

@Serializable
data class PhdPatch(
    val title: String? = null,
    @SerialName("abstract_md") val abstractMd: String? = null,
    val laboratory: String? = null,
    val specialty: String? = null,
    @SerialName("enrollment_year") val enrollmentYear: Int? = null,
    val state: String? = null,
    @SerialName("defended_on") val defendedOn: String? = null,
)

@Serializable
data class StageInput(val title: String, @SerialName("description_md") val descriptionMd: String = "", @SerialName("due_on") val dueOn: String? = null)

@Serializable
data class StagePatch(val title: String? = null, @SerialName("description_md") val descriptionMd: String? = null, @SerialName("due_on") val dueOn: String? = null, val status: String? = null)

@Serializable
private data class PhdReviewBody(@SerialName("reviewer_note_md") val reviewerNoteMd: String)

@Serializable
private data class ProfessorBody(@SerialName("professor_id") val professorId: String)

class ProfMentorApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun projectPath(id: String) = "app/projects/${enc(id)}"
    private fun phdPath(id: String) = "app/phd/${enc(id)}"

    // Projects

    suspend fun projects(state: String = "", kind: String = "", q: String = ""): ApiResult<List<Project>> {
        val out = mutableListOf<Project>()
        var cursor = ""
        repeat(20) {
            val url = http.url("app/projects").newBuilder().apply {
                if (state.isNotEmpty()) addQueryParameter("state", state)
                if (kind.isNotEmpty()) addQueryParameter("kind", kind)
                if (q.isNotEmpty()) addQueryParameter("q", q)
                if (cursor.isNotEmpty()) addQueryParameter("cursor", cursor)
            }.build()
            when (val r = http.call("GET", url, null, MentorProjectPage.serializer())) {
                is ApiResult.Ok -> {
                    out += r.value.projects
                    cursor = r.value.next
                    if (cursor.isEmpty()) return ApiResult.Ok(out)
                }
                is ApiResult.HttpError -> return r
                is ApiResult.NetworkError -> return r
            }
        }
        return ApiResult.Ok(out)
    }

    suspend fun projectStudents(q: String): ApiResult<List<StudentOption>> {
        val url = http.url("app/projects/students").newBuilder().addQueryParameter("q", q).build()
        return http.call("GET", url, null, StudentOptions.serializer()).map { it.students }
    }

    suspend fun project(id: String): ApiResult<Project> = http.get(projectPath(id), MentorProjectOne.serializer()).map { it.project }

    suspend fun createProject(input: ProjectInput): ApiResult<Project> =
        http.send("POST", "app/projects", input, ProjectInput.serializer(), MentorProjectOne.serializer()).map { it.project }

    suspend fun patchProject(id: String, patch: ProjectPatch): ApiResult<Project> =
        http.send("PATCH", projectPath(id), patch, ProjectPatch.serializer(), MentorProjectOne.serializer()).map { it.project }

    suspend fun deleteProject(id: String): ApiResult<Unit> = http.sendEmpty("DELETE", projectPath(id), null)

    suspend fun linkStudent(id: String, accountId: String): ApiResult<Project> =
        http.send("POST", "${projectPath(id)}/students", AccountBody(accountId), AccountBody.serializer(), MentorProjectOne.serializer()).map { it.project }

    suspend fun unlinkStudent(id: String, accountId: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${projectPath(id)}/students/${enc(accountId)}", null)

    suspend fun milestones(id: String): ApiResult<List<Milestone>> = http.get("${projectPath(id)}/milestones", MentorMilestones.serializer()).map { it.milestones }

    suspend fun addMilestone(id: String, input: MilestoneInput): ApiResult<Unit> = http.send("POST", "${projectPath(id)}/milestones", input, MilestoneInput.serializer(), null)

    suspend fun patchMilestone(id: String, mid: String, patch: MilestonePatch): ApiResult<Unit> =
        http.send("PATCH", "${projectPath(id)}/milestones/${enc(mid)}", patch, MilestonePatch.serializer(), null)

    suspend fun deleteMilestone(id: String, mid: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${projectPath(id)}/milestones/${enc(mid)}", null)

    suspend fun meetings(id: String): ApiResult<List<Meeting>> = http.get("${projectPath(id)}/meetings", MentorMeetings.serializer()).map { it.meetings }

    suspend fun addMeeting(id: String, input: MeetingInput): ApiResult<Unit> = http.send("POST", "${projectPath(id)}/meetings", input, MeetingInput.serializer(), null)

    suspend fun patchMeeting(id: String, mid: String, patch: MeetingPatch): ApiResult<Unit> =
        http.send("PATCH", "${projectPath(id)}/meetings/${enc(mid)}", patch, MeetingPatch.serializer(), null)

    suspend fun deleteMeeting(id: String, mid: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${projectPath(id)}/meetings/${enc(mid)}", null)

    suspend fun projectReports(id: String): ApiResult<List<ProjectReport>> = http.get("${projectPath(id)}/reports", MentorReports.serializer()).map { it.reports }

    suspend fun reportFeedback(id: String, rid: String, status: String, comment: String): ApiResult<Unit> =
        http.send("POST", "${projectPath(id)}/reports/${enc(rid)}/feedback", FeedbackBody(status, comment), FeedbackBody.serializer(), null)

    fun projectFileUrl(id: String, fileId: String): String = http.url("${projectPath(id)}/reports/files/${enc(fileId)}/download").toString()

    // PhD

    suspend fun phds(): ApiResult<List<PhdRecord>> {
        val out = mutableListOf<PhdRecord>()
        var cursor = ""
        repeat(20) {
            val url = http.url("app/phd").newBuilder().apply { if (cursor.isNotEmpty()) addQueryParameter("cursor", cursor) }.build()
            when (val r = http.call("GET", url, null, MentorPhdPage.serializer())) {
                is ApiResult.Ok -> {
                    out += r.value.phds
                    cursor = r.value.next
                    if (cursor.isEmpty()) return ApiResult.Ok(out)
                }
                is ApiResult.HttpError -> return r
                is ApiResult.NetworkError -> return r
            }
        }
        return ApiResult.Ok(out)
    }

    suspend fun phdStudents(q: String): ApiResult<List<StudentOption>> {
        val url = http.url("app/phd/students").newBuilder().addQueryParameter("q", q).build()
        return http.call("GET", url, null, StudentOptions.serializer()).map { it.students }
    }

    suspend fun phdProfessors(q: String): ApiResult<List<ProfessorOption>> {
        val url = http.url("app/phd/professors").newBuilder().addQueryParameter("q", q).build()
        return http.call("GET", url, null, ProfessorOptions.serializer()).map { it.professors }
    }

    suspend fun phd(id: String): ApiResult<PhdRecord> = http.get(phdPath(id), MentorPhdOne.serializer()).map { it.phd }

    suspend fun createPhd(input: PhdInput): ApiResult<PhdRecord> = http.send("POST", "app/phd", input, PhdInput.serializer(), MentorPhdOne.serializer()).map { it.phd }

    suspend fun patchPhd(id: String, patch: PhdPatch): ApiResult<PhdRecord> = http.send("PATCH", phdPath(id), patch, PhdPatch.serializer(), MentorPhdOne.serializer()).map { it.phd }

    suspend fun deletePhd(id: String): ApiResult<Unit> = http.sendEmpty("DELETE", phdPath(id), null)

    suspend fun addCosupervisor(id: String, professorId: String): ApiResult<Unit> =
        http.send("POST", "${phdPath(id)}/cosupervisors", ProfessorBody(professorId), ProfessorBody.serializer(), null)

    suspend fun stages(id: String): ApiResult<List<PhdStage>> = http.get("${phdPath(id)}/stages", MentorStages.serializer()).map { it.stages }

    suspend fun addStage(id: String, input: StageInput): ApiResult<Unit> = http.send("POST", "${phdPath(id)}/stages", input, StageInput.serializer(), null)

    suspend fun patchStage(id: String, sid: String, patch: StagePatch): ApiResult<Unit> = http.send("PATCH", "${phdPath(id)}/stages/${enc(sid)}", patch, StagePatch.serializer(), null)

    suspend fun deleteStage(id: String, sid: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${phdPath(id)}/stages/${enc(sid)}", null)

    suspend fun phdReports(id: String): ApiResult<List<PhdReport>> = http.get("${phdPath(id)}/reports", MentorPhdReports.serializer()).map { it.reports }

    suspend fun reviewReport(id: String, rid: String, note: String): ApiResult<Unit> =
        http.send("PUT", "${phdPath(id)}/reports/${enc(rid)}/review", PhdReviewBody(note), PhdReviewBody.serializer(), null)

    fun phdFileUrl(id: String, fileId: String): String = http.url("${phdPath(id)}/reports/files/${enc(fileId)}/download").toString()

    suspend fun deliverables(id: String): ApiResult<List<PhdDeliverable>> = http.get("${phdPath(id)}/deliverables", MentorDeliverables.serializer()).map { it.deliverables }

    suspend fun addDeliverable(id: String, body: PhdDeliverableBody): ApiResult<Unit> = http.send("POST", "${phdPath(id)}/deliverables", body, PhdDeliverableBody.serializer(), null)

    suspend fun deleteDeliverable(id: String, did: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${phdPath(id)}/deliverables/${enc(did)}", null)

    suspend fun comments(id: String): ApiResult<List<PhdComment>> = http.get("${phdPath(id)}/comments", MentorComments.serializer()).map { it.comments }

    suspend fun comment(id: String, body: String): ApiResult<Unit> = http.send("POST", "${phdPath(id)}/comments", MentorComment(body), MentorComment.serializer(), null)

    suspend fun timeline(id: String): ApiResult<List<PhdEvent>> = http.get("${phdPath(id)}/timeline", MentorEvents.serializer()).map { it.events }

    companion object {
        val KINDS = listOf("pfe", "internship", "project")
        val STATES = listOf("active", "completed", "archived")
        val STEP_STATUSES = listOf("todo", "in_progress", "done")
        val FEEDBACK = listOf("approved", "needs_revision", "commented")
        val PHD_STATES = listOf("active", "defended", "suspended", "archived")
        val DELIVERABLE_KINDS = listOf("journal", "conference", "book_chapter", "patent")
        val DELIVERABLE_STATUSES = listOf("draft", "submitted", "accepted", "published")

        val PROJECT_ERRORS = mapOf(
            "invalid_title" to online.kourassa.app.R.string.projects_error_title,
            "invalid_kind" to online.kourassa.app.R.string.projects_error_kind,
            "invalid_state" to online.kourassa.app.R.string.projects_error_state,
            "invalid_dates" to online.kourassa.app.R.string.projects_error_dates,
            "already_linked" to online.kourassa.app.R.string.projects_error_alreadyLinked,
            "too_many_students" to online.kourassa.app.R.string.projects_error_tooManyStudents,
            "student_not_active" to online.kourassa.app.R.string.projects_error_studentNotActive,
            "project_archived" to online.kourassa.app.R.string.projects_error_archived,
            "invalid_due_at" to online.kourassa.app.R.string.projects_milestones_error_dueAt,
            "invalid_scheduled_at" to online.kourassa.app.R.string.projects_meetings_error_scheduledAt,
            "invalid_comment" to online.kourassa.app.R.string.projects_reports_feedback_error_commentRequired,
            "invalid_account" to online.kourassa.app.R.string.projects_error_invalidAccount,
            "invalid_query" to online.kourassa.app.R.string.projects_error_invalidQuery,
            "invalid_description" to online.kourassa.app.R.string.projects_error_description,
            "invalid_company_name" to online.kourassa.app.R.string.projects_error_companyName,
            "invalid_external_supervisor" to online.kourassa.app.R.string.projects_error_externalSupervisor,
        )
        val PHD_ERRORS = mapOf(
            "invalid_title" to online.kourassa.app.R.string.phd_error_title,
            "invalid_enrollment_year" to online.kourassa.app.R.string.phd_error_enrollmentYear,
            "invalid_student" to online.kourassa.app.R.string.phd_error_student,
            "student_not_active" to online.kourassa.app.R.string.phd_error_studentNotActive,
            "already_linked" to online.kourassa.app.R.string.phd_error_alreadyLinked,
            "too_many_cosupervisors" to online.kourassa.app.R.string.phd_error_tooManyCosupervisors,
            "cannot_cosupervise_self" to online.kourassa.app.R.string.phd_error_cannotCosuperviseSelf,
            "invalid_due_on" to online.kourassa.app.R.string.phd_stages_error_dueOn,
            "invalid_year" to online.kourassa.app.R.string.phd_deliverables_error_year,
            "invalid_doi_or_url" to online.kourassa.app.R.string.phd_deliverables_error_link,
            "invalid_account" to online.kourassa.app.R.string.phd_error_student,
        )
    }
}
