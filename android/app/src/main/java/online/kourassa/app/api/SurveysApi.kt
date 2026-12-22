package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject

// A student's polls (web auth/student-surveys-api.ts): the class's open
// surveys, one with its form, the draft, the submit and the edit.

@Serializable
data class FormOption(val id: String? = null, val value: String = "", val label: String = "", val exclusive: Boolean = false)

@Serializable
data class FormQuestion(
    val id: String? = null,
    val key: String = "",
    val type: String = "short_text",
    val label: String = "",
    val help: String = "",
    val placeholder: String = "",
    val required: Boolean = false,
    @SerialName("default_value") val defaultValue: String? = null,
    @SerialName("institutional_id") val institutionalId: Boolean = false,
    val settings: JsonObject = JsonObject(emptyMap()),
    val options: List<FormOption> = emptyList(),
    val rows: List<FormOption> = emptyList(),
    val logic: JsonElement? = null,
)

@Serializable
data class FormPage(
    val id: String? = null,
    val title: String = "",
    val description: String = "",
    val logic: JsonElement? = null,
    val questions: List<FormQuestion> = emptyList(),
)

@Serializable
data class SurveyForm(val pages: List<FormPage> = emptyList())

@Serializable
data class SurveyDraft(val answers: JsonObject = JsonObject(emptyMap()), @SerialName("updated_at") val updatedAt: String? = null)

@Serializable
data class SurveyResponse(
    val id: String,
    @SerialName("submitted_at") val submittedAt: String? = null,
    @SerialName("updated_at") val updatedAt: String? = null,
    val editable: Boolean = false,
    val answers: JsonObject = JsonObject(emptyMap()),
)

@Serializable
data class StudentSurvey(
    val id: String,
    @SerialName("class_id") val classId: String = "",
    val title: String = "",
    val description: String = "",
    @SerialName("thanks_message") val thanksMessage: String = "",
    @SerialName("closes_at") val closesAt: String? = null,
    val timezone: String? = null,
    val anonymous: Boolean = false,
    @SerialName("max_responses") val maxResponses: Int = 1,
    @SerialName("allow_edit") val allowEdit: Boolean = false,
    @SerialName("allow_draft") val allowDraft: Boolean = false,
    val submitted: Int = 0,
    @SerialName("can_submit") val canSubmit: Boolean = false,
    @SerialName("has_draft") val hasDraft: Boolean = false,
    val form: SurveyForm? = null,
    val draft: SurveyDraft? = null,
    val responses: List<SurveyResponse> = emptyList(),
)

@Serializable
private data class SurveyList(val surveys: List<StudentSurvey> = emptyList())

@Serializable
private data class SurveyOne(val survey: StudentSurvey)

@Serializable
private data class AnswersBody(val answers: JsonObject)

class SurveysApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun root(classId: String) = "app/me/classes/${enc(classId)}/surveys"

    suspend fun list(classId: String): ApiResult<List<StudentSurvey>> = http.get(root(classId), SurveyList.serializer()).map { it.surveys }

    suspend fun get(classId: String, id: String): ApiResult<StudentSurvey> = http.get("${root(classId)}/${enc(id)}", SurveyOne.serializer()).map { it.survey }

    suspend fun saveDraft(classId: String, id: String, answers: JsonObject): ApiResult<StudentSurvey> =
        http.send("PUT", "${root(classId)}/${enc(id)}/draft", AnswersBody(answers), AnswersBody.serializer(), SurveyOne.serializer()).map { it.survey }

    suspend fun submit(classId: String, id: String, answers: JsonObject): ApiResult<StudentSurvey> =
        http.send("POST", "${root(classId)}/${enc(id)}/responses", AnswersBody(answers), AnswersBody.serializer(), SurveyOne.serializer()).map { it.survey }

    suspend fun edit(classId: String, id: String, responseId: String, answers: JsonObject): ApiResult<StudentSurvey> =
        http.send("PUT", "${root(classId)}/${enc(id)}/responses/${enc(responseId)}", AnswersBody(answers), AnswersBody.serializer(), SurveyOne.serializer()).map { it.survey }
}
