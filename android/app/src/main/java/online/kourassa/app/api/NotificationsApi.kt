package online.kourassa.app.api

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject

/** One bell item (docs/specs/notifications.md): ids and short labels only; the app builds the sentence. */
@Serializable
data class Notification(
    val id: String,
    val kind: String,
    @SerialName("class_id") val classId: String? = null,
    val payload: JsonObject = JsonObject(emptyMap()),
    @SerialName("created_at") val createdAt: String = "",
    @SerialName("read_at") val readAt: String? = null,
) {
    val unread: Boolean get() = readAt == null
}

@Serializable
data class NotificationPage(val notifications: List<Notification> = emptyList(), val next: String = "")

@Serializable
data class UnreadCount(val unread: Int = 0)

@Serializable
data class Marked(val marked: Int = 0)

/** The bell's routes (`authz.Self`, the active org's notifications). */
class NotificationsApi(private val http: Http) {
    suspend fun list(before: String? = null, limit: Int = 20): ApiResult<NotificationPage> {
        val url = http.url("app/notifications").newBuilder()
            .addQueryParameter("limit", limit.toString())
            .apply { if (!before.isNullOrEmpty()) addQueryParameter("before", before) }
            .build()
        return http.call("GET", url, null, NotificationPage.serializer())
    }

    suspend fun unreadCount(): ApiResult<Int> = http.get("app/notifications/unread-count", UnreadCount.serializer()).map { it.unread }

    suspend fun markRead(id: String): ApiResult<Int> =
        http.sendEmpty("POST", "app/notifications/$id/read", Marked.serializer()).map { it.marked }

    suspend fun readAll(): ApiResult<Int> = http.sendEmpty("POST", "app/notifications/read-all", Marked.serializer()).map { it.marked }
}
