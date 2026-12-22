package online.kourassa.app.realtime

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject

/** What the app hears on the socket (docs/specs/realtime.md). */
sealed interface RealtimeEvent {
    /** A stored or ephemeral event: refetch what [type] names over REST (payloads hold ids only). */
    data class Message(val type: String, val topic: String?, val data: JsonObject) : RealtimeEvent

    /** [topic]'s events were missed (window passed, server restored): refetch it all. */
    data class Resync(val topic: String) : RealtimeEvent

    /** The socket came back after a drop: anything may have changed, refetch what is shown. */
    data object Reconnected : RealtimeEvent
}

/**
 * The client side of the protocol, without the socket (testable on the JVM):
 * the last seq per stored topic, the resume after a reconnect, and the rule
 * "until the resume ack, ignore stored events of the resumed topics; after
 * it, ignore seqs at or below the last applied".
 */
class RealtimeState(private val newId: () -> String) {
    private val lastSeq = mutableMapOf<String, Long>()
    private var resuming: Set<String> = emptySet()
    private var resumeId: String? = null

    /** A new connection: nothing is being resumed yet. */
    fun opened() {
        resuming = emptySet()
        resumeId = null
    }

    /**
     * Handles one server frame; returns what to send back (a resume, or
     * nothing) and the events for the app.
     */
    fun onFrame(frame: JsonObject): Pair<JsonObject?, List<RealtimeEvent>> {
        val type = frame.string("type") ?: return null to emptyList()
        val topic = frame.string("topic")
        return when (type) {
            "subscribed" -> {
                val topics = (frame["data"] as? JsonObject)?.get("topics").strings()
                val resume = topics.filter { lastSeq.containsKey(it) }.associateWith { lastSeq.getValue(it) }
                lastSeq.keys.retainAll(topics.toSet())
                if (resume.isEmpty()) {
                    null to emptyList()
                } else {
                    val id = newId()
                    resumeId = id
                    resuming = resume.keys
                    val msg = buildJsonObject {
                        put("id", id)
                        put("type", "resume")
                        putJsonObject("data") { putJsonObject("topics") { resume.forEach { (t, s) -> put(t, s) } } }
                    }
                    msg to emptyList()
                }
            }
            "ack" -> {
                if (frame.string("id") != resumeId || resumeId == null) return null to emptyList()
                resumeId = null
                resuming = emptySet()
                val resync = (frame["data"] as? JsonObject)?.get("resync").strings()
                null to resync.map { RealtimeEvent.Resync(it) }
            }
            "resync" -> {
                if (topic == null) return null to emptyList()
                frame.long("seq")?.let { lastSeq[topic] = it }
                null to listOf(RealtimeEvent.Resync(topic))
            }
            else -> {
                val seq = frame.long("seq")
                if (topic != null && seq != null) {
                    if (topic in resuming) return null to emptyList()
                    val last = lastSeq[topic]
                    if (last != null && seq <= last) return null to emptyList()
                    lastSeq[topic] = seq
                }
                null to listOf(RealtimeEvent.Message(type, topic, frame["data"] as? JsonObject ?: JsonObject(emptyMap())))
            }
        }
    }

    /** Forgets everything (sign-out). */
    fun reset() {
        lastSeq.clear()
        opened()
    }

    private fun JsonObject.string(key: String): String? = (this[key] as? JsonPrimitive)?.takeIf { it.isString }?.content

    private fun JsonObject.long(key: String): Long? = (this[key] as? JsonPrimitive)?.longOrNull

    private fun JsonElement?.strings(): List<String> =
        (this as? JsonArray)?.mapNotNull { (it as? JsonPrimitive)?.takeIf { p -> p.isString }?.content }.orEmpty()
}
