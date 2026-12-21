package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// A student's labs (backend labs/student.go, submissions.go, help.go).

@Serializable
data class LabSummary(
    val id: String,
    val kind: String = "homework",
    val title: String = "",
    val state: String = "open",
    @SerialName("opens_at") val opensAt: String? = null,
    @SerialName("closes_at") val closesAt: String? = null,
    val exercises: Int = 0,
    @SerialName("extension_until") val extensionUntil: String? = null,
)

@Serializable
private data class LabList(val labs: List<LabSummary> = emptyList())

@Serializable
data class LabFeedback(val status: String = "", val comment: String = "", val rev: Int = 0, val cleared: Boolean = false)

@Serializable
data class LabAnswer(
    val id: String = "",
    val rev: Int = 0,
    @SerialName("text_md") val textMd: String = "",
    val files: List<StudentFile> = emptyList(),
    @SerialName("updated_at") val updatedAt: String? = null,
    val feedback: LabFeedback? = null,
)

@Serializable
data class LabExercise(
    val id: String,
    val position: Int = 0,
    val title: String = "",
    @SerialName("body_md") val bodyMd: String = "",
    val file: StudentFile? = null,
    val answer: LabAnswer? = null,
)

@Serializable
data class LabHelp(
    val id: String,
    @SerialName("exercise_id") val exerciseId: String? = null,
    val note: String = "",
    val state: String = "waiting",
    @SerialName("taken_at") val takenAt: String? = null,
)

@Serializable
data class RoomMessage(val text: String = "", val at: String? = null, val until: String? = null)

@Serializable
data class MyLab(
    val id: String,
    val kind: String = "homework",
    val title: String = "",
    val present: Boolean? = null,
    @SerialName("body_md") val bodyMd: String = "",
    val state: String = "open",
    @SerialName("opens_at") val opensAt: String? = null,
    @SerialName("closes_at") val closesAt: String? = null,
    val files: List<StudentFile> = emptyList(),
    val exercises: List<LabExercise> = emptyList(),
    @SerialName("extension_until") val extensionUntil: String? = null,
    @SerialName("server_time") val serverTime: String? = null,
    val help: LabHelp? = null,
    @SerialName("room_message") val roomMessage: RoomMessage? = null,
)

@Serializable
private data class LabOne(val lab: MyLab)

@Serializable
data class LabAnswerBody(val rev: Int, @SerialName("text_md") val textMd: String, @SerialName("file_ids") val fileIds: List<String>)

@Serializable
private data class LabAnswerOne(val answer: LabAnswer)

@Serializable
data class HelpBody(@SerialName("exercise_id") val exerciseId: String? = null, val note: String = "")

class LabsApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun root(classId: String) = "app/me/classes/${enc(classId)}/labs"

    suspend fun list(classId: String): ApiResult<List<LabSummary>> = http.get(root(classId), LabList.serializer()).map { it.labs }

    suspend fun get(classId: String, id: String): ApiResult<MyLab> = http.get("${root(classId)}/${enc(id)}", LabOne.serializer()).map { it.lab }

    suspend fun save(classId: String, labId: String, exerciseId: String, body: LabAnswerBody): ApiResult<LabAnswer> =
        http.send("PUT", "${root(classId)}/${enc(labId)}/exercises/${enc(exerciseId)}/submission", body, LabAnswerBody.serializer(), LabAnswerOne.serializer()).map { it.answer }

    suspend fun askHelp(classId: String, labId: String, body: HelpBody): ApiResult<Unit> =
        http.send("POST", "${root(classId)}/${enc(labId)}/help", body, HelpBody.serializer(), null)

    suspend fun withdrawHelp(classId: String, labId: String): ApiResult<Unit> =
        http.sendEmpty("DELETE", "${root(classId)}/${enc(labId)}/help", null)
}
