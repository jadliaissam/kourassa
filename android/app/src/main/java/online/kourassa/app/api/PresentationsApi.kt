package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// A student's presentations (web auth/student-presentations-api.ts).

@Serializable
data class PresentationAssignee(@SerialName("member_id") val memberId: String, val name: String = "", val me: Boolean = false)

@Serializable
data class PresentationCategory(val id: String, val name: String = "", @SerialName("max_points") val maxPoints: Double = 0.0)

@Serializable
data class PresentationMark(@SerialName("member_id") val memberId: String, @SerialName("category_id") val categoryId: String, val value: Double = 0.0)

@Serializable
data class PresentationTotal(@SerialName("member_id") val memberId: String, val total: Double? = null, val marked: Int = 0)

@Serializable
data class PresentationResource(
    val id: String,
    val name: String = "",
    val mime: String = "",
    val size: Long = 0,
    @SerialName("by_professor") val byProfessor: Boolean = false,
    val mine: Boolean = false,
    @SerialName("created_at") val createdAt: String? = null,
    val url: String = "",
)

@Serializable
data class Presentation(
    val id: String,
    @SerialName("class_id") val classId: String = "",
    val title: String = "",
    val description: String = "",
    @SerialName("scheduled_at") val scheduledAt: String? = null,
    @SerialName("duration_minutes") val durationMinutes: Int? = null,
    val room: String? = null,
    val timezone: String? = null,
    val status: String = "in_progress",
    val motif: String? = null,
    @SerialName("uploads_open") val uploadsOpen: Boolean = true,
    @SerialName("marks_published_at") val marksPublishedAt: String? = null,
    val assignees: List<PresentationAssignee> = emptyList(),
    val categories: List<PresentationCategory> = emptyList(),
    @SerialName("max_total") val maxTotal: Double = 0.0,
    val marks: List<PresentationMark> = emptyList(),
    val totals: List<PresentationTotal> = emptyList(),
    val resources: List<PresentationResource> = emptyList(),
)

@Serializable
private data class PresentationList(val presentations: List<Presentation> = emptyList())

@Serializable
private data class PresentationOne(val presentation: Presentation)

@Serializable
data class PresentationStatusBody(val status: String, val motif: String? = null)

@Serializable
private data class ResourceBody(@SerialName("file_id") val fileId: String)

class PresentationsApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun root(classId: String) = "app/me/classes/${enc(classId)}/presentations"

    suspend fun list(classId: String): ApiResult<List<Presentation>> = http.get(root(classId), PresentationList.serializer()).map { it.presentations }

    suspend fun setStatus(classId: String, id: String, body: PresentationStatusBody): ApiResult<Presentation> =
        http.send("PUT", "${root(classId)}/${enc(id)}/status", body, PresentationStatusBody.serializer(), PresentationOne.serializer()).map { it.presentation }

    suspend fun addResource(classId: String, id: String, fileId: String): ApiResult<Presentation> =
        http.send("POST", "${root(classId)}/${enc(id)}/resources", ResourceBody(fileId), ResourceBody.serializer(), PresentationOne.serializer()).map { it.presentation }

    suspend fun removeResource(classId: String, id: String, resourceId: String): ApiResult<Unit> =
        http.sendEmpty("DELETE", "${root(classId)}/${enc(id)}/resources/${enc(resourceId)}", null)

    companion object {
        val STATUSES = listOf("in_progress", "ready_to_present", "done", "cancelled", "excused")
        val MOTIF = setOf("cancelled", "excused")
    }
}
