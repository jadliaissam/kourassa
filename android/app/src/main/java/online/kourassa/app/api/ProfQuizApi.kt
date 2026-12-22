package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement

// The professor's quiz routes (web workspace/quizzes-api.ts, quiz-results-api.ts, attempt-review-api.ts).

@Serializable
data class QuizStats(val submitted: Int = 0, val total: Int = 0, @SerialName("to_grade") val toGrade: Int = 0, val average: Double? = null, val published: Boolean = false)

@Serializable
data class QuizItem(
    @SerialName("question_id") val questionId: String,
    val kind: String = "",
    val excerpt: String = "",
    val tags: List<String> = emptyList(),
    val points: Double = 1.0,
    val position: Int = 0,
    @SerialName("has_rubric") val hasRubric: Boolean = false,
)

@Serializable
data class QuizPool(val id: String, val title: String = "", @SerialName("pick_count") val pickCount: Int = 1, val points: Double = 1.0, val questions: List<QuizItem> = emptyList())

@Serializable
data class QuizExtension(@SerialName("member_id") val memberId: String, val name: String = "", val minutes: Int = 0)

@Serializable
data class ProfQuiz(
    val id: String,
    val title: String = "",
    val state: String = "draft",
    @SerialName("category_id") val categoryId: String? = null,
    @SerialName("opens_at") val opensAt: String? = null,
    @SerialName("closes_at") val closesAt: String? = null,
    @SerialName("time_limit_minutes") val timeLimitMinutes: Int? = null,
    @SerialName("max_attempts") val maxAttempts: Int = 1,
    val questions: Int = 0,
    @SerialName("max_points") val maxPoints: Double = 0.0,
    val stats: QuizStats? = null,
    @SerialName("scoring_policy") val scoringPolicy: String = "best",
    val navigation: String = "free",
    @SerialName("shuffle_questions") val shuffleQuestions: Boolean = false,
    @SerialName("shuffle_choices") val shuffleChoices: Boolean = false,
    @SerialName("score_rounding") val scoreRounding: Double = 0.0,
    @SerialName("published_at") val publishedAt: String? = null,
    @SerialName("review_mode") val reviewMode: String = "score",
    @SerialName("show_rubric") val showRubric: Boolean = false,
    val items: List<QuizItem> = emptyList(),
    val pools: List<QuizPool> = emptyList(),
    val extensions: List<QuizExtension> = emptyList(),
)

@Serializable
data class QuizList(val quizzes: List<ProfQuiz> = emptyList())

@Serializable
private data class QuizAnswer(val quiz: ProfQuiz)

@Serializable
private data class TitleBody(val title: String)

@Serializable
data class QuizSettings(
    val title: String,
    @SerialName("category_id") val categoryId: String?,
    @SerialName("opens_at") val opensAt: String,
    @SerialName("closes_at") val closesAt: String,
    @SerialName("time_limit_minutes") val timeLimitMinutes: Int?,
    @SerialName("max_attempts") val maxAttempts: Int,
    @SerialName("scoring_policy") val scoringPolicy: String,
    val navigation: String,
    @SerialName("shuffle_questions") val shuffleQuestions: Boolean,
    @SerialName("shuffle_choices") val shuffleChoices: Boolean,
    @SerialName("score_rounding") val scoreRounding: Double,
)

@Serializable
private data class ReviewBody(@SerialName("review_mode") val reviewMode: String? = null, @SerialName("show_rubric") val showRubric: Boolean? = null)

@Serializable
private data class MinutesBody(val minutes: Int)

@Serializable
data class ResultsKpis(val submitted: Int = 0, val absent: Int = 0, val excused: Int = 0, val total: Int = 0, val average: Double? = null, val median: Double? = null, @SerialName("under_10") val under10: Int = 0)

@Serializable
data class ResultsBin(val from: Double = 0.0, val to: Double = 0.0, val count: Int = 0)

@Serializable
data class ResultsQuestion(@SerialName("question_id") val questionId: String, val position: Int = 0, val kind: String = "", val answered: Int = 0, @SerialName("correct_rate") val correctRate: Double? = null)

@Serializable
data class ResultsStudent(
    @SerialName("member_id") val memberId: String,
    val name: String = "",
    val score: Double? = null,
    @SerialName("submitted_at") val submittedAt: String? = null,
    @SerialName("duration_s") val durationS: Int? = null,
    val status: String = "absent",
    val excused: Boolean = false,
    val override: Double? = null,
    @SerialName("attempt_id") val attemptId: String? = null,
    val attempts: Int = 0,
    val grading: Boolean = false,
)

@Serializable
data class QuizResults(val kpis: ResultsKpis = ResultsKpis(), val histogram: List<ResultsBin> = emptyList(), val questions: List<ResultsQuestion> = emptyList(), val students: List<ResultsStudent> = emptyList())

@Serializable
data class AnswerGrade(val points: Double = 0.0, val comment: String = "", @SerialName("rubric_scores") val rubricScores: RubricScores? = null, @SerialName("graded_at") val gradedAt: String = "")

@Serializable
data class ReviewData(
    val choices: List<Choice> = emptyList(),
    val words: List<Choice> = emptyList(),
    val premises: List<Choice> = emptyList(),
    val responses: List<Choice> = emptyList(),
    val items: List<Choice> = emptyList(),
) {
    /** Every labelled option by id (choices, words, premises, responses, items). */
    val labels: Map<String, String> get() = (choices + words + premises + responses + items).associate { it.id to it.text }
}

@Serializable
data class ReviewQuestion(
    @SerialName("question_id") val questionId: String,
    val position: Int = 0,
    val kind: String = "",
    @SerialName("prompt_md") val promptMd: String = "",
    val points: Double = 0.0,
    val data: ReviewData = ReviewData(),
    val answer: JsonElement? = null,
    val earned: Double? = null,
    val grade: AnswerGrade? = null,
    @SerialName("pool_title") val poolTitle: String? = null,
) {
    /** Essays and code are graded by hand. */
    val manual: Boolean get() = kind == "essay" || kind == "code"
}

@Serializable
data class AttemptReview(
    val id: String,
    @SerialName("member_id") val memberId: String = "",
    val name: String = "",
    @SerialName("attempt_no") val attemptNo: Int = 1,
    val state: String = "submitted",
    @SerialName("submitted_at") val submittedAt: String? = null,
    val score: Double = 0.0,
    @SerialName("max_points") val maxPoints: Double = 0.0,
    val ungraded: Int = 0,
    val questions: List<ReviewQuestion> = emptyList(),
)

@Serializable
private data class AttemptAnswer(val attempt: AttemptReview)

@Serializable
data class QueueQuestion(val id: String, val kind: String = "", @SerialName("prompt_md") val promptMd: String = "", val data: ReviewData = ReviewData())

@Serializable
data class QueueAnswer(
    @SerialName("attempt_id") val attemptId: String,
    @SerialName("member_id") val memberId: String = "",
    val name: String = "",
    @SerialName("attempt_no") val attemptNo: Int = 1,
    val latest: Boolean = true,
    val state: String = "grading",
    @SerialName("submitted_at") val submittedAt: String? = null,
    val points: Double = 0.0,
    val answer: String? = null,
    val grade: AnswerGrade? = null,
)

@Serializable
data class QuestionQueue(val question: QueueQuestion, val rubric: AttachedRubric? = null, val answers: List<QueueAnswer> = emptyList(), val ungraded: Int = 0)

@Serializable
private data class OverrideBody(val value: Double?, val excused: Boolean, val reason: String)

/** An answer as text: ids replaced by their labels, pairs as "a → b", lists joined. */
fun answerText(answer: JsonElement?, labels: Map<String, String>): String? {
    fun one(e: JsonElement): String = when (e) {
        is kotlinx.serialization.json.JsonPrimitive -> e.content.let { labels[it] ?: it }
        is kotlinx.serialization.json.JsonArray -> e.joinToString(" · ") { one(it) }
        is kotlinx.serialization.json.JsonObject -> e.entries.joinToString("\n") { (k, v) -> "${labels[k] ?: k} → ${one(v)}" }
    }
    return when (answer) {
        null, is kotlinx.serialization.json.JsonNull -> null
        else -> one(answer).ifBlank { null }
    }
}

class ProfQuizApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun root(classId: String) = "app/classes/${enc(classId)}/quizzes"
    private fun one(classId: String, quizId: String) = "${root(classId)}/${enc(quizId)}"

    suspend fun quizzes(classId: String): ApiResult<List<ProfQuiz>> = http.get(root(classId), QuizList.serializer()).map { it.quizzes }

    suspend fun quiz(classId: String, quizId: String): ApiResult<ProfQuiz> = http.get(one(classId, quizId), QuizAnswer.serializer()).map { it.quiz }

    suspend fun create(classId: String, title: String): ApiResult<ProfQuiz> = http.send("POST", root(classId), TitleBody(title), TitleBody.serializer(), QuizAnswer.serializer()).map { it.quiz }

    suspend fun saveSettings(classId: String, quizId: String, s: QuizSettings): ApiResult<ProfQuiz> =
        http.send("PUT", one(classId, quizId), s, QuizSettings.serializer(), QuizAnswer.serializer()).map { it.quiz }

    /** publish, unpublish or close. */
    suspend fun transition(classId: String, quizId: String, action: String): ApiResult<ProfQuiz> =
        http.sendEmpty("POST", "${one(classId, quizId)}/$action", QuizAnswer.serializer()).map { it.quiz }

    suspend fun setReview(classId: String, quizId: String, mode: String? = null, showRubric: Boolean? = null): ApiResult<ProfQuiz> =
        http.send("PUT", "${one(classId, quizId)}/review", ReviewBody(mode, showRubric), ReviewBody.serializer(), QuizAnswer.serializer()).map { it.quiz }

    suspend fun setExtension(classId: String, quizId: String, memberId: String, minutes: Int): ApiResult<ProfQuiz> =
        http.send("PUT", "${one(classId, quizId)}/extensions/${enc(memberId)}", MinutesBody(minutes), MinutesBody.serializer(), QuizAnswer.serializer()).map { it.quiz }

    suspend fun removeItem(classId: String, quizId: String, questionId: String): ApiResult<ProfQuiz> =
        http.sendEmpty("DELETE", "${one(classId, quizId)}/items/${enc(questionId)}", QuizAnswer.serializer()).map { it.quiz }

    suspend fun delete(classId: String, quizId: String): ApiResult<Unit> = http.sendEmpty("DELETE", one(classId, quizId), null)

    suspend fun results(classId: String, quizId: String): ApiResult<QuizResults> = http.get("${one(classId, quizId)}/results", QuizResults.serializer())

    suspend fun attempt(classId: String, quizId: String, attemptId: String): ApiResult<AttemptReview> =
        http.get("${one(classId, quizId)}/attempts/${enc(attemptId)}", AttemptAnswer.serializer()).map { it.attempt }

    suspend fun gradeAnswer(classId: String, quizId: String, attemptId: String, questionId: String, input: GradeInput): ApiResult<AttemptReview> =
        http.send("PUT", "${one(classId, quizId)}/attempts/${enc(attemptId)}/grades/${enc(questionId)}", input, GradeInput.serializer(), AttemptAnswer.serializer()).map { it.attempt }

    suspend fun questionQueue(classId: String, quizId: String, questionId: String): ApiResult<QuestionQueue> =
        http.get("${one(classId, quizId)}/questions/${enc(questionId)}/grading", QuestionQueue.serializer())

    /** Excuses a student from the quiz (a gradebook override on the quiz's column). */
    suspend fun excuse(classId: String, quizId: String, memberId: String, reason: String): ApiResult<Unit> =
        http.send("PUT", "app/classes/${enc(classId)}/gradebook/columns/${enc(quizId)}/overrides/${enc(memberId)}", OverrideBody(null, true, reason), OverrideBody.serializer(), null)

    suspend fun unexcuse(classId: String, quizId: String, memberId: String): ApiResult<Unit> =
        http.sendEmpty("DELETE", "app/classes/${enc(classId)}/gradebook/columns/${enc(quizId)}/overrides/${enc(memberId)}", null)

    companion object {
        val QUIZ_ERRORS = mapOf(
            "invalid_title" to online.kourassa.app.R.string.quizzes_error_title,
            "invalid_window" to online.kourassa.app.R.string.quizzes_error_window,
            "invalid_time_limit" to online.kourassa.app.R.string.quizzes_error_timeLimit,
            "invalid_attempts" to online.kourassa.app.R.string.quizzes_error_attempts,
            "invalid_category" to online.kourassa.app.R.string.quizzes_error_category,
            "invalid_items" to online.kourassa.app.R.string.quizzes_error_items,
            "invalid_points" to online.kourassa.app.R.string.quizzes_error_points,
            "too_many_items" to online.kourassa.app.R.string.quizzes_error_tooManyItems,
            "too_many" to online.kourassa.app.R.string.quizzes_error_tooMany,
            "no_questions" to online.kourassa.app.R.string.quizzes_error_noQuestions,
            "quiz_locked" to online.kourassa.app.R.string.quizzes_error_locked,
            "already_published" to online.kourassa.app.R.string.quizzes_error_locked,
            "not_open" to online.kourassa.app.R.string.quizzes_error_locked,
            "invalid_extension" to online.kourassa.app.R.string.quizzes_error_extension,
            "invalid_review_mode" to online.kourassa.app.R.string.quizzes_error_reviewMode,
            "not_found" to online.kourassa.app.R.string.quizzes_error_gone,
            "class_read_only" to online.kourassa.app.R.string.class_error_readOnly,
        )

        val ANSWER_ERRORS = mapOf(
            "invalid_points" to online.kourassa.app.R.string.review_error_points,
            "points_mismatch" to online.kourassa.app.R.string.review_error_points,
            "invalid_comment" to online.kourassa.app.R.string.grader_error_comment,
            "invalid_rubric_comment" to online.kourassa.app.R.string.grader_error_criterionComment,
            "invalid_rubric_points" to online.kourassa.app.R.string.grader_error_override,
            "invalid_rubric_scores" to online.kourassa.app.R.string.grader_error_scores,
            "no_rubric" to online.kourassa.app.R.string.qgrader_error_rubricChanged,
            "rubric_changed" to online.kourassa.app.R.string.qgrader_error_rubricChanged,
            "attempt_open" to online.kourassa.app.R.string.review_error_open,
            "not_manual" to online.kourassa.app.R.string.review_error_notManual,
            "not_found" to online.kourassa.app.R.string.review_error_gone,
            "class_read_only" to online.kourassa.app.R.string.class_error_readOnly,
        )
    }
}
