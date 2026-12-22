package online.kourassa.app.grade

import online.kourassa.app.api.AttachedRubric
import online.kourassa.app.api.CriterionScore
import online.kourassa.app.api.GradeInput
import online.kourassa.app.api.RubricScores
import kotlin.math.abs
import kotlin.math.min
import kotlin.math.roundToLong

/** What is stored for a graded thing: the points (null: none), the comment, the rubric scores (null: plain points). */
data class Graded(val value: Double?, val comment: String, val rubricScores: RubricScores?)

/** The grader's form as the professor fills it (the web's GradeDraft). */
data class GradeDraft(
    val rubricMode: Boolean,
    val levels: Map<String, String> = emptyMap(),
    val overrides: Map<String, String> = emptyMap(),
    val notes: Map<String, String> = emptyMap(),
    val points: String = "",
    val comment: String = "",
    val touched: Boolean = false,
)

sealed interface GradePart {
    data object None : GradePart
    data class Points(val points: Double) : GradePart
    data class Rubric(val scores: RubricScores) : GradePart
}

data class Evaluation(
    val grade: GradePart,
    val pointsInvalid: Boolean = false,
    val overridesInvalid: List<String> = emptyList(),
    val scored: Int = 0,
    val criteria: Int = 0,
    val raw: Double? = null,
    val total: Double? = null,
    val incomplete: Boolean = false,
) {
    val invalid: Boolean get() = pointsInvalid || overridesInvalid.isNotEmpty()
}

/** The grading rules of the web's grader.ts, without the screen. */
object Grader {
    fun round2(n: Double) = (n * 100).roundToLong() / 100.0

    /** A number as typed (decimal comma or point, Arabic digits), or null. */
    fun numberOf(text: String): Double? {
        val s = buildString {
            for (ch in text) {
                when {
                    ch.isWhitespace() || ch == '\u066c' -> {}
                    ch in '\u0660'..'\u0669' -> append('0' + (ch - '\u0660'))
                    ch in '\u06f0'..'\u06f9' -> append('0' + (ch - '\u06f0'))
                    ch == ',' || ch == '\u066b' || ch == '\u060c' -> append('.')
                    else -> append(ch)
                }
            }
        }.replaceFirst(Regex("^\u2212"), "-")
        if (!Regex("^[+-]?(\\d+\\.?\\d*|\\.\\d+)$").matches(s)) return null
        return s.toDoubleOrNull()?.takeIf { it.isFinite() }
    }

    /** A grade over [max]: the number, null for empty, NaN when it is not a grade (the web's undefined). */
    fun entryOf(text: String, max: Double): Double? {
        if (text.isBlank()) return null
        val n = numberOf(text) ?: return Double.NaN
        return if (n >= 0 && n <= max && abs(n * 100 - (n * 100).roundToLong()) < 1e-6) n else Double.NaN
    }

    fun num(n: Double): String = if (n == n.roundToLong().toDouble()) n.roundToLong().toString() else round2(n).toString()

    fun stored(row: Graded): GradePart = when {
        row.rubricScores != null -> GradePart.Rubric(row.rubricScores)
        row.value != null -> GradePart.Points(row.value)
        else -> GradePart.None
    }

    fun initial(row: Graded, rubric: AttachedRubric?): GradeDraft {
        var d = GradeDraft(rubricMode = rubric != null, comment = row.comment)
        val scores = row.rubricScores
        if (scores != null && rubric != null) {
            d = d.copy(
                levels = scores.criteria.associate { it.criterionId to it.levelId },
                overrides = scores.criteria.associate { it.criterionId to (it.points?.let(::num) ?: "") },
                notes = scores.criteria.associate { it.criterionId to it.comment },
            )
        } else if (row.value != null) {
            d = d.copy(points = num(row.value), rubricMode = false)
        }
        return d
    }

    fun evaluate(d: GradeDraft, row: Graded, rubric: AttachedRubric?, max: Double): Evaluation {
        if (d.rubricMode && rubric != null) {
            var sum = 0.0
            var scored = 0
            val bad = mutableListOf<String>()
            val criteria = mutableListOf<CriterionScore>()
            for (c in rubric.criteria) {
                val text = d.overrides[c.id].orEmpty()
                val override = if (text.isBlank()) null else entryOf(text, c.max)
                if (override != null && override.isNaN()) bad += c.id
                val level = c.levels.firstOrNull { it.id == d.levels[c.id] } ?: continue
                scored++
                val o = override?.takeIf { !it.isNaN() }
                sum += o ?: level.points
                criteria += CriterionScore(c.id, level.id, o, d.notes[c.id].orEmpty())
            }
            val raw = if (scored > 0) round2(sum) else null
            val complete = scored == rubric.criteria.size
            val grade = if (d.touched && complete && bad.isEmpty()) GradePart.Rubric(RubricScores(rubric.sourceId, rubric.attachedAt, criteria)) else stored(row)
            return Evaluation(grade, false, bad, scored, rubric.criteria.size, raw, raw?.let { min(it, max) }, d.touched && !complete)
        }
        val p = entryOf(d.points, max)
        val invalid = p != null && p.isNaN()
        val total = p?.takeIf { !it.isNaN() }
        val grade = when {
            !d.touched || invalid -> stored(row)
            total == null -> GradePart.None
            else -> GradePart.Points(total)
        }
        return Evaluation(grade, invalid, raw = total, total = total)
    }

    fun body(e: Evaluation, d: GradeDraft): GradeInput = when (val g = e.grade) {
        is GradePart.Rubric -> GradeInput(comment = d.comment, rubricScores = g.scores)
        is GradePart.Points -> GradeInput(points = g.points, comment = d.comment)
        GradePart.None -> GradeInput(comment = d.comment)
    }

    private fun key(g: GradePart): String = when (g) {
        GradePart.None -> "none"
        is GradePart.Points -> "points:${round2(g.points)}"
        is GradePart.Rubric -> g.scores.criteria.sortedBy { it.criterionId }.joinToString("|") { "${it.criterionId},${it.levelId},${it.points?.let(::round2)},${clean(it.comment)}" }
    }

    fun clean(s: String) = s.replace(Regex("\r\n?"), "\n").trim()

    fun sameAsStored(e: Evaluation, d: GradeDraft, row: Graded) = key(e.grade) == key(stored(row)) && clean(d.comment) == clean(row.comment)
}
