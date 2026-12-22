package online.kourassa.app.chat

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import java.util.UUID
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import online.kourassa.app.api.ApiJson
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.ChatApi
import online.kourassa.app.api.ChatDeleted
import online.kourassa.app.api.ChatMessage
import online.kourassa.app.api.ChatPlace
import online.kourassa.app.api.ChatReaction
import online.kourassa.app.api.SendBody
import online.kourassa.app.realtime.Realtime
import online.kourassa.app.realtime.RealtimeEvent

/** A message not acked yet: kept on the phone and sent again until the server takes it (its client_id makes a resend safe). */
@Serializable
data class Pending(
    val clientId: String,
    val body: String,
    val replyTo: String? = null,
    val replyExcerpt: String? = null,
    val fileId: String? = null,
    val fileName: String? = null,
    val failed: String? = null,
)

/**
 * One conversation as the web's chat log keeps it: pages of messages in id
 * order, the live catch-up on `chat.message` (`?after=`), the extras' events
 * applied in place (reactions, pins, deletes), typing, read marks, and the
 * queued sends. UUIDv7 ids sort as strings, so the order is the ids' order.
 */
class Conversation(
    context: Context,
    private val api: ChatApi,
    private val realtime: Realtime,
    private val scope: CoroutineScope,
    val place: ChatPlace,
    private val myAccountId: String?,
) {
    val messages = mutableStateListOf<ChatMessage>()
    val pending = mutableStateListOf<Pending>()
    var more by mutableStateOf(false)
        private set
    var loading by mutableStateOf(true)
        private set
    var failure by mutableStateOf<ApiResult<*>?>(null)
        private set
    /** Who is typing: account id to (name, until). */
    val typing = mutableStateMapOf<String, Pair<String, Long>>()
    var pinsVersion by mutableStateOf(0)
        private set

    private val prefs = context.getSharedPreferences("chat_queue", Context.MODE_PRIVATE)
    private val queueKey get() = "q:" + place.channelId
    private var lastMarked: String? = null
    private var markJob: Job? = null
    private var flushing = false
    private var lastTyping = 0L

    fun start() {
        restoreQueue()
        scope.launch { loadNewest() }
        scope.launch {
            realtime.events.collect { e ->
                when (e) {
                    is RealtimeEvent.Message -> onEvent(e)
                    is RealtimeEvent.Resync, RealtimeEvent.Reconnected -> { catchUp(); flush() }
                }
            }
        }
        scope.launch { realtime.connected.filter { it }.collect { flush() } }
        scope.launch {
            while (true) {
                delay(1000)
                val now = System.currentTimeMillis()
                typing.entries.filter { it.value.second < now }.map { it.key }.forEach { typing.remove(it) }
            }
        }
    }

    private suspend fun loadNewest() {
        loading = true
        when (val r = api.messages(place)) {
            is ApiResult.Ok -> {
                merge(r.value.messages)
                more = r.value.more
                failure = null
            }
            else -> failure = r
        }
        loading = false
        flush()
    }

    suspend fun loadOlder() {
        val oldest = messages.firstOrNull()?.id ?: return
        if (!more) return
        val r = api.messages(place, before = oldest)
        if (r is ApiResult.Ok) {
            merge(r.value.messages)
            more = r.value.more
        }
    }

    private suspend fun catchUp() {
        var after = messages.lastOrNull()?.id ?: return loadNewest()
        repeat(10) {
            val r = api.messages(place, after = after)
            if (r !is ApiResult.Ok) return
            merge(r.value.messages)
            after = messages.lastOrNull()?.id ?: return
            if (!r.value.more) return
        }
    }

    private fun merge(list: List<ChatMessage>) {
        if (list.isEmpty()) return
        val byId = messages.associateBy { it.id }.toMutableMap()
        for (m in list) byId[m.id] = m
        val sorted = byId.values.sortedBy { it.id }
        messages.clear()
        messages.addAll(sorted)
    }

    private fun update(id: String, f: (ChatMessage) -> ChatMessage) {
        val i = messages.indexOfFirst { it.id == id }
        if (i >= 0) messages[i] = f(messages[i])
    }

    private fun str(e: RealtimeEvent.Message, key: String) = (e.data[key] as? JsonPrimitive)?.contentOrNull

    private suspend fun onEvent(e: RealtimeEvent.Message) {
        val channel = str(e, "channel") ?: return
        if (channel != place.channelId) return
        val id = str(e, "id")
        when (e.type) {
            "chat.message" -> catchUp()
            "chat.deleted" -> if (id != null) {
                val wasPinned = messages.any { it.id == id && it.pinned }
                update(id) { it.copy(body = "", file = null, reactions = emptyList(), pinned = false, deleted = it.deleted ?: ChatDeleted(by = "")) }
                clearLinks(id)
                if (wasPinned) pinsVersion++
            }
            "chat.message_reaction" -> {
                val emoji = str(e, "emoji") ?: return
                val count = (e.data["count"] as? JsonPrimitive)?.intOrNull ?: return
                if (id != null) update(id) { m -> m.copy(reactions = setCount(m.reactions, emoji, count)) }
            }
            "chat.reaction_mine" -> {
                val emoji = str(e, "emoji") ?: return
                val active = (e.data["active"] as? JsonPrimitive)?.booleanOrNull ?: return
                if (id != null) update(id) { m -> m.copy(reactions = m.reactions.map { if (it.emoji == emoji) it.copy(mine = active) else it }) }
            }
            "chat.message_pinned" -> {
                val pinned = (e.data["pinned"] as? JsonPrimitive)?.booleanOrNull ?: return
                if (id != null) update(id) { it.copy(pinned = pinned) }
                pinsVersion++
            }
            "chat.message_answered" -> catchUpAround()
            "chat.typing" -> {
                val who = str(e, "account_id") ?: return
                if (who == myAccountId) return
                typing[who] = (str(e, "name") ?: "") to System.currentTimeMillis() + 5000
            }
        }
    }

    private suspend fun catchUpAround() {
        val r = api.messages(place)
        if (r is ApiResult.Ok) merge(r.value.messages)
    }

    private fun setCount(list: List<ChatReaction>, emoji: String, count: Int): List<ChatReaction> {
        val has = list.any { it.emoji == emoji }
        return when {
            count <= 0 -> list.filter { it.emoji != emoji }
            has -> list.map { if (it.emoji == emoji) it.copy(count = count) else it }
            else -> list + ChatReaction(emoji, count, false)
        }
    }

    // ---- Sending ----

    fun send(body: String, replyTo: ChatMessage?, fileId: String? = null, fileName: String? = null) {
        val p = Pending(UUID.randomUUID().toString(), body, replyTo?.id, replyTo?.let { excerpt(it) }, fileId, fileName)
        pending += p
        storeQueue()
        scope.launch { sendOne(p) }
    }

    fun retry(p: Pending) {
        val i = pending.indexOfFirst { it.clientId == p.clientId }
        if (i < 0) return
        pending[i] = p.copy(failed = null)
        storeQueue()
        scope.launch { sendOne(pending[i]) }
    }

    fun discard(p: Pending) {
        pending.removeAll { it.clientId == p.clientId }
        storeQueue()
    }

    private suspend fun sendOne(p: Pending): Boolean {
        val r = api.send(place, SendBody(p.clientId, p.body, p.fileId, p.replyTo))
        return when (r) {
            is ApiResult.Ok -> {
                pending.removeAll { it.clientId == p.clientId }
                merge(listOf(r.value))
                storeQueue()
                true
            }
            is ApiResult.NetworkError -> false
            is ApiResult.HttpError -> {
                if (r.status >= 500 || r.code == "rate_limited") return false
                val i = pending.indexOfFirst { it.clientId == p.clientId }
                if (i >= 0) pending[i] = p.copy(failed = r.code)
                storeQueue()
                true
            }
        }
    }

    /** Sends the queue in order (on open, on reconnect). */
    private suspend fun flush() {
        if (flushing) return
        flushing = true
        try {
            for (p in pending.toList()) {
                if (p.failed != null) continue
                if (!sendOne(p)) break
            }
        } finally {
            flushing = false
        }
    }

    private fun restoreQueue() {
        val raw = prefs.getString(queueKey, null) ?: return
        runCatching { ApiJson.decodeFromString(ListSerializer(Pending.serializer()), raw) }.getOrNull()?.let { pending.addAll(it) }
    }

    private fun storeQueue() {
        val e = prefs.edit()
        if (pending.isEmpty()) e.remove(queueKey) else e.putString(queueKey, ApiJson.encodeToString(ListSerializer(Pending.serializer()), pending.toList()))
        e.apply()
    }

    // ---- Read marks and typing ----

    /** The newest message is in view: marks it read (1 s later, forward only, never one's own). */
    fun seenNewest() {
        if (place is ChatPlace.Project && place.channelId.isEmpty()) return
        val newest = messages.lastOrNull { !it.mine } ?: return
        val last = lastMarked
        if (last != null && newest.id <= last) return
        markJob?.cancel()
        markJob = scope.launch {
            delay(1000)
            if (api.markRead(place.channelId, newest.id) is ApiResult.Ok) lastMarked = newest.id
        }
    }

    /** The composer changed: tells the others, at most once per 3 s. */
    fun typed() {
        val now = System.currentTimeMillis()
        if (now - lastTyping < 3000 || place.channelId.isEmpty()) return
        lastTyping = now
        scope.launch { realtime.request("chat.typing", buildJsonObject { put("channel_id", JsonPrimitive(place.channelId)) }, timeoutMs = 3000) }
    }

    // ---- Actions ----

    suspend fun react(m: ChatMessage, emoji: String): ApiResult<*> {
        val r = api.react(m.id, emoji)
        if (r is ApiResult.Ok) update(m.id) { it.copy(reactions = r.value.reactions) }
        return r
    }

    /** One's own message, or (the class's owner) anyone's: "par l'auteur" or "par l'enseignant" at once. */
    suspend fun delete(m: ChatMessage): ApiResult<*> {
        val r = api.delete(m.id)
        if (r is ApiResult.Ok) {
            update(m.id) { it.copy(body = "", file = null, reactions = emptyList(), pinned = false, deleted = ChatDeleted(by = if (it.mine) "author" else "professor")) }
            clearLinks(m.id)
            if (m.pinned) pinsVersion++
        }
        return r
    }

    /** Pins or unpins (the owner, class channel); the pinned list is read again. */
    suspend fun pin(m: ChatMessage, on: Boolean): ApiResult<*> {
        val r = api.pin(m.id, on)
        if (r is ApiResult.Ok) {
            update(m.id) { it.copy(pinned = on) }
            pinsVersion++
        }
        return r
    }

    /** Marks a reply as the answer to its question, or removes the mark (web applyAnswered). */
    suspend fun answer(m: ChatMessage, on: Boolean): ApiResult<*> {
        val r = api.answer(m.id, on)
        val q = m.replyTo?.id ?: m.answer?.questionId
        if (r is ApiResult.Ok && q != null) {
            for (i in messages.indices) {
                val x = messages[i]
                val next = when {
                    x.id == m.id -> x.copy(answer = if (on) online.kourassa.app.api.ChatAnswer(q) else null)
                    on && x.answer?.questionId == q -> x.copy(answer = null)
                    x.id == q -> if (on) x.copy(answerId = m.id) else if (x.answerId == m.id) x.copy(answerId = null) else x
                    else -> x
                }
                if (next !== x) messages[i] = next
            }
        }
        return r
    }

    /** A deleted message's links go with it: its question's answer, its replies' answer mark, the quotes of it. */
    private fun clearLinks(id: String) {
        for (i in messages.indices) {
            var x = messages[i]
            if (x.answerId == id) x = x.copy(answerId = null)
            if (x.answer?.questionId == id) x = x.copy(answer = null)
            x.replyTo?.let { r -> if (r.id == id) x = x.copy(replyTo = r.copy(deleted = true, excerpt = "")) }
            if (x !== messages[i]) messages[i] = x
        }
    }

    /**
     * Brings a message into the log for a jump (a pin, a search hit, a
     * report): older pages until it is held, the channel has nothing older,
     * or [maxPages] were read (web loadUntil). "found", "absent" or "gave_up".
     */
    suspend fun loadUntil(id: String, maxPages: Int = 20): String {
        repeat(maxPages + 1) { i ->
            if (messages.any { it.id == id }) return "found"
            val oldest = messages.firstOrNull()?.id
            if (!more || (oldest != null && oldest < id)) return "absent"
            if (i == maxPages) return "gave_up"
            loadOlder()
            if (messages.firstOrNull()?.id == oldest) return "gave_up"
        }
        return "gave_up"
    }

    companion object {
        fun excerpt(m: ChatMessage): String {
            val t = m.body.replace(Regex("""\s+"""), " ").trim().ifEmpty { m.file?.name.orEmpty() }
            return if (t.length > 140) t.take(140) + "…" else t
        }
    }
}
