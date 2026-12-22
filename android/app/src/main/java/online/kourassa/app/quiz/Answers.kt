package online.kourassa.app.quiz

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull

/** Reading and building answers in the shapes the server checks (backend attempts/answers.go). */
object Answers {
    /** Essay limit without max_words (the server's). */
    const val ESSAY_WORDS = 1500
    const val TEXT_MAX = 200
    const val LONG_MAX = 15_000

    fun text(a: JsonElement?): String = (a as? JsonPrimitive)?.takeIf { it.isString }?.contentOrNull.orEmpty()

    fun list(a: JsonElement?): List<String> = (a as? JsonArray)?.map { (it as? JsonPrimitive)?.contentOrNull.orEmpty() }.orEmpty()

    fun map(a: JsonElement?): Map<String, String> =
        (a as? JsonObject)?.mapNotNull { (k, v) -> (v as? JsonPrimitive)?.contentOrNull?.let { k to it } }?.toMap().orEmpty()

    fun ofText(s: String): JsonElement = if (s.isEmpty()) JsonNull else JsonPrimitive(s)

    fun ofList(l: List<String>): JsonElement = JsonArray(l.map { JsonPrimitive(it) })

    /** Blanks (word bag, cloze): null when every blank is empty. */
    fun ofBlanks(l: List<String>): JsonElement = if (l.all { it.isEmpty() }) JsonNull else ofList(l)

    fun ofMap(m: Map<String, String>): JsonElement = if (m.isEmpty()) JsonNull else JsonObject(m.mapValues { JsonPrimitive(it.value) })

    fun words(s: String): Int = s.trim().split(Regex("""\s+""")).count { it.isNotEmpty() }

    /** Whether the question counts as answered (the map and the confirm count it). */
    fun answered(kind: String, a: JsonElement?): Boolean = when {
        a == null || a is JsonNull -> false
        kind == "matching" -> map(a).isNotEmpty()
        kind == "ordering" -> a is JsonArray
        a is JsonArray -> list(a).any { it.isNotEmpty() }
        else -> text(a).isNotBlank()
    }

    /** Word-bag blanks: the highest [[n]] marker (or [declared] when the server sends it). */
    fun blankCount(prompt: String, declared: Int): Int {
        if (declared > 0) return declared
        return Regex("""\[\[(\d{1,2})]]""").findAll(prompt).maxOfOrNull { it.groupValues[1].toInt() } ?: 0
    }

    /** The prompt with each blank marker shown as a bold [n], for the fields under it. */
    fun labelBlanks(prompt: String, kind: String): String = when (kind) {
        "word_bag" -> prompt.replace(Regex("""\[\[(\d{1,2})]]""")) { " **[${it.groupValues[1]}]** " }
        "cloze" -> prompt.replace(Regex("""(?<!\\)\{\{(\d{1,2})}}""")) { " **[${it.groupValues[1]}]** " }
        else -> prompt
    }

    /** "12:05" or "1:02:05", in Latin digits (a timer reads the same in every language). */
    fun clock(ms: Long): String {
        val s = maxOf(0L, (ms + 999) / 1000)
        val h = s / 3600
        val m = (s % 3600) / 60
        val sec = s % 60
        val mm = if (h > 0) m.toString().padStart(2, '0') else m.toString()
        return (if (h > 0) "$h:" else "") + mm + ":" + sec.toString().padStart(2, '0')
    }
}
