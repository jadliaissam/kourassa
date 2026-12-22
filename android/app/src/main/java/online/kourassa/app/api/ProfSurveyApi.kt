package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import okhttp3.HttpUrl

@Serializable
data class SurveyLink(
    val token: String = "",
    val path: String = "",
    val paused: Boolean = false,
    val cap: Int = 0,
    @SerialName("proof_of_work") val proofOfWork: Boolean = true,
    val answering: Boolean = false,
)

@Serializable
data class SurveyCounts(val `class`: Long = 0, val public: Long = 0, val drafts: Long = 0, val questions: Long = 0)

@Serializable
data class ProfSurvey(
    val id: String,
    @SerialName("class_id") val classId: String? = null,
    val title: String = "",
    val description: String = "",
    @SerialName("thanks_message") val thanksMessage: String = "",
    val status: String = "draft",
    val state: String = "draft",
    @SerialName("opens_at") val opensAt: String? = null,
    @SerialName("closes_at") val closesAt: String? = null,
    val timezone: String = "",
    val anonymous: Boolean = false,
    @SerialName("max_responses") val maxResponses: Int = 1,
    @SerialName("allow_edit") val allowEdit: Boolean = false,
    @SerialName("allow_draft") val allowDraft: Boolean = true,
    @SerialName("group_ids") val groupIds: List<String> = emptyList(),
    @SerialName("reminder_hours") val reminderHours: Int? = null,
    val access: String = "signin",
    @SerialName("public_link") val publicLink: SurveyLink? = null,
    @SerialName("public_allowed") val publicAllowed: Boolean = false,
    val locked: Boolean = false,
    val template: String? = null,
    val counts: SurveyCounts = SurveyCounts(),
    val form: SurveyForm? = null,
) {
    val global get() = classId == null
    val responses get() = counts.`class` + counts.public
}

@Serializable
data class ProfSurveyList(val surveys: List<ProfSurvey> = emptyList(), @SerialName("public_allowed") val publicAllowed: Boolean = false)

@Serializable
private data class ProfSurveyOne(val survey: ProfSurvey)

@Serializable
data class SurveyTemplate(val key: String, val title: String = "", val description: String = "", val questions: Int = 0)

@Serializable
private data class SurveyTemplates(val templates: List<SurveyTemplate> = emptyList())

/** The settings body of a create (with a template) and of a settings replace; dates are the org's wall clock. */
@Serializable
data class SurveyInput(
    val title: String,
    val description: String = "",
    @SerialName("thanks_message") val thanksMessage: String = "",
    @SerialName("opens_at") val opensAt: String? = null,
    @SerialName("closes_at") val closesAt: String? = null,
    val anonymous: Boolean = false,
    @SerialName("max_responses") val maxResponses: Int = 1,
    @SerialName("allow_edit") val allowEdit: Boolean = false,
    @SerialName("allow_draft") val allowDraft: Boolean = true,
    @SerialName("group_ids") val groupIds: List<String> = emptyList(),
    @SerialName("reminder_hours") val reminderHours: Int? = null,
    val template: String? = null,
    val locale: String? = null,
) {
    companion object {
        /** The settings of [s] as they stand, dates as wall clock in [zone]. */
        fun of(s: ProfSurvey, opensAt: String?, closesAt: String?) = SurveyInput(
            s.title, s.description, s.thanksMessage, opensAt, closesAt, s.anonymous, s.maxResponses, s.allowEdit, s.allowDraft, s.groupIds, s.reminderHours,
        )
    }
}

@Serializable
private data class AccessBody(val access: String, @SerialName("public_cap") val publicCap: Int?, @SerialName("proof_of_work") val proofOfWork: Boolean)

@Serializable
private data class PausedBody(val paused: Boolean)

@Serializable
data class OptionCount(val value: String = "", val label: String = "", val count: Int = 0, val percent: Double = 0.0)

@Serializable
data class RowResult(val value: String = "", val label: String = "", val answered: Int = 0, val options: List<OptionCount> = emptyList())

@Serializable
data class NumberStats(val count: Int = 0, val mean: Double = 0.0, val median: Double = 0.0, val min: String = "", val max: String = "")

@Serializable
data class RankItem(val value: String = "", val label: String = "", @SerialName("mean_position") val meanPosition: Double = 0.0, val first: Int = 0)

@Serializable
data class TextRange(val min: String = "", val max: String = "")

@Serializable
data class QuestionResult(
    val key: String = "",
    val type: String = "",
    val label: String = "",
    val answered: Int = 0,
    val options: List<OptionCount>? = null,
    val other: Int? = null,
    val rows: List<RowResult>? = null,
    val numbers: NumberStats? = null,
    val range: TextRange? = null,
    val ranking: List<RankItem>? = null,
    val texts: List<String>? = null,
)

@Serializable
data class ResultCounts(
    val responses: Int = 0,
    val `class`: Int = 0,
    val public: Int = 0,
    val anonymous: Int = 0,
    val withheld: Int = 0,
    val targeted: Int = 0,
    val respondents: Int = 0,
    val rate: Double? = null,
)

@Serializable
data class SurveyResults(
    val anonymous: Boolean = false,
    val access: String = "",
    @SerialName("min_anonymous") val minAnonymous: Int = 0,
    val counts: ResultCounts = ResultCounts(),
    val questions: List<QuestionResult> = emptyList(),
)

@Serializable
private data class ResultsOne(val results: SurveyResults)

@Serializable
data class Respondent(@SerialName("member_id") val memberId: String = "", val name: String = "", val status: String = "", @SerialName("submitted_count") val submittedCount: Int = 0)

@Serializable
data class Respondents(val respondents: List<Respondent> = emptyList(), val answered: Int = 0)

@Serializable
data class ExportRecipe(val id: String, val name: String = "", val config: JsonObject = JsonObject(emptyMap()))

@Serializable
private data class ExportRecipes(val recipes: List<ExportRecipe> = emptyList())

@Serializable
private data class ExportPreviewOne(val preview: ExportPreviewBody)

@Serializable
private data class ExportPreviewBody(val config: JsonObject = JsonObject(emptyMap()))

@Serializable
private data class ConfigBody(val config: JsonObject)

/** A professor's surveys: a class's polls, or their global (public research) surveys when classId is null. */
class ProfSurveyApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun surveysPath(classId: String?) = if (classId == null) "app/global-surveys" else "app/classes/${enc(classId)}/surveys"
    private fun surveyPath(classId: String?, id: String) = "${surveysPath(classId)}/${enc(id)}"
    private fun answered(r: ApiResult<ProfSurveyOne>) = r.map { it.survey }

    suspend fun list(classId: String?): ApiResult<ProfSurveyList> = http.get(surveysPath(classId), ProfSurveyList.serializer())

    suspend fun get(classId: String?, id: String): ApiResult<ProfSurvey> = answered(http.get(surveyPath(classId, id), ProfSurveyOne.serializer()))

    suspend fun templates(locale: String): ApiResult<List<SurveyTemplate>> =
        http.get("app/surveys/templates?locale=${enc(locale)}", SurveyTemplates.serializer()).map { it.templates }

    suspend fun create(classId: String?, input: SurveyInput): ApiResult<ProfSurvey> =
        answered(http.send("POST", surveysPath(classId), input, SurveyInput.serializer(), ProfSurveyOne.serializer()))

    suspend fun update(classId: String?, id: String, input: SurveyInput): ApiResult<ProfSurvey> =
        answered(http.send("PUT", surveyPath(classId, id), input, SurveyInput.serializer(), ProfSurveyOne.serializer()))

    suspend fun delete(classId: String?, id: String): ApiResult<Unit> = http.sendEmpty("DELETE", surveyPath(classId, id), null)

    suspend fun saveForm(classId: String?, id: String, form: SurveyForm): ApiResult<ProfSurvey> =
        answered(http.send("PUT", "${surveyPath(classId, id)}/form", form, SurveyForm.serializer(), ProfSurveyOne.serializer()))

    suspend fun setAccess(classId: String?, id: String, access: String, cap: Int?, proofOfWork: Boolean): ApiResult<ProfSurvey> =
        answered(http.send("PUT", "${surveyPath(classId, id)}/access", AccessBody(access, cap, proofOfWork), AccessBody.serializer(), ProfSurveyOne.serializer()))

    suspend fun regenerateLink(classId: String?, id: String): ApiResult<ProfSurvey> = answered(http.sendEmpty("POST", "${surveyPath(classId, id)}/public-link/token", ProfSurveyOne.serializer()))

    suspend fun setPaused(classId: String?, id: String, paused: Boolean): ApiResult<ProfSurvey> =
        answered(http.send("PUT", "${surveyPath(classId, id)}/public-link", PausedBody(paused), PausedBody.serializer(), ProfSurveyOne.serializer()))

    /** open, close or duplicate. */
    suspend fun act(classId: String?, id: String, action: String): ApiResult<ProfSurvey> = answered(http.sendEmpty("POST", "${surveyPath(classId, id)}/$action", ProfSurveyOne.serializer()))

    suspend fun results(classId: String?, id: String, source: String = ""): ApiResult<SurveyResults> =
        http.get("${surveyPath(classId, id)}/results" + (if (source.isEmpty()) "" else "?source=${enc(source)}"), ResultsOne.serializer()).map { it.results }

    suspend fun respondents(classId: String, id: String): ApiResult<Respondents> = http.get("${surveyPath(classId, id)}/respondents", Respondents.serializer())

    suspend fun recipes(classId: String?, id: String): ApiResult<List<ExportRecipe>> = http.get("${surveyPath(classId, id)}/export/recipes", ExportRecipes.serializer()).map { it.recipes }

    /** The server's default export configuration for this survey. */
    suspend fun defaultConfig(classId: String?, id: String): ApiResult<JsonObject> =
        http.send("POST", "${surveyPath(classId, id)}/export/preview", JsonObject(emptyMap()), JsonObject.serializer(), ExportPreviewOne.serializer()).map { it.preview.config }

    /** The export's address (POST it with [exportBody]). */
    fun exportUrl(classId: String?, id: String): HttpUrl = http.url("${surveyPath(classId, id)}/export")

    companion object {
        /** The body of an export: [config] with its file format set to [format] (csv, xlsx or json). */
        fun exportBody(config: JsonObject, format: String): String {
            val fmt = (config["format"] as? JsonObject)?.jsonObject ?: JsonObject(emptyMap())
            val next = JsonObject(config + ("format" to JsonObject(fmt + ("type" to JsonPrimitive(format)))))
            return ApiJson.encodeToString(ConfigBody.serializer(), ConfigBody(next))
        }

        /** Whether a question type takes options, and how many at least. */
        fun leastOptions(type: String) = when (type) {
            "single_choice", "multiple_choice" -> 1
            "likert", "ranking" -> 2
            else -> 0
        }

        val TYPES = listOf(
            "short_text", "long_text", "number", "email", "url", "phone", "date", "time", "datetime",
            "single_choice", "multiple_choice", "yes_no", "rating", "likert", "ranking", "slider", "statement",
        )

        /** [q] changed to [type]: options kept only where the new type takes them, rows only for a grid, settings reset. */
        fun retype(q: FormQuestion, type: String): FormQuestion {
            if (q.type == type) return q
            val opts = if (leastOptions(type) == 0) emptyList() else q.options.ifEmpty { listOf(FormOption(label = "1"), FormOption(label = "2")) }.map { it.copy(exclusive = it.exclusive && type == "multiple_choice") }
            val rows = if (type == "likert") q.rows.ifEmpty { listOf(FormOption(label = "1")) } else emptyList()
            return q.copy(type = type, options = opts, rows = rows, settings = JsonObject(emptyMap()), defaultValue = null)
        }

        fun setting(q: FormQuestion, name: String, value: JsonElement?): FormQuestion =
            q.copy(settings = JsonObject(if (value == null) q.settings - name else q.settings + (name to value)))

        val ERRORS = mapOf(
            "invalid_survey" to online.kourassa.app.R.string.surveys_error_invalid,
            "unknown_group" to online.kourassa.app.R.string.surveys_error_group,
            "unknown_template" to online.kourassa.app.R.string.surveys_error_template,
            "too_many_surveys" to online.kourassa.app.R.string.surveys_error_tooMany,
            "closes_at_required" to online.kourassa.app.R.string.surveys_error_closesRequired,
            "closes_at_passed" to online.kourassa.app.R.string.surveys_error_closesPassed,
            "survey_has_responses" to online.kourassa.app.R.string.surveys_error_hasResponses,
            "invalid_form" to online.kourassa.app.R.string.surveys_error_invalidForm,
            "public_forbidden_question" to online.kourassa.app.R.string.surveys_error_publicForbidden,
            "anonymous_forbidden_question" to online.kourassa.app.R.string.surveys_error_anonymousForbidden,
            "public_surveys_off" to online.kourassa.app.R.string.surveys_error_publicOff,
            "invalid_access" to online.kourassa.app.R.string.surveys_error_access,
            "not_public" to online.kourassa.app.R.string.surveys_error_notPublic,
            "empty_survey" to online.kourassa.app.R.string.surveys_error_empty,
            "not_open" to online.kourassa.app.R.string.surveys_error_notOpen,
            "class_read_only" to online.kourassa.app.R.string.surveys_error_readOnly,
            "survey_read_only" to online.kourassa.app.R.string.surveys_error_surveyReadOnly,
            "too_many_open_surveys" to online.kourassa.app.R.string.surveys_error_tooManyOpen,
            "not_found" to online.kourassa.app.R.string.surveys_error_gone,
            "too_many_responses" to online.kourassa.app.R.string.surveys_export_error_tooManyResponses,
            "too_many_columns" to online.kourassa.app.R.string.surveys_export_error_tooManyColumns,
            "export_too_large" to online.kourassa.app.R.string.surveys_export_error_tooLarge,
            "export_timeout" to online.kourassa.app.R.string.surveys_export_error_timeout,
        )
    }
}
