package online.kourassa.app.ui.prof

import java.text.Normalizer
import online.kourassa.app.api.BankQuestion
import online.kourassa.app.api.ChoiceIn
import online.kourassa.app.api.ItemIn
import online.kourassa.app.api.PairIn
import online.kourassa.app.api.QuestionInput

// The question form's rules (web workspace/questions-api.ts, cloze.ts and
// pages/QuestionPage.tsx): the draft as typed, the body the server takes and
// the first thing it would refuse, so the form can say it before the request.

internal data class ChoiceDraft(val key: String, val id: String? = null, val text: String = "", val correct: Boolean = false)
internal data class TextRow(val key: String, val id: String? = null, val text: String = "")
internal data class PairRow(val key: String, val id: String? = null, val premise: String = "", val response: String = "")

/** The form as typed (web QuestionPage Draft). */
internal data class QDraft(
    val kind: String = "single",
    val prompt: String = "",
    val choices: List<ChoiceDraft> = listOf(ChoiceDraft("n1"), ChoiceDraft("n2")),
    val partial: Boolean = false,
    val value: Boolean? = null,
    val number: String = "",
    val tolerance: String = "0",
    val accepted: List<TextRow> = listOf(TextRow("a1")),
    val distractors: String = "",
    val pairs: List<PairRow> = listOf(PairRow("p1"), PairRow("p2")),
    val extras: String = "",
    val items: List<TextRow> = listOf(TextRow("i1"), TextRow("i2"), TextRow("i3")),
    val maxWords: String = "",
    val language: String = "python",
    val guidance: String = "",
    val points: String = "1",
    val tags: String = "",
)

/** One blank of a cloze prompt, as the server reads it. */
internal data class ClozeBlankInfo(val n: Int, val kind: String, val raw: String, val accepted: List<String>, val right: String, val wrong: List<String>, val error: String?)

/** What the server would refuse in a cloze prompt: code (unclosed, none, tooMany or a blank's error), with its blank or text. */
internal data class ClozeProblem(val code: String, val n: Int = 0, val near: String = "")

internal data class ClozeDraft(val blanks: List<ClozeBlankInfo>, val problem: ClozeProblem?)

internal object QuestionRules {
    val KINDS = listOf("single", "multiple", "true_false", "numeric", "short_text", "word_bag", "matching", "ordering", "cloze", "essay", "code")

    /** A code question's languages with their names; plaintext is named by questions_language_plaintext. */
    val CODE_LANGUAGES = listOf(
        "python" to "Python", "java" to "Java", "c" to "C", "cpp" to "C++", "csharp" to "C#", "javascript" to "JavaScript", "typescript" to "TypeScript",
        "php" to "PHP", "sql" to "SQL", "bash" to "Bash", "go" to "Go", "rust" to "Rust", "kotlin" to "Kotlin", "r" to "R", "matlab" to "MATLAB",
        "haskell" to "Haskell", "ocaml" to "OCaml", "prolog" to "Prolog", "plaintext" to "",
    )

    const val PROMPT_MAX = 20000
    const val CHOICES_MIN = 2
    const val CHOICES_MAX = 10
    const val CHOICE_TEXT_MAX = 500
    const val TAGS_MAX = 10
    const val TAG_MAX = 40
    const val POINTS_MAX = 100.0
    const val ACCEPTED_MAX = 10
    const val ANSWER_TEXT_MAX = 200
    const val NUMBER_MAX = 1e12
    const val BLANKS_MAX = 20
    const val DISTRACTORS_MAX = 20
    const val PAIRS_MIN = 2
    const val PAIRS_MAX = 10
    const val MATCH_DISTRACTORS_MAX = 5
    const val ITEMS_MIN = 3
    const val ITEMS_MAX = 10
    const val PART_MAX = 300
    const val WORD_MAX = 60
    const val MAX_WORDS = 1500
    const val GUIDANCE_MAX = 5000
    const val CLOZE_BLANKS_MAX = 20
    const val WRONG_OPTIONS_MAX = 9
    const val OPTION_MAX = 100
    const val CLOZE_ACCEPTED_MAX = 10
    const val CLOZE_ANSWER_MAX = 200

    fun isManual(kind: String) = kind == "essay" || kind == "code"

    private fun len(s: String) = s.codePointCount(0, s.length)
    private val hiddenRe = Regex("[\\p{Cc}\\p{Cf}]")
    fun hasHidden(s: String) = hiddenRe.containsMatchIn(s)
    private val spaces = Regex("\\s+")

    /** A premise, response or item as the server reads it: spaces trimmed and collapsed. */
    fun partText(s: String) = s.trim().replace(spaces, " ")

    /** "Tris, Chapitre 1" as tags: trimmed, each once (whatever the case). */
    fun parseTags(text: String): List<String> {
        val out = mutableListOf<String>()
        val seen = HashSet<String>()
        for (raw in text.split(',', '،')) {
            val tag = raw.trim().replace(spaces, " ")
            val k = tag.lowercase()
            if (tag.isEmpty() || !seen.add(k)) continue
            out += tag
        }
        return out
    }

    /** A number as typed: a decimal comma or point (or the Arabic ones), Latin or Arabic-Indic digits, a leading sign; null when it is not one. */
    fun numberOf(text: String): Double? {
        val b = StringBuilder()
        for (ch in text) {
            when {
                ch.isWhitespace() || ch == '\u066c' -> Unit
                ch in '\u0660'..'\u0669' -> b.append('0' + (ch - '\u0660'))
                ch in '\u06f0'..'\u06f9' -> b.append('0' + (ch - '\u06f0'))
                ch == ',' || ch == '\u066b' || ch == '\u060c' -> b.append('.')
                else -> b.append(ch)
            }
        }
        var s = b.toString()
        if (s.startsWith('\u2212')) s = "-" + s.substring(1)
        if (!Regex("^[+-]?(\\d+\\.?\\d*|\\.\\d+)$").matches(s)) return null
        return s.toDoubleOrNull()?.takeIf { it.isFinite() }
    }

    /** At most six decimals, as the server stores them. */
    private fun sixDecimals(n: Double) = Math.abs(n * 1e6 - Math.round(n * 1e6)) <= Math.max(1e-6, Math.abs(n * 1e6) * 1e-15)

    /** The extra responses written one per line, as the server would keep them (empty lines out). */
    fun extrasOf(text: String) = text.split(Regex("\\r?\\n")).map(::partText).filter { it.isNotEmpty() }

    private fun partOk(s: String) = s.isNotEmpty() && len(s) <= PART_MAX

    fun matchingProblem(pairs: List<PairRow>, extrasText: String): String? {
        if (pairs.size < PAIRS_MIN || pairs.size > PAIRS_MAX) return "pairs"
        val premises = pairs.map { partText(it.premise) }
        val responses = pairs.map { partText(it.response) }
        if ((premises + responses + extrasOf(extrasText)).any(::hasHidden)) return "hiddenChars"
        if (!(premises + responses).all(::partOk)) return "pairs"
        if (premises.toSet().size != premises.size || responses.toSet().size != responses.size) return "duplicatePairs"
        val unique = extrasOf(extrasText).distinct()
        if (unique.size > MATCH_DISTRACTORS_MAX || !unique.all(::partOk) || unique.any { it in responses }) return "matchExtras"
        return null
    }

    fun itemsProblem(items: List<TextRow>): String? {
        if (items.size < ITEMS_MIN || items.size > ITEMS_MAX) return "items"
        val texts = items.map { partText(it.text) }
        if (texts.any(::hasHidden)) return "hiddenChars"
        if (!texts.all(::partOk)) return "items"
        return if (texts.toSet().size != texts.size) "duplicateItems" else null
    }

    private fun wordOk(w: String) = w.isNotEmpty() && len(w) <= WORD_MAX && '[' !in w && ']' !in w

    /** What the server would refuse in a word-bag question (blanks or distractors), if anything. */
    fun wordBagProblem(authored: String, distractors: List<String>): String? {
        val right = mutableListOf<String>()
        var problem: String? = null
        for (m in Regex("\\[\\[([^\\[\\]\\n]*)\\]\\]").findAll(authored)) {
            val w = m.groupValues[1].trim().replace(spaces, " ")
            if (!wordOk(w)) problem = "blanks"
            right += w
        }
        if (right.isEmpty() || right.size > BLANKS_MAX) problem = "blanks"
        val extra = mutableListOf<String>()
        for (d in distractors.map { it.trim().replace(spaces, " ") }.filter { it.isNotEmpty() }) {
            if (!wordOk(d) || d in right) problem = problem ?: "distractors"
            if (d !in extra) extra += d
        }
        if (extra.size > DISTRACTORS_MAX) problem = problem ?: "distractors"
        return problem
    }

    /** The first lines of a prompt as one line of text: Markdown marks and images taken out (web excerptText). */
    fun excerptText(md: String): String = md
        .replace(Regex("\\[\\[\\d{1,2}\\]\\]|\\{\\{\\d{1,2}\\}\\}"), "…")
        .replace(Regex("\\{\\{\\d{0,2}\\}?$"), "…")
        .replace(Regex("!\\[[^\\]]*\\]\\([^)]*\\)(?:\\{width=\\d{1,5} height=\\d{1,5}\\})?"), " ")
        .replace(Regex("\\[([^\\]]*)\\]\\([^)]*\\)"), "$1")
        .replace(Regex("```\\w*"), " ")
        .replace(Regex("[*_`#>]"), "")
        .replace(spaces, " ")
        .trim()

    // Cloze (web workspace/cloze.ts, backend questions/cloze.go).

    private val ARABIC_LETTERS = mapOf("ٱ" to "ا", "ى" to "ي", "ی" to "ي", "ة" to "ه", "ک" to "ك")
    private val trailing = Regex("[ .!،؛;:]+$")
    private val markRe = Regex("\\p{Mn}")
    private val letterOrDigit = Regex("[\\p{L}\\p{Nd}]")
    private val formatRe = Regex("\\p{Cf}")
    private val controlRe = Regex("\\p{Cc}")

    /** The form in which two typed answers are compared (backend questions.Normalize). */
    fun normalizeAnswer(s: String): String {
        val before = s.replace(Regex("[´′]"), "'").replace(Regex("[œŒ]"), "oe").replace(Regex("[æÆ]"), "ae").replace(Regex("[ßẞ]"), "ss")
        val out = StringBuilder()
        var space = false
        var base = ""
        val nfkd = Normalizer.normalize(before, Normalizer.Form.NFKD)
        var i = 0
        while (i < nfkd.length) {
            val cp = nfkd.codePointAt(i)
            i += Character.charCount(cp)
            val ch = String(Character.toChars(cp))
            if (markRe.matches(ch)) {
                if (base.isNotEmpty() && !letterOrDigit.matches(base)) out.append(ch)
                continue
            }
            if (formatRe.matches(ch) || ch == "ـ") continue
            if (ch.isBlank() || controlRe.matches(ch)) {
                space = true
                base = ""
                continue
            }
            if (space && out.isNotEmpty()) out.append(' ')
            space = false
            var r = ARABIC_LETTERS[ch] ?: ch
            val c0 = r[0]
            r = when {
                r.length == 1 && c0 in '٠'..'٩' -> ('0' + (c0 - '٠')).toString()
                r.length == 1 && c0 in '۰'..'۹' -> ('0' + (c0 - '۰')).toString()
                r.length == 1 && c0 in "’‘ʼ`" -> "'"
                r.length == 1 && c0 in "‐‑‒–—−" -> "-"
                else -> r
            }
            r = r.lowercase()
            out.append(r)
            base = r
        }
        return out.toString().replace(trailing, "")
    }

    private data class Segment(val text: String, val blank: Boolean)

    private fun collapse(s: String) = s.trim().split(spaces).filter { it.isNotEmpty() }.joinToString(" ")

    private fun parseBlank(n: Int, raw: String): ClozeBlankInfo {
        val info = ClozeBlankInfo(n, "text", raw, emptyList(), "", emptyList(), null)
        if (hasHidden(raw)) return info.copy(error = "hidden")
        if ('{' in raw || '}' in raw) return info.copy(error = "braces")
        val parts = raw.split('|').map(::collapse)
        if (parts.any { it.isEmpty() }) return info.copy(error = "empty")
        if (parts.none { it.startsWith('~') }) {
            val seen = HashSet<String>()
            val accepted = mutableListOf<String>()
            for (a in parts) {
                val norm = normalizeAnswer(a)
                if (len(a) > CLOZE_ANSWER_MAX || norm.isEmpty()) return info.copy(error = "answerLength")
                if (seen.add(norm)) accepted += a
            }
            return info.copy(accepted = accepted, error = if (accepted.size > CLOZE_ACCEPTED_MAX) "manyAnswers" else null)
        }
        val seen = HashSet<String>()
        var right = ""
        val wrong = mutableListOf<String>()
        val list = info.copy(kind = "list")
        for (part in parts) {
            val isWrong = part.startsWith('~')
            val p = if (isWrong) collapse(part.substring(1)) else part
            val norm = normalizeAnswer(p)
            if (p.isEmpty() || norm.isEmpty() || len(p) > OPTION_MAX) return list.copy(error = "option")
            if (!seen.add(norm)) return list.copy(error = "optionTwice")
            if (isWrong) wrong += p else if (right.isNotEmpty()) return list.copy(error = "twoRight") else right = p
        }
        val error = when {
            right.isEmpty() -> "noRight"
            wrong.isEmpty() -> "noWrong"
            wrong.size > WRONG_OPTIONS_MAX -> "manyWrong"
            else -> null
        }
        return list.copy(right = right, wrong = wrong, error = error)
    }

    /** Reads a cloze prompt as written: its blanks and what the server would refuse first. */
    fun parseCloze(authored: String): ClozeDraft {
        val s = authored.replace(Regex("\\r\\n?"), "\n")
        val segs = mutableListOf<Segment>()
        var unclosed: String? = null
        var start = 0
        var i = 0
        while (i < s.length) {
            val c = s[i]
            if (c == '\\' && i + 1 < s.length && (s[i + 1] == '{' || s[i + 1] == '\\')) {
                i += 2
            } else if (s.startsWith("{{", i)) {
                val rest = s.substring(i + 2)
                val end = rest.indexOf("}}")
                val nl = rest.indexOf('\n')
                if (end < 0 || (nl in 0 until end)) {
                    if (i > start) segs += Segment(s.substring(start, i), false)
                    unclosed = s.substring(i, minOf(s.length, i + 24))
                    break
                }
                if (i > start) segs += Segment(s.substring(start, i), false)
                segs += Segment(rest.substring(0, end), true)
                i += 2 + end + 2
                start = i
            } else {
                i++
            }
        }
        val blanks = mutableListOf<ClozeBlankInfo>()
        var problem: ClozeProblem? = null
        var over = false
        for (sg in segs) {
            if (!sg.blank) continue
            if (blanks.size == CLOZE_BLANKS_MAX) {
                over = true
                break
            }
            val info = parseBlank(blanks.size + 1, sg.text)
            blanks += info
            if (problem == null && info.error != null) problem = ClozeProblem(info.error, info.n)
        }
        when {
            unclosed != null -> problem = ClozeProblem("unclosed", near = unclosed)
            over -> problem = problem ?: ClozeProblem("tooMany")
            blanks.isEmpty() -> problem = ClozeProblem("none")
        }
        return ClozeDraft(blanks, problem)
    }

    // The form.

    fun draftOf(q: BankQuestion): QDraft {
        val blank = QDraft()
        return QDraft(
            kind = q.kind,
            prompt = q.promptMd,
            choices = q.choices.map { ChoiceDraft(it.id, it.id, it.text, it.correct) },
            partial = q.partialCredit,
            value = q.value,
            number = q.number?.let(::numText).orEmpty(),
            tolerance = numText(q.tolerance),
            accepted = if (q.accepted.isNotEmpty()) q.accepted.mapIndexed { i, t -> TextRow("s$i", null, t) } else blank.accepted,
            distractors = q.distractors.joinToString(", "),
            pairs = if (q.pairs.isNotEmpty()) q.pairs.map { PairRow(it.id, it.id, it.premise, it.response) } else blank.pairs,
            extras = if (q.kind == "matching") q.distractors.joinToString("\n") else "",
            items = if (q.items.isNotEmpty()) q.items.map { TextRow(it.id, it.id, it.text) } else blank.items,
            maxWords = if (q.maxWords > 0) q.maxWords.toString() else "",
            language = q.language.ifEmpty { "python" },
            guidance = q.guidance,
            points = numText(q.points),
            tags = q.tags.joinToString(", "),
        )
    }

    /** A number as the web's String(n): no trailing ".0". */
    fun numText(n: Double): String = if (n % 1.0 == 0.0 && Math.abs(n) < 1e15) n.toLong().toString() else n.toString()

    /** What the server compares: the form's fields trimmed as it trims them. */
    fun inputOf(d: QDraft, creating: Boolean): QuestionInput {
        val base = QuestionInput(kind = if (creating) d.kind else null, promptMd = d.prompt, points = d.points.replace(',', '.').toDoubleOrNull() ?: Double.NaN, tags = parseTags(d.tags))
        return when (d.kind) {
            "true_false" -> base.copy(value = d.value)
            "numeric" -> base.copy(number = numberOf(d.number), tolerance = numberOf(d.tolerance.ifEmpty { "0" }) ?: 0.0)
            "word_bag" -> base.copy(distractors = parseTags(d.distractors))
            "matching" -> base.copy(
                pairs = d.pairs.map { PairIn(it.id, partText(it.premise), partText(it.response)) },
                distractors = extrasOf(d.extras).distinct(),
                partialCredit = d.partial,
            )
            "ordering" -> base.copy(items = d.items.map { ItemIn(it.id, partText(it.text)) }, partialCredit = d.partial)
            "cloze" -> base.copy(partialCredit = d.partial)
            "short_text" -> base.copy(accepted = d.accepted.map { it.text.trim().replace(spaces, " ") }.filter { it.isNotEmpty() })
            "essay" -> base.copy(maxWords = d.maxWords.trim().ifEmpty { "0" }.toIntOrNull() ?: 0, guidance = d.guidance.replace(Regex("\\r\\n?"), "\n").trim())
            "code" -> base.copy(language = d.language, guidance = d.guidance.replace(Regex("\\r\\n?"), "\n").trim())
            else -> base.copy(
                choices = d.choices.map { ChoiceIn(it.id, it.text.trim(), it.correct) },
                partialCredit = if (d.kind == "multiple") d.partial else null,
            )
        }
    }

    /** The first thing the server would refuse (a key of questions_error_*, or "cloze"), or null. */
    fun problemOf(d: QDraft): String? {
        if (d.prompt.isBlank()) return "prompt"
        when (d.kind) {
            "true_false" -> if (d.value == null) return "answer"
            "numeric" -> {
                val n = numberOf(d.number)
                if (n == null || Math.abs(n) > NUMBER_MAX || !sixDecimals(n)) return "number"
                val tol = numberOf(d.tolerance.ifEmpty { "0" })
                if (tol == null || tol < 0 || tol > NUMBER_MAX || !sixDecimals(tol)) return "tolerance"
            }
            "short_text" -> if (d.accepted.none { it.text.isNotBlank() }) return "accepted"
            "word_bag" -> wordBagProblem(d.prompt, parseTags(d.distractors))?.let { return it }
            "matching" -> matchingProblem(d.pairs, d.extras)?.let { return it }
            "ordering" -> itemsProblem(d.items)?.let { return it }
            "cloze" -> if (parseCloze(d.prompt).problem != null) return "cloze"
            "essay", "code" -> {
                val w = d.maxWords.trim()
                if (d.kind == "essay" && w.isNotEmpty() && (!w.all { it in '0'..'9' } || (w.toIntOrNull() ?: Int.MAX_VALUE) > MAX_WORDS)) return "maxWords"
                if (len(d.guidance.trim()) > GUIDANCE_MAX) return "guidance"
            }
            else -> {
                val texts = d.choices.map { it.text.trim() }
                if (texts.any { it.isEmpty() }) return "choices"
                if (texts.toSet().size != texts.size) return "duplicate"
                val right = d.choices.count { it.correct }
                if (if (d.kind == "single") right != 1 else right < 1) return "answer"
            }
        }
        val p = d.points.replace(',', '.').toDoubleOrNull()
        if (p == null || !p.isFinite() || p <= 0 || p > POINTS_MAX || Math.abs(p * 100 - Math.round(p * 100)) > 1e-6) return "points"
        val tags = parseTags(d.tags)
        if (tags.size > TAGS_MAX || tags.any { it.length > TAG_MAX }) return "tags"
        return null
    }

    /** A new kind: single keeps one right choice; matching, ordering and cloze start with partial credit on. */
    fun withKind(d: QDraft, kind: String): QDraft {
        val first = d.choices.firstOrNull { it.correct }?.key
        fun withPartial(k: String) = k == "matching" || k == "ordering" || k == "cloze"
        val partial = if (withPartial(kind)) true else if (withPartial(d.kind)) false else d.partial
        return d.copy(kind = kind, partial = partial, choices = if (kind == "single") d.choices.map { it.copy(correct = it.key == first) } else d.choices)
    }

    fun <T> move(list: List<T>, index: Int, by: Int): List<T> {
        val j = index + by
        if (index !in list.indices || j !in list.indices) return list
        return list.toMutableList().apply { this[index] = list[j]; this[j] = list[index] }
    }
}
