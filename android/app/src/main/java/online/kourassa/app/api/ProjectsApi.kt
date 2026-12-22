package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// A student's supervised projects (web workspace/projects-api.ts, student side).

@Serializable
data class LinkedStudent(@SerialName("account_id") val accountId: String = "", @SerialName("display_name") val displayName: String = "")

@Serializable
data class StudentAttention(
    @SerialName("overdue_milestones") val overdueMilestones: Int = 0,
    @SerialName("revision_requested") val revisionRequested: Boolean = false,
    @SerialName("no_report") val noReport: Boolean = false,
    @SerialName("needs_action") val needsAction: Boolean = false,
    @SerialName("next_due_at") val nextDueAt: String? = null,
    @SerialName("next_meeting_at") val nextMeetingAt: String? = null,
    val unread: Int = 0,
)

@Serializable
data class Project(
    val id: String,
    @SerialName("supervisor_name") val supervisorName: String = "",
    @SerialName("semester_label") val semesterLabel: String? = null,
    val title: String = "",
    val kind: String = "project",
    val state: String = "active",
    @SerialName("description_md") val descriptionMd: String = "",
    @SerialName("company_name") val companyName: String = "",
    @SerialName("external_supervisor") val externalSupervisor: String = "",
    @SerialName("starts_on") val startsOn: String? = null,
    @SerialName("ends_on") val endsOn: String? = null,
    @SerialName("read_only") val readOnly: Boolean = false,
    val students: List<LinkedStudent> = emptyList(),
    val attention: StudentAttention? = null,
)

@Serializable
private data class ProjectPage(val projects: List<Project> = emptyList(), val next: String = "")

@Serializable
private data class ProjectOne(val project: Project)

@Serializable
data class Milestone(
    val id: String,
    val title: String = "",
    @SerialName("description_md") val descriptionMd: String = "",
    @SerialName("due_at") val dueAt: String? = null,
    val position: Int = 0,
    val status: String = "todo",
    @SerialName("completed_at") val completedAt: String? = null,
)

@Serializable
private data class Milestones(val milestones: List<Milestone> = emptyList())

@Serializable
private data class MilestoneOne(val milestone: Milestone)

@Serializable
private data class StatusBody(val status: String)

@Serializable
data class Meeting(
    val id: String,
    val title: String = "",
    @SerialName("scheduled_at") val scheduledAt: String? = null,
    val location: String = "",
    @SerialName("agenda_md") val agendaMd: String = "",
    @SerialName("minutes_md") val minutesMd: String = "",
    val state: String = "scheduled",
)

@Serializable
private data class Meetings(val meetings: List<Meeting> = emptyList())

@Serializable
data class ReportFile(val id: String, val name: String = "", val mime: String = "", val size: Long = 0)

@Serializable
data class ReportFeedback(
    val id: String,
    val status: String = "commented",
    @SerialName("comment_md") val commentMd: String = "",
    @SerialName("author_name") val authorName: String = "",
    @SerialName("created_at") val createdAt: String? = null,
)

@Serializable
data class ProjectReport(
    val id: String,
    val rev: Int = 1,
    @SerialName("note_md") val noteMd: String = "",
    @SerialName("submitted_by_name") val submittedByName: String = "",
    val files: List<ReportFile> = emptyList(),
    val feedback: List<ReportFeedback> = emptyList(),
    @SerialName("created_at") val createdAt: String? = null,
)

@Serializable
private data class Reports(val reports: List<ProjectReport> = emptyList())

@Serializable
private data class ReportOne(val report: ProjectReport)

@Serializable
data class ReportBody(@SerialName("note_md") val noteMd: String, @SerialName("file_ids") val fileIds: List<String>)

class ProjectsApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun one(id: String) = "app/me/projects/${enc(id)}"

    /** Every project of the student, all pages. */
    suspend fun list(): ApiResult<List<Project>> {
        val out = mutableListOf<Project>()
        var cursor = ""
        repeat(20) {
            val url = http.url("app/me/projects").newBuilder().apply { if (cursor.isNotEmpty()) addQueryParameter("cursor", cursor) }.build()
            when (val r = http.call("GET", url, null, ProjectPage.serializer())) {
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

    suspend fun get(id: String): ApiResult<Project> = http.get(one(id), ProjectOne.serializer()).map { it.project }

    suspend fun milestones(id: String): ApiResult<List<Milestone>> = http.get("${one(id)}/milestones", Milestones.serializer()).map { it.milestones }

    suspend fun setMilestone(id: String, milestoneId: String, status: String): ApiResult<Milestone> =
        http.send("PATCH", "${one(id)}/milestones/${enc(milestoneId)}", StatusBody(status), StatusBody.serializer(), MilestoneOne.serializer()).map { it.milestone }

    suspend fun meetings(id: String): ApiResult<List<Meeting>> = http.get("${one(id)}/meetings", Meetings.serializer()).map { it.meetings }

    suspend fun reports(id: String): ApiResult<List<ProjectReport>> = http.get("${one(id)}/reports", Reports.serializer()).map { it.reports }

    suspend fun submitReport(id: String, body: ReportBody): ApiResult<ProjectReport> =
        http.send("POST", "${one(id)}/reports", body, ReportBody.serializer(), ReportOne.serializer()).map { it.report }

    fun fileUrl(id: String, fileId: String): String = http.url("${one(id)}/reports/files/${enc(fileId)}/download").toString()
}
