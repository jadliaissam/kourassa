package online.kourassa.app.survey

import java.math.BigDecimal
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import online.kourassa.app.api.FormQuestion
import online.kourassa.app.api.SurveyForm

/**
 * A survey's form as a student fills it (web pages/survey-form.ts and
 * survey-answers.ts): the show/hide rules, the answers' starting values and
 * the body sent to the server. The server checks every answer; the app only
 * asks for the required ones before a page moves on.
 */
object SurveyLogic {
    private val NUMERIC = setOf("number", "rating", "slider")

    fun all(form: SurveyForm): List<FormQuestion> = form.pages.flatMap { it.questions }

    private fun types(form: SurveyForm) = all(form).associate { it.key to it.type }

    fun empty(v: JsonElement?): Boolean = when (v) {
        null, JsonNull -> true
        is JsonPrimitive -> v.isString && v.content.isEmpty()
        is JsonArray -> v.isEmpty()
        is JsonObject -> v.isEmpty()
    }

    /** web blank(): nothing typed or picked (an "other" with text counts). */
    fun blank(v: JsonElement?): Boolean = when (v) {
        null, JsonNull -> true
        is JsonPrimitive -> v.isString && v.content.isBlank()
        is JsonArray -> v.isEmpty()
        is JsonObject -> if ("values" in v) ((v["values"] as? JsonArray)?.isEmpty() ?: true) && v["other"] == null else v.isEmpty()
    }

    /** Whether a rule shows its target (no rule: shown). */
    fun shown(rule: JsonElement?, answers: Map<String, JsonElement>, types: Map<String, String>): Boolean {
        val r = rule as? JsonObject ?: return true
        val hit = compare(r["when"] as? JsonObject ?: return true, answers, types)
        return if ((r["action"] as? JsonPrimitive)?.contentOrNull == "show") hit else !hit
    }

    private fun num(e: JsonElement?): Double? = (e as? JsonPrimitive)?.contentOrNull?.trim()?.replace(',', '.')?.toDoubleOrNull()

    private fun compare(c: JsonObject, answers: Map<String, JsonElement>, types: Map<String, String>): Boolean {
        (c["all"] as? JsonArray)?.let { list -> return list.all { (it as? JsonObject)?.let { x -> compare(x, answers, types) } ?: false } }
        (c["any"] as? JsonArray)?.let { list -> return list.any { (it as? JsonObject)?.let { x -> compare(x, answers, types) } ?: false } }
        val key = (c["question"] as? JsonPrimitive)?.contentOrNull.orEmpty()
        val op = (c["op"] as? JsonPrimitive)?.contentOrNull.orEmpty()
        val v = answers[key]
        val want = c["value"]
        when (op) {
            "is_empty" -> return empty(v)
            "is_not_empty" -> return !empty(v)
        }
        if (empty(v)) return op == "not_equals" || op == "not_in" || op == "not_contains"
        val numeric = types[key] in NUMERIC
        fun same(a: JsonElement?, b: JsonElement?): Boolean =
            if (numeric) num(a) != null && num(a) == num(b) else a == b
        return when (op) {
            "equals" -> same(v, want)
            "not_equals" -> !same(v, want)
            "in" -> (want as? JsonArray)?.any { same(v, it) } ?: false
            "not_in" -> !((want as? JsonArray)?.any { same(v, it) } ?: false)
            "contains" -> (v as? JsonArray)?.any { it == want } ?: false
            "not_contains" -> !((v as? JsonArray)?.any { it == want } ?: false)
            "gt", "gte", "lt", "lte" -> {
                val d = if (numeric) {
                    val a = num(v) ?: return false
                    val b = num(want) ?: return false
                    a.compareTo(b)
                } else {
                    val a = (v as? JsonPrimitive)?.contentOrNull ?: return false
                    val b = (want as? JsonPrimitive)?.contentOrNull ?: return false
                    a.compareTo(b)
                }
                when (op) { "gt" -> d > 0; "gte" -> d >= 0; "lt" -> d < 0; else -> d <= 0 }
            }
            else -> false
        }
    }

    /** The questions shown now, page by page (a hidden page shows none). */
    fun visiblePages(form: SurveyForm, answers: Map<String, JsonElement>): List<Pair<Int, List<FormQuestion>>> {
        val ty = types(form)
        return form.pages.mapIndexedNotNull { i, p ->
            if (!shown(p.logic, answers, ty)) null else i to p.questions.filter { shown(it.logic, answers, ty) }
        }
    }

    fun visible(form: SurveyForm, answers: Map<String, JsonElement>): List<FormQuestion> = visiblePages(form, answers).flatMap { it.second }

    /** The values the form starts with: the questions' defaults. */
    fun defaults(form: SurveyForm): Map<String, JsonElement> {
        val out = LinkedHashMap<String, JsonElement>()
        for (q in all(form)) {
            val v = q.defaultValue
            if (v.isNullOrEmpty() || q.type == "statement") continue
            out[q.key] = when (q.type) {
                "yes_no" -> JsonPrimitive(v == "yes")
                "rating", "slider" -> v.toBigDecimalOrNull()?.let { JsonPrimitive(it) } ?: JsonPrimitive(v)
                "multiple_choice" -> JsonArray(listOf(JsonPrimitive(v)))
                else -> JsonPrimitive(v)
            }
        }
        return out
    }

    /** A saved answer set, keeping only the form's questions. */
    fun fromServer(form: SurveyForm, saved: JsonObject?): Map<String, JsonElement> {
        val keys = all(form).map { it.key }.toSet()
        return saved.orEmpty().filterKeys { it in keys }
    }

    /** The required questions left blank among [questions]. */
    fun missing(questions: List<FormQuestion>, answers: Map<String, JsonElement>): List<String> =
        questions.filter { it.type != "statement" && it.required && blank(answers[it.key]) }.map { it.key }

    /** The body of a draft or a submit: the shown, non-blank answers, numbers as numbers. */
    fun payload(form: SurveyForm, answers: Map<String, JsonElement>): JsonObject {
        val out = LinkedHashMap<String, JsonElement>()
        for (q in visible(form, answers)) {
            val v = answers[q.key]
            if (q.type == "statement" || blank(v)) continue
            out[q.key] = when (q.type) {
                "number", "slider", "rating" -> {
                    val lit = (v as? JsonPrimitive)?.contentOrNull?.trim()?.replace(',', '.').orEmpty()
                    if (Regex("""^-?\d+(\.\d+)?$""").matches(lit)) JsonPrimitive(BigDecimal(lit)) else JsonPrimitive(lit)
                }
                "likert" -> {
                    val m = (v as? JsonObject)?.filterValues { (it as? JsonPrimitive)?.contentOrNull?.isNotEmpty() == true }.orEmpty()
                    if (m.isEmpty()) continue
                    JsonObject(m)
                }
                else -> v!!
            }
        }
        return JsonObject(out)
    }

    /** The {n}, {min} and {max} of a refusal's message, from the question's settings. */
    fun params(q: FormQuestion, code: String): Array<Pair<String, Any?>> {
        val s = q.settings
        fun str(name: String) = (s[name] as? JsonPrimitive)?.contentOrNull
        val n = when (code) {
            "too_short" -> str("min_length")
            "too_long" -> str("max_length") ?: "10000"
            "too_many_decimals" -> str("decimals")
            "too_small", "too_early" -> str("min")
            "too_large", "too_late" -> str("max")
            "step_mismatch" -> str("step") ?: "1"
            "too_few_choices" -> str("min_count")
            "too_many_choices" -> str("max_count")
            else -> null
        }
        val min = str("min") ?: if (q.type == "rating") "1" else ""
        val max = str("max") ?: if (q.type == "rating") "5" else ""
        return arrayOf("n" to n.orEmpty(), "min" to min, "max" to max)
    }

    fun bool(e: JsonElement?): Boolean? = (e as? JsonPrimitive)?.takeIf { !it.isString }?.booleanOrNull
}
