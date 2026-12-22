package online.kourassa.app.api

import java.io.IOException
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import okhttp3.Call
import okhttp3.Callback
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import online.kourassa.app.R

// Content authoring (web workspace/questions-api.ts, quizzes-api.ts (layout),
// rubrics-api.ts, sections-api.ts (copy), import-outline.ts, ai-prompts-api.ts,
// GeneratePageDialog.tsx).

// ---- Question bank -------------------------------------------------------

@Serializable
data class BankChoice(val id: String = "", val text: String = "", val correct: Boolean = false)

@Serializable
data class BankPair(val id: String = "", val premise: String = "", val response: String = "")

@Serializable
data class BankItem(val id: String = "", val text: String = "")

/** A rubric as attached to an item, with what became of its library rubric (same, changed or deleted). */
@Serializable
data class RubricSnapshot(
    @SerialName("source_id") val sourceId: String = "",
    @SerialName("source_rev") val sourceRev: Int = 0,
    val title: String = "",
    val description: String = "",
    val criteria: List<RubricCriterion> = emptyList(),
    @SerialName("total_points") val totalPoints: Double = 0.0,
    @SerialName("attached_at") val attachedAt: String = "",
    val source: String = "same",
)

@Serializable
data class CopySource(@SerialName("course_id") val courseId: String = "", @SerialName("course_title") val courseTitle: String = "")

/** One question of a course's bank, whole (web Question). */
@Serializable
data class BankQuestion(
    val id: String,
    val kind: String = "single",
    @SerialName("prompt_md") val promptMd: String = "",
    val choices: List<BankChoice> = emptyList(),
    @SerialName("partial_credit") val partialCredit: Boolean = false,
    val pairs: List<BankPair> = emptyList(),
    val items: List<BankItem> = emptyList(),
    val value: Boolean? = null,
    val number: Double? = null,
    val tolerance: Double = 0.0,
    val accepted: List<String> = emptyList(),
    val distractors: List<String> = emptyList(),
    @SerialName("max_words") val maxWords: Int = 0,
    val language: String = "",
    val guidance: String = "",
    val points: Double = 1.0,
    val tags: List<String> = emptyList(),
    @SerialName("retired_at") val retiredAt: String? = null,
    @SerialName("copied_from") val copiedFrom: CopySource? = null,
    val rubric: RubricSnapshot? = null,
    val graded: Boolean = false,
)

@Serializable
data class ChoiceIn(val id: String? = null, val text: String, val correct: Boolean)

@Serializable
data class PairIn(val id: String? = null, val premise: String, val response: String)

@Serializable
data class ItemIn(val id: String? = null, val text: String)

/** The body of a create or an update (web QuestionInput); null fields are not sent. */
@Serializable
data class QuestionInput(
    val kind: String? = null,
    @SerialName("prompt_md") val promptMd: String,
    val choices: List<ChoiceIn>? = null,
    @SerialName("partial_credit") val partialCredit: Boolean? = null,
    val pairs: List<PairIn>? = null,
    val items: List<ItemIn>? = null,
    val value: Boolean? = null,
    val number: Double? = null,
    val tolerance: Double? = null,
    val accepted: List<String>? = null,
    val distractors: List<String>? = null,
    @SerialName("max_words") val maxWords: Int? = null,
    val language: String? = null,
    val guidance: String? = null,
    val points: Double,
    val tags: List<String>,
)

@Serializable
private data class QuestionAnswer(val question: BankQuestion)

/** A bank page with the bank's tags (the picker's filter). */
@Serializable
data class TaggedBankPage(val questions: List<QuestionRow> = emptyList(), val tags: List<String> = emptyList(), val next: String = "")

@Serializable
private data class QuestionsCopyBody(@SerialName("source_id") val sourceId: String, @SerialName("question_ids") val questionIds: List<String>)

@Serializable
data class CopiedQuestionCounts(val questions: Int = 0, val files: Int = 0)

@Serializable
data class SkippedQuestionCounts(val retired: Int = 0, val existing: Int = 0)

@Serializable
data class QuestionsCopied(val copied: CopiedQuestionCounts = CopiedQuestionCounts(), val skipped: SkippedQuestionCounts = SkippedQuestionCounts())

// ---- Quiz layout ---------------------------------------------------------

@Serializable
data class LayoutQuestion(
    @SerialName("question_id") val questionId: String,
    val kind: String = "",
    val excerpt: String = "",
    val tags: List<String> = emptyList(),
    val points: Double = 1.0,
    val position: Int = 0,
)

@Serializable
data class LayoutPool(
    val id: String,
    val title: String = "",
    @SerialName("pick_count") val pickCount: Int = 1,
    val points: Double = 1.0,
    val position: Int = 0,
    val questions: List<LayoutQuestion> = emptyList(),
)

/** A quiz as its builder reads it: the hand-picked questions and the draws, with their places. */
@Serializable
data class LayoutQuiz(
    val id: String,
    val title: String = "",
    val state: String = "draft",
    val items: List<LayoutQuestion> = emptyList(),
    val pools: List<LayoutPool> = emptyList(),
)

@Serializable
private data class LayoutQuizAnswer(val quiz: LayoutQuiz)

@Serializable
data class PoolIn(val title: String, @SerialName("pick_count") val pickCount: Int, val points: Double, @SerialName("question_ids") val questionIds: List<String>)

/** One entry of PUT …/items: a question (question_id, points) or a draw (pool). */
@Serializable
data class LayoutEntryIn(@SerialName("question_id") val questionId: String? = null, val points: Double? = null, val pool: PoolIn? = null)

@Serializable
private data class LayoutBody(val items: List<LayoutEntryIn>)

// ---- Rubrics -------------------------------------------------------------

@Serializable
data class RubricUseLabel(
    val kind: String = "assignment",
    val id: String = "",
    val title: String = "",
    @SerialName("context_id") val contextId: String = "",
    @SerialName("context_title") val contextTitle: String = "",
)

@Serializable
data class RubricUseCounts(val assignments: Int = 0, val questions: Int = 0, val recent: List<RubricUseLabel> = emptyList())

@Serializable
data class RubricSummary(
    val id: String,
    val title: String = "",
    @SerialName("criteria_count") val criteriaCount: Int = 0,
    @SerialName("level_count") val levelCount: Int = 0,
    @SerialName("total_points") val totalPoints: Double = 0.0,
    @SerialName("updated_at") val updatedAt: String = "",
    val uses: RubricUseCounts = RubricUseCounts(),
) {
    val used: Boolean get() = uses.assignments + uses.questions > 0
}

@Serializable
private data class RubricList(val rubrics: List<RubricSummary> = emptyList())

@Serializable
data class LibraryRubric(
    val id: String,
    val title: String = "",
    val description: String = "",
    val criteria: List<RubricCriterion> = emptyList(),
    @SerialName("total_points") val totalPoints: Double = 0.0,
    val rev: Int = 0,
    @SerialName("created_at") val createdAt: String = "",
    @SerialName("updated_at") val updatedAt: String = "",
)

@Serializable
data class RubricUse(
    val kind: String = "assignment",
    val id: String = "",
    val title: String = "",
    @SerialName("context_id") val contextId: String = "",
    @SerialName("context_title") val contextTitle: String = "",
    @SerialName("attached_at") val attachedAt: String = "",
    val source: String = "same",
    val graded: Boolean = false,
    val archived: Boolean = false,
    val retired: Boolean = false,
)

@Serializable
data class RubricWithUses(val rubric: LibraryRubric, val uses: List<RubricUse> = emptyList())

@Serializable
private data class RubricAnswer(val rubric: LibraryRubric)

@Serializable
data class LevelIn(val id: String? = null, val title: String, val description: String, val points: Double)

@Serializable
data class CriterionIn(val id: String? = null, val title: String, val description: String, val levels: List<LevelIn>)

@Serializable
data class RubricIn(val title: String, val description: String, val criteria: List<CriterionIn>)

@Serializable
private data class RubricUpdate(val rev: Int, val title: String, val description: String, val criteria: List<CriterionIn>)

@Serializable
data class RubricTemplate(
    val key: String,
    val language: String = "fr",
    val title: String = "",
    val description: String = "",
    val criteria: List<RubricCriterion> = emptyList(),
    @SerialName("total_points") val totalPoints: Double = 0.0,
)

@Serializable
private data class Templates(val templates: List<RubricTemplate> = emptyList())

@Serializable
private data class TemplateBody(val key: String, val language: String)

@Serializable
data class CourseRubric(
    @SerialName("question_id") val questionId: String,
    val title: String = "",
    val description: String = "",
    val criteria: List<RubricCriterion> = emptyList(),
    @SerialName("total_points") val totalPoints: Double = 0.0,
)

@Serializable
private data class CourseRubrics(val rubrics: List<CourseRubric> = emptyList())

@Serializable
private data class CourseImportBody(@SerialName("course_id") val courseId: String, @SerialName("question_id") val questionId: String)

@Serializable
private data class CsvBody(val title: String, val description: String, val csv: String)

/** A refused CSV row (400 invalid_csv). */
@Serializable
data class CsvRowError(val line: Int = 0, val code: String = "", val message: String = "")

/** The answer of an attach or a detach. */
@Serializable
data class RubricAttachment(val rubric: RubricSnapshot? = null, @SerialName("item_points") val itemPoints: Double = 0.0, val graded: Boolean = false)

@Serializable
private data class RubricIdBody(@SerialName("rubric_id") val rubricId: String)

/** What the assignment rubric dialog needs of an assignment. */
@Serializable
data class AssignmentRubricState(val id: String = "", val title: String = "", @SerialName("max_points") val maxPoints: Double = 20.0, val rubric: RubricSnapshot? = null, val graded: Boolean = false)

@Serializable
private data class AssignmentRubricAnswer(val assignment: AssignmentRubricState)

// ---- Sections: import from text, copy from a course ---------------------

@Serializable
data class ImportedNode(val id: String? = null, val title: String = "", val line: Int = 0, @SerialName("has_body") val hasBody: Boolean = false, val chapters: List<ImportedNode> = emptyList())

@Serializable
data class ImportCounts(val sections: Int = 0, val chapters: Int = 0, val items: Int = 0)

@Serializable
data class ImportOutline(val sections: List<ImportedNode> = emptyList(), val counts: ImportCounts = ImportCounts())

@Serializable
private data class ImportBody(val text: String, @SerialName("parent_id") val parentId: String? = null, @SerialName("dry_run") val dryRun: Boolean? = null)

@Serializable
private data class SectionsCopyBody(@SerialName("source_id") val sourceId: String, @SerialName("section_ids") val sectionIds: List<String>)

@Serializable
data class CopiedCounts(val sections: Int = 0, val chapters: Int = 0, val items: Int = 0, val files: Int = 0)

@Serializable
private data class SectionsCopied(val copied: CopiedCounts = CopiedCounts())

// ---- AI: section content, page content ----------------------------------

@Serializable
data class SectionDraft(
    val id: String,
    @SerialName("class_id") val classId: String? = null,
    val language: String? = null,
    val provider: String = "",
    val status: String = "queued",
    @SerialName("error_code") val errorCode: String? = null,
    val markdown: String? = null,
    @SerialName("created_at") val createdAt: String = "",
    @SerialName("finished_at") val finishedAt: String? = null,
) {
    val running: Boolean get() = status == "queued" || status == "running"
}

@Serializable
private data class SectionDrafts(val drafts: List<SectionDraft> = emptyList())

@Serializable
private data class SectionGenBody(val provider: String, @SerialName("class_id") val classId: String)

@Serializable
private data class PageGenBody(val provider: String, val prompt: String? = null)

@Serializable
data class AiStarted(val id: String, val status: String = "queued")

/** An AI request as a page generation reads it: its markdown once done (for an hour). */
@Serializable
data class AiRun(val id: String, val status: String = "queued", @SerialName("error_code") val errorCode: String? = null, val markdown: String? = null)

@Serializable
private data class AuthoringEmpty(val ok: Boolean? = null)

/** A call whose refusal carries more than a code: the error's whole body ([body], null on success or no JSON). */
data class Detailed<T>(val result: ApiResult<T>, val body: JsonObject?)

class AuthoringApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun course(id: String) = "app/courses/${enc(id)}"
    private fun bankPath(courseId: String) = "${course(courseId)}/questions"
    private fun questionPath(courseId: String, id: String) = "${bankPath(courseId)}/${enc(id)}"

    // Questions

    suspend fun question(courseId: String, questionId: String): ApiResult<BankQuestion> =
        http.get(questionPath(courseId, questionId), QuestionAnswer.serializer()).map { it.question }

    suspend fun createQuestion(courseId: String, input: QuestionInput): ApiResult<BankQuestion> =
        http.send("POST", bankPath(courseId), input, QuestionInput.serializer(), QuestionAnswer.serializer()).map { it.question }

    suspend fun updateQuestion(courseId: String, questionId: String, input: QuestionInput): ApiResult<BankQuestion> =
        http.send("PUT", questionPath(courseId, questionId), input, QuestionInput.serializer(), QuestionAnswer.serializer()).map { it.question }

    /** Retires a question (out of the bank and the picker, kept by its quizzes) or restores it. */
    suspend fun setRetired(courseId: String, questionId: String, retire: Boolean): ApiResult<BankQuestion> =
        http.sendEmpty("POST", "${questionPath(courseId, questionId)}/${if (retire) "retire" else "restore"}", QuestionAnswer.serializer()).map { it.question }

    suspend fun setQuestionRubric(courseId: String, questionId: String, rubricId: String?): ApiResult<RubricAttachment> {
        val path = "${questionPath(courseId, questionId)}/rubric"
        return if (rubricId == null) http.sendEmpty("DELETE", path, RubricAttachment.serializer())
        else http.send("PUT", path, RubricIdBody(rubricId), RubricIdBody.serializer(), RubricAttachment.serializer())
    }

    /** One page of the active bank, filtered by a tag ("": all). */
    suspend fun bank(courseId: String, tag: String = "", cursor: String = ""): ApiResult<TaggedBankPage> {
        val url = http.url(bankPath(courseId)).newBuilder().apply {
            if (tag.isNotEmpty()) addQueryParameter("tag", tag)
            if (cursor.isNotEmpty()) addQueryParameter("cursor", cursor)
        }.build()
        return http.call("GET", url, null, TaggedBankPage.serializer())
    }

    /** Every page of the bank for a tag (the "add all of this tag" of a draw). */
    suspend fun wholeBank(courseId: String, tag: String): ApiResult<List<QuestionRow>> {
        val out = mutableListOf<QuestionRow>()
        var cursor = ""
        do {
            when (val r = bank(courseId, tag, cursor)) {
                is ApiResult.Ok -> { out += r.value.questions; cursor = r.value.next }
                is ApiResult.HttpError -> return r
                is ApiResult.NetworkError -> return r
            }
        } while (cursor.isNotEmpty())
        return ApiResult.Ok(out)
    }

    suspend fun copyQuestions(courseId: String, sourceId: String, ids: List<String>): ApiResult<QuestionsCopied> =
        http.send("POST", "${bankPath(courseId)}/copy", QuestionsCopyBody(sourceId, ids), QuestionsCopyBody.serializer(), QuestionsCopied.serializer())

    // Quiz layout

    suspend fun quizLayout(classId: String, quizId: String): ApiResult<LayoutQuiz> =
        http.get("app/classes/${enc(classId)}/quizzes/${enc(quizId)}", LayoutQuizAnswer.serializer()).map { it.quiz }

    /** Replaces the quiz's layout as a whole (questions and draws, in order). */
    suspend fun saveLayout(classId: String, quizId: String, items: List<LayoutEntryIn>): ApiResult<LayoutQuiz> =
        http.send("PUT", "app/classes/${enc(classId)}/quizzes/${enc(quizId)}/items", LayoutBody(items), LayoutBody.serializer(), LayoutQuizAnswer.serializer()).map { it.quiz }

    // Rubrics

    suspend fun rubrics(): ApiResult<List<RubricSummary>> = http.get("app/rubrics", RubricList.serializer()).map { it.rubrics }

    suspend fun rubric(id: String): ApiResult<RubricWithUses> = http.get("app/rubrics/${enc(id)}", RubricWithUses.serializer())

    suspend fun createRubric(input: RubricIn): ApiResult<LibraryRubric> =
        http.send("POST", "app/rubrics", input, RubricIn.serializer(), RubricAnswer.serializer()).map { it.rubric }

    /** Saves the whole document over revision [rev]; a 409 rubric_changed means another save came first. */
    suspend fun updateRubric(id: String, rev: Int, input: RubricIn): ApiResult<LibraryRubric> =
        http.send("PUT", "app/rubrics/${enc(id)}", RubricUpdate(rev, input.title, input.description, input.criteria), RubricUpdate.serializer(), RubricAnswer.serializer()).map { it.rubric }

    suspend fun deleteRubric(id: String): ApiResult<Unit> = http.sendEmpty("DELETE", "app/rubrics/${enc(id)}", null)

    suspend fun duplicateRubric(id: String): ApiResult<LibraryRubric> =
        http.sendEmpty("POST", "app/rubrics/${enc(id)}/duplicate", RubricAnswer.serializer()).map { it.rubric }

    suspend fun templates(language: String): ApiResult<List<RubricTemplate>> =
        http.get("app/rubrics/templates?language=${enc(language)}", Templates.serializer()).map { it.templates }

    suspend fun fromTemplate(key: String, language: String): ApiResult<LibraryRubric> =
        http.send("POST", "app/rubrics/from-template", TemplateBody(key, language), TemplateBody.serializer(), RubricAnswer.serializer()).map { it.rubric }

    suspend fun courseRubrics(courseId: String): ApiResult<List<CourseRubric>> =
        http.get("app/rubrics/import/course/${enc(courseId)}", CourseRubrics.serializer()).map { it.rubrics }

    suspend fun importFromCourse(courseId: String, questionId: String): ApiResult<LibraryRubric> =
        http.send("POST", "app/rubrics/import/course", CourseImportBody(courseId, questionId), CourseImportBody.serializer(), RubricAnswer.serializer()).map { it.rubric }

    /** A CSV import; a 400 invalid_csv carries the refused rows ([csvErrors]). */
    suspend fun importCsv(title: String, csv: String): Detailed<LibraryRubric> =
        detailed("POST", "app/rubrics/import/csv", CsvBody(title, "", csv), CsvBody.serializer(), RubricAnswer.serializer()).let { Detailed(it.result.map { a -> a.rubric }, it.body) }

    suspend fun assignmentRubric(classId: String, assignmentId: String): ApiResult<AssignmentRubricState> =
        http.get("app/classes/${enc(classId)}/assignments/${enc(assignmentId)}", AssignmentRubricAnswer.serializer()).map { it.assignment }

    suspend fun setAssignmentRubric(classId: String, assignmentId: String, rubricId: String?): ApiResult<RubricAttachment> {
        val path = "app/classes/${enc(classId)}/assignments/${enc(assignmentId)}/rubric"
        return if (rubricId == null) http.sendEmpty("DELETE", path, RubricAttachment.serializer())
        else http.send("PUT", path, RubricIdBody(rubricId), RubricIdBody.serializer(), RubricAttachment.serializer())
    }

    // Sections

    /** Previews (dryRun) or appends a pasted outline; parentId null: the course level. A refusal may name its line ([errorLine]). */
    suspend fun importSections(courseId: String, text: String, parentId: String?, dryRun: Boolean): Detailed<ImportOutline> =
        detailed("POST", "${course(courseId)}/sections/import", ImportBody(text, parentId, if (dryRun) true else null), ImportBody.serializer(), ImportOutline.serializer())

    suspend fun copySections(courseId: String, sourceId: String, ids: List<String>): ApiResult<CopiedCounts> =
        http.send("POST", "${course(courseId)}/sections/copy", SectionsCopyBody(sourceId, ids), SectionsCopyBody.serializer(), SectionsCopied.serializer()).map { it.copied }

    // AI

    suspend fun sectionDrafts(courseId: String, sectionId: String): ApiResult<List<SectionDraft>> =
        http.get("${course(courseId)}/sections/${enc(sectionId)}/ai/drafts", SectionDrafts.serializer()).map { it.drafts }

    suspend fun generateSection(courseId: String, sectionId: String, provider: String, classId: String): ApiResult<AiStarted> =
        http.send("POST", "${course(courseId)}/sections/${enc(sectionId)}/ai/generate", SectionGenBody(provider, classId), SectionGenBody.serializer(), AiStarted.serializer())

    suspend fun generatePage(courseId: String, itemId: String, provider: String, prompt: String?): ApiResult<AiStarted> =
        http.send("POST", "${course(courseId)}/items/${enc(itemId)}/ai/generate", PageGenBody(provider, prompt), PageGenBody.serializer(), AiStarted.serializer())

    suspend fun aiRun(id: String): ApiResult<AiRun> = http.get("app/ai/requests/${enc(id)}", AiRun.serializer())

    suspend fun cancelGeneration(courseId: String, id: String): ApiResult<Unit> =
        http.send("POST", "${course(courseId)}/ai/generations/${enc(id)}/cancel", AuthoringEmpty(), AuthoringEmpty.serializer(), null)

    /** The professor's classes of [courseId] (not archived), every page. */
    suspend fun classesOf(courseId: String): ApiResult<List<SchoolClass>> {
        val out = mutableListOf<SchoolClass>()
        var cursor = ""
        do {
            val url = http.url("app/classes").newBuilder().apply { if (cursor.isNotEmpty()) addQueryParameter("cursor", cursor) }.build()
            when (val r = http.call("GET", url, null, ClassPage.serializer())) {
                is ApiResult.Ok -> { out += r.value.classes; cursor = r.value.next }
                is ApiResult.HttpError -> return r
                is ApiResult.NetworkError -> return r
            }
        } while (cursor.isNotEmpty())
        return ApiResult.Ok(out.filter { it.courseId == courseId && !it.archived })
    }

    // A request whose error body is kept (Http keeps only the code).

    private val unsafe by lazy { http.client.newBuilder().retryOnConnectionFailure(false).build() }

    private suspend fun <B, T> detailed(method: String, path: String, body: B, bodySer: KSerializer<B>, ser: KSerializer<T>): Detailed<T> {
        val request = Request.Builder().url(http.url(path))
            .header("Accept", Http.JSON_TYPE)
            .header("Content-Type", Http.JSON_TYPE)
            .method(method, ApiJson.encodeToString(bodySer, body).encodeToByteArray().toRequestBody(Http.JSON))
            .build()
        val (status, text) = try {
            unsafe.newCall(request).awaitText()
        } catch (e: IOException) {
            return Detailed(ApiResult.NetworkError(e), null)
        }
        if (status in 200..299) {
            return try {
                Detailed(ApiResult.Ok(ApiJson.decodeFromString(ser, text)), null)
            } catch (_: SerializationException) {
                Detailed(ApiResult.HttpError(status, ApiResult.CODE_INVALID_RESPONSE, "unexpected response body"), null)
            } catch (_: IllegalArgumentException) {
                Detailed(ApiResult.HttpError(status, ApiResult.CODE_INVALID_RESPONSE, "unexpected response body"), null)
            }
        }
        val obj = try {
            ApiJson.parseToJsonElement(text) as? JsonObject
        } catch (_: SerializationException) {
            null
        } catch (_: IllegalArgumentException) {
            null
        }
        val err = obj?.get("error") as? JsonObject
        val code = (err?.get("code") as? JsonPrimitive)?.contentOrNull?.takeIf { it.isNotBlank() } ?: "http_$status"
        val message = (err?.get("message") as? JsonPrimitive)?.contentOrNull ?: "HTTP $status"
        return Detailed(ApiResult.HttpError(status, code, message), obj)
    }

    private suspend fun Call.awaitText(): Pair<Int, String> = suspendCancellableCoroutine { cont ->
        cont.invokeOnCancellation { cancel() }
        enqueue(object : Callback {
            override fun onFailure(call: Call, e: IOException) {
                cont.resumeWithException(e)
            }

            override fun onResponse(call: Call, response: Response) {
                val out = try {
                    response.use { it.code to it.body.string() }
                } catch (e: IOException) {
                    cont.resumeWithException(e)
                    return
                }
                cont.resume(out) { _, _, _ -> }
            }
        })
    }

    companion object {
        const val RUBRIC_CSV_MAX_BYTES = 256 * 1024

        /** The refused rows of a 400 invalid_csv. */
        fun csvErrors(d: Detailed<*>): List<CsvRowError>? {
            val r = d.result as? ApiResult.HttpError ?: return null
            if (r.code != "invalid_csv") return null
            val list = d.body?.get("errors") ?: return null
            return try {
                ApiJson.decodeFromJsonElement(kotlinx.serialization.builtins.ListSerializer(CsvRowError.serializer()), list)
            } catch (_: SerializationException) {
                null
            } catch (_: IllegalArgumentException) {
                null
            }
        }

        /** The `error.line` of an import's refusal, or null. */
        fun errorLine(d: Detailed<*>): Int? {
            val err = d.body?.get("error") as? JsonObject ?: return null
            return (err["line"] as? JsonPrimitive)?.contentOrNull?.toIntOrNull()?.takeIf { it > 0 }
        }

        val QUESTION_ERRORS: Map<String, Int> = mapOf(
            "invalid_prompt" to R.string.questions_error_prompt,
            "invalid_choices" to R.string.questions_error_choices,
            "duplicate_choices" to R.string.questions_error_duplicate,
            "invalid_answer" to R.string.questions_error_answer,
            "invalid_tolerance" to R.string.questions_error_tolerance,
            "invalid_blanks" to R.string.questions_error_blanks,
            "invalid_distractors" to R.string.questions_error_distractors,
            "invalid_pairs" to R.string.questions_error_pairs,
            "duplicate_pairs" to R.string.questions_error_duplicatePairs,
            "invalid_items" to R.string.questions_error_items,
            "duplicate_items" to R.string.questions_error_duplicateItems,
            "invalid_points" to R.string.questions_error_points,
            "invalid_max_words" to R.string.questions_error_maxWords,
            "invalid_language" to R.string.questions_error_language,
            "invalid_guidance" to R.string.questions_error_guidance,
            "invalid_tags" to R.string.questions_error_tags,
            "too_many" to R.string.questions_error_tooMany,
            "not_found" to R.string.questions_error_gone,
            "question_in_use" to R.string.questions_error_inUse,
            "forbidden" to R.string.items_error_forbidden,
            "quiz_locked" to R.string.quizzes_error_locked,
            "pool_too_small" to R.string.quizzes_error_poolTooSmallTakeOut,
            "no_questions" to R.string.quizzes_error_noQuestions,
            "class_read_only" to R.string.class_error_readOnly,
        )

        /** A cloze names its blanks and typed answers apart from the word bag's. */
        val CLOZE_ERRORS: Map<String, Int> = QUESTION_ERRORS + mapOf(
            "invalid_blanks" to R.string.questions_error_clozeBlanks,
            "invalid_answer" to R.string.questions_error_clozeAnswer,
        )

        val MATCHING_ERRORS: Map<String, Int> = QUESTION_ERRORS + mapOf("invalid_distractors" to R.string.questions_error_matchExtras)

        val RUBRIC_ERRORS: Map<String, Int> = mapOf(
            "invalid_title" to R.string.rubric_error_title,
            "invalid_description" to R.string.rubric_error_description,
            "invalid_criteria" to R.string.rubric_error_criteria,
            "invalid_criterion_title" to R.string.rubric_error_criterionTitle,
            "invalid_criterion_description" to R.string.rubric_error_criterionDescription,
            "invalid_levels" to R.string.rubric_error_levels,
            "invalid_level_title" to R.string.rubric_error_levelTitle,
            "invalid_level_description" to R.string.rubric_error_levelDescription,
            "invalid_points" to R.string.rubric_error_points,
            "duplicate_id" to R.string.rubric_error_duplicateId,
            "too_many_rubrics" to R.string.rubric_error_tooMany,
            "rubric_changed" to R.string.rubric_error_changed,
            "not_found" to R.string.rubric_missing,
            "csv_too_large" to R.string.rubric_csv_tooLarge,
            "invalid_csv" to R.string.rubric_csv_invalid,
            "invalid_template" to R.string.rubric_error_template,
            "rubric_not_found" to R.string.rubric_course_gone,
            "forbidden" to R.string.rubric_course_forbidden,
        )

        val RUBRIC_ATTACH_ERRORS: Map<String, Int> = mapOf(
            "rubric_in_use" to R.string.rubricAttach_error_inUse,
            "rubric_not_found" to R.string.rubricAttach_error_rubricGone,
            "rubric_wrong_kind" to R.string.rubricAttach_error_wrongKind,
            "class_read_only" to R.string.class_error_readOnly,
            "not_found" to R.string.rubricAttach_error_itemGone,
        )

        val IMPORT_ERRORS: Map<String, Int> = mapOf(
            "invalid_structure" to R.string.import_error_structure,
            "invalid_title" to R.string.import_error_title,
            "invalid_body" to R.string.import_error_body,
            "invalid_parent" to R.string.import_error_parent,
            "too_long" to R.string.import_error_tooLong,
            "too_many" to R.string.import_error_tooMany,
            "not_found" to R.string.import_error_gone,
            "forbidden" to R.string.import_error_forbidden,
        )

        val COPY_ERRORS: Map<String, Int> = mapOf(
            "invalid_source" to R.string.copy_error_source,
            "invalid_selection" to R.string.copy_error_selection,
            "too_large" to R.string.copy_error_tooLarge,
            "too_many" to R.string.copy_error_tooMany,
            "file_gone" to R.string.copy_error_fileGone,
            "forbidden" to R.string.copy_error_forbidden,
            "not_found" to R.string.copy_error_sourceGone,
        )

        val QCOPY_ERRORS: Map<String, Int> = COPY_ERRORS + mapOf(
            "invalid_selection" to R.string.qcopy_error_selection,
            "too_large" to R.string.qcopy_error_tooLarge,
            "too_many" to R.string.qcopy_error_tooMany,
        )

        /** The start's refusals of a generation (web ai-drafts-api GENERATE_ERRORS). */
        val GENERATE_ERRORS: Map<String, Int> = mapOf(
            "invalid_provider" to R.string.aiGen_error_provider,
            "invalid_class" to R.string.aiGen_error_class,
            "not_cancelable" to R.string.aiGen_error_notCancelable,
            "prompt_too_long" to R.string.aiPrompt_error_tooLong,
            "ai_no_key" to R.string.aiGen_error_noKey,
            "ai_busy" to R.string.ai_test_busy,
            "ai_rate_limited" to R.string.ai_usage_rateLimited,
            "ai_cap_reached" to R.string.ai_usage_capReached,
            "ai_budget_reached" to R.string.ai_usage_budgetReached,
            "ai_unsupported" to R.string.aiGen_error_unsupported,
            "ai_unavailable" to R.string.ai_keys_unavailable,
            "not_found" to R.string.aiGen_error_courseGone,
        )

        val PAGE_START_ERRORS: Map<String, Int> = GENERATE_ERRORS + mapOf("not_found" to R.string.pageAi_error_pageGone)

        /** Why a run failed (its error_code; web GENERATION_FAILURES). */
        val GENERATION_FAILURES: Map<String, Int> = mapOf(
            "ai_key_rejected" to R.string.ai_test_error_keyRejected,
            "ai_provider_busy" to R.string.ai_test_error_providerBusy,
            "ai_provider_error" to R.string.ai_test_error_providerError,
            "ai_bad_output" to R.string.ai_test_error_badOutput,
            "ai_address_refused" to R.string.ai_test_error_addressRefused,
            "ai_no_key" to R.string.aiGen_failure_noKey,
            "ai_key_unreadable" to R.string.ai_test_error_keyUnreadable,
            "ai_timeout" to R.string.ai_test_error_timeout,
            "ai_unsupported" to R.string.ai_test_error_unsupported,
            "ai_course_gone" to R.string.aiGen_failure_courseGone,
            "ai_target_gone" to R.string.pageAi_failure_gone,
        )

        /** The codes that read as a whole sentence. */
        val WHOLE_FAILURES: Map<String, Int> = mapOf(
            "ai_busy" to R.string.ai_test_busy,
            "ai_rate_limited" to R.string.ai_usage_rateLimited,
            "ai_cap_reached" to R.string.ai_usage_capReached,
            "ai_unavailable" to R.string.ai_keys_unavailable,
        )
    }
}
