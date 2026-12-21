package online.kourassa.app.realtime

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The socket protocol's client rules (docs/specs/realtime.md "Resume"). */
class RealtimeStateTest {
    private fun f(s: String) = Json.parseToJsonElement(s) as JsonObject
    private var n = 0
    private val state = RealtimeState { "id${++n}" }

    @Test
    fun firstConnectionNeedsNoResume() {
        val (reply, out) = state.onFrame(f("""{"type":"subscribed","data":{"topics":["user:a"]}}"""))
        assertNull(reply)
        assertTrue(out.isEmpty())
    }

    @Test
    fun eventsInOrderAndDuplicatesDropped() {
        state.onFrame(f("""{"type":"subscribed","data":{"topics":["user:a"]}}"""))
        val (_, a) = state.onFrame(f("""{"type":"notification.created","topic":"user:a","seq":5,"data":{"kind":"x"}}"""))
        assertEquals(listOf(RealtimeEvent.Message("notification.created", "user:a", f("""{"kind":"x"}"""))), a)
        assertTrue(state.onFrame(f("""{"type":"notification.created","topic":"user:a","seq":5}""")).second.isEmpty())
        assertTrue(state.onFrame(f("""{"type":"notification.created","topic":"user:a","seq":4}""")).second.isEmpty())
        assertEquals(1, state.onFrame(f("""{"type":"chat.typing","topic":"class:x"}""")).second.size) // ephemeral: no seq
    }

    @Test
    fun reconnectResumesThenIgnoresUntilAck() {
        state.onFrame(f("""{"type":"subscribed","data":{"topics":["user:a","class:c"]}}"""))
        state.onFrame(f("""{"type":"x","topic":"user:a","seq":7}"""))
        state.opened()
        val (reply, _) = state.onFrame(f("""{"type":"subscribed","data":{"topics":["user:a"]}}"""))
        val msg = reply!!
        assertEquals("resume", msg["type"]!!.jsonPrimitive.content)
        assertEquals(7L, msg["data"]!!.jsonObject["topics"]!!.jsonObject["user:a"]!!.jsonPrimitive.long)
        assertTrue("live before the ack is dropped", state.onFrame(f("""{"type":"x","topic":"user:a","seq":9}""")).second.isEmpty())
        val (_, acked) = state.onFrame(f("""{"type":"ack","id":"${msg["id"]!!.jsonPrimitive.content}","ok":true,"data":{"resync":[],"ignored":[]}}"""))
        assertTrue(acked.isEmpty())
        assertEquals(1, state.onFrame(f("""{"type":"x","topic":"user:a","seq":8}""")).second.size)
    }

    @Test
    fun resyncAsksForARefetch() {
        state.onFrame(f("""{"type":"subscribed","data":{"topics":["user:a"]}}"""))
        assertEquals(listOf(RealtimeEvent.Resync("user:a")), state.onFrame(f("""{"type":"resync","topic":"user:a","seq":40}""")).second)
        assertTrue(state.onFrame(f("""{"type":"x","topic":"user:a","seq":40}""")).second.isEmpty())
        assertEquals(1, state.onFrame(f("""{"type":"x","topic":"user:a","seq":41}""")).second.size)
    }
}
