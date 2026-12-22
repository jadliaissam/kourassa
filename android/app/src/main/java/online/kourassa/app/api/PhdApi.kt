package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// A doctoral student's record (web workspace/phd-api.ts, student side).

@Serializable
data class PhdPerson(@SerialName("display_name") val displayName: String = "")

@Serializable
data class PhdCosupervisor(@SerialName("display_name") val displayName: String = "")

@Serializable
data class PhdRecord(
    val id: String,
    @SerialName("supervisor_name") val supervisorName: String = "",
    val student: PhdPerson = PhdPerson(),
    val title: String = "",
    @SerialName("abstract_md") val abstractMd: String = "",
    val laboratory: String = "",
    val specialty: String = "",
    @SerialName("enrollment_year") val enrollmentYear: Int = 0,
    val state: String = "active",
    @SerialName("started_on") val startedOn: String? = null,
    @SerialName("defended_on") val defendedOn: String? = null,
    @SerialName("read_only") val readOnly: Boolean = false,
    val cosupervisors: List<PhdCosupervisor> = emptyList(),
)

@Serializable
private data class PhdPage(val phds: List<PhdRecord> = emptyList(), val next: String = "")

@Serializable
private data class PhdOne(val phd: PhdRecord)

@Serializable
data class PhdStage(
    val id: String,
    val title: String = "",
    @SerialName("description_md") val descriptionMd: String = "",
    val status: String = "todo",
    @SerialName("due_on") val dueOn: String? = null,
    val position: Int = 0,
)

@Serializable
private data class PhdStages(val stages: List<PhdStage> = emptyList())

@Serializable
data class PhdReport(
    val id: String,
    @SerialName("year_label") val yearLabel: String = "",
    @SerialName("summary_md") val summaryMd: String = "",
    val state: String = "submitted",
    @SerialName("reviewer_note_md") val reviewerNoteMd: String = "",
    @SerialName("reviewed_at") val reviewedAt: String? = null,
    @SerialName("reviewer_name") val reviewerName: String = "",
    val files: List<ReportFile> = emptyList(),
    @SerialName("created_at") val createdAt: String? = null,
)

@Serializable
private data class PhdReports(val reports: List<PhdReport> = emptyList())

@Serializable
data class PhdReportBody(@SerialName("year_label") val yearLabel: String, @SerialName("summary_md") val summaryMd: String, @SerialName("file_ids") val fileIds: List<String>)

@Serializable
data class PhdReportPatch(@SerialName("summary_md") val summaryMd: String, @SerialName("file_ids") val fileIds: List<String>)

@Serializable
data class PhdDeliverable(
    val id: String,
    val kind: String = "journal",
    val title: String = "",
    val venue: String = "",
    val year: Int? = null,
    val status: String = "draft",
    @SerialName("doi_or_url") val doiOrUrl: String = "",
    @SerialName("authors_text") val authorsText: String = "",
    @SerialName("notes_md") val notesMd: String = "",
    @SerialName("created_by_role") val createdByRole: String = "student",
)

@Serializable
private data class PhdDeliverables(val deliverables: List<PhdDeliverable> = emptyList())

@Serializable
data class PhdDeliverableBody(
    val kind: String,
    val title: String,
    val venue: String,
    val year: Int?,
    val status: String,
    @SerialName("doi_or_url") val doiOrUrl: String,
    @SerialName("authors_text") val authorsText: String,
    @SerialName("notes_md") val notesMd: String,
)

@Serializable
data class PhdComment(
    val id: String,
    @SerialName("author_name") val authorName: String = "",
    @SerialName("author_kind") val authorKind: String = "",
    @SerialName("target_kind") val targetKind: String = "record",
    @SerialName("body_md") val bodyMd: String = "",
    @SerialName("created_at") val createdAt: String? = null,
)

@Serializable
private data class PhdComments(val comments: List<PhdComment> = emptyList(), val next: String = "")

@Serializable
private data class CommentBody(@SerialName("body_md") val bodyMd: String, @SerialName("target_kind") val targetKind: String = "record")

@Serializable
data class PhdEvent(
    val type: String = "",
    val at: String? = null,
    val title: String = "",
    val excerpt: String = "",
    @SerialName("actor_name") val actorName: String = "",
)

@Serializable
private data class PhdEvents(val events: List<PhdEvent> = emptyList(), val next: String = "")

class PhdApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun one(id: String) = "app/me/phd/${enc(id)}"

    suspend fun list(): ApiResult<List<PhdRecord>> = http.get("app/me/phd", PhdPage.serializer()).map { it.phds }

    suspend fun get(id: String): ApiResult<PhdRecord> = http.get(one(id), PhdOne.serializer()).map { it.phd }

    suspend fun stages(id: String): ApiResult<List<PhdStage>> = http.get("${one(id)}/stages", PhdStages.serializer()).map { it.stages }

    suspend fun reports(id: String): ApiResult<List<PhdReport>> = http.get("${one(id)}/reports", PhdReports.serializer()).map { it.reports }

    suspend fun submitReport(id: String, body: PhdReportBody): ApiResult<Unit> = http.send("POST", "${one(id)}/reports", body, PhdReportBody.serializer(), null)

    suspend fun editReport(id: String, reportId: String, body: PhdReportPatch): ApiResult<Unit> =
        http.send("PATCH", "${one(id)}/reports/${enc(reportId)}", body, PhdReportPatch.serializer(), null)

    fun fileUrl(id: String, fileId: String): String = http.url("${one(id)}/reports/files/${enc(fileId)}/download").toString()

    suspend fun deliverables(id: String): ApiResult<List<PhdDeliverable>> = http.get("${one(id)}/deliverables", PhdDeliverables.serializer()).map { it.deliverables }

    suspend fun addDeliverable(id: String, body: PhdDeliverableBody): ApiResult<Unit> =
        http.send("POST", "${one(id)}/deliverables", body, PhdDeliverableBody.serializer(), null)

    suspend fun editDeliverable(id: String, deliverableId: String, body: PhdDeliverableBody): ApiResult<Unit> =
        http.send("PATCH", "${one(id)}/deliverables/${enc(deliverableId)}", body, PhdDeliverableBody.serializer(), null)

    suspend fun deleteDeliverable(id: String, deliverableId: String): ApiResult<Unit> = http.sendEmpty("DELETE", "${one(id)}/deliverables/${enc(deliverableId)}", null)

    suspend fun comments(id: String): ApiResult<List<PhdComment>> = http.get("${one(id)}/comments", PhdComments.serializer()).map { it.comments }

    suspend fun comment(id: String, body: String): ApiResult<Unit> = http.send("POST", "${one(id)}/comments", CommentBody(body), CommentBody.serializer(), null)

    suspend fun timeline(id: String): ApiResult<List<PhdEvent>> = http.get("${one(id)}/timeline", PhdEvents.serializer()).map { it.events }
}
