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
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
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
import online.kourassa.app.i18n.trp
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
    "pin_limit" to R.string.chat_error_pinLimit,
    "not_a_reply" to R.string.chat_error_notAReply,
    "not_class_channel" to R.string.chat_error_notClassChannel,
    "member_not_found" to R.string.chat_mute_unknown,
    "file_too_large" to R.string.files_error_file_too_large,
    "type_not_allowed" to R.string.files_error_type_not_allowed,
    "invalid_name" to R.string.files_error_invalid_name,
    "invalid_size" to R.string.files_error_invalid_size,
    "files_not_configured" to R.string.files_error_files_not_configured,
    "upload_refused" to R.string.files_error_upload_refused,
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
 * and the queued sends. The class's owner ([moderator], M8-T04b, UX3-T01s)
 * also pins, marks answers, deletes anyone's message and mutes an author
 * (with [classId]); [classId] adds the search and the shared files (UX3-T03s).
 * [focus] brings a message into view (a pin, a search hit, a report).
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
    classId: String? = null,
    moderator: Boolean = place is ChatPlace.Channel && graph.session.account?.isProfessor == true && graph.session.account?.impersonating != true,
    canPinNew: Boolean = true,
    focus: String? = null,
    onFocusDone: () -> Unit = {},
    draft: String? = null,
    onReplyPrivate: ((ChatMessage) -> Unit)? = null,
    tools: Boolean = classId != null && place is ChatPlace.Channel,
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
    var showSearch by remember { mutableStateOf(false) }
    var showFiles by remember { mutableStateOf(false) }
    var notice by remember { mutableStateOf<String?>(null) }
    var highlighted by remember { mutableStateOf<String?>(null) }
    var jump by remember(place) { mutableStateOf(focus) }
    LaunchedEffect(focus) { if (focus != null) jump = focus }
    LaunchedEffect(place, conv.pinsVersion) {
        if (classChannel) (graph.chatApi.pins(place.channelId) as? ApiResult.Ok)?.let { pins.value = it.value }
    }
    // The owner's mute from a message (class channel): the class's active members by account.
    val mod = remember(graph) { online.kourassa.app.api.ModerationApi(graph.http) }
    val muting = moderator && classChannel && classId != null
    var membersTick by remember { mutableStateOf(0) }
    val members = online.kourassa.app.ui.common.rememberLoaded(classId, muting, membersTick) {
        if (muting && classId != null) graph.profApi.allMembers(classId) else ApiResult.Ok(emptyList<online.kourassa.app.api.Member>())
    }
    val byAccount = members.value.orEmpty().filter { it.status == "active" }.associateBy { it.accountId }
    val missingText = stringResource(R.string.chat_reports_missing)
    val notReachedText = stringResource(R.string.chat_reports_notReached)
    // Reversed layout: item 0 is the newest; the end of the list is the oldest.
    val rows = conv.messages.asReversed()
    LaunchedEffect(list, conv) {
        snapshotFlow { list.firstVisibleItemIndex to list.layoutInfo.visibleItemsInfo.lastOrNull()?.index }.collect { (first, last) ->
            if (first == 0) conv.seenNewest()
            if (last != null && last >= rows.size + conv.pending.size - 3) conv.loadOlder()
        }
    }
    LaunchedEffect(conv.messages.size, conv.pending.size) { if (jump == null && list.firstVisibleItemIndex <= 1) list.animateScrollToItem(0) }
    LaunchedEffect(highlighted) { if (highlighted != null) { delay(2500); highlighted = null } }
    // A jump: older pages until the message is held, then it is scrolled to and highlighted (web loadUntil).
    LaunchedEffect(jump, conv) {
        val id = jump ?: return@LaunchedEffect
        notice = null
        snapshotFlow { conv.loading }.first { !it }
        when (conv.loadUntil(id)) {
            "found" -> {
                val i = conv.messages.asReversed().indexOfFirst { it.id == id }
                if (i >= 0) list.animateScrollToItem(conv.pending.size + i)
                highlighted = id
                jump = null
                onFocusDone()
            }
            "absent" -> { notice = missingText; jump = null; onFocusDone() }
            else -> { notice = notReachedText; jump = null; onFocusDone() }
        }
    }

    Column(modifier.fillMaxSize().testTag("chat-conversation")) {
        if ((classChannel && pins.value.isNotEmpty()) || tools) {
            Row(Modifier.fillMaxWidth().background(c.surfaceSunken), verticalAlignment = Alignment.CenterVertically) {
                if (classChannel && pins.value.isNotEmpty()) {
                    Row(
                        Modifier.weight(1f).heightIn(min = 44.dp).clickable(onClickLabel = stringResource(R.string.discussion_pinsTitle)) { showPins = true }.padding(horizontal = 16.dp, vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(stringResource(R.string.discussion_pinnedBanner) + " · ", style = MaterialTheme.typography.labelMedium, color = c.primaryFg)
                        Text(Conversation.excerpt(pins.value.first()), style = MaterialTheme.typography.bodySmall, color = c.fg, maxLines = 1, modifier = Modifier.weight(1f))
                        if (pins.value.size > 1) Text("+${pins.value.size - 1}", style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                    }
                } else {
                    androidx.compose.foundation.layout.Spacer(Modifier.weight(1f))
                }
                if (tools) {
                    IconButton(onClick = { showSearch = true }) { Icon(painterResource(R.drawable.ic_search), stringResource(R.string.discussion_search_open), tint = c.fgMuted) }
                    // The shared files are the owner's (web DiscussionDetails); a student has the search only.
                    if (moderator) IconButton(onClick = { showFiles = true }) { Icon(painterResource(R.drawable.ic_download), stringResource(R.string.discussion_files_title), tint = c.fgMuted) }
                }
            }
        }
        disabledNotice?.let { Banner(it, Tone.Neutral, Modifier.padding(horizontal = 12.dp, vertical = 6.dp)) }
        notice?.let { Banner(it, Tone.Neutral, Modifier.padding(horizontal = 12.dp, vertical = 6.dp), onDismiss = { notice = null }) }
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
                        highlighted = highlighted == m.id,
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
            Composer(graph, conv, reply, draft, onCancelReply = { reply = null }, onSent = { reply = null }, onError = { error = it })
        }
    }

    acting?.let { m ->
        val quoted = m.replyTo != null && !m.replyTo.deleted
        val author = m.sender?.let { s -> if (muting && s.role == "student") byAccount[s.id] else null }
        val muteDone = author?.let { tr(if (it.chatMutedAt != null) R.string.chat_mute_undone else R.string.chat_mute_done, "name" to (m.sender?.name ?: "")) }
        MessageActions(
            m, emojis,
            canReply = canSend,
            canDelete = m.mine || moderator,
            canReport = canReport && classChannel && !m.mine && !moderator,
            onDismiss = { acting = null },
            onReply = { reply = m; acting = null },
            onReact = { e -> acting = null; scope.launch { (conv.react(m, e) as? ApiResult.HttpError)?.let { error = it } } },
            onCopy = { clipboard.setText(AnnotatedString(m.body)); acting = null },
            onDelete = { deleting = m; acting = null },
            onReport = { reporting = m; acting = null },
            pinLabel = if (moderator && classChannel && (m.pinned || canPinNew)) stringResource(if (m.pinned) R.string.discussion_unpin else R.string.discussion_pin) else null,
            onPin = { acting = null; scope.launch { (conv.pin(m, !m.pinned) as? ApiResult.HttpError)?.let { error = it } } },
            answerLabel = if (moderator && classChannel && quoted && (m.answer != null || canPinNew)) stringResource(if (m.answer != null) R.string.discussion_unmarkAnswer else R.string.discussion_markAnswer) else null,
            onAnswer = { acting = null; scope.launch { (conv.answer(m, m.answer == null) as? ApiResult.HttpError)?.let { error = it } } },
            replyPrivateLabel = if (onReplyPrivate != null && moderator && classChannel && !m.mine && author != null) stringResource(R.string.discussion_replyPrivate) else null,
            onReplyPrivate = { acting = null; onReplyPrivate?.invoke(m) },
            muteLabel = author?.let { tr(if (it.chatMutedAt != null) R.string.chat_mute_off else R.string.chat_mute_on, "name" to (m.sender?.name ?: "")) },
            onMute = {
                acting = null
                val a = author ?: return@MessageActions
                val cid = classId ?: return@MessageActions
                scope.launch {
                    when (val r = mod.setMute(cid, a.id, a.chatMutedAt == null)) {
                        is ApiResult.Ok -> { notice = muteDone; membersTick++ }
                        else -> error = r
                    }
                }
            },
        )
    }
    deleting?.let { m ->
        val other = !m.mine
        AlertDialog(
            onDismissRequest = { deleting = null },
            title = { Text(stringResource(if (other) R.string.chat_deleteOtherTitle else R.string.chat_deleteTitle)) },
            text = { Text(if (other) tr(R.string.chat_deleteOtherBody, "name" to (m.sender?.name ?: stringResource(R.string.chat_accountDeleted))) else stringResource(R.string.chat_deleteBody)) },
            confirmButton = { PrimaryButton(stringResource(if (other) R.string.chat_deleteOther else R.string.chat_deleteLabel), onClick = { deleting = null; scope.launch { (conv.delete(m) as? ApiResult.HttpError)?.let { error = it } } }) },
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
                        Column(Modifier.fillMaxWidth().heightIn(min = 44.dp).clickable(onClickLabel = stringResource(R.string.chat_reports_jumpInChat)) { showPins = false; jump = p.id }) {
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
    if (showSearch && classId != null) {
        ChatSheet(onDismiss = { showSearch = false }) {
            ChatSearchPanel(graph, classId, channelId = place.channelId, onJump = { _, id -> showSearch = false; jump = id }, lockChannel = true)
        }
    }
    if (showFiles) {
        ChatSheet(onDismiss = { showFiles = false }) { SharedFilesPanel(graph, place.channelId) }
    }
}

/** A tall bottom sheet for the search and the shared files. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ChatSheet(onDismiss: () -> Unit, content: @Composable () -> Unit) {
    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = KTheme.colors.surface, sheetState = androidx.compose.material3.rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        Box(Modifier.fillMaxWidth().heightIn(min = 320.dp).padding(bottom = 16.dp)) { content() }
    }
}

@OptIn(ExperimentalFoundationApi::class, ExperimentalLayoutApi::class)
@Composable
private fun Bubble(m: ChatMessage, highlighted: Boolean, onLongPress: () -> Unit, onReact: (String) -> Unit, onOpenFile: (online.kourassa.app.api.ChatFile) -> Unit) {
    val c = KTheme.colors
    val mine = m.mine
    val shape = RoundedCornerShape(16.dp, 16.dp, if (mine) 4.dp else 16.dp, if (mine) 16.dp else 4.dp)
    val actionsLabel = tr(R.string.chat_actions, "name" to (m.sender?.name ?: ""))
    Column(
        Modifier.fillMaxWidth().background(if (highlighted) c.warningSubtle else androidx.compose.ui.graphics.Color.Transparent, Radii.Small),
        horizontalAlignment = if (mine) Alignment.End else Alignment.Start,
    ) {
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
private fun Composer(graph: AppGraph, conv: Conversation, reply: ChatMessage?, draft: String?, onCancelReply: () -> Unit, onSent: () -> Unit, onError: (ApiResult<*>) -> Unit) {
    val c = KTheme.colors
    val scope = rememberCoroutineScope()
    var text by remember(conv, draft) { mutableStateOf(draft.orEmpty()) }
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
    pinLabel: String? = null,
    onPin: () -> Unit = {},
    answerLabel: String? = null,
    onAnswer: () -> Unit = {},
    replyPrivateLabel: String? = null,
    onReplyPrivate: () -> Unit = {},
    muteLabel: String? = null,
    onMute: () -> Unit = {},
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
            replyPrivateLabel?.let { ActionRow(it, onReplyPrivate) }
            if (m.body.isNotEmpty()) ActionRow(stringResource(R.string.calendarFeed_copy), onCopy)
            pinLabel?.let { ActionRow(it, onPin) }
            answerLabel?.let { ActionRow(it, onAnswer) }
            muteLabel?.let { ActionRow(it, onMute) }
            if (canDelete) ActionRow(stringResource(if (m.mine) R.string.chat_deleteLabel else R.string.chat_deleteOther), onDelete, danger = true)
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

// ---- Search and shared files (web DiscussionSearch.tsx, ChatFiles.tsx; UX3-T03s) ----

private val SEARCH_SCOPES = listOf("all", "messages", "people", "files")

/** An RFC 3339 instant in UTC, as the search's since/until take it. */
private fun rfc3339(d: java.util.Date): String =
    java.text.SimpleDateFormat("yyyy-MM-dd'T'HH:mm:ss'Z'", java.util.Locale.ROOT).apply { timeZone = java.util.TimeZone.getTimeZone("UTC") }.format(d)

/** A server highlight with its marked ranges (UTF-16, clamped, sorted; a bad span never throws) and the cut's ellipses. */
@Composable
private fun markedText(h: online.kourassa.app.api.ChatHighlight): AnnotatedString {
    val mark = androidx.compose.ui.text.SpanStyle(fontWeight = androidx.compose.ui.text.font.FontWeight.Bold, background = KTheme.colors.warningSubtle)
    val text = h.text
    return androidx.compose.ui.text.buildAnnotatedString {
        if (h.cutStart) append("… ")
        var at = 0
        h.matches.map { it.start.coerceIn(0, text.length) to it.end.coerceIn(0, text.length) }.filter { it.second > it.first }.sortedBy { it.first }.forEach { (s0, e) ->
            val start = maxOf(s0, at)
            if (e > start) {
                if (start > at) append(text.substring(at, start))
                pushStyle(mark)
                append(text.substring(start, e))
                pop()
                at = e
            }
        }
        if (at < text.length) append(text.substring(at))
        if (h.cutEnd) append(" …")
    }
}

/**
 * The discussion search (web DiscussionSearch): a query of 2 characters or
 * more, the scopes (all, messages, people, files), the "De" and "Période"
 * filters, the conversations with matches, then the hits; "Voir plus" pages a
 * scope. [channelId] limits it to one conversation (cleared by the user unless [lockChannel]). A
 * message hit calls [onJump]; a person with a DM calls [onOpenDm].
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ChatSearchPanel(
    graph: AppGraph,
    classId: String,
    channelId: String? = null,
    onJump: (channelId: String, messageId: String) -> Unit,
    onOpenDm: ((channelId: String, name: String) -> Unit)? = null,
    modifier: Modifier = Modifier,
    lockChannel: Boolean = false,
) {
    val c = KTheme.colors
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val openFile = rememberFileOpener(graph)
    val zone = graph.session.account?.activeOrgTimezone
    val meId = graph.session.account?.id
    var q by remember { mutableStateOf("") }
    var debounced by remember { mutableStateOf("") }
    var searchScope by remember { mutableStateOf("all") }
    var fromMe by remember { mutableStateOf(false) }
    var period by remember { mutableStateOf("all") }
    var chan by remember(channelId) { mutableStateOf(channelId) }
    var result by remember { mutableStateOf<online.kourassa.app.api.ChatSearchResult?>(null) }
    var messageHits by remember { mutableStateOf<List<online.kourassa.app.api.ChatMessageHit>>(emptyList()) }
    var fileHits by remember { mutableStateOf<List<online.kourassa.app.api.ChatFileHit>>(emptyList()) }
    var cursor by remember { mutableStateOf("") }
    var failure by remember { mutableStateOf<ApiResult<*>?>(null) }
    var loading by remember { mutableStateOf(false) }
    var moreBusy by remember { mutableStateOf(false) }
    var tick by remember { mutableStateOf(0) }
    LaunchedEffect(q) { delay(300); debounced = q.trim() }
    val ready = debounced.codePointCount(0, debounced.length) >= 2
    fun params(cur: String?): online.kourassa.app.api.ChatSearchParams {
        val now = java.util.Date()
        val since = when (period) {
            "today" -> Dates.startOfToday(zone)
            "week" -> Dates.plusDays(now, -7)
            "month" -> Dates.plusDays(now, -30)
            else -> null
        }
        return online.kourassa.app.api.ChatSearchParams(debounced, searchScope, if (fromMe) meId else null, since?.let { rfc3339(it) }, null, chan, cur)
    }
    LaunchedEffect(debounced, searchScope, fromMe, period, chan, tick) {
        if (!ready) { result = null; failure = null; return@LaunchedEffect }
        loading = true
        when (val r = graph.chatApi.search(classId, params(null))) {
            is ApiResult.Ok -> {
                result = r.value
                messageHits = r.value.messages?.hits.orEmpty()
                fileHits = r.value.files?.hits.orEmpty()
                cursor = (if (searchScope == "files") r.value.files?.nextCursor else r.value.messages?.nextCursor).orEmpty()
                failure = null
            }
            else -> { result = null; failure = r }
        }
        loading = false
    }
    val listState = rememberLazyListState()
    Column(modifier.fillMaxWidth().padding(horizontal = 16.dp).testTag("chat-search"), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(stringResource(R.string.discussion_search_title), style = MaterialTheme.typography.titleLarge, color = c.fg)
        KTextField(
            value = q,
            onValueChange = { q = it.take(200) },
            label = stringResource(R.string.discussion_search_field),
            modifier = Modifier.fillMaxWidth(),
            trailingIcon = { if (q.isNotEmpty()) IconButton(onClick = { q = "" }) { Icon(painterResource(R.drawable.ic_close), stringResource(R.string.discussion_search_clear), tint = c.fgMuted) } },
        )
        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            SEARCH_SCOPES.forEach { sc ->
                val label = stringResource(
                    when (sc) {
                        "messages" -> R.string.discussion_search_scope_messages
                        "people" -> R.string.discussion_search_scope_people
                        "files" -> R.string.discussion_search_scope_files
                        else -> R.string.discussion_search_scope_all
                    },
                )
                online.kourassa.app.ui.kit.FilterPill(label, searchScope == sc, onClick = { searchScope = sc })
            }
        }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            online.kourassa.app.ui.kit.FilterPill(stringResource(if (fromMe) R.string.discussion_search_from_me else R.string.discussion_search_from_all), fromMe, onClick = { fromMe = !fromMe })
            val next = mapOf("all" to "today", "today" to "week", "week" to "month", "month" to "all")
            val periodLabel = when (period) {
                "today" -> R.string.discussion_search_period_today
                "week" -> R.string.discussion_search_period_week
                "month" -> R.string.discussion_search_period_month
                else -> R.string.discussion_search_period_all
            }
            online.kourassa.app.ui.kit.FilterPill(stringResource(periodLabel), period != "all", onClick = { period = next.getValue(period) })
            if (chan != null && !lockChannel) online.kourassa.app.ui.kit.FilterPill(stringResource(R.string.discussion_search_channelClear), false, onClick = { chan = null })
        }
        HorizontalDivider(color = c.border)
        val res = result
        LazyColumn(state = listState, modifier = Modifier.fillMaxWidth().heightIn(max = 560.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            when {
                !ready -> item { Text(stringResource(R.string.discussion_search_tooShort), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted, modifier = Modifier.padding(vertical = 8.dp)) }
                failure != null -> item {
                    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        ErrorText.text(failure)?.let { Banner(it, Tone.Danger) }
                        GhostButton(stringResource(R.string.discussion_search_retry), onClick = { tick++ })
                    }
                }
                res == null -> item { Text("…", color = c.fgMuted, modifier = Modifier.padding(vertical = 8.dp)) }
                loading && res.query != debounced -> item { Text("…", color = c.fgMuted, modifier = Modifier.padding(vertical = 8.dp)) }
                else -> {
                    val totals = res.totals
                    val partialDates = res.channels.filter { it.partial && it.searchedFrom != null }.mapNotNull { it.searchedFrom }
                    val partial = if (partialDates.isNotEmpty()) partialDates.max() else if (res.channels.any { it.partial }) "" else null
                    fun count(n: Int) = if (totals?.capped == true && n >= 1000) "1000+" else n.toString()
                    partial?.let { since ->
                        item(key = "partial") {
                            val day = Dates.parse(since)?.let { Dates.shortDay(it, zone) }
                            Banner(if (day == null) stringResource(R.string.discussion_search_partialNoDate) else tr(R.string.discussion_search_partial, "date" to day), Tone.Warning)
                        }
                    }
                    if (totals?.capped == true) item(key = "capped") { Banner(stringResource(R.string.discussion_search_capped), Tone.Neutral) }
                    val people = res.people.orEmpty()
                    if (totals != null && totals.all == 0 && people.isEmpty()) {
                        item(key = "empty") { Text(tr(R.string.discussion_search_empty, "q" to debounced), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted, modifier = Modifier.padding(vertical = 8.dp)) }
                    }
                    val peerOf = { id: String -> res.channels.firstOrNull { it.id == id } }
                    val chanLabel = @Composable { id: String ->
                        val ch = peerOf(id)
                        if (ch?.kind == "dm") tr(R.string.discussion_search_privateWith, "name" to (ch.memberName ?: "")) else stringResource(R.string.discussion_allClass)
                    }
                    val matching = res.channels.filter { it.matches > 0 }
                    if (searchScope == "all" && chan == null && matching.isNotEmpty()) {
                        item(key = "h-conv") { SearchHeading(tr(R.string.discussion_search_section_conversations, "count" to matching.size)) }
                        items(matching, key = { "c" + it.id }) { ch ->
                            val name = if (ch.kind == "dm") ch.memberName.orEmpty() else stringResource(R.string.discussion_allClass)
                            val sub = trp(R.plurals.discussion_search_matches, ch.matches) + if (ch.partial) " · " + stringResource(R.string.discussion_search_recentOnly) else ""
                            online.kourassa.app.ui.kit.ListRow(name, subtitle = sub, icon = if (ch.kind == "dm") R.drawable.ic_person else R.drawable.ic_groups, onClick = { chan = ch.id })
                        }
                    }
                    if ((searchScope == "all" || searchScope == "messages") && messageHits.isNotEmpty()) {
                        item(key = "h-msg") { SearchHeading(tr(R.string.discussion_search_section_messages, "count" to (totals?.let { count(it.messages) } ?: messageHits.size.toString()))) }
                        items(messageHits, key = { "m" + it.id }) { h ->
                            val who = if (h.mine) stringResource(R.string.discussion_search_you) else (h.sender?.name ?: stringResource(R.string.chat_accountDeleted))
                            Column(
                                Modifier.fillMaxWidth().heightIn(min = 48.dp).clickable(onClickLabel = stringResource(R.string.discussion_search_openConversation)) { onJump(h.channelId, h.id) }
                                    .padding(vertical = 8.dp),
                            ) {
                                Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                                    Text(who, style = MaterialTheme.typography.labelLarge, color = c.fg)
                                    Text(chanLabel(h.channelId), style = MaterialTheme.typography.labelSmall, color = c.fgMuted, maxLines = 1, modifier = Modifier.weight(1f))
                                    Dates.parse(h.createdAt)?.let { Text(Dates.dateTime(it, zone), style = MaterialTheme.typography.labelSmall, color = c.fgMuted) }
                                }
                                Text(markedText(h.excerpt), style = MaterialTheme.typography.bodyMedium, color = c.fgMuted, maxLines = 2)
                            }
                        }
                    }
                    if ((searchScope == "all" || searchScope == "people") && people.isNotEmpty()) {
                        item(key = "h-ppl") { SearchHeading(tr(R.string.discussion_search_section_people, "count" to people.size)) }
                        items(people, key = { "p" + it.id }) { x ->
                            val dm = x.dmChannelId
                            val hint = stringResource(
                                when {
                                    x.id == meId -> R.string.discussion_search_you
                                    dm != null -> R.string.discussion_search_openDm
                                    x.role == "professor" -> R.string.chat_professor
                                    else -> R.string.discussion_search_noDm
                                },
                            )
                            val open = if (dm != null && onOpenDm != null && x.id != meId) ({ onOpenDm(dm, x.name.text) }) else null
                            Row(
                                Modifier.fillMaxWidth().heightIn(min = 48.dp).then(if (open != null) Modifier.clickable(onClick = open) else Modifier).padding(vertical = 8.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                online.kourassa.app.ui.kit.Avatar(x.name.text, size = 36.dp)
                                Column(Modifier.weight(1f)) {
                                    Text(markedText(x.name), style = MaterialTheme.typography.titleSmall, color = c.fg, maxLines = 1)
                                    x.altName?.let { Text(markedText(it), style = MaterialTheme.typography.bodySmall, color = c.fgMuted, maxLines = 1) }
                                    Text(hint, style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                                }
                            }
                        }
                    }
                    if ((searchScope == "all" || searchScope == "files") && fileHits.isNotEmpty()) {
                        item(key = "h-files") { SearchHeading(tr(R.string.discussion_search_section_files, "count" to (totals?.let { count(it.files) } ?: fileHits.size.toString()))) }
                        items(fileHits, key = { "f" + it.messageId }) { h ->
                            val size = android.text.format.Formatter.formatShortFileSize(context, h.file.size)
                            val whenText = Dates.parse(h.createdAt)?.let { Dates.dateTime(it, zone) }.orEmpty()
                            Row(Modifier.fillMaxWidth().heightIn(min = 48.dp), verticalAlignment = Alignment.CenterVertically) {
                                Column(
                                    Modifier.weight(1f).clickable(onClickLabel = stringResource(R.string.discussion_search_openConversation)) { onJump(h.channelId, h.messageId) }.padding(vertical = 8.dp),
                                ) {
                                    Text(markedText(h.name), style = MaterialTheme.typography.titleSmall, color = c.fg, maxLines = 1)
                                    Text(tr(R.string.discussion_search_sharedBy, "name" to (h.sender?.name ?: stringResource(R.string.chat_accountDeleted)), "when" to whenText, "size" to size), style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                                }
                                IconButton(onClick = { openFile("/app/files/${h.file.id}", h.file.name, h.file.mime) }) {
                                    Icon(painterResource(R.drawable.ic_download), tr(R.string.chat_download, "name" to h.file.name), tint = c.fgMuted)
                                }
                            }
                        }
                    }
                    if (searchScope == "all" && totals != null) {
                        if (messageHits.size < totals.messages) item(key = "all-msg") { GhostButton(stringResource(R.string.discussion_search_seeAllMessages), onClick = { searchScope = "messages" }) }
                        if (fileHits.size < totals.files) item(key = "all-files") { GhostButton(stringResource(R.string.discussion_search_seeAllFiles), onClick = { searchScope = "files" }) }
                    }
                    if ((searchScope == "messages" || searchScope == "files") && cursor.isNotEmpty()) {
                        item(key = "more") {
                            GhostButton(stringResource(R.string.discussion_search_more), enabled = !moreBusy, onClick = {
                                moreBusy = true
                                scope.launch {
                                    when (val r = graph.chatApi.search(classId, params(cursor))) {
                                        is ApiResult.Ok -> {
                                            if (searchScope == "files") {
                                                fileHits = fileHits + r.value.files?.hits.orEmpty().filter { n -> fileHits.none { it.messageId == n.messageId } }
                                                cursor = r.value.files?.nextCursor.orEmpty()
                                            } else {
                                                messageHits = messageHits + r.value.messages?.hits.orEmpty().filter { n -> messageHits.none { it.id == n.id } }
                                                cursor = r.value.messages?.nextCursor.orEmpty()
                                            }
                                        }
                                        else -> failure = r
                                    }
                                    moreBusy = false
                                }
                            })
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun SearchHeading(text: String) {
    Text(text, style = MaterialTheme.typography.labelSmall, color = KTheme.colors.fgMuted, modifier = Modifier.padding(top = 12.dp, bottom = 2.dp).semantics { heading() })
}

/** The files shared in a conversation (web SharedFiles): newest first, "Voir plus" reads the next page. */
@Composable
fun SharedFilesPanel(graph: AppGraph, channelId: String, modifier: Modifier = Modifier) {
    val c = KTheme.colors
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val openFile = rememberFileOpener(graph)
    val zone = graph.session.account?.activeOrgTimezone
    var files by remember(channelId) { mutableStateOf<List<online.kourassa.app.api.ChatSharedFile>?>(null) }
    var more by remember(channelId) { mutableStateOf(false) }
    var failed by remember(channelId) { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    LaunchedEffect(channelId) {
        when (val r = graph.chatApi.sharedFiles(channelId)) {
            is ApiResult.Ok -> { files = r.value.files; more = r.value.more }
            else -> failed = true
        }
    }
    Column(modifier.fillMaxWidth().padding(horizontal = 16.dp).testTag("chat-files"), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Text(stringResource(R.string.discussion_files_title), style = MaterialTheme.typography.titleLarge, color = c.fg, modifier = Modifier.semantics { heading() })
        val list = files
        when {
            failed -> Text(stringResource(R.string.discussion_files_error), color = c.dangerFg)
            list == null -> Text("…", color = c.fgMuted)
            list.isEmpty() -> Text(stringResource(R.string.discussion_files_empty), color = c.fgMuted)
            else -> LazyColumn(Modifier.fillMaxWidth().heightIn(max = 560.dp)) {
                items(list, key = { it.messageId }) { f ->
                    val meta = android.text.format.Formatter.formatShortFileSize(context, f.file.size) + (Dates.parse(f.createdAt)?.let { " · " + Dates.dateTime(it, zone) } ?: "")
                    Row(
                        Modifier.fillMaxWidth().heightIn(min = 48.dp).clickable(onClickLabel = tr(R.string.chat_download, "name" to f.file.name)) { openFile("/app/files/${f.file.id}", f.file.name, f.file.mime) }
                            .padding(vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Icon(painterResource(R.drawable.ic_download), contentDescription = null, tint = c.fgMuted, modifier = Modifier.size(20.dp))
                        Column(Modifier.weight(1f)) {
                            Text(f.file.name, style = MaterialTheme.typography.titleSmall, color = c.fg, maxLines = 1)
                            Text(meta, style = MaterialTheme.typography.labelSmall, color = c.fgMuted)
                        }
                    }
                }
                if (more) item(key = "more") {
                    GhostButton(stringResource(R.string.discussion_files_more), enabled = !busy, onClick = {
                        busy = true
                        scope.launch {
                            val r = graph.chatApi.sharedFiles(channelId, list.lastOrNull()?.messageId)
                            if (r is ApiResult.Ok) {
                                files = list + r.value.files.filter { n -> list.none { it.messageId == n.messageId } }
                                more = r.value.more
                            }
                            busy = false
                        }
                    })
                }
            }
        }
    }
}
