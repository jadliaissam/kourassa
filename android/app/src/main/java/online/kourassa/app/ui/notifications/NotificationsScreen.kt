package online.kourassa.app.ui.notifications

import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.Account
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.Notification
import online.kourassa.app.notifications.NotificationText
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.kit.EmptyState
import online.kourassa.app.ui.kit.ErrorState
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.IconTile
import online.kourassa.app.ui.kit.Skeleton
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Tone

/**
 * The bell's list (web NotificationBell's panel, as a full screen): newest
 * first, 20 at a time, unread ones marked; opening one marks it read. Reloads
 * when the socket says something changed. An impersonation reads only.
 */
@Composable
fun NotificationsScreen(graph: AppGraph, account: Account, onBack: () -> Unit) {
    val c = KTheme.colors
    val res = LocalContext.current.resources
    val scope = rememberCoroutineScope()
    val items = remember { mutableStateListOf<Notification>() }
    var next by remember { mutableStateOf("") }
    var loading by remember { mutableStateOf(true) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    val changes by graph.notifications.changes.collectAsStateWithLifecycle()
    val unread by graph.notifications.unread.collectAsStateWithLifecycle()
    val readOnly = account.impersonating
    suspend fun load(more: Boolean) {
        loading = true
        val r = graph.notificationsApi.list(before = if (more) next else null)
        if (r is ApiResult.Ok) {
            if (!more) items.clear()
            items.addAll(r.value.notifications.filter { n -> items.none { it.id == n.id } })
            next = r.value.next
            failure = null
        } else {
            failure = r
        }
        loading = false
    }
    LaunchedEffect(changes) { load(more = false) }
    Column(Modifier.fillMaxSize().background(c.canvas).testTag("notifications")) {
        online.kourassa.app.ui.kit.ScreenHeader(stringResource(R.string.notifications_title), onBack = onBack) {
            if (!readOnly && unread > 0) {
                GhostButton(stringResource(R.string.notifications_markAll), onClick = { scope.launch { graph.notifications.readAll(); load(false) } })
            }
        }
        if (readOnly) Text(stringResource(R.string.notifications_readOnly), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(16.dp))
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
            when {
                items.isEmpty() && loading -> Column(Modifier.widthIn(max = 640.dp).padding(16.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
                    repeat(5) { Skeleton(Modifier.fillMaxWidth(), height = 44.dp) }
                }
                items.isEmpty() && failure != null -> ErrorState(ErrorText.text(failure) ?: "", onRetry = { scope.launch { load(false) } }, modifier = Modifier.widthIn(max = 640.dp))
                items.isEmpty() -> EmptyState(stringResource(R.string.notifications_empty), body = stringResource(R.string.notifications_emptyHint), icon = R.drawable.ic_notifications)
                else -> LazyColumn(Modifier.widthIn(max = 640.dp).fillMaxSize(), contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 8.dp, bottom = 16.dp)) {
                    itemsIndexed(items, key = { _, it -> it.id }) { i, n ->
                        val shown = NotificationText.describe(n, res, account.activeOrgTimezone)
                        online.kourassa.app.ui.kit.GroupSegment(i, items.size) { NotificationRow(n, shown, onOpen = {
                            if (n.unread && !readOnly) {
                                scope.launch {
                                    if (graph.notifications.markRead(n.id) is ApiResult.Ok) {
                                        val i = items.indexOfFirst { it.id == n.id }
                                        if (i >= 0) items[i] = n.copy(readAt = "now")
                                    }
                                }
                            }
                        }) }
                    }
                    if (next.isNotEmpty()) {
                        item {
                            Box(Modifier.fillMaxWidth().padding(12.dp), contentAlignment = Alignment.Center) {
                                online.kourassa.app.ui.kit.SecondaryButton(stringResource(R.string.notifications_more), onClick = { scope.launch { load(true) } }, enabled = !loading, modifier = Modifier.fillMaxWidth())
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun NotificationRow(n: Notification, shown: NotificationText.Shown, onOpen: () -> Unit) {
    val c = KTheme.colors
    val unreadLabel = stringResource(R.string.notifications_unread)
    Row(
        Modifier.fillMaxWidth().heightIn(min = 58.dp)
            .clickable(role = Role.Button, onClick = onOpen)
            .padding(horizontal = 14.dp, vertical = 10.dp)
            .semantics(mergeDescendants = true) { if (n.unread) contentDescription = "${shown.text}, $unreadLabel" },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        IconTile(shown.icon, if (n.unread) Tone.Brand else Tone.Neutral)
        Column(Modifier.weight(1f)) {
            Text(shown.text, style = MaterialTheme.typography.titleSmall, color = c.fg)
            Text(NotificationText.formatDate(n.createdAt, null), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
        }
        if (n.unread) Box(Modifier.size(9.dp).background(c.primary, CircleShape))
    }
}
