package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import okhttp3.HttpUrl

// The class chat, its DMs and a project's discussion (docs/specs/chat.md).

@Serializable
data class ChatSender(val id: String = "", val name: String = "", val role: String = "student")

@Serializable
data class ChatFile(val id: String, val name: String = "", val mime: String = "", val size: Long = 0)

@Serializable
data class ChatDeleted(val at: String? = null, val by: String = "")

@Serializable
data class ChatReaction(val emoji: String, val count: Int = 0, val mine: Boolean = false)

@Serializable
data class ChatReplyTo(val id: String, val author: String? = null, val excerpt: String = "", val deleted: Boolean = false)

@Serializable
data class ChatAnswer(@SerialName("question_id") val questionId: String, val at: String? = null)

@Serializable
data class ChatMessage(
    val id: String,
    @SerialName("channel_id") val channelId: String = "",
    val sender: ChatSender? = null,
    val mine: Boolean = false,
    val body: String = "",
    val file: ChatFile? = null,
    @SerialName("created_at") val createdAt: String? = null,
    val deleted: ChatDeleted? = null,
    val reactions: List<ChatReaction> = emptyList(),
    @SerialName("reply_to") val replyTo: ChatReplyTo? = null,
    val pinned: Boolean = false,
    val answer: ChatAnswer? = null,
    @SerialName("answer_id") val answerId: String? = null,
)

@Serializable
data class ChatChannel(
    val id: String,
    val kind: String = "class",
    val enabled: Boolean = true,
    @SerialName("can_send") val canSend: Boolean = false,
    @SerialName("member_id") val memberId: String? = null,
    val unread: Int = 0,
    @SerialName("read_only") val readOnly: String = "",
)

@Serializable
data class ChatUpload(@SerialName("max_bytes") val maxBytes: Long = 0, val types: List<String> = emptyList())

@Serializable
data class ClassChat(
    @SerialName("class_enabled") val classEnabled: Boolean = false,
    @SerialName("dm_enabled") val dmEnabled: Boolean = false,
    @SerialName("read_only") val readOnly: String = "",
    val muted: Boolean = false,
    val channels: List<ChatChannel> = emptyList(),
    val upload: ChatUpload? = null,
    @SerialName("reaction_emojis") val reactionEmojis: List<String> = emptyList(),
)

@Serializable
private data class ClassChatAnswer(val chat: ClassChat)

@Serializable
private data class ChannelAnswer(val channel: ChatChannel)

@Serializable
private data class DmBody(@SerialName("member_id") val memberId: String? = null)

@Serializable
data class MessagePage(val messages: List<ChatMessage> = emptyList(), val more: Boolean = false, val channel: ChatChannel? = null)

@Serializable
data class SendBody(
    @SerialName("client_id") val clientId: String,
    val body: String,
    @SerialName("file_id") val fileId: String? = null,
    @SerialName("reply_to") val replyTo: String? = null,
)

@Serializable
private data class MessageAnswer(val message: ChatMessage)

@Serializable
private data class ReactionBody(val emoji: String, val on: Boolean? = null)

@Serializable
data class ReactionAnswer(@SerialName("message_id") val messageId: String, val emoji: String, val active: Boolean = false, val reactions: List<ChatReaction> = emptyList())

@Serializable
private data class ReadBody(@SerialName("last_read_id") val lastReadId: String)

@Serializable
private data class ChatReportBody(val kind: String? = null, val details: String? = null)

@Serializable
data class UnreadClass(@SerialName("class_id") val classId: String, val unread: Int = 0)

@Serializable
data class UnreadTotals(val classes: List<UnreadClass> = emptyList(), val total: Int = 0)

@Serializable
data class Presence(@SerialName("professor_online") val professorOnline: Boolean = false, @SerialName("online_count") val onlineCount: Int = 0)

/** Where a conversation's messages live: a class or DM channel, or a project's discussion. */
sealed interface ChatPlace {
    val channelId: String

    data class Channel(override val channelId: String) : ChatPlace

    /** [professor]: the supervisor's routes (`/app/projects/…`) instead of the student's (`/app/me/projects/…`). */
    data class Project(val projectId: String, override val channelId: String, val professor: Boolean = false) : ChatPlace
}

// Search, shared files (web chat-search-api.ts; server: docs/specs/chat.md "Search, jump, shared files").

/** A range of a highlight's text in UTF-16 units (what Kotlin's String indexes), end exclusive. */
@Serializable
data class ChatSpan(val start: Int = 0, val end: Int = 0)

@Serializable
data class ChatHighlight(
    val text: String = "",
    @SerialName("cut_start") val cutStart: Boolean = false,
    @SerialName("cut_end") val cutEnd: Boolean = false,
    val matches: List<ChatSpan> = emptyList(),
)

@Serializable
data class ChatSearchChannel(
    val id: String,
    val kind: String = "class",
    @SerialName("member_id") val memberId: String? = null,
    @SerialName("member_name") val memberName: String? = null,
    val matches: Int = 0,
    val partial: Boolean = false,
    @SerialName("searched_from") val searchedFrom: String? = null,
)

@Serializable
data class ChatMessageHit(
    val id: String,
    @SerialName("channel_id") val channelId: String = "",
    @SerialName("channel_kind") val channelKind: String = "class",
    val sender: ChatSender? = null,
    val mine: Boolean = false,
    @SerialName("created_at") val createdAt: String? = null,
    val excerpt: ChatHighlight = ChatHighlight(),
    val file: ChatFile? = null,
)

@Serializable
data class ChatFileHit(
    @SerialName("message_id") val messageId: String,
    @SerialName("channel_id") val channelId: String = "",
    @SerialName("channel_kind") val channelKind: String = "class",
    val sender: ChatSender? = null,
    @SerialName("created_at") val createdAt: String? = null,
    val file: ChatFile,
    val name: ChatHighlight = ChatHighlight(),
)

@Serializable
data class ChatPersonHit(
    val id: String,
    val name: ChatHighlight = ChatHighlight(),
    @SerialName("alt_name") val altName: ChatHighlight? = null,
    val role: String = "student",
    @SerialName("dm_channel_id") val dmChannelId: String? = null,
)

@Serializable
data class ChatSearchTotals(val all: Int = 0, val messages: Int = 0, val people: Int = 0, val files: Int = 0, val capped: Boolean = false)

@Serializable
data class ChatMessageHits(val hits: List<ChatMessageHit> = emptyList(), val more: Boolean = false, @SerialName("next_cursor") val nextCursor: String = "")

@Serializable
data class ChatFileHits(val hits: List<ChatFileHit> = emptyList(), val more: Boolean = false, @SerialName("next_cursor") val nextCursor: String = "")

@Serializable
data class ChatSearchResult(
    val query: String = "",
    val scope: String = "all",
    val totals: ChatSearchTotals? = null,
    val channels: List<ChatSearchChannel> = emptyList(),
    val messages: ChatMessageHits? = null,
    val files: ChatFileHits? = null,
    val people: List<ChatPersonHit>? = null,
)

/** The search's filters (web ChatSearchParams); since/until are RFC 3339 instants. */
data class ChatSearchParams(
    val q: String,
    val scope: String = "all",
    val from: String? = null,
    val since: String? = null,
    val until: String? = null,
    val channel: String? = null,
    val cursor: String? = null,
)

@Serializable
data class ChatSharedFile(
    @SerialName("message_id") val messageId: String,
    val file: ChatFile,
    val sender: ChatSender? = null,
    @SerialName("created_at") val createdAt: String? = null,
)

@Serializable
data class ChatSharedFiles(val files: List<ChatSharedFile> = emptyList(), val more: Boolean = false)

class ChatApi(private val http: Http) {
    private fun enc(s: String) = java.net.URLEncoder.encode(s, "UTF-8").replace("+", "%20")

    suspend fun classChat(classId: String): ApiResult<ClassChat> = http.get("app/classes/${enc(classId)}/chat", ClassChatAnswer.serializer()).map { it.chat }

    suspend fun openDm(classId: String): ApiResult<ChatChannel> =
        http.send("POST", "app/classes/${enc(classId)}/chat/dms", DmBody(), DmBody.serializer(), ChannelAnswer.serializer()).map { it.channel }

    /** The owner opens a student's DM (made on first use). */
    suspend fun openDmWith(classId: String, memberId: String): ApiResult<ChatChannel> =
        http.send("POST", "app/classes/${enc(classId)}/chat/dms", DmBody(memberId), DmBody.serializer(), ChannelAnswer.serializer()).map { it.channel }

    private fun pageUrl(place: ChatPlace, before: String?, after: String?): HttpUrl {
        val path = when (place) {
            is ChatPlace.Channel -> "app/chat/channels/${enc(place.channelId)}/messages"
            is ChatPlace.Project -> "${projects(place)}/${enc(place.projectId)}/chat"
        }
        return http.url(path).newBuilder().apply {
            before?.let { addQueryParameter("before", it) }
            after?.let { addQueryParameter("after", it) }
        }.build()
    }

    /** Newest first with [before] (or none), oldest first with [after]. */
    suspend fun messages(place: ChatPlace, before: String? = null, after: String? = null): ApiResult<MessagePage> =
        http.call("GET", pageUrl(place, before, after), null, MessagePage.serializer())

    private fun projects(place: ChatPlace.Project) = if (place.professor) "app/projects" else "app/me/projects"

    /** A project's discussion: its channel and newest page. */
    suspend fun projectChat(projectId: String, professor: Boolean = false): ApiResult<MessagePage> = messages(ChatPlace.Project(projectId, "", professor))

    suspend fun send(place: ChatPlace, body: SendBody): ApiResult<ChatMessage> {
        val path = when (place) {
            is ChatPlace.Channel -> "app/chat/channels/${enc(place.channelId)}/messages"
            is ChatPlace.Project -> "${projects(place)}/${enc(place.projectId)}/chat/messages"
        }
        return http.send("POST", path, body, SendBody.serializer(), MessageAnswer.serializer()).map { it.message }
    }

    suspend fun delete(messageId: String): ApiResult<Unit> = http.sendEmpty("DELETE", "app/chat/messages/${enc(messageId)}", null)

    suspend fun react(messageId: String, emoji: String): ApiResult<ReactionAnswer> =
        http.send("PUT", "app/chat/messages/${enc(messageId)}/reaction", ReactionBody(emoji), ReactionBody.serializer(), ReactionAnswer.serializer())

    suspend fun pins(channelId: String): ApiResult<List<ChatMessage>> = http.get("app/chat/channels/${enc(channelId)}/pins", MessagePage.serializer()).map { it.messages }

    /** Pins or unpins (the owner, class channel). */
    suspend fun pin(messageId: String, on: Boolean): ApiResult<Unit> =
        http.sendEmpty(if (on) "PUT" else "DELETE", "app/chat/messages/${enc(messageId)}/pin", null)

    /** Marks a reply as the answer to its question, or removes the mark (the owner). */
    suspend fun answer(messageId: String, on: Boolean): ApiResult<Unit> =
        http.sendEmpty(if (on) "PUT" else "DELETE", "app/chat/messages/${enc(messageId)}/answer", null)

    /** `GET /app/classes/{id}/chat/search`: what the caller can read, among each channel's newest 2000 messages. */
    suspend fun search(classId: String, p: ChatSearchParams): ApiResult<ChatSearchResult> {
        val url = http.url("app/classes/${enc(classId)}/chat/search").newBuilder().apply {
            addQueryParameter("q", p.q)
            if (p.scope.isNotEmpty()) addQueryParameter("scope", p.scope)
            p.from?.let { addQueryParameter("from", it) }
            p.since?.let { addQueryParameter("since", it) }
            p.until?.let { addQueryParameter("until", it) }
            p.channel?.let { addQueryParameter("channel", it) }
            p.cursor?.let { addQueryParameter("cursor", it) }
        }.build()
        return http.call("GET", url, null, ChatSearchResult.serializer())
    }

    /** The files shared in a channel, newest first, keyset on the message id. */
    suspend fun sharedFiles(channelId: String, before: String? = null): ApiResult<ChatSharedFiles> {
        val url = http.url("app/chat/channels/${enc(channelId)}/files").newBuilder().apply { before?.let { addQueryParameter("before", it) } }.build()
        return http.call("GET", url, null, ChatSharedFiles.serializer())
    }

    suspend fun markRead(channelId: String, lastReadId: String): ApiResult<Unit> =
        http.send("PUT", "app/chat/channels/${enc(channelId)}/read", ReadBody(lastReadId), ReadBody.serializer(), null)

    suspend fun report(messageId: String, kind: String?, details: String?): ApiResult<Unit> =
        http.send("POST", "app/chat/messages/${enc(messageId)}/report", ChatReportBody(kind, details?.ifBlank { null }), ChatReportBody.serializer(), null)

    suspend fun unread(): ApiResult<UnreadTotals> = http.get("app/chat/unread", UnreadTotals.serializer())

    suspend fun presence(classId: String): ApiResult<Presence> = http.get("app/classes/${enc(classId)}/chat/presence", Presence.serializer())

    companion object {
        const val MAX_BODY = 2000
        val REPORT_KINDS = listOf("disrespectful", "spam", "cheating", "personal_data", "other")
        val DEFAULT_EMOJIS = listOf("👍", "❤️", "😂", "🎉", "😮", "😢", "🙏", "👏")
    }
}
