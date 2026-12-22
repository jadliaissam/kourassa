package online.kourassa.app.chat

import online.kourassa.app.api.ApiJson
import online.kourassa.app.api.ChatMessage
import online.kourassa.app.api.ClassChat
import online.kourassa.app.api.MessagePage
import online.kourassa.app.api.SendBody
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** Chat payloads parse as docs/specs/chat.md has them; a reply's excerpt is the web's. */
class ChatParseTest {
    @Test
    fun message() {
        val m = ApiJson.decodeFromString(
            ChatMessage.serializer(),
            """{"id":"0193","channel_id":"c","sender":{"id":"a","name":"Ali","role":"student"},"mine":false,"body":"hi","file":null,"created_at":"2026-01-01T00:00:00Z","deleted":null,"reactions":[{"emoji":"👍","count":2,"mine":true}],"reply_to":{"id":"0192","author":null,"excerpt":"q","deleted":false},"pinned":true,"answer":null,"answer_id":null}""",
        )
        assertEquals(2, m.reactions.single().count)
        assertNull(m.replyTo?.author)
        assertTrue(m.pinned)
    }

    @Test
    fun classChatAndPage() {
        val c = ApiJson.decodeFromString(
            ClassChat.serializer(),
            """{"class_enabled":true,"dm_enabled":true,"read_only":"","muted":false,"channels":[{"id":"x","kind":"class","enabled":true,"can_send":true,"unread":3},{"id":"y","kind":"dm","enabled":true,"can_send":true,"member_id":"m","unread":0}],"upload":{"max_bytes":10485760,"types":["pdf"]},"reaction_emojis":["👍"]}""",
        )
        assertEquals(3, c.channels.first().unread)
        val p = ApiJson.decodeFromString(MessagePage.serializer(), """{"channel":{"id":"pc","kind":"project","enabled":true,"can_send":true,"read_only":"","unread":0,"last_read_id":null},"messages":[],"more":false}""")
        assertEquals("pc", p.channel?.id)
        assertEquals("""{"client_id":"k","body":"b"}""", ApiJson.encodeToString(SendBody.serializer(), SendBody("k", "b")))
    }

    @Test
    fun excerpt() {
        val long = ChatMessage("i", body = "a  b\n" + "x".repeat(200))
        val e = Conversation.excerpt(long)
        assertTrue(e.startsWith("a b x"))
        assertEquals(141, e.length)
    }
}
