package online.kourassa.app.ui.notifications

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
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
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
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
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
import online.kourassa.app.ui.kit.autoMirror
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
        Row(Modifier.fillMaxWidth().padding(horizontal = 4.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = onBack) {
                Icon(painterResource(R.drawable.ic_arrow_back), stringResource(R.string.account_phone_back), tint = c.fgMuted, modifier = Modifier.autoMirror())
            }
            Text(
                stringResource(R.string.notifications_title),
                style = MaterialTheme.typography.titleLarge,
                color = c.fg,
                modifier = Modifier.weight(1f).semantics { heading() },
            )
            if (!readOnly && unread > 0) {
                GhostButton(stringResource(R.string.notifications_markAll), onClick = { scope.launch { graph.notifications.readAll(); load(false) } })
            }
        }
        HorizontalDivider(color = c.border)
        if (readOnly) Text(stringResource(R.string.notifications_readOnly), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, modifier = Modifier.padding(16.dp))
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
            when {
                items.isEmpty() && loading -> Column(Modifier.widthIn(max = 640.dp).padding(16.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
                    repeat(5) { Skeleton(Modifier.fillMaxWidth(), height = 44.dp) }
                }
                items.isEmpty() && failure != null -> ErrorState(ErrorText.text(failure) ?: "", onRetry = { scope.launch { load(false) } }, modifier = Modifier.widthIn(max = 640.dp))
                items.isEmpty() -> EmptyState(stringResource(R.string.notifications_empty), body = stringResource(R.string.notifications_emptyHint), icon = R.drawable.ic_notifications)
                else -> LazyColumn(Modifier.widthIn(max = 640.dp).fillMaxSize(), contentPadding = PaddingValues(vertical = 8.dp)) {
                    items(items, key = { it.id }) { n ->
                        val shown = NotificationText.describe(n, res, account.activeOrgTimezone)
                        NotificationRow(n, shown, onOpen = {
                            if (n.unread && !readOnly) {
                                scope.launch {
                                    if (graph.notifications.markRead(n.id) is ApiResult.Ok) {
                                        val i = items.indexOfFirst { it.id == n.id }
                                        if (i >= 0) items[i] = n.copy(readAt = "now")
                                    }
                                }
                            }
                        })
                    }
                    if (next.isNotEmpty()) {
                        item {
                            Box(Modifier.fillMaxWidth().padding(12.dp), contentAlignment = Alignment.Center) {
                                GhostButton(stringResource(R.string.notifications_more), onClick = { scope.launch { load(true) } }, enabled = !loading)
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
        Modifier.fillMaxWidth().heightIn(min = 64.dp)
            .clickable(role = Role.Button, onClick = onOpen)
            .background(if (n.unread) c.primarySubtle.copy(alpha = 0.35f) else c.canvas)
            .padding(horizontal = 16.dp, vertical = 12.dp)
            .semantics(mergeDescendants = true) { if (n.unread) contentDescription = "${shown.text}, $unreadLabel" },
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        IconTile(shown.icon, if (n.unread) Tone.Brand else Tone.Neutral, size = 40)
        Column(Modifier.weight(1f)) {
            Text(shown.text, style = MaterialTheme.typography.bodyMedium, color = c.fg)
            Text(NotificationText.formatDate(n.createdAt, null), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
        }
        if (n.unread) Box(Modifier.size(8.dp).background(c.primary, CircleShape))
    }
}
