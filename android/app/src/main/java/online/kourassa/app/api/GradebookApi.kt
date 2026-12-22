package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

// A class's gradebook (web workspace/gradebook-api.ts): students × columns, each cell on 20.

@Serializable
data class BookCell(
    val status: String = "pending",
    val value: Double? = null,
    val points: Double? = null,
    val overridden: Boolean = false,
    val raw: Double? = null,
    val reason: String? = null,
    val counts: Double? = null,
    @SerialName("to_grade") val toGrade: Boolean = false,
    val dropped: Boolean = false,
    val outside: Boolean = false,
)

@Serializable
data class BookColumn(
    val id: String,
    val kind: String = "manual",
    val title: String = "",
    @SerialName("category_id") val categoryId: String? = null,
    @SerialName("replaces_id") val replacesId: String? = null,
    @SerialName("max_points") val maxPoints: Double = 20.0,
    val state: String = "open",
    @SerialName("closes_at") val closesAt: String? = null,
    @SerialName("published_at") val publishedAt: String? = null,
    @SerialName("final_at") val finalAt: String? = null,
    @SerialName("lab_id") val labId: String? = null,
    @SerialName("written_exam") val writtenExam: Boolean = false,
    val presentation: Boolean = false,
    val graded: Int = 0,
    val mean: Double? = null,
    @SerialName("to_grade") val toGrade: Int = 0,
    val excluded: Boolean = false,
    val missing: Int = 0,
    val pending: Int = 0,
    val readiness: String = "pending",
) {
    /** Typed grades go in a manual column that no lab, exam or presentation feeds. */
    val typed: Boolean get() = kind == "manual" && labId == null && !presentation
}

@Serializable
data class BookStudent(
    @SerialName("member_id") val memberId: String,
    val name: String = "",
    @SerialName("group_ids") val groupIds: List<String> = emptyList(),
    val cells: List<BookCell> = emptyList(),
    val averages: List<Double?> = emptyList(),
    val final: Double? = null,
    @SerialName("final_rounded") val finalRounded: Double? = null,
    val passed: Boolean? = null,
)

@Serializable
data class BookCategory(val id: String, val name: String = "", val weight: Double = 0.0, val position: Int = 0, @SerialName("drop_lowest") val dropLowest: Int = 0)

@Serializable
data class BookRules(val scale: Double = 20.0, @SerialName("pass_mark") val passMark: Double = 10.0)

@Serializable
data class BookSummary(
    val students: Int = 0,
    @SerialName("class_average") val classAverage: Double? = null,
    @SerialName("with_final") val withFinal: Int = 0,
    val validated: Int = 0,
    @SerialName("to_grade") val toGrade: Int = 0,
    val drafts: Int = 0,
    val ready: Int = 0,
    val provisional: Int = 0,
)

@Serializable
data class Gradebook(
    val rules: BookRules = BookRules(),
    val categories: List<BookCategory> = emptyList(),
    val columns: List<BookColumn> = emptyList(),
    val students: List<BookStudent> = emptyList(),
    val summary: BookSummary = BookSummary(),
)

@Serializable
data class CellAnswer(
    val student: BookStudent,
    val column: BookColumn,
    @SerialName("column_ids") val columnIds: List<String> = emptyList(),
    val summary: BookSummary = BookSummary(),
)

@Serializable
private data class ValueBody(val value: Double?)

@Serializable
data class OverrideInput(val value: Double?, val excused: Boolean, val reason: String)

@Serializable
private data class Ids(@SerialName("assessment_ids") val ids: List<String>, @SerialName("confirm_ungraded") val confirmUngraded: Boolean? = null)

@Serializable
data class ColumnInput(
    val title: String,
    @SerialName("category_id") val categoryId: String?,
    @SerialName("max_points") val maxPoints: Double,
    @SerialName("closes_at") val closesAt: String?,
)

class GradebookApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")
    private fun root(classId: String) = "app/classes/${enc(classId)}/gradebook"
    private fun column(classId: String, id: String) = "${root(classId)}/columns/${enc(id)}"

    suspend fun book(classId: String): ApiResult<Gradebook> = http.get(root(classId), Gradebook.serializer())

    suspend fun setGrade(classId: String, columnId: String, memberId: String, value: Double?): ApiResult<CellAnswer> =
        http.send("PUT", "${column(classId, columnId)}/grades/${enc(memberId)}", ValueBody(value), ValueBody.serializer(), CellAnswer.serializer())

    suspend fun setOverride(classId: String, columnId: String, memberId: String, input: OverrideInput): ApiResult<CellAnswer> =
        http.send("PUT", "${column(classId, columnId)}/overrides/${enc(memberId)}", input, OverrideInput.serializer(), CellAnswer.serializer())

    suspend fun removeOverride(classId: String, columnId: String, memberId: String): ApiResult<CellAnswer> =
        http.sendEmpty("DELETE", "${column(classId, columnId)}/overrides/${enc(memberId)}", CellAnswer.serializer())

    /** publish, unpublish, finalize or unfinalize the given columns; the answer is the whole gradebook. */
    suspend fun act(classId: String, action: String, ids: List<String>, confirmUngraded: Boolean = false): ApiResult<Gradebook> =
        http.send("POST", "${root(classId)}/$action", Ids(ids, if (confirmUngraded) true else null), Ids.serializer(), Gradebook.serializer())

    suspend fun createColumn(classId: String, input: ColumnInput): ApiResult<Gradebook> =
        http.send("POST", "${root(classId)}/columns", input, ColumnInput.serializer(), Gradebook.serializer())

    fun exportPath(classId: String, format: String, lang: String) = "/${root(classId)}/export?format=$format&lang=$lang"

    companion object {
        /** [book] with one cell's answer merged in (as the web's patch); null when it no longer lines up. */
        fun merge(book: Gradebook, a: CellAnswer): Gradebook? {
            if (book.columns.map { it.id } != a.columnIds || book.students.none { it.memberId == a.student.memberId }) return null
            return book.copy(
                columns = book.columns.map { if (it.id == a.column.id) a.column else it },
                students = book.students.map { if (it.memberId == a.student.memberId) a.student else it },
                summary = a.summary,
            )
        }

        val ERRORS = mapOf(
            "invalid_title" to online.kourassa.app.R.string.gradebook_error_title,
            "invalid_max_points" to online.kourassa.app.R.string.gradebook_error_points,
            "invalid_category" to online.kourassa.app.R.string.gradebook_error_category,
            "invalid_closes_at" to online.kourassa.app.R.string.gradebook_error_date,
            "invalid_value" to online.kourassa.app.R.string.gradebook_error_value,
            "invalid_reason" to online.kourassa.app.R.string.gradebook_error_reason,
            "invalid_override" to online.kourassa.app.R.string.gradebook_error_value,
            "grades_above_max" to online.kourassa.app.R.string.gradebook_error_gradesAboveMax,
            "invalid_columns" to online.kourassa.app.R.string.gradebook_error_gone,
            "ungraded_work" to online.kourassa.app.R.string.gradebook_error_ungradedWork,
            "lab_column" to online.kourassa.app.R.string.gradebook_error_labColumn,
            "presentation_column" to online.kourassa.app.R.string.gradebook_error_presentationColumn,
            "too_many" to online.kourassa.app.R.string.gradebook_error_tooMany,
            "class_read_only" to online.kourassa.app.R.string.class_error_readOnly,
        )
    }
}
