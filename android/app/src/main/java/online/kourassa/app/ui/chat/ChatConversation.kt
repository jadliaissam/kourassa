package online.kourassa.app.ui.chat

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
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
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import online.kourassa.app.AppGraph
import online.kourassa.app.R
import online.kourassa.app.api.ApiResult
import online.kourassa.app.api.ChatApi
import online.kourassa.app.api.ChatMessage
import online.kourassa.app.api.ChatPlace
import online.kourassa.app.chat.Conversation
import online.kourassa.app.chat.Pending
import online.kourassa.app.i18n.tr
import online.kourassa.app.ui.common.Dates
import online.kourassa.app.ui.common.ErrorText
import online.kourassa.app.ui.common.rememberFileOpener
import online.kourassa.app.ui.kit.Banner
import online.kourassa.app.ui.kit.GhostButton
import online.kourassa.app.ui.kit.KTextField
import online.kourassa.app.ui.kit.PrimaryButton
import online.kourassa.app.ui.student.Picker
import online.kourassa.app.api.Choice
import online.kourassa.app.ui.theme.KTheme
import online.kourassa.app.ui.theme.Radii
import online.kourassa.app.ui.theme.Tone

val CHAT_ERRORS = mapOf(
    "invalid_body" to R.string.chat_error_body,
    "chat_disabled" to R.string.chat_error_disabled,
    "invalid_file" to R.string.chat_error_file,
    "upload_missing" to R.string.chat_error_file,
    "upload_mismatch" to R.string.chat_error_file,
    "message_deleted" to R.string.chat_error_messageDeleted,
    "chat_muted" to R.string.chat_error_muted,
    "not_author" to R.string.chat_error_notAuthor,
    "not_found" to R.string.chat_error_notFound,
    "not_reportable" to R.string.chat_error_notReportable,
    "already_reported" to R.string.chat_error_alreadyReported,
    "class_read_only" to R.string.chat_error_readOnly,
    "invalid_reason" to R.string.chat_error_reason,
    "invalid_reply" to R.string.chat_error_invalidReply,
    "invalid_emoji" to R.string.chat_error_invalidEmoji,
)

private val REPORT_KIND = mapOf(
    "disrespectful" to R.string.chat_report_kind_disrespectful,
    "spam" to R.string.chat_report_kind_spam,
    "cheating" to R.string.chat_report_kind_cheating,
    "personal_data" to R.string.chat_report_kind_personal_data,
    "other" to R.string.chat_report_kind_other,
)

/**
 * A conversation (web ChatConversation): the log, newest at the bottom, older
 * pages on scrolling up, the composer with a reply and a file, long-press
 * actions (reply, react, copy, delete one's own, report), typing, read marks
 * and the queued sends.
 */
@OptIn(ExperimentalFoundationApi::class, ExperimentalLayoutApi::class)
@Composable
fun ChatConversation(
    graph: AppGraph,
    place: ChatPlace,
    canSend: Boolean,
    classChannel: Boolean,
    canReport: Boolean,
    emojis: List<String>,
    disabledNotice: String? = null,
    modifier: Modifier = Modifier,
) {
    val c = KTheme.colors
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val clipboard = LocalClipboardManager.current
    val openFile = rememberFileOpener(graph)
    val conv = remember(place) { Conversation(context.applicationContext, graph.chatApi, graph.realtime, scope, place, graph.session.account?.id) }
    LaunchedEffect(conv) { conv.start() }
    val list = rememberLazyListState()
    var reply by remember(place) { mutableStateOf<ChatMessage?>(null) }
    var acting by remember { mutableStateOf<ChatMessage?>(null) }
    var reporting by remember { mutableStateOf<ChatMessage?>(null) }
    var deleting by remember { mutableStateOf<ChatMessage?>(null) }
    var error by remember { mutableStateOf<ApiResult<*>?>(null) }
    val pins = remember(place) { mutableStateOf<List<ChatMessage>>(emptyList()) }
    var showPins by remember { mutableStateOf(false) }
    LaunchedEffect(place, conv.pinsVersion) {
        if (classChannel) (graph.chatApi.pins(place.channelId) as? ApiResult.Ok)?.let { pins.value = it.value }
    }
    // Reversed layout: item 0 is the newest; the end of the list is the oldest.
    val rows = conv.messages.asReversed()
    LaunchedEffect(list, conv) {
        snapshotFlow { list.firstVisibleItemIndex to list.layoutInfo.visibleItemsInfo.lastOrNull()?.index }.collect { (first, last) ->
            if (first == 0) conv.seenNewest()
            if (last != null && last >= rows.size + conv.pending.size - 3) conv.loadOlder()
        }
    }
    LaunchedEffect(conv.messages.size, conv.pending.size) { if (list.firstVisibleItemIndex <= 1) list.animateScrollToItem(0) }

    Column(modifier.fillMaxSize()) {
        if (classChannel && pins.value.isNotEmpty()) {
            Row(
                Modifier.fillMaxWidth().background(c.surfaceSunken).clickable { showPins = true }.padding(horizontal = 16.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(stringResource(R.string.discussion_pinnedBanner) + " · ", style = MaterialTheme.typography.labelMedium, color = c.primaryFg)
                Text(Conversation.excerpt(pins.value.first()), style = MaterialTheme.typography.bodySmall, color = c.fg, maxLines = 1, modifier = Modifier.weight(1f))
                if (pins.value.size > 1) Text("+${pins.value.size - 1}", style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
            }
        }
        disabledNotice?.let { Banner(it, Tone.Neutral, Modifier.padding(horizontal = 12.dp, vertical = 6.dp)) }
        ErrorText.text(conv.failure ?: error, CHAT_ERRORS)?.let { Banner(it, Tone.Danger, Modifier.padding(horizontal = 12.dp, vertical = 6.dp), onDismiss = { error = null }) }
        Box(Modifier.weight(1f).fillMaxWidth()) {
            if (!conv.loading && conv.messages.isEmpty() && conv.pending.isEmpty()) {
                Text(stringResource(R.string.chat_empty), color = c.fgMuted, modifier = Modifier.align(Alignment.Center))
            }
            LazyColumn(
                state = list,
                reverseLayout = true,
                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
                modifier = Modifier.fillMaxSize(),
            ) {
                items(conv.pending.asReversed(), key = { "p" + it.clientId }) { p -> PendingBubble(p, onRetry = { conv.retry(p) }, onDiscard = { conv.discard(p) }) }
                items(rows, key = { it.id }) { m ->
                    Bubble(
                        m,
                        onLongPress = { if (m.deleted == null) acting = m },
                        onReact = { e -> scope.launch { (conv.react(m, e) as? ApiResult.HttpError)?.let { error = it } } },
                        onOpenFile = { f -> openFile("/app/files/${f.id}", f.name, f.mime) },
                    )
                }
            }
        }
        val typers = conv.typing.values.map { it.first.ifBlank { stringResource(R.string.chat_typing_someone) } }
        if (typers.isNotEmpty()) {
            val text = when (typers.size) {
                1 -> tr(R.string.chat_typing_one, "name" to typers[0])
                2 -> tr(R.string.chat_typing_two, "first" to typers[0], "second" to typers[1])
                else -> stringResource(R.string.chat_typing_many)
            }
            Text(text, style = MaterialTheme.typography.labelSmall, color = c.fgMuted, modifier = Modifier.padding(horizontal = 16.dp).semantics { liveRegion = LiveRegionMode.Polite })
        }
        if (canSend) {
            Composer(graph, conv, reply, onCancelReply = { reply = null }, onSent = { reply = null }, onError = { error = it })
        }
    }

    acting?.let { m ->
        MessageActions(
            m, emojis,
            canReply = canSend,
            canDelete = m.mine,
            canReport = canReport && classChannel && !m.mine,
            onDismiss = { acting = null },
            onReply = { reply = m; acting = null },
            onReact = { e -> acting = null; scope.launch { (conv.react(m, e) as? ApiResult.HttpError)?.let { error = it } } },
            onCopy = { clipboard.setText(AnnotatedString(m.body)); acting = null },
            onDelete = { deleting = m; acting = null },
            onReport = { reporting = m; acting = null },
        )
    }
    deleting?.let { m ->
        AlertDialog(
            onDismissRequest = { deleting = null },
            title = { Text(stringResource(R.string.chat_deleteTitle)) },
            text = { Text(stringResource(R.string.chat_deleteBody)) },
            confirmButton = { PrimaryButton(stringResource(R.string.chat_deleteLabel), onClick = { deleting = null; scope.launch { (conv.delete(m) as? ApiResult.HttpError)?.let { error = it } } }) },
            dismissButton = { GhostButton(stringResource(R.string.common_cancel), onClick = { deleting = null }) },
            containerColor = c.surface,
        )
    }
    reporting?.let { m -> ReportDialog(graph, m, onDone = { reporting = null }) }
    if (showPins) {
        AlertDialog(
            onDismissRequest = { showPins = false },
            title = { Text(stringResource(R.string.discussion_pinsTitle)) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    if (pins.value.isEmpty()) Text(stringResource(R.string.discussion_pinsEmpty))
                    pins.value.forEach { p ->
                        Column {
                            Text(p.sender?.name ?: stringResource(R.string.chat_accountDeleted), style = MaterialTheme.typography.labelMedium, color = c.fgMuted)
                            Text(p.body.ifBlank { p.file?.name.orEmpty() }, style = MaterialTheme.typography.bodyMedium, color = c.fg)
                        }
                    }
                }
            },
            confirmButton = { GhostButton(stringResource(R.string.common_close), onClick = { showPins = false }) },
            containerColor = c.surface,
        )
    }
}

@OptIn(ExperimentalFoundationApi::class, ExperimentalLayoutApi::class)
@Composable
private fun Bubble(m: ChatMessage, onLongPress: () -> Unit, onReact: (String) -> Unit, onOpenFile: (online.kourassa.app.api.ChatFile) -> Unit) {
    val c = KTheme.colors
    val mine = m.mine
    val shape = RoundedCornerShape(18.dp, 18.dp, if (mine) 6.dp else 18.dp, if (mine) 18.dp else 6.dp)
    val actionsLabel = tr(R.string.chat_actions, "name" to (m.sender?.name ?: ""))
    Column(Modifier.fillMaxWidth(), horizontalAlignment = if (mine) Alignment.End else Alignment.Start) {
        if (!mine) {
            val role = if (m.sender?.role == "professor") " · " + stringResource(R.string.chat_professor) else ""
            Text((m.sender?.name ?: stringResource(R.string.chat_accountDeleted)) + role, style = MaterialTheme.typography.labelSmall, color = c.fgMuted, modifier = Modifier.padding(start = 8.dp, bottom = 2.dp))
        }
        Column(
            Modifier.widthIn(max = 320.dp)
                .background(if (mine) c.primary else c.surface, shape)
                .border(1.dp, if (mine) c.primary else c.border, shape)
                .combinedClickable(onClick = {}, onLongClick = onLongPress, onLongClickLabel = actionsLabel)
                .padding(horizontal = 12.dp, vertical = 8.dp),
        ) {
            val fg = if (mine) c.fgOnBrand else c.fg
            val muted = if (mine) c.fgOnBrand.copy(alpha = 0.75f) else c.fgMuted
            val d = m.deleted
            if (d != null) {
                val text = when (d.by) {
                    "author" -> R.string.chat_deletedByAuthor
                    "professor" -> R.string.chat_deletedByProfessor
                    "account" -> R.string.chat_deletedAccount
                    else -> R.string.chat_deletedUnknown
                }
                Text(stringResource(text), style = MaterialTheme.typography.bodyMedium.copy(fontStyle = FontStyle.Italic), color = muted)
            } else {
                m.replyTo?.let { r ->
                    Column(Modifier.padding(bottom = 6.dp).background(if (mine) c.primaryHover else c.surfaceSunken, Radii.Small).padding(8.dp)) {
                        Text(r.author ?: stringResource(R.string.chat_accountDeleted), style = MaterialTheme.typography.labelSmall, color = muted)
                        Text(if (r.deleted) stringResource(R.string.chat_deletedUnknown) else r.excerpt, style = MaterialTheme.typography.bodySmall, color = fg, maxLines = 2)
                    }
                }
                m.file?.let { f ->
                    val fileLabel = tr(R.string.chat_download, "name" to f.name)
                    Row(
                        Modifier.padding(bottom = if (m.body.isNotEmpty()) 6.dp else 0.dp).clickable(onClickLabel = fileLabel) { onOpenFile(f) },
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Icon(painterResource(R.drawable.ic_download), contentDescription = null, tint = fg, modifier = Modifier.size(18.dp))
                        Text(f.name, style = MaterialTheme.typography.bodyMedium, color = fg)
                    }
                }
                if (m.body.isNotEmpty()) Text(m.body, style = MaterialTheme.typography.bodyLarge, color = fg)
            }
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                if (m.pinned) Text(stringResource(R.string.discussion_pinnedBadge), style = MaterialTheme.typography.labelSmall, color = muted)
                if (m.answer != null) Text(stringResource(R.string.discussion_answered), style = MaterialTheme.typography.labelSmall, color = muted)
                Dates.parse(m.createdAt)?.let { Text(Dates.time(it, null), style = MaterialTheme.typography.labelSmall, color = muted) }
            }
        }
        if (m.reactions.isNotEmpty()) {
            FlowRow(Modifier.padding(top = 2.dp), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                m.reactions.forEach { r ->
                    val state = stringResource(if (r.mine) R.string.discussion_reactionMine else R.string.discussion_reactionOthers)
                    val label = tr(R.string.discussion_reactionChip, "emoji" to r.emoji, "count" to r.count, "state" to state)
                    Box(
                        Modifier.heightIn(min = 32.dp).background(if (r.mine) c.primarySubtle else c.surfaceSunken, Radii.Pill)
                            .border(1.dp, if (r.mine) c.primary else c.border, Radii.Pill)
                            .clickable(onClickLabel = label) { onReact(r.emoji) }.padding(horizontal = 8.dp, vertical = 4.dp)
                            .semantics { contentDescription = label },
                        contentAlignment = Alignment.Center,
                    ) { Text("${r.emoji} ${r.count}", style = MaterialTheme.typography.labelMedium, color = c.fg) }
                }
            }
        }
    }
}

@Composable
private fun PendingBubble(p: Pending, onRetry: () -> Unit, onDiscard: () -> Unit) {
    val c = KTheme.colors
    Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.End) {
        Column(Modifier.widthIn(max = 320.dp).background(c.primarySubtle, RoundedCornerShape(16.dp)).padding(horizontal = 12.dp, vertical = 8.dp)) {
            p.fileName?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = c.fg) }
            if (p.body.isNotEmpty()) Text(p.body, style = MaterialTheme.typography.bodyLarge, color = c.fg)
            Text(stringResource(if (p.failed != null) R.string.chat_failed else R.string.chat_sending), style = MaterialTheme.typography.labelSmall, color = if (p.failed != null) c.dangerFg else c.fgMuted)
        }
        if (p.failed != null) {
            ErrorText.text(online.kourassa.app.api.ApiResult.HttpError(400, p.failed, ""), CHAT_ERRORS)?.let { Text(it, style = MaterialTheme.typography.labelSmall, color = c.dangerFg) }
            Row {
                GhostButton(stringResource(R.string.chat_retry), onClick = onRetry)
                GhostButton(stringResource(R.string.chat_discard), onClick = onDiscard)
            }
        }
    }
}

@Composable
private fun Composer(graph: AppGraph, conv: Conversation, reply: ChatMessage?, onCancelReply: () -> Unit, onSent: () -> Unit, onError: (ApiResult<*>) -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var text by remember(conv) { mutableStateOf("") }
    var uploading by remember { mutableStateOf<String?>(null) }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        val picked = graph.filesApi.describe(uri) ?: return@rememberLauncherForActivityResult
        uploading = picked.name
        scope.launch {
            val up = graph.filesApi.upload("chat_attachment", picked, conv.place.channelId)
            uploading = null
            if (up is ApiResult.Ok) {
                conv.send(text.trim(), reply, up.value.id, up.value.name)
                text = ""
                onSent()
            } else onError(up)
        }
    }
    Column(Modifier.fillMaxWidth().background(c.surface)) {
        HorizontalDivider(color = c.border)
        reply?.let { r ->
            Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(tr(R.string.discussion_replyingTo, "name" to (r.sender?.name ?: "")), style = MaterialTheme.typography.labelSmall, color = c.primaryFg)
                    Text(Conversation.excerpt(r), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, maxLines = 1)
                }
                IconButton(onClick = onCancelReply) { Icon(painterResource(R.drawable.ic_close), stringResource(R.string.discussion_replyCancel), tint = c.fgMuted) }
            }
        }
        uploading?.let { Text(tr(R.string.chat_uploadProgress, "name" to it), style = MaterialTheme.typography.labelSmall, color = c.fgMuted, modifier = Modifier.padding(horizontal = 16.dp)) }
        Row(Modifier.fillMaxWidth().padding(8.dp), verticalAlignment = Alignment.Bottom) {
            IconButton(onClick = { picker.launch(arrayOf("*/*")) }, enabled = uploading == null) {
                Icon(painterResource(R.drawable.ic_link), stringResource(R.string.chat_attach), tint = c.fgMuted)
            }
            KTextField(
                value = text,
                onValueChange = { if (it.length <= ChatApi.MAX_BODY) { text = it; if (it.isNotEmpty()) conv.typed() } },
                label = stringResource(R.string.chat_placeholder),
                modifier = Modifier.weight(1f),
                singleLine = false,
            )
            IconButton(
                onClick = {
                    val body = text.trim()
                    if (body.isEmpty()) return@IconButton
                    conv.send(body, reply)
                    text = ""
                    onSent()
                },
                enabled = text.isNotBlank() && uploading == null,
            ) { Icon(painterResource(R.drawable.ic_send), stringResource(R.string.chat_send), tint = if (text.isNotBlank()) c.primaryFg else c.fgMuted) }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun MessageActions(
    m: ChatMessage,
    emojis: List<String>,
    canReply: Boolean,
    canDelete: Boolean,
    canReport: Boolean,
    onDismiss: () -> Unit,
    onReply: () -> Unit,
    onReact: (String) -> Unit,
    onCopy: () -> Unit,
    onDelete: () -> Unit,
    onReport: () -> Unit,
) {
    val c = KTheme.colors
    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = c.surface) {
        Column(Modifier.padding(horizontal = 16.dp, vertical = 8.dp).padding(bottom = 24.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                emojis.forEach { e ->
                    Box(
                        Modifier.size(44.dp).clickable(onClickLabel = stringResource(R.string.discussion_react) + " " + e) { onReact(e) },
                        contentAlignment = Alignment.Center,
                    ) { Text(e, style = MaterialTheme.typography.titleLarge) }
                }
            }
            HorizontalDivider(color = c.border, modifier = Modifier.padding(vertical = 6.dp))
            if (canReply) ActionRow(stringResource(R.string.discussion_reply), onReply)
            if (m.body.isNotEmpty()) ActionRow(stringResource(R.string.calendarFeed_copy), onCopy)
            if (canDelete) ActionRow(stringResource(R.string.chat_deleteLabel), onDelete, danger = true)
            if (canReport) ActionRow(stringResource(R.string.chat_report_label), onReport)
        }
    }
}

@Composable
private fun ActionRow(text: String, onClick: () -> Unit, danger: Boolean = false) {
    val c = KTheme.colors
    Text(
        text,
        style = MaterialTheme.typography.bodyLarge,
        color = if (danger) c.dangerFg else c.fg,
        modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).clickable(onClick = onClick).padding(vertical = 12.dp),
    )
}

@Composable
private fun ReportDialog(graph: AppGraph, m: ChatMessage, onDone: () -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var kind by remember { mutableStateOf("") }
    var details by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var sent by remember { mutableStateOf(false) }
    AlertDialog(
        onDismissRequest = { if (!busy) onDone() },
        title = { Text(stringResource(R.string.chat_report_title)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                if (sent) {
                    Text(stringResource(R.string.chat_report_sent), color = c.successFg)
                } else {
                    Text(stringResource(R.string.chat_report_body), style = MaterialTheme.typography.bodySmall, color = c.fgMuted)
                    ErrorText.text(failure, CHAT_ERRORS)?.let { Text(it, color = c.dangerFg) }
                    Picker(stringResource(R.string.chat_review_kind), ChatApi.REPORT_KINDS.map { Choice(it, stringResource(REPORT_KIND.getValue(it))) }, kind, "—", !busy) { kind = it }
                    KTextField(value = details, onValueChange = { if (it.length <= 300) details = it }, label = stringResource(R.string.chat_report_reason), hint = stringResource(R.string.chat_report_reasonHint), modifier = Modifier.fillMaxWidth(), singleLine = false, enabled = !busy)
                }
            }
        },
        confirmButton = {
            if (sent) GhostButton(stringResource(R.string.common_close), onClick = onDone)
            else PrimaryButton(stringResource(R.string.chat_report_submit), loading = busy, enabled = !busy, onClick = {
                busy = true
                scope.launch {
                    val r = graph.chatApi.report(m.id, kind.ifEmpty { null }, details.trim())
                    busy = false
                    if (r is ApiResult.Ok) sent = true else failure = r
                }
            })
        },
        dismissButton = { if (!sent) GhostButton(stringResource(R.string.common_cancel), onClick = onDone, enabled = !busy) },
        containerColor = c.surface,
    )
}
