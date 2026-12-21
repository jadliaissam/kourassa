package online.kourassa.app.quiz

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.MapSerializer
import kotlinx.serialization.builtins.serializer
import kotlinx.serialization.json.JsonElement
import online.kourassa.app.api.ApiJson
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.Attempt
import online.kourassa.app.api.QuizApi
import online.kourassa.app.api.SaveOutcome

/** One answer as this phone holds it: its revision, and whether the server acked it. */
@Serializable
data class Entry(val answer: JsonElement? = null, val rev: Long, val saved: Boolean)

/**
 * Autosave of an attempt's answers, as the web's quiz/autosave.ts: each change
 * takes the question's next revision; the latest goes out over the socket,
 * one save per question in flight. A higher stored revision (another device)
 * sends this phone's answer again above it; a refusal for good puts the
 * server's answer back; attempt_closed ends it; anything else is tried again.
 * Unsaved answers are kept on the phone, so a restart during an outage loses
 * nothing.
 */
class Autosave(private val context: Context, private val api: QuizApi, private val scope: CoroutineScope, attempt: Attempt) {
    private val attemptId = attempt.id
    private val questionIds = attempt.questions.map { it.questionId }.toSet()
    val entries = mutableStateMapOf<String, Entry>()
    var refused by mutableStateOf<String?>(null)
        private set
    var closed by mutableStateOf(false)
        private set
    private val inFlight = mutableSetOf<String>()
    private var disposed = false

    init {
        entries.putAll(merge(attempt, load()))
    }

    val unsaved: Int get() = entries.values.count { !it.saved }

    fun answer(questionId: String): JsonElement? = entries[questionId]?.answer

    /** A newer read of the attempt: answers saved elsewhere, where this phone has nothing newer to send. */
    fun absorb(attempt: Attempt) {
        for (s in attempt.answers) {
            val cur = entries[s.questionId]
            if (cur == null || (cur.saved && s.rev > cur.rev)) entries[s.questionId] = Entry(s.answer, s.rev, true)
        }
    }

    fun set(questionId: String, answer: JsonElement?) {
        val prev = entries[questionId]
        entries[questionId] = Entry(answer, (prev?.rev ?: 0) + 1, false)
        refused = null
        store()
        pump(questionId)
    }

    /** Sends what is not saved (on open and when the socket comes back). */
    fun pumpAll() = entries.keys.toList().forEach(::pump)

    private fun pump(questionId: String) {
        val e = entries[questionId] ?: return
        if (e.saved || questionId in inFlight || closed || disposed) return
        val sent = e.rev
        inFlight += questionId
        scope.launch {
            val out = api.save(attemptId, questionId, sent, e.answer)
            inFlight -= questionId
            val cur = entries[questionId] ?: return@launch
            when (out) {
                is SaveOutcome.Saved -> {
                    if (out.rev > sent && out.rev >= cur.rev) {
                        entries[questionId] = cur.copy(rev = out.rev + 1, saved = false)
                    } else if (cur.rev <= out.rev) {
                        entries[questionId] = cur.copy(saved = true)
                        store()
                        return@launch
                    }
                    store()
                    pump(questionId)
                }
                is SaveOutcome.Refused -> when (out.code) {
                    "attempt_closed", "not_found" -> closed = true
                    "sequential_locked", "invalid_answer", "too_many_words" -> {
                        refused = out.code
                        val fresh = api.attempt(attemptId)
                        if (fresh is ApiResult.Ok) {
                            val s = fresh.value.answers.firstOrNull { it.questionId == questionId }
                            if (s != null) entries[questionId] = Entry(s.answer, s.rev, true) else entries.remove(questionId)
                            store()
                        } else {
                            delay(RETRY_MS)
                            pump(questionId)
                        }
                    }
                    "session_ended" -> Unit
                    else -> {
                        delay(RETRY_MS)
                        pump(questionId)
                    }
                }
                SaveOutcome.Offline -> {
                    delay(RETRY_MS)
                    pump(questionId)
                }
            }
        }
    }

    /** Waits until every answer is saved (or the attempt closed); false after [ms]. */
    suspend fun flush(ms: Long): Boolean =
        withTimeoutOrNull(ms) { snapshotFlow { closed || entries.values.all { it.saved } }.first { it } } != null

    fun revs(): Map<String, Long> = entries.mapValues { it.value.rev }

    /** After the submit: nothing more is kept or sent. */
    fun forget() {
        disposed = true
        prefs().edit().remove(attemptId).apply()
    }

    private fun prefs() = context.getSharedPreferences("attempts", Context.MODE_PRIVATE)

    private fun load(): Map<String, Entry> = runCatching {
        prefs().getString(attemptId, null)?.let { ApiJson.decodeFromString(SERIALIZER, it) }
    }.getOrNull().orEmpty()

    private fun store() {
        if (disposed) return
        runCatching { prefs().edit().putString(attemptId, ApiJson.encodeToString(SERIALIZER, entries.toMap())).apply() }
    }

    private fun merge(attempt: Attempt, local: Map<String, Entry>): Map<String, Entry> {
        val out = HashMap<String, Entry>()
        for (s in attempt.answers) out[s.questionId] = Entry(s.answer, s.rev, true)
        for ((q, l) in local) {
            if (q !in questionIds) continue
            if (l.rev > (out[q]?.rev ?: 0)) out[q] = l.copy(saved = false)
        }
        return out
    }

    companion object {
        const val RETRY_MS = 2_000L
        private val SERIALIZER = MapSerializer(String.serializer(), Entry.serializer())
    }
}
