package online.kourassa.app.notifications

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.NotificationsApi
import online.kourassa.app.api.valueOrNull
import online.kourassa.app.realtime.RealtimeEvent

/**
 * The bell's count, kept current by the socket: `notification.created` and
 * `notification.read` on the account's `user:` topic, a resync or a
 * reconnect refetch it (docs/specs/notifications.md).
 */
class NotificationsRepository(private val api: NotificationsApi, private val scope: CoroutineScope) {
    private val _unread = MutableStateFlow(0)

    /** Unread notifications in the active org (100 means "100 or more"). */
    val unread: StateFlow<Int> = _unread.asStateFlow()

    /** Bumped on every change so an open list reloads. */
    private val _changes = MutableStateFlow(0)
    val changes: StateFlow<Int> = _changes.asStateFlow()

    fun refresh() {
        scope.launch { api.unreadCount().valueOrNull()?.let { _unread.value = it } }
    }

    fun onEvent(e: RealtimeEvent) {
        val relevant = when (e) {
            is RealtimeEvent.Message -> e.type == "notification.created" || e.type == "notification.read"
            is RealtimeEvent.Resync -> e.topic.startsWith("user:")
            RealtimeEvent.Reconnected -> true
        }
        if (relevant) {
            refresh()
            _changes.value++
        }
    }

    suspend fun markRead(id: String): ApiResult<Int> = api.markRead(id).also { if (it is ApiResult.Ok && it.value > 0) _unread.value = (_unread.value - 1).coerceAtLeast(0) }

    suspend fun readAll(): ApiResult<Int> = api.readAll().also { if (it is ApiResult.Ok) _unread.value = 0 }

    fun clear() {
        _unread.value = 0
    }
}
