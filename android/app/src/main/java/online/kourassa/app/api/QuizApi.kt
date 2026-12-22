package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.longOrNull
import online.kourassa.app.realtime.Realtime

// A student's quizzes (docs/specs/attempts.md), as the web's
// student-quizzes-api.ts reads them: the list, an attempt to take, answers
// saved over the socket (attempt.answer_save), the submit, the results and
// the review.

@Serializable
data class Choice(val id: String, val text: String = "")

@Serializable
data class ClozeBlank(val kind: String = "text", val options: List<Choice> = emptyList())

@Serializable
data class MyQuiz(
    val id: String,
    val title: String = "",
    val state: String = "open",
    @SerialName("opens_at") val opensAt: String? = null,
    @SerialName("closes_at") val closesAt: String? = null,
    @SerialName("extension_minutes") val extensionMinutes: Int = 0,
    @SerialName("time_limit_minutes") val timeLimitMinutes: Int? = null,
    @SerialName("max_attempts") val maxAttempts: Int = 1,
    @SerialName("attempts_used") val attemptsUsed: Int = 0,
    val questions: Int = 0,
    @SerialName("attempt_id") val attemptId: String? = null,
    @SerialName("attempt_deadline_at") val attemptDeadlineAt: String? = null,
)

@Serializable
private data class MyQuizzes(val quizzes: List<MyQuiz> = emptyList(), @SerialName("server_time") val serverTime: String? = null)

@Serializable
data class AttemptQuestion(
    @SerialName("question_id") val questionId: String,
    val position: Int = 0,
    val kind: String,
    @SerialName("prompt_md") val promptMd: String = "",
    val points: Double = 0.0,
    val choices: List<Choice> = emptyList(),
    val blanks: Int = 0,
    val words: List<Choice> = emptyList(),
    val premises: List<Choice> = emptyList(),
    val responses: List<Choice> = emptyList(),
    val items: List<Choice> = emptyList(),
    val cloze: List<ClozeBlank> = emptyList(),
    @SerialName("max_words") val maxWords: Int = 0,
    val language: String = "",
)

@Serializable
data class SavedAnswer(@SerialName("question_id") val questionId: String, val rev: Long = 0, val answer: JsonElement? = null)

@Serializable
data class Attempt(
    val id: String,
    @SerialName("quiz_id") val quizId: String = "",
    @SerialName("class_id") val classId: String = "",
    val title: String = "",
    @SerialName("attempt_no") val attemptNo: Int = 1,
    @SerialName("max_attempts") val maxAttempts: Int = 1,
    val state: String = "in_progress",
    val navigation: String = "free",
    @SerialName("started_at") val startedAt: String? = null,
    @SerialName("deadline_at") val deadlineAt: String? = null,
    @SerialName("submitted_at") val submittedAt: String? = null,
    @SerialName("server_time") val serverTime: String? = null,
    val questions: List<AttemptQuestion> = emptyList(),
    val answers: List<SavedAnswer> = emptyList(),
)

@Serializable
private data class AttemptResponse(val attempt: Attempt)

@Serializable
private data class SubmitBody(val revs: Map<String, Long>)

@Serializable
data class QuizResult(
    @SerialName("quiz_id") val quizId: String,
    val title: String = "",
    val attempts: Int = 0,
    val grading: Int = 0,
    val released: Boolean = false,
    val score: Double? = null,
    val override: Double? = null,
    val excused: Boolean = false,
    val scale: Double = 20.0,
    @SerialName("submitted_at") val submittedAt: String? = null,
    val review: Boolean = false,
)

@Serializable
private data class Results(val results: List<QuizResult> = emptyList())

@Serializable
data class ClozeKey(val accepted: List<String> = emptyList(), val correct: String? = null)

@Serializable
data class ReviewKey(
    val correct: List<String> = emptyList(),
    val value: Boolean? = null,
    val number: Double? = null,
    val tolerance: Double? = null,
    val accepted: List<String> = emptyList(),
    val blanks: List<String> = emptyList(),
    val pairs: Map<String, String> = emptyMap(),
    val order: List<String> = emptyList(),
    val cloze: List<ClozeKey> = emptyList(),
)

@Serializable
data class ReviewItem(
    @SerialName("question_id") val questionId: String,
    val position: Int = 0,
    val kind: String,
    @SerialName("prompt_md") val promptMd: String = "",
    val points: Double = 0.0,
    val choices: List<Choice> = emptyList(),
    val words: List<Choice> = emptyList(),
    val premises: List<Choice> = emptyList(),
    val responses: List<Choice> = emptyList(),
    val items: List<Choice> = emptyList(),
    val cloze: List<ClozeBlank> = emptyList(),
    val answer: JsonElement? = null,
    val earned: Double? = null,
    val comment: String = "",
    val key: ReviewKey? = null,
)

@Serializable
data class ReviewAttempt(
    val id: String,
    @SerialName("attempt_no") val attemptNo: Int = 1,
    val state: String = "",
    @SerialName("submitted_at") val submittedAt: String? = null,
    val score: Double? = null,
    val questions: List<ReviewItem> = emptyList(),
)

@Serializable
data class StudentReview(
    @SerialName("quiz_id") val quizId: String = "",
    val title: String = "",
    val mode: String = "answers",
    val attempts: List<ReviewAttempt> = emptyList(),
)

@Serializable
private data class ReviewResponse(val review: StudentReview)

/** The outcome of one answer save: the stored rev, or the server's refusal code; null: no answer (offline, timeout). */
sealed interface SaveOutcome {
    data class Saved(val rev: Long) : SaveOutcome
    data class Refused(val code: String) : SaveOutcome
    data object Offline : SaveOutcome
}

class QuizApi(private val http: Http, private val realtime: Realtime) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")

    suspend fun quizzes(classId: String): ApiResult<List<MyQuiz>> =
        http.get("app/me/classes/${enc(classId)}/quizzes", MyQuizzes.serializer()).map { it.quizzes }

    /** Starts an attempt, or resumes the one in progress. */
    suspend fun start(classId: String, quizId: String): ApiResult<Attempt> =
        http.sendEmpty("POST", "app/me/classes/${enc(classId)}/quizzes/${enc(quizId)}/attempts", AttemptResponse.serializer()).map { it.attempt }

    suspend fun attempt(id: String): ApiResult<Attempt> = http.get("app/attempts/${enc(id)}", AttemptResponse.serializer()).map { it.attempt }

    suspend fun submit(id: String, revs: Map<String, Long>): ApiResult<Attempt> =
        http.send("POST", "app/attempts/${enc(id)}/submit", SubmitBody(revs), SubmitBody.serializer(), AttemptResponse.serializer()).map { it.attempt }

    suspend fun results(classId: String): ApiResult<List<QuizResult>> =
        http.get("app/me/classes/${enc(classId)}/quiz-results", Results.serializer()).map { it.results }

    suspend fun review(classId: String, quizId: String): ApiResult<StudentReview> =
        http.get("app/me/classes/${enc(classId)}/quizzes/${enc(quizId)}/review", ReviewResponse.serializer()).map { it.review }

    /** attempt.answer_save over the socket: the only way an answer is saved (docs/specs/attempts.md). */
    suspend fun save(attemptId: String, questionId: String, rev: Long, answer: JsonElement?): SaveOutcome {
        val data = buildJsonObject {
            put("attempt_id", JsonPrimitive(attemptId))
            put("question_id", JsonPrimitive(questionId))
            put("rev", JsonPrimitive(rev))
            put("answer", answer ?: JsonNull)
        }
        val ack = realtime.request(ANSWER_SAVE, data) ?: return SaveOutcome.Offline
        return parseAck(ack)
    }

    companion object {
        const val ANSWER_SAVE = "attempt.answer_save"

        fun parseAck(ack: JsonObject): SaveOutcome {
            val ok = (ack["ok"] as? JsonPrimitive)?.contentOrNull == "true"
            if (!ok) {
                val code = runCatching { (ack["error"]?.jsonObject?.get("code") as? JsonPrimitive)?.contentOrNull }.getOrNull()
                return SaveOutcome.Refused(code ?: "internal")
            }
            val rev = runCatching { (ack["data"]?.jsonObject?.get("rev") as? JsonPrimitive)?.longOrNull }.getOrNull() ?: 0L
            return SaveOutcome.Saved(rev)
        }
    }
}
